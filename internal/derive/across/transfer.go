package across

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The transfer of one op: what its reads give, its value, what its
// writes write, and the contents of the cells it defines.

// readValue is what read access x gives: an aggregate's object; for a pointer-like cell its contents (the written
// value when the read is Exact), the function's writes of the key when a container of the cell, or any aggregate,
// was written whole, what the cell of a library result holds when the call's rule says so (heldCell), and the
// object read from state when a base object is given (and is no such result), or exposed at the read, or, in a
// language of model.UnitInheritedMembers, when a member of an object made here may still hold its creation state
// (inherits); nothing for any other cell. A read through an Open base is Open.
func (a *fn) readValue(x access) setID {
	o, m := a.org, a.m
	base := a.baseSet(x)
	if _, open := o.ss.isOpen(base); open {
		return base
	}
	if a.inPlace(x.cell) {
		return a.cellObject(x, base)
	}
	if !a.pointerLike(x.cell) {
		return emptySet
	}
	ou := m.ops[x.op]
	own := m.reach[ou.off]
	inherited := a.inherits(x, base, own)
	if !o.lost[x.op] && !inherited {
		if dOp, dAcc, ok := a.exact(x); ok {
			return o.xv[dOp][dAcc]
		}
		o.lost[x.op] = true
	}
	s := a.content(m.uses[ou.off], own)
	other := model.NoIndex
	whole := partition{key: a.typed(model.PartitionDeref, x.cell), flavor: model.FlavorWhole} // stores of the cell's type
	for u := ou.off + 1; u < ou.off+ou.nRead; u++ {
		a.w.Add(1)
		v := m.uses[u]
		switch p := a.pt.rows[v]; {
		case p.kind == model.PartitionOtherCode:
			other = m.reach[u]
		case p.kind == model.PartitionWholeWrite && m.reach[u] != model.NoIndex: // an aggregate written whole may hold the cell
			s = o.ss.union(s, o.all[x.key])
		case markers[p.kind]:
		case p == whole: // a store of the cell's whole type through a pointer: no place's own write (throughContent)
			s = o.ss.union(s, a.throughContent(v, m.reach[u]))
		case p.flavor == model.FlavorCell:
			s = o.ss.union(s, a.content(v, m.reach[u]))
		case p.flavor == model.FlavorWhole && m.reach[u] != model.NoIndex: // a container of the cell written whole
			s = o.ss.union(s, o.all[x.key])
		}
	}
	held := false // every base object is a library result whose rule says what this cell of it holds, untouched since
	if len(a.held) > 0 {
		var v setID
		v, held = a.heldCell(x, base, other)
		s = o.ss.union(s, v)
	}
	if len(a.shared) > 0 && !held {
		var v setID
		v, held = a.sharedElem(x, base, other)
		s = o.ss.union(s, v)
	}
	if !held && (inherited || a.hasFlag(base, model.ObjGiven) || x.exposed && a.hasFlag(base, model.ObjExposed)) {
		s = o.ss.union(s, a.readObject(x, base, own, a.beforeLocks(other)))
	}
	return s
}

// inherits reports whether member read x, through base, may read a member of an object made here that holds its
// creation state, in a language of model.UnitInheritedMembers: a member no write made the object's own is its
// prototype's (ECMA-262 OrdinaryGet), put there by other code (a class's methods, Object.prototype's), never the
// zero value. It holds when base has an object made here and the creation state — the creation's definition or
// the function's entry, whose state an object made here holds before its creation — reaches the read's own
// variable (own) on some path through merges.
func (a *fn) inherits(x access, base setID, own uint32) bool {
	if a.sem&model.UnitInheritedMembers == 0 || x.key.kind != model.PartitionField {
		return false
	}
	o := a.org
	made := false
	for _, r := range o.ss.at(base) {
		a.w.Add(1)
		made = made || o.os.rows[r].kind == model.ObjAlloc
	}
	if !made {
		return false
	}
	m := a.m
	v := m.uses[m.ops[x.op].off]
	// a walk back from own through the merges' incoming nodes, with a stack of its own (a merge chain
	// is as long as the function)
	seen := map[uint32]bool{}
	stack := []uint32{own}
	for len(stack) > 0 {
		a.w.Add(1)
		n := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		switch {
		case n == model.NoIndex:
			return true
		case seen[n]:
			continue
		case n >= m.base:
			seen[n] = true
			ins := m.pl.In[n-m.base]
			for k := len(ins) - 1; k >= 0; k-- { // the first incoming node is visited first, as the recursion did
				a.w.Add(1)
				stack = append(stack, ins[k])
			}
			continue
		}
		if d, ok := m.def(int(n), v); ok && d.acc >= 0 && creation(a.b, m.acc[d.op][d.acc]) {
			return true
		}
	}
	return false
}

