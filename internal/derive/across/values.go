package across

import (
	"encoding/binary"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Value numbering: inside one function, after its memory nodes exist, every live op yielding a value
// gets a number; two ops get one number when they have the same kind and sub-kind, the same type, the same constant,
// symbol, local, slot or callee key, and operands with the same numbers (sorted for a commutative operator). A read
// of memory matches only with the same memory node at every variable it uses: its base has one number, its key is
// one, and nothing wrote between (a write, or other code where the base is exposed, defines one of them). A call
// never matches another, except a call of a library callee whose rule is deterministic (catalog.Summary). An op
// whose value is a fresh object, comes from other code, or that the model does not state gets a number of its own.
// One pass over the live blocks in reverse postorder with a hash table: an operand's op dominates its use.
// A use of a local that is no cell takes its definition's number but is never a stored member: the def→use rows
// already join it to its definition, and a class of one definition and its uses would copy them.
// In a language whose declared types the run time does not check (UnitUndefined, as derive's CoversDeclared), a
// deterministic library call merges only when every operand is a primitive by how the code makes it, and a member
// read never merges (a getter may answer it). A literal that creates an object (a regular expression) is its own.
// Writes of another goroutine between two reads are out of scope: a Go data race is undefined behaviour.

// freshKinds are the op kinds whose value is never another op's: a parameter or capture on entry, a creation, a
// join, what other code or the language hands over at the op (a receive, an iteration step, a recovered panic, an
// awaited or resumed value, a caught one), a write that yields a value, and what the model does not state.
var freshKinds = map[model.OpKind]bool{model.OpParam: true, model.OpCaptureIn: true, model.OpMerge: true,
	model.OpAppend: true, model.OpCopyElems: true, model.OpConstructObject: true, model.OpConstructCollection: true,
	model.OpChanMake: true, model.OpClosure: true, model.OpRecover: true, model.OpChanRecv: true, model.OpIterNext: true,
	model.OpIterKey: true, model.OpIterElem: true, model.OpIterDerived: true, model.OpOpaqueValue: true,
	model.OpOpaqueCall: true, model.OpAwait: true, model.OpYield: true, model.OpCatch: true, model.OpCopyMembers: true}

// cellReads are the op kinds whose value is a cell's content: one only with a read access to prove it.
var cellReads = map[model.OpKind]bool{model.OpUse: true, model.OpGlobalRead: true, model.OpFieldRead: true,
	model.OpElemRead: true, model.OpLoad: true}

// memberReads are the op kinds reading a member of an object. In a language whose declared types the run time does
// not check (UnitUndefined), the member a read finds may be a getter (ECMA-262 OrdinaryGet calls it on every read):
// a getter implementing a declared property (TypeScript lets one implement an interface's or a class's property, and
// a structurally typed value of the class may be any object), or a proxy's get trap. Each such read is a value of
// its own; only a proven own data property would be one value, and the memory rows do not prove one.
var memberReads = map[model.OpKind]bool{model.OpFieldRead: true, model.OpElemRead: true}

// objectLits are the literal kinds whose evaluation creates a new object (ECMA-262 §13.2.7.3: a regular expression
// literal makes a new RegExp, with its own lastIndex, each time it is evaluated, whatever its flags).
var objectLits = map[model.LitKind]bool{model.LitRegex: true}

// objectLiteral reports whether literal operand l of body b names a literal whose evaluation creates an object; a
// literal row the body does not hold is one too (nothing proves it a constant).
func objectLiteral(b *model.Body, l model.Operand) bool {
	if int(l) >= len(b.Lits.Kind) {
		return true
	}
	return objectLits[b.Lits.Kind[l]]
}

// sameConverts are the conversions whose value is a function of the operand's value (a bytes or runes conversion
// to a string reads the operand's elements: its read accesses carry the memory nodes). Not: a fresh collection, an
// unsafe reinterpretation, a slice's backing array, a coercion that may run a callable.
var sameConverts = map[model.ConvertKind]bool{model.ConvertValue: true, model.ConvertToInterface: true,
	model.ConvertTypeOnly: true, model.ConvertIntToString: true, model.ConvertBytesToString: true,
	model.ConvertRunesToString: true}

// commutative are the operators whose operands may be swapped; Add only on numbers (on strings it concatenates).
var commutative = map[model.OperatorKind]bool{model.OperatorAdd: true, model.OperatorMul: true, model.OperatorAnd: true,
	model.OperatorOr: true, model.OperatorXor: true, model.OperatorEq: true, model.OperatorNe: true,
	model.OperatorMin: true, model.OperatorMax: true, model.OperatorIs: true}

// stateOperators are the operators whose value reads state no access states (a key's presence in an object) or
// that may run the language's conversions (a loose comparison): never one value with another.
var stateOperators = map[model.OperatorKind]bool{model.OperatorIn: true, model.OperatorLooseEq: true,
	model.OperatorLooseNe: true}

// numberKinds are the basic kinds whose Add is commutative.
var numberKinds = map[model.BasicKind]bool{model.BasicInt: true, model.BasicUint: true, model.BasicFloat: true,
	model.BasicComplex: true, model.BasicUntypedInt: true, model.BasicUntypedFloat: true, model.BasicUntypedRune: true}

// numbering is one function's value numbering: per derived value (an op; ops + a MergeTable row) its number, 0 for
// none, and the number of each key.
type numbering struct {
	vn    []uint32
	keys  map[string]uint32
	next  uint32
	calls Calls
	lib   *Library
}

func (n *numbering) fresh() uint32 {
	n.next++
	return n.next
}

// recordValues numbers the function's live values and stores the numbers with at least two members (x.Values).
func (a *fn) recordValues(calls Calls, lib *Library, x *model.AcrossFacts) {
	b, d := a.b, a.d
	nops := len(b.Ops.Kind)
	n := &numbering{vn: make([]uint32, nops+len(d.Merges.Block)), keys: map[string]uint32{}, calls: calls, lib: lib}
	merges := make([][]int, len(b.Blocks.Ops))
	for r, blk := range d.Merges.Block {
		a.w.Add(1)
		merges[blk] = append(merges[blk], r)
	}
	var order []int
	for blk, k := range a.flow.RPONum {
		a.w.Add(1)
		if k >= 0 {
			order = append(order, blk)
		}
	}
	sort.Slice(order, func(i, j int) bool { return a.flow.RPONum[order[i]] < a.flow.RPONum[order[j]] })
	if a.recovered >= 0 {
		order = append(order, a.recovered) // no edge enters it: its uses read merges and the named results
	}
	for _, blk := range order {
		a.w.Add(1)
		for _, r := range merges[blk] {
			a.w.Add(1)
			n.vn[nops+r] = n.fresh()
		}
		sp := b.Blocks.Ops[blk]
		for i := int(sp.Off); i < int(sp.Off+sp.N); i++ {
			a.w.Add(1)
			if a.live[i] {
				n.vn[i] = a.number(n, i)
			}
		}
	}
	members := map[uint32][]model.OpIx{}
	var firsts []uint32
	for i := 0; i < nops; i++ {
		a.w.Add(1)
		if v := n.vn[i]; v != 0 && !a.plainUse(i) {
			if len(members[v]) == 0 {
				firsts = append(firsts, v)
			}
			members[v] = append(members[v], model.OpIx(i))
		}
	}
	vc := &x.Values
	for _, v := range firsts {
		a.w.Add(1)
		if ms := members[v]; len(ms) >= 2 {
			vc.Members = append(vc.Members, model.Span{Off: uint32(len(vc.Member)), N: uint32(len(ms))})
			vc.Member = append(vc.Member, ms...)
		}
	}
	a.recordUseIdentities(vc)
}

// recordUseIdentities stores the identity of each use of a local that is no stored member and has one exact
// definition (model.AcrossValueClasses.Uses): its definition's identity — the definition's class when it is a stored
// member, the identity of its own definition when it is such a use itself, else the definition (an op, or a merge
// past the ops). Each use's chain is followed once (memoised); a chain that comes back to itself is its own value.
func (a *fn) recordUseIdentities(vc *model.AcrossValueClasses) {
	o := &a.b.Ops
	classOf := map[uint32]uint32{}
	for c, sp := range vc.Members {
		a.w.Add(1)
		for _, m := range vc.Member[sp.Off : sp.Off+sp.N] {
			a.w.Add(1)
			classOf[uint32(m)] = uint32(c)
		}
	}
	defs := a.exactDefs()
	type ident struct{ class, rep uint32 }
	memo := map[uint32]ident{}
	var of func(x uint32, on map[uint32]bool) ident
	of = func(x uint32, on map[uint32]bool) ident {
		a.w.Add(1)
		if id, ok := memo[x]; ok {
			return id
		}
		id := ident{class: model.NoIndex, rep: x}
		if c, ok := classOf[x]; ok {
			id = ident{class: c, rep: model.NoIndex}
		} else if d, ok := defs[x]; ok && int(x) < len(o.Kind) && o.Kind[x] == model.OpUse && !on[x] {
			on[x] = true
			id = of(d, on)
		}
		memo[x] = id
		return id
	}
	for i, k := range o.Kind {
		a.w.Add(1)
		if k != model.OpUse {
			continue
		}
		if _, member := classOf[uint32(i)]; member {
			continue
		}
		d, ok := defs[uint32(i)]
		if !ok {
			continue
		}
		id := of(d, map[uint32]bool{uint32(i): true})
		vc.Uses, vc.UseClass, vc.UseRep = append(vc.Uses, model.OpIx(i)), append(vc.UseClass, id.class), append(vc.UseRep, id.rep)
	}
}

// number is live op i's value number: its key's, or a number of its own; 0 when the op yields no value.
func (a *fn) number(n *numbering, i int) uint32 {
	o := &a.b.Ops
	k := o.Kind[i]
	s, ok := model.OpSchemaOf(k)
	if !ok || !s.Result {
		return 0
	}
	if k == model.OpUse && !a.storage[model.LocalIx(o.A[i])] {
		// a local's value is its definition's, when derive found nothing else can change the local between
		if def, ok := a.exactDefs()[uint32(i)]; ok && n.vn[def] != 0 {
			return n.vn[def]
		}
		return n.fresh()
	}
	key, ok := a.valueKey(n, i, s)
	if !ok {
		return n.fresh()
	}
	if v, seen := n.keys[string(key)]; seen {
		return v
	}
	v := n.fresh()
	n.keys[string(key)] = v
	return v
}

// valueKey is op i's key, or false when its value is its own: the kind, sub-kind and type, its non-value operands
// as written (a literal by its value), its value operands' numbers and, for a read, the memory node reaching it at
// each variable it uses.
func (a *fn) valueKey(n *numbering, i int, s model.OpSchema) ([]byte, bool) {
	o := &a.b.Ops
	k := o.Kind[i]
	call := k == model.OpCall
	var callee catalog.Callee
	if call {
		var ok bool
		if callee, ok = a.deterministicCall(n, i); !ok {
			return nil, false
		}
	}
	switch {
	case freshKinds[k], a.runsCode(i):
		return nil, false
	case k == model.OpFuncRef && !funcObject(model.FuncRefForm(o.Sub[i])):
		return nil, false // a method value is an object of its own
	case a.aggregateConstant(i):
		return nil, false // an aggregate constant is an allocation
	case k == model.OpLiteral && objectLiteral(a.b, o.A[i]):
		return nil, false // a literal that creates an object on every evaluation
	case memberReads[k] && a.sem&model.UnitUndefined != 0:
		return nil, false // a member read may run a getter: no own data property is proven
	case k == model.OpConvert && !a.sameConvert(i):
		return nil, false
	case k == model.OpOperator && !a.sameOperator(i):
		return nil, false
	}
	reads := 0
	for _, x := range a.m.acc[i] {
		a.w.Add(1)
		if x.write {
			return nil, false
		}
		reads++
	}
	if cellReads[k] && reads == 0 {
		return nil, false // a cell read the memory rows do not state: nothing proves no write came between
	}
	key := binary.AppendUvarint(nil, uint64(k))
	key = binary.AppendUvarint(key, uint64(o.Sub[i]))
	key = binary.AppendUvarint(key, uint64(o.Type[i]))
	key = binary.AppendUvarint(key, uint64(o.Flags[i]&model.OpSpread))
	var vals []uint32 // the value operands' numbers, in slot order
	for slot, x := range [3]model.Operand{o.A[i], o.B[i], o.C[i]} {
		a.w.Add(1)
		sl := [3]model.OperandSlot{s.A, s.B, s.C}[slot]
		switch sl.Kind {
		case model.OperandVal, model.OperandOptVal:
			if call && sl.Role == model.RoleCallee {
				continue // the callee key names the function
			}
			if x == model.NoOperand {
				vals = append(vals, 0)
				continue
			}
			if !a.valid(x) || n.vn[x] == 0 {
				return nil, false
			}
			vals = append(vals, n.vn[x])
		case model.OperandLit:
			var ok bool
			if key, ok = a.appendLiteral(key, model.LitIx(x)); !ok {
				return nil, false
			}
		case model.OperandInvalid, model.OperandNone, model.OperandLocal, model.OperandSym, model.OperandOptSym,
			model.OperandType, model.OperandIndex, model.OperandOpaque, model.OperandIncoming:
			key = binary.AppendUvarint(key, uint64(x))
		}
	}
	switch s.Extra.Kind {
	case model.OperandVal, model.OperandOptVal:
		for _, x := range a.extra(i) {
			a.w.Add(1)
			if !a.valid(x) || n.vn[x] == 0 {
				return nil, false
			}
			vals = append(vals, n.vn[x])
		}
	case model.OperandNone:
	case model.OperandInvalid, model.OperandLocal, model.OperandSym, model.OperandOptSym, model.OperandType,
		model.OperandLit, model.OperandIndex, model.OperandOpaque, model.OperandIncoming:
		for _, x := range a.extra(i) {
			a.w.Add(1)
			key = binary.AppendUvarint(key, uint64(x))
		}
	}
	if k == model.OpOperator && commutative[model.OperatorKind(o.Sub[i])] && a.commutes(i) {
		sort.Slice(vals, func(p, q int) bool { return vals[p] < vals[q] })
	}
	key = binary.AppendUvarint(key, uint64(len(vals)))
	for _, v := range vals {
		a.w.Add(1)
		key = binary.AppendUvarint(key, uint64(v))
	}
	if call {
		name := callee.String()
		key = binary.AppendUvarint(key, uint64(len(name)))
		key = append(key, name...)
	}
	ou := a.m.ops[i]
	for u := ou.off; u < ou.off+ou.nRead; u++ {
		a.w.Add(1)
		key = binary.AppendUvarint(key, uint64(a.m.uses[u]))
		key = binary.AppendUvarint(key, uint64(a.m.reach[u]))
	}
	return key, true
}

// sameConvert reports whether conversion op i's value is a function of its operand's value; boxing an aggregate
// allocates.
func (a *fn) sameConvert(i int) bool {
	o := &a.b.Ops
	ck := model.ConvertKind(o.Sub[i])
	return sameConverts[ck] && (ck != model.ConvertToInterface || !a.inPlace(a.typeOf(o.A[i])))
}

// sameOperator reports whether operator op i's value is a function of its operands' values: a length or capacity
// only where the value fixes it (lengthOfValue: a map's or a channel's changes with its contents).
func (a *fn) sameOperator(i int) bool {
	o := &a.b.Ops
	switch ok := model.OperatorKind(o.Sub[i]); {
	case stateOperators[ok]:
		return false
	case ok == model.OperatorLen || ok == model.OperatorCap:
		return a.lengthOfValue(a.typeOf(o.A[i]))
	default:
		return true
	}
}

// lengthOfValue reports whether the length of a value of type t is fixed by the value: a string, a slice, an array
// or a pointer to an array. A dynamic array held in place in storage (UnitStorageInPlace) is grown and shrunk where
// it is (Solidity's push and pop), so two reads of its length may differ though they name one array: only one whose
// type states that it is in memory or in the call's data has a fixed length.
func (a *fn) lengthOfValue(t model.TypeIx) bool {
	k := a.kind(t)
	if k == model.TypeSlice && a.sem&model.UnitStorageInPlace != 0 {
		return a.b.Types.Flags[t]&(model.TypeLocMemory|model.TypeLocCalldata) != 0
	}
	if k == model.TypeBasic {
		bk := a.b.Types.Basic[t]
		return bk == model.BasicString || bk == model.BasicUntypedString
	}
	return k == model.TypeSlice || k == model.TypeArray || k == model.TypePointer && a.kind(a.b.Types.Elem[t]) == model.TypeArray
}

// commutes reports whether commutative operator op i's operands may be swapped: Add only on numbers.
func (a *fn) commutes(i int) bool {
	o := &a.b.Ops
	if model.OperatorKind(o.Sub[i]) != model.OperatorAdd {
		return true
	}
	t := o.Type[i]
	return a.kind(t) == model.TypeBasic && numberKinds[a.b.Types.Basic[t]]
}

// appendLiteral appends literal l's value to key: its kind, bits and text (0, or 1 + its length); false when the body has no row l.
func (a *fn) appendLiteral(key []byte, l model.LitIx) ([]byte, bool) {
	ls := &a.b.Lits
	if int(l) >= len(ls.Kind) {
		return key, false
	}
	key = binary.AppendUvarint(key, uint64(ls.Kind[l]))
	key = binary.AppendUvarint(key, ls.Bits[l])
	if t := ls.Text[l]; t != model.NoStr && int(t) < a.b.Strings.Len() {
		s := a.b.Strings.At(t)
		key = binary.AppendUvarint(key, uint64(len(s))+1)
		key = append(key, s...)
	} else {
		key = binary.AppendUvarint(key, 0)
	}
	return key, true
}
