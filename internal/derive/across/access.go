package across

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What each op's memory accesses touch: an access is a read or a write of one
// cell; it uses the variables whose definitions a read of the cell may see and defines the variables whose reads
// may see it. A write also uses every variable it defines and every variable a read of its cell uses, so the node
// before it is known.

// form is how an access reaches its cell.
type form uint8

// Access forms.
const (
	formPart  form = iota + 1 // a field or element cell below a base value: its levels and its root are containers of it
	formDeref                 // what a pointer points at: a load or a store
	formPlace                 // a local's storage or a package variable
	formFlat                  // a map value or key, a channel element: no container of it is a cell of this function
)

// access is one memory access of an op.
type access struct {
	op      uint32
	write   bool
	form    form
	key     key           // the cell's key
	base    model.Operand // the value the cell is reached through (formPart: below; formDeref: the pointer; formFlat: the map or channel); NoOperand for a place and a fresh collection
	at      uint32        // the op whose operand base is (an iteration's element and key: its OpIterNext); op for a place
	slot    uint32        // which operand of op at base is (Origins.Operand); 0 for a place; NoIndex for a fresh collection
	cell    model.TypeIx  // the type of what the cell holds
	exposed bool          // its base is exposed at the op (exposure.go): it uses the other-code variable
	owner   uint32        // 1 + the private object its base is exactly (private.go): it touches that object's variables only; 0 for none
	// under, for a library call's access of a declared cell below its operand by more than one level
	// (catalog.Endpoint.Depth), and for each load before the last one: 1 + the op's load access whose value its base
	// is (base is then NoOperand and slot the operand the levels start from); 0 for none
	under uint32
	// maybe: a write the op may not make (a library writing what a function it invokes returns: the invocation is
	// conditional, repeated or after the call, callbackStores), so it never replaces its cell
	maybe bool
	// field: a load or store through a pointer to one field or element of a private object (r := &s.n; *r = 7). The
	// access is then one of that field: key is the field's, and its containers those of the field (containers)
	field bool
}