// written is the value write access x of op i writes; rv is the value of the op's read access (an append of a
// spread slice, a copy).
func (a *fn) written(i int, x access, rv setID) setID {
	ops := &a.b.Ops
	switch k := ops.Kind[i]; {
	case k == model.OpDefine || k == model.OpAssign || k == model.OpGlobalWrite || k == model.OpStore || k == model.OpChanSend,
		k == model.OpElemWrite && x.key.kind == model.PartitionMapKey:
		return a.of(ops.B[i])
	case k == model.OpParam || k == model.OpCaptureIn:
		return a.org.val[i]
	case k == model.OpFieldWrite || k == model.OpElemWrite:
		return a.of(ops.C[i])
	case k == model.OpAppend && ops.Flags[i]&model.OpSpread == 0, packedSlice(ops, i):
		s := emptySet
		for _, e := range a.extra(i) {
			a.w.Add(1)
			s = a.org.ss.union(s, a.of(e))
		}
		return s
	case k == model.OpAppend || k == model.OpCopyElems:
		return rv
	}
	return emptySet // a fresh conversion's elements, a removal: no value
}

// packedSlice reports whether op i is the slice a variadic call packs its trailing arguments into: a fresh
// collection whose elements are its operands, written where it is made.
func packedSlice(ops *model.Ops, i int) bool {
	return ops.Kind[i] == model.OpConstructCollection && model.CollectionForm(ops.Sub[i]) == model.CollectionVariadic
}

// transfer evaluates op i: its reads, its value, its writes and the contents of the cells it defines, then the
// flags it raises. It reports whether an origin or a content changed.
func (a *fn) transfer(i int) bool {
	o, m := a.org, a.m
	xs := m.acc[i]
	changed := false
	rv := emptySet
	for xi, x := range xs {
		a.w.Add(1)
		if !x.write {
			rv = a.readValue(x)
			changed = a.setAccess(i, xi, rv) || changed
		}
	}
	changed = a.setVal(uint32(i), a.value(i, rv)) || changed
	for xi, x := range xs {
		a.w.Add(1)
		if x.write {
			changed = a.setAccess(i, xi, a.written(i, x, rv)) || changed
		}
	}
	ou := m.ops[i]
	for u := ou.off; u < ou.off+ou.n; u++ {
		a.w.Add(1)
		v := m.uses[u]
		def, ok := m.def(i, v)
		if !ok || def.use != int(u) || def.acc < 0 || !a.holds(v) {
			continue
		}
		j := m.defAt[[2]int{i, v}]
		c := o.ss.union(o.xv[i][def.acc], a.content(v, m.reach[u]))
		t := a.throughContent(v, m.reach[u])
		if xs[def.acc].form != formPlace {
			t = o.ss.union(o.xv[i][def.acc], t)
		}
		if o.cDef[j] != c || o.tDef[j] != t {
			o.cDef[j], o.tDef[j], changed = c, t, true
		}
	}
	a.raise(i, xs)
	return changed
}

func (a *fn) setAccess(i, xi int, s setID) bool {
	if a.org.xv[i][xi] == s {
		return false
	}
	a.org.xv[i][xi] = s
	return true
}