// accesses are op i's memory accesses, a read before a write of the same op. An op not modelled and a
// synchronisation point have none: they define the other-code variable (otherCode); so does a call, which has the
// reads its library callee's rule states and no other.
func (a *fn) accesses(i int) []access {
	o := &a.b.Ops
	t := o.Type[i]
	op := uint32(i)
	// through is a base: operand slot of op at.
	type through struct {
		at, slot uint32
	}
	own := func(slot uint32) through { return through{at: op, slot: slot} }
	operand := func(t through) model.Operand { return a.operand(int(t.at), t.slot) }
	part := func(write bool, k key, t through, cell model.TypeIx) access {
		return access{op: op, write: write, form: formPart, key: k, base: operand(t), at: t.at, slot: t.slot, cell: cell}
	}
	flat := func(write bool, k key, t through, cell model.TypeIx) access {
		return access{op: op, write: write, form: formFlat, key: k, base: operand(t), at: t.at, slot: t.slot, cell: cell}
	}
	place := func(write bool, cell model.TypeIx) access {
		return access{op: op, write: write, form: formPlace, key: a.typed(model.PartitionDeref, cell), base: model.NoOperand, at: op, cell: cell}
	}
	deref := func(write bool, cell model.TypeIx) access {
		return access{op: op, write: write, form: formDeref, key: a.typed(model.PartitionDeref, cell), base: o.A[i], at: op, cell: cell}
	}
	iter := through{at: uint32(o.A[i]), slot: 0} // an iteration's element or key: the iterated value, its OpIterNext's operand
	switch o.Kind[i] {
	case model.OpUse: // a local's storage is one cell of the local's own type, whatever type a use gives its value
		if l := model.LocalIx(o.A[i]); a.storage[l] {
			return []access{place(false, a.b.Locals.Type[l])}
		}
	case model.OpDefine, model.OpAssign:
		if l := model.LocalIx(o.A[i]); a.storage[l] {
			return []access{place(true, a.b.Locals.Type[l])}
		}
	case model.OpParam:
		if l := model.LocalIx(o.A[i]); a.storage[l] {
			return []access{place(true, a.b.Locals.Type[l])}
		}
	case model.OpCaptureIn:
		byRef := a.sharedCapture(i) // the parent's variable itself: nothing is written
		if l := model.LocalIx(o.A[i]); a.storage[l] && !byRef {
			return []access{place(true, a.b.Locals.Type[l])}
		}
	case model.OpGlobalRead:
		return []access{place(false, t)}
	case model.OpGlobalWrite:
		return []access{place(true, a.typeOf(o.B[i]))}
	case model.OpLoad:
		return []access{deref(false, t)}
	case model.OpStore:
		return []access{deref(true, or(a.pointee(a.typeOf(o.A[i])), a.typeOf(o.B[i])))}
	case model.OpFieldRead:
		return []access{part(false, a.fieldKey(model.SymIx(o.B[i])), own(0), a.fieldCell(model.SymIx(o.B[i]), t))}
	case model.OpFieldWrite:
		return []access{part(true, a.fieldKey(model.SymIx(o.B[i])), own(0), a.fieldCell(model.SymIx(o.B[i]), a.typeOf(o.C[i])))}
	case model.OpElemRead:
		switch model.ElemAccess(o.Sub[i]) {
		case model.ElemMapIndex, model.ElemMapIndexOk:
			return []access{flat(false, a.mapVal(i), own(0), a.mapValType(i))}
		case model.ElemIndex:
			return []access{part(false, a.elemKey(i), own(0), t)}
		case model.ElemStringIndex: // a string's byte: a value, no cell
		case model.ElemMember: // a member named by a run-time key: no cell is modelled (its value is Open, transfer.go)
		case model.ElemInvalid:
		}
	case model.OpElemWrite:
		if model.ElemStore(o.Sub[i]) == model.StoreMap {
			return []access{flat(true, a.mapVal(i), own(0), a.mapValType(i)), flat(true, a.mapKey(i), own(0), a.mapKeyType(i))}
		}
		if a.sem&model.UnitIndexedMaps != 0 && a.kind(a.typeOf(o.A[i])) == model.TypeMap {
			// a subscript store into a map in a language storing a map's entries as its elements (mapValues): the
			// value goes to its element cells, the key to its key cells, which its iteration and keys read
			return []access{part(true, a.elemKey(i), own(0), a.elemType(i)), flat(true, a.mapKey(i), own(0), a.mapKeyType(i))}
		}
		return []access{part(true, a.elemKey(i), own(0), a.elemType(i))}
	case model.OpAppend: // the write goes through the append's own value: the old array or the fresh one
		e := a.elemType(i)
		w := access{op: op, write: true, form: formPart, key: a.elemKey(i), base: model.NoOperand, at: op, slot: model.NoIndex, cell: e}
		if xs := a.extra(i); o.Flags[i]&model.OpSpread != 0 && len(xs) > 0 {
			return []access{part(false, a.elemKey(i), own(3+uint32(len(xs)-1)), e), w}
		}
		return []access{w}
	case model.OpCopyElems:
		e := a.elemType(i)
		return []access{part(false, a.elemKey(i), own(1), e), part(true, a.elemKey(i), own(0), e)}
	case model.OpInvalidate:
		if a.kind(a.typeOf(o.A[i])) == model.TypeMap || model.InvalidateForm(o.Sub[i]) == model.InvalidateMapDelete {
			return []access{flat(true, a.mapVal(i), own(0), a.mapValType(i)), flat(true, a.mapKey(i), own(0), a.mapKeyType(i))}
		}
		return []access{part(true, a.elemKey(i), own(0), a.elemType(i))}
	case model.OpIterKey:
		if a.iterSource(i) == model.IterMap {
			return []access{flat(false, a.mapKey(i), iter, a.mapKeyType(i))}
		}
	case model.OpIterElem:
		switch a.iterSource(i) {
		case model.IterMap:
			return []access{flat(false, a.mapVal(i), iter, a.mapValType(i))}
		case model.IterSlice, model.IterArray, model.IterArrayPointer:
			return []access{part(false, a.elemKey(i), iter, t)}
		case model.IterChannel:
			return []access{flat(false, a.typed(model.PartitionChanElem, t), iter, t)}
		case model.IterInteger, model.IterIntegerRange, model.IterFunction, model.IterUnknown, model.IterInvalid: // no cell
		case model.IterProtocol, model.IterAsyncProtocol:
			// an iterator protocol's element is what its next call returns (its value is Open, transfer.go)
		case model.IterKeys, model.IterString: // never an IterElem: an OpIterDerived (model validation)
		}
	case model.OpChanSend, model.OpChanClose: // a close writes the element cell with no value: a receive after it gets the zero value
		e := a.chanElemType(i)
		return []access{flat(true, a.typed(model.PartitionChanElem, e), own(0), e)}
	case model.OpChanRecv:
		e := a.chanElemType(i)
		return []access{flat(false, a.typed(model.PartitionChanElem, e), own(0), e)}
	case model.OpConvert:
		var xs []access
		if elemReads[model.ConvertKind(o.Sub[i])] {
			xs = append(xs, part(false, a.elemKey(i), own(0), a.elemType(i)))
		}
		if freshConversions[model.ConvertKind(o.Sub[i])] {
			e := a.elem(t)
			xs = append(xs, access{op: op, write: true, form: formPart, key: a.typed(model.PartitionElem, e), base: model.NoOperand, at: op, slot: model.NoIndex, cell: e})
		}
		return xs
	case model.OpConstructCollection:
		if packedSlice(o, i) { // a variadic call's packed slice: a write of the fresh collection's elements, its operands
			e := a.elem(t)
			return []access{{op: op, write: true, form: formPart, key: a.typed(model.PartitionElem, e), base: model.NoOperand, at: op, slot: model.NoIndex, cell: e}}
		}
	case model.OpConstructObject:
		// its creation: a whole write of the aggregate it makes, which covers every part (covered): a read of a cell
		// of the object reaches the state it was made with (zero; a literal's fields are FieldWrite ops after it), never
		// the function's entry state
		if c := or(a.pointee(t), t); a.aggregate(c) {
			return []access{{op: op, write: true, form: formPart, key: a.typed(model.PartitionDeref, c), base: model.NoOperand, at: op,
				slot: model.NoIndex, cell: c}}
		}
	case model.OpAddrElem, model.OpAddrField, model.OpAddrGlobal, model.OpAddrLocal, model.OpChanMake, model.OpClosure,
		model.OpExtract, model.OpFuncRef, model.OpLiteral, model.OpMerge,
		model.OpOperator, model.OpRecover, model.OpSlice, model.OpTypeAssert, model.OpZero, model.OpIterDerived:
		// values only: no cell is read or written (an iteration's member name or code point is computed from the
		// iterated value, held in no cell of it)
	case model.OpCall:
		// other code (otherCode); a library call also reads what its rule's rows say it reads (libraryReads)
		return append([]access(nil), a.libAcc[i]...)
	case model.OpOpaqueCall, model.OpOpaqueStmt, model.OpOpaqueValue, model.OpIterNext, model.OpCleanup:
		// other code (otherCode), or the step of an iteration: no cell of this function
	case model.OpAwait:
		// other code (otherCode): a suspension lets other code run; an await of a promise reads its rejection cell
		// (awaitReads), what it raises when the promise rejects
		return append([]access(nil), a.libAcc[i]...)
	case model.OpYield, model.OpCopyMembers:
		// other code (otherCode): a suspension lets other code run; a member copy's cells are not modelled, so it
		// counts as code this function does not see
	case model.OpCatch:
		// the raised value in flight: a value only (its origins: caught, calls.go)
	}
	return nil
}

// otherCode reports whether op i runs code this function does not see, or lets another goroutine's writes become
// visible: a call (not a deferred one: it runs at the exit, after every read of this function; a spawned call
// does), an opaque op, a suspension point (model.Suspends: an await, a yield, a channel operation, a step of an
// iteration over a channel or an asynchronous iterator), a step of a range over a function (the iterator runs until
// its next yield: spec 5 row 25, a call of the ranged value), and the kinds of otherCodeKinds.
func (a *fn) otherCode(i int) bool {
	o := &a.b.Ops
	k := o.Kind[i]
	if k == model.OpCall || k == model.OpOpaqueCall {
		return model.CallMode(o.Sub[i]) != model.CallDefer
	}
	if o.IteratesFunction(i) {
		return true
	}
	if a.runsCode(i) || a.runsUnmarked(i) {
		return true // it may run a callable of the program its operand's type chooses
	}
	return model.Suspends(a.b, i) || otherCodeKinds[k]
}

// otherCodeKinds are the op kinds other than calls and suspension points that run code this function does not see.
var otherCodeKinds = map[model.OpKind]bool{model.OpOpaqueStmt: true, model.OpOpaqueValue: true,
	model.OpCleanup:     true, // the deferred calls run there
	model.OpCopyMembers: true} // a member copy is not modelled

// level is one container a cell sits in: an aggregate held in place under key, holding a value of type agg.
type level struct {
	key key
	agg model.TypeIx
}