// value is op i's own value's origins (§1.4's table); rv is the value of its read access.
func (a *fn) value(i int, rv setID) setID {
	ops := &a.b.Ops
	t := ops.Type[i]
	o := a.org
	if (a.runsCode(i) || a.runsOwn(i) && a.mayBeWrittenHere(i)) && ops.Type[i] != model.NoType {
		return o.ss.open(model.ReasonNotBuilt) // a callable its operand's type chooses may make the value
	}
	switch ops.Kind[i] {
	case model.OpParam:
		l := model.LocalIx(ops.A[i])
		if a.inPlace(t) {
			return a.storageOf(l)
		}
		if a.tracked(t) {
			return a.one(o.os.intern(model.ObjParam, uint32(i), model.ObjSingle|model.ObjGiven, emptySet, key{}))
		}
	case model.OpCaptureIn:
		l := model.LocalIx(ops.A[i])
		if a.sharedCapture(i) || a.inPlace(t) {
			return a.storageOf(l)
		}
		if a.tracked(t) {
			return a.one(o.os.intern(model.ObjCapture, uint32(i), model.ObjSingle|model.ObjGiven, emptySet, key{}))
		}
	case model.OpLiteral, model.OpZero:
		if a.aggregateConstant(i) {
			return a.alloc(i, 0)
		}
	case model.OpUse:
		if a.storage[model.LocalIx(ops.A[i])] {
			return rv
		}
		if d, ok := o.useDef[uint32(i)]; ok && a.tracked(t) {
			return o.val[d]
		}
	case model.OpElemRead:
		if model.ElemAccess(ops.Sub[i]) == model.ElemMember {
			return o.ss.open(model.ReasonNotBuilt) // a member named by a run-time key: no cell is modelled
		}
		return rv
	case model.OpIterElem:
		switch a.iterSource(i) {
		case model.IterProtocol, model.IterAsyncProtocol:
			// what the iterator hands out at each step: given at the step by the code its iterator method runs (link's
			// rows of the step op name that method, or are Open), never the iterated value itself
			if !a.tracked(t) {
				return emptySet
			}
			return a.one(o.os.intern(model.ObjResult, uint32(ops.A[i]), a.singleUnlessLoop(uint32(ops.A[i]))|model.ObjGiven, emptySet, key{}))
		case model.IterInvalid, model.IterSlice, model.IterArray, model.IterArrayPointer, model.IterMap,
			model.IterChannel, model.IterInteger, model.IterIntegerRange, model.IterFunction, model.IterUnknown:
		case model.IterKeys, model.IterString: // never an IterElem: an OpIterDerived (model validation)
		}
		return rv
	case model.OpIterDerived:
		// a member name or a code point: a string or a number the language computes from the iterated value (its
		// schema's operand), no object
		return emptySet
	case model.OpGlobalRead, model.OpFieldRead, model.OpLoad, model.OpIterKey, model.OpChanRecv:
		return rv
	case model.OpAwait, model.OpYield:
		// what the awaited computation settles to, the value a generator is resumed with: given by other code, never the operand's origins (a promise is not the value it settles to)
		if !a.tracked(t) {
			break
		}
		if ops.Kind[i] == model.OpAwait && a.readsFulfilled(i) {
			return rv // an await of a promise gives what its read of the promise's elements gives (awaitReads)
		}
		// a library call's rule states what awaiting it gives (an async method's result): an aliased result is its input
		if x := ops.A[i]; ops.Kind[i] == model.OpAwait && a.valid(x) && ops.Kind[x] == model.OpCall {
			if s, ok := a.aliased(int(x), 0); ok {
				return s
			}
		}
		return a.callResult(i)
	case model.OpCatch:
		return a.caught(i)
	case model.OpSlice, model.OpTypeAssert:
		return a.of(ops.A[i])
	case model.OpAppend:
		return o.ss.union(a.of(ops.A[i]), a.alloc(i, 0))
	case model.OpCall, model.OpOpaqueCall:
		if !a.tracked(t) {
			break
		}
		if s, ok := a.aliased(i, 0); ok && a.kind(t) != model.TypeTuple {
			return s // the input the result is (catalog.Result.Alias); a tuple's slots are its OpExtracts'
		}
		return a.callResult(i)
	case model.OpExtract:
		if !a.tracked(t) {
			return emptySet
		}
		if k := ops.Kind[ops.A[i]]; k == model.OpCall || k == model.OpOpaqueCall {
			if s, ok := a.aliased(int(ops.A[i]), uint32(ops.B[i])); ok {
				return s
			}
			return a.callResult(i)
		}
		return a.of(ops.A[i])
	case model.OpOperator:
		if !a.tracked(t) {
			return emptySet
		}
		s := o.ss.union(a.of(ops.A[i]), a.of(ops.B[i]))
		for _, e := range a.extra(i) {
			a.w.Add(1)
			s = o.ss.union(s, a.of(e))
		}
		return s
	case model.OpConvert:
		return a.converted(i)
	case model.OpConstructObject, model.OpConstructCollection, model.OpChanMake:
		return a.alloc(i, 0)
	case model.OpClosure:
		return a.one(o.os.intern(model.ObjClosure, uint32(i), a.singleUnlessLoop(uint32(i)), emptySet, key{}))
	case model.OpFuncRef:
		switch form := model.FuncRefForm(ops.Sub[i]); {
		case form == model.FuncRefMethodValue:
			// a method value is the method bound to its receiver when it is made: one object per op, as a closure
			return a.one(o.os.intern(model.ObjBound, uint32(i), a.singleUnlessLoop(uint32(i)), emptySet, key{}))
		case form == model.FuncRefUnbound:
			// a method read as a value with no receiver bound: one object per op, as a method value
			return a.one(o.os.intern(model.ObjUnbound, uint32(i), a.singleUnlessLoop(uint32(i)), emptySet, key{}))
		case funcObject(form):
			return a.one(o.os.intern(model.ObjFunction, o.funcs[funcKey{sym: model.SymIx(ops.A[i]), form: form}], model.ObjSingle, emptySet, key{}))
		}
	case model.OpAddrLocal:
		return a.storageOf(model.LocalIx(ops.A[i]))
	case model.OpAddrGlobal:
		return a.placeSet(i)
	case model.OpAddrField:
		return a.interior(i, a.of(ops.A[i]), a.fieldKey(model.SymIx(ops.B[i])))
	case model.OpAddrElem:
		return a.interior(i, a.of(ops.A[i]), a.elemKey(i))
	case model.OpRecover:
		return a.callResult(i) // the value a recover receives: given at the op, as a caught value is (caught)
	case model.OpOpaqueValue:
		return o.ss.open(a.b.Opaques.Reason[ops.A[i]])
	case model.OpMerge:
		s := emptySet
		ex := a.extra(i)
		for j := 1; j < len(ex); j += 2 {
			a.w.Add(1)
			s = o.ss.union(s, a.of(ex[j]))
		}
		return s
	case model.OpInvalid, model.OpDefine, model.OpAssign, model.OpGlobalWrite, model.OpFieldWrite, model.OpElemWrite,
		model.OpCopyElems, model.OpInvalidate, model.OpStore, model.OpIterNext, model.OpChanSend, model.OpChanClose,
		model.OpOpaqueStmt, model.OpCleanup, model.OpCopyMembers:
	}
	return emptySet
}

// converted is a conversion's origins: a fresh collection or array is created; an aggregate boxed into an interface
// is a copy of its cells (given: this function did not write them there); an unsafe reinterpretation is Open; any
// other conversion keeps its operand's origins.
func (a *fn) converted(i int) setID {
	ops := &a.b.Ops
	switch model.ConvertKind(ops.Sub[i]) {
	case model.ConvertStringToBytes, model.ConvertStringToRunes, model.ConvertSliceToArray:
		return a.alloc(i, 0)
	case model.ConvertReinterpret:
		return a.org.ss.open(model.ReasonUnsafeAccess)
	case model.ConvertToInterface:
		if a.inPlace(a.typeOf(ops.A[i])) {
			return a.alloc(i, model.ObjGiven)
		}
	case model.ConvertBytesToString, model.ConvertRunesToString, model.ConvertIntToString:
		return emptySet
	case model.ConvertCoerce:
		return emptySet // the coerced value is a string, a number or a boolean
	case model.ConvertInvalid, model.ConvertValue, model.ConvertSliceToArrayPointer, model.ConvertTypeOnly:
		// ConvertTypeOnly changes nothing at run time: the operand's own origins
	}
	return a.of(ops.A[i])
}