// levels are the containers of the cells below base, innermost first: each aggregate field or element read, and
// each field or element address, on the way from base back to a value that is none of them; then root, the type
// of the whole cell that value is (what a pointer points at, an aggregate value itself). hasRoot is false when the
// value is neither (a slice, a map). outermost is true when that value is an aggregate value: its cell is no part of
// another object.
func (a *fn) levels(base model.Operand) (lv []level, root model.TypeIx, hasRoot, outermost bool) {
	o := &a.b.Ops
	x := base
	for a.valid(x) {
		a.w.Add(1)
		i := int(x)
		var l level
		switch k := o.Kind[i]; {
		case k == model.OpFieldRead && a.aggregate(o.Type[i]):
			l = level{key: a.fieldKey(model.SymIx(o.B[i])), agg: o.Type[i]}
		case k == model.OpElemRead && model.ElemAccess(o.Sub[i]) == model.ElemIndex && a.aggregate(o.Type[i]):
			l = level{key: a.elemKey(i), agg: o.Type[i]}
		case k == model.OpElemRead && model.ElemAccess(o.Sub[i]) != model.ElemStringIndex && a.aggregate(o.Type[i]):
			l = level{key: a.mapVal(i), agg: o.Type[i]}
		case k == model.OpAddrField:
			l = level{key: a.fieldKey(model.SymIx(o.B[i])), agg: a.pointee(o.Type[i])}
		case k == model.OpAddrElem:
			l = level{key: a.elemKey(i), agg: a.pointee(o.Type[i])}
		default:
			t := o.Type[i]
			if p := a.pointee(t); a.kind(t) == model.TypePointer {
				return lv, p, true, false
			}
			if a.aggregate(t) {
				return lv, t, true, true
			}
			return lv, model.NoType, false, false
		}
		lv = append(lv, l)
		x = o.A[i]
	}
	return lv, model.NoType, false, false
}

// containers are the containers of the cell access x is of, innermost first, and the types of the whole cells they lie
// in (roots). They are those of the expression (levels), and for an access of a private object also those of the
// objects: the field objects from the access's own up to the object made here, whose types an expression leaves out
// where it goes on from a merge of addresses or from a value asserted to be of a variant. A load or store through a
// pointer to a field (access.field) has those of its object alone. inside is false for an access of no cell below a
// value.
func (a *fn) containers(x access) (lv []level, roots []model.TypeIx, inside bool) {
	var b setID
	switch {
	case x.field:
		b = a.org.os.rows[a.org.ss.at(a.baseSet(x))[0]].base
	case x.form != formPart || !a.valid(x.base):
		return nil, nil, false
	default:
		l, root, hasRoot, _ := a.levels(x.base)
		if lv = l; hasRoot {
			roots = []model.TypeIx{root}
		}
		if x.owner == 0 || a.exp == nil { // privacy assumed before the first solve is of accesses of the creation itself
			return lv, roots, true
		}
		b = a.baseSet(x)
	}
	for { // owned: every set up to the object made here has one member
		a.w.Add(1)
		ob := a.org.os.rows[a.org.ss.at(b)[0]]
		t := a.objectOf(ob)
		if ob.kind != model.ObjInterior {
			return lv, append(roots, t), true
		}
		lv = append(lv, level{key: ob.key, agg: t})
		b = ob.base
	}
}

// elemReads are the conversions that read their operand's elements: to a string from bytes or runes, a slice to an
// array.
var elemReads = map[model.ConvertKind]bool{model.ConvertBytesToString: true, model.ConvertRunesToString: true,
	model.ConvertSliceToArray: true}

// fieldCell is the type of what field s holds, where an access of it gives type t: t, or where that is unknown (a field that a library declares:
// Reverse(n).0) the type another access of the field in the body knows, if the types they know are all of cells with none below them, or
// none is. So the two are of one variable.
func (a *fn) fieldCell(s model.SymIx, t model.TypeIx) model.TypeIx {
	if t != model.NoType && !a.unknown(t) {
		return t
	}
	if a.fieldCells == nil {
		a.fieldCells = map[key]model.TypeIx{}
		split := map[key]bool{}
		o := &a.b.Ops
		for i, k := range o.Kind {
			var of model.TypeIx
			switch {
			case k == model.OpFieldRead:
				of = o.Type[i]
			case k == model.OpFieldWrite:
				of = a.typeOf(o.C[i])
			default:
				continue
			}
			f := a.fieldKey(model.SymIx(o.B[i]))
			a.w.Add(1)
			if of == model.NoType || a.unknown(of) || split[f] {
				continue
			}
			if before, ok := a.fieldCells[f]; ok && a.aggregate(before) != a.aggregate(of) {
				split[f] = true
				delete(a.fieldCells, f)
				continue
			} else if !ok {
				a.fieldCells[f] = of
			}
		}
	}
	if of, ok := a.fieldCells[a.fieldKey(s)]; ok {
		return of
	}
	return t
}

// own is the variable a write access defines for its own cell: its key's whole for an aggregate, else its cell (a
// private object's own when the access is of one).
func (a *fn) own(x access) partition {
	if x.form != formFlat && a.aggregate(x.cell) {
		return partition{key: x.key, flavor: model.FlavorWhole, owner: x.owner}
	}
	return partition{key: x.key, flavor: model.FlavorCell, owner: x.owner}
}

var (
	otherCodeVar = partition{key: key{kind: model.PartitionOtherCode}, flavor: model.FlavorCell}
	partWriteVar = partition{key: key{kind: model.PartitionPartWrite}, flavor: model.FlavorCell}
	wholeVar     = partition{key: key{kind: model.PartitionWholeWrite}, flavor: model.FlavorCell}
)

// touch is what access x uses (its own variable first) and, for a write, what it defines. A variable may be listed twice; the caller keeps the first. The
// other-code variable is used only where the access's base is exposed.
//
// An access of a cell of unknown type (a field that a library declares) may be of a cell with none below it: it uses, and
// defines, that variable of its key too. Another access of the same cell may know the type: the write of a number.
//
// The keys of an access name its cell's type and the containers on its own path. A pointer may also point inside
// another object, by a path the body does not show and through types it does not state (a named type's fields):
// a write whose outermost object is not known (a store, a part write through a pointer, a slice or a map) defines
// the part-write variable, which every whole read of an aggregate uses; a whole write of an aggregate defines the
// whole-write variable, which every field or element read, load and whole read of an aggregate uses.
func (a *fn) touch(x access) (uses, defs []partition) {
	if x.owner != 0 {
		return a.touchPrivate(x)
	}
	v := func(k key, f model.PartitionFlavor) partition { return partition{key: k, flavor: f} }
	agg := a.aggregate(x.cell)
	derefA := a.typed(model.PartitionDeref, x.cell)
	switch {
	case x.form == formFlat:
		uses = []partition{v(x.key, model.FlavorCell)}
		defs = []partition{v(x.key, model.FlavorCell)}
	case agg:
		uses = []partition{v(x.key, model.FlavorWhole), v(x.key, model.FlavorPart), v(derefA, model.FlavorWhole), v(derefA, model.FlavorPart),
			partWriteVar, wholeVar}
		defs = []partition{v(x.key, model.FlavorWhole), v(derefA, model.FlavorWhole), wholeVar}
		if a.unknown(x.cell) {
			uses, defs = append(uses, v(x.key, model.FlavorCell)), append(defs, v(x.key, model.FlavorCell))
		}
	default:
		uses = []partition{v(x.key, model.FlavorCell)}
		defs = []partition{v(x.key, model.FlavorCell)}
	}
	store := a.typed(model.PartitionPointerStore, x.cell) // stores through a pointer of the cell's type
	fields := a.typed(model.PartitionFieldStore, x.cell)  // field and element writes of the cell's type
	switch x.form {
	case formPart:
		if !agg {
			uses = append(uses, v(store, model.FlavorCell), wholeVar)
			defs = append(defs, v(fields, model.FlavorCell))
		}
		// a fresh collection's elements; an append may write the old array; a cell below a load's value is in an object
		// other routes reach
		outermost := !a.valid(x.base) && x.under == 0 && a.b.Ops.Kind[x.op] != model.OpAppend
		if a.valid(x.base) {
			lv, root, hasRoot, out := a.levels(x.base)
			outermost = out
			for _, l := range lv {
				a.w.Add(1)
				d := a.typed(model.PartitionDeref, l.agg)
				uses = append(uses, v(l.key, model.FlavorWhole), v(d, model.FlavorWhole))
				defs = append(defs, v(l.key, model.FlavorPart), v(d, model.FlavorPart))
			}
			if hasRoot {
				r := a.typed(model.PartitionDeref, root)
				uses, defs = append(uses, v(r, model.FlavorWhole)), append(defs, v(r, model.FlavorPart))
			}
		}
		if !outermost {
			defs = append(defs, partWriteVar)
		}
	case formDeref:
		uses = append(uses, v(fields, model.FlavorCell), wholeVar)
		defs = append(defs, v(store, model.FlavorCell), partWriteVar)
	case formPlace, formFlat:
	}
	if x.exposed {
		uses = append(uses, otherCodeVar)
	}
	if !x.write {
		return uses, nil
	}
	return uses, defs
}
