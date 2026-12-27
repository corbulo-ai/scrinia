package across

import (
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Objects: an object is named by the op through which it enters the
// function. A read from state and an interior object are shared by every op reaching them the same way: an
// interior object by every op with the same single-member base set and key, a state-read object by every read with
// the same single-member base set, key and memory nodes (its own variable's and the other-code variable's); the
// shared object is named by the least such op. A base set of several members names its own op's object.
//
// The worklist terminates without the work fuse: a shared object is interned by its group, never by an op, so an
// op's object changes only when its base set does; a base set of several members makes the op's object its own for
// good (forced); a single flag only falls; a read once found not Exact stays so (lost). Between these finitely many
// events every transfer is monotone over a finite set of objects, so each run of passes between two of them ends.
// A forced op's former shared object may live on in a cycle of cell contents (going round it for ever when the cycle
// crosses two one-pass delays), so a solve starts over at the end of the pass that forced such an op, with every
// origin empty and the events kept: at most one more solve per forced op.

// object is one object of the function.
type object struct {
	kind   model.ObjectKind
	op     uint32
	flags  model.ObjectFlags
	base   setID // ObjInterior: its parents (it inherits their given and exposed flags)
	key    key   // ObjInterior, ObjRead: the key it is reached from its parents by
	shared bool  // interned by its group: op is the least op naming it in the last pass
}

// objKey interns an object of its own op: its kind and the op naming it.
type objKey struct {
	kind model.ObjectKind
	op   uint32
}

// groupKey is how ops reach a shared object: its kind, the single-member base set and the key, and for a state
// read the memory nodes reaching it.
type groupKey struct {
	kind       model.ObjectKind
	base       setID
	key        key
	own, other uint32
}

// objects interns one function's objects: by op, and the shared ones by group, each with the least op naming it in
// the current pass.
type objects struct {
	w       *work
	rows    []object
	byOp    map[objKey]uint32
	byGroup map[groupKey]uint32
	least   []uint32 // per object: the least op naming it in this pass; NoIndex before one does
}

func newObjects(w *work) *objects {
	return &objects{w: w, byOp: map[objKey]uint32{}, byGroup: map[groupKey]uint32{}}
}

// add appends a new object.
func (os *objects) add(o object) uint32 {
	r := uint32(len(os.rows))
	os.rows = append(os.rows, o)
	os.least = append(os.least, model.NoIndex)
	return r
}

// intern is the object of kind k named by op, with flags f: an existing object keeps its given and exposed flags
// and takes f's single flag.
func (os *objects) intern(k model.ObjectKind, op uint32, f model.ObjectFlags, base setID, by key) uint32 {
	key := objKey{kind: k, op: op}
	if r, ok := os.byOp[key]; ok {
		o := &os.rows[r]
		o.flags = o.flags&^model.ObjSingle | f
		o.base, o.key = base, by
		return r
	}
	r := os.add(object{kind: k, op: op, flags: f, base: base, key: by})
	os.byOp[key] = r
	return r
}

// share is the shared object of group g that op names, with flags f: its single flag falls for good when an op
// naming it is not single (f lacks it); its other flags only grow.
func (os *objects) share(g groupKey, op uint32, f model.ObjectFlags) uint32 {
	r, ok := os.byGroup[g]
	if !ok {
		r = os.add(object{kind: g.kind, op: op, flags: f, base: g.base, key: g.key, shared: true})
		os.byGroup[g] = r
	}
	o := &os.rows[r]
	o.flags = o.flags&(f|^model.ObjSingle) | f&^model.ObjSingle
	if l := os.least[r]; l == model.NoIndex || op < l {
		os.least[r] = op
	}
	return r
}

// nextPass ends a pass: every shared object named in it is named by its least op, and the next pass starts over.
func (os *objects) nextPass() {
	for r := range os.rows {
		os.w.Add(1)
		if l := os.least[r]; os.rows[r].shared && l != model.NoIndex {
			os.rows[r].op = l
		}
		os.least[r] = model.NoIndex
	}
}

// table is the objects as stored: the rows keep[r] marks, in interned order; rows maps each interned row to its
// stored row (NoIndex for one not kept).
func (os *objects) table(keep []bool) (t model.ObjectTable, rows []uint32) {
	rows = make([]uint32, len(os.rows))
	for r, o := range os.rows {
		os.w.Add(1)
		rows[r] = model.NoIndex
		if !keep[r] {
			continue
		}
		rows[r] = uint32(len(t.Kind))
		t.Kind, t.Op, t.Flags = append(t.Kind, o.kind), append(t.Op, model.OpIx(o.op)), append(t.Flags, o.flags&^(objThroughout|objEnded))
	}
	return t, rows
}

func (a *fn) singleUnlessLoop(op uint32) model.ObjectFlags {
	if a.inLoop[a.opBlock[op]] {
		return 0
	}
	return model.ObjSingle
}

// alloc is the object op i creates.
func (a *fn) alloc(i int, f model.ObjectFlags) setID {
	return a.one(a.org.os.intern(model.ObjAlloc, uint32(i), a.singleUnlessLoop(uint32(i))|f, emptySet, key{}))
}

// storageOf is the set of local l's storage: the captured variable's cell for a by-reference capture.
func (a *fn) storageOf(l model.LocalIx) setID {
	o := a.org
	op := o.declOp[l] // an op naming l: heldLocals proved every local a closure holds has one
	ops := &a.b.Ops
	k := ops.Kind[op]
	if k == model.OpCaptureIn && a.sharedCapture(int(op)) {
		return a.one(o.os.intern(model.ObjCapture, op, model.ObjSingle|model.ObjGiven|model.ObjExposed, emptySet, key{}))
	}
	f := a.singleUnlessLoop(op)
	if a.inPlace(a.b.Locals.Type[l]) && (k == model.OpParam || k == model.OpCaptureIn) {
		f |= model.ObjGiven
	}
	return a.one(o.os.intern(model.ObjStorage, op, f, emptySet, key{}))
}

// placeSet is the storage a place access names: its local's or its package variable's.
func (a *fn) placeSet(i int) setID {
	ops := &a.b.Ops
	if k := ops.Kind[i]; k == model.OpGlobalRead || k == model.OpGlobalWrite || k == model.OpAddrGlobal {
		s := model.SymIx(ops.A[i])
		return a.one(a.org.os.intern(model.ObjGlobal, a.org.globals[s], model.ObjSingle|model.ObjGiven|model.ObjExposed, emptySet, key{}))
	}
	return a.storageOf(model.LocalIx(ops.A[i]))
}

// interior is the interior object op i reaches from base by key k: the shared object of its group when base has
// one member, else its own op's; nothing below an empty base. It is single when its parent is and k is not
// element-like.
func (a *fn) interior(i int, base setID, k key) setID {
	o := a.org
	if _, open := o.ss.isOpen(base); open {
		return base
	}
	op := uint32(i)
	n := o.ss.len(base)
	if n == 0 {
		return emptySet
	}
	if n > 1 || o.forced[op] {
		a.force(op)
		return a.one(o.os.intern(model.ObjInterior, op, 0, base, k))
	}
	f := o.os.rows[o.ss.at(base)[0]].flags & model.ObjSingle
	if elementLike(k) {
		f = 0
	}
	o.named[op] = true
	return a.one(o.os.share(groupKey{kind: model.ObjInterior, base: base, key: k, own: model.NoIndex, other: model.NoIndex}, op, f))
}

// cellObject is the object the aggregate cell access x reaches is: a place's storage, what a pointer points at, or
// the interior object below its base.
func (a *fn) cellObject(x access, base setID) setID {
	if x.form == formPlace || x.form == formDeref {
		return base
	}
	return a.interior(int(x.op), base, x.key)
}

// force makes op's object its own for good; it replaces a shared object op named in this solve.
func (a *fn) force(op uint32) {
	o := a.org
	if !o.forced[op] && o.named[op] {
		o.replaced = true
	}
	o.forced[op] = true
}

// readObject is the object a pointer-like read x through base gives that this function did not write: the shared
// object of its group (the same single-member base, key and memory nodes), else its own op's. It is single when its
// base object is, its key is not element-like and no read naming it is in a loop.
func (a *fn) readObject(x access, base setID, own, other uint32) setID {
	o := a.org
	if o.ss.len(base) != 1 || o.forced[x.op] {
		a.force(x.op)
		return a.one(o.os.intern(model.ObjRead, x.op, model.ObjGiven, base, x.key))
	}
	f := model.ObjGiven | o.os.rows[o.ss.at(base)[0]].flags&a.singleUnlessLoop(x.op)
	if elementLike(x.key) {
		f &^= model.ObjSingle
	}
	o.named[x.op] = true
	return a.one(o.os.share(groupKey{kind: model.ObjRead, base: base, key: x.key, own: own, other: other}, x.op, f))
}

// structTypes records the types whose underlying type the body does not state (a named type, an instance, a type
// parameter, an unresolved type with a name) that the body proves are structs: it selects a field of a value of the
// type or of a pointer to it, or builds a value of it field by field (a composite literal; not new(T), which
// allocates a zero value of a type of any kind: a named integer proven a struct makes its constants objects with no
// creation rule), or takes an address inside it: of a payload, which is in the value of the variant's enum, or by a
// library call whose rule says its result points into the operand. An enum only built and matched is not proven: its
// value is copied whole, and the literal that made it stands for it. A type that could not be established and has no
// name (unknown) is never proven: its one row stands for every such type of the body, so a field selected of one value
// says nothing about another (a constant, a zero value), which would become an object with invented cells.
// Nor is one with a name by a field selected of a value of it: a named pointer (type P *S, type P = *S) admits the
// selection too, and a parameter taken for a struct held in place would be storage no caller can reach.
func (a *fn) structTypes() {
	ops := &a.b.Ops
	prove := func(t model.TypeIx) {
		if p := a.pointee(t); p != model.NoType {
			t = p
		}
		if a.aggregate(t) && !a.unknown(t) {
			a.org.structs[t] = true
		}
	}
	for i, k := range ops.Kind {
		a.w.Add(1)
		if t := a.typeOf(ops.A[i]); fieldSelects[k] && a.kind(t) != model.TypeUnresolved {
			prove(t)
		}
		if k == model.OpConstructObject && model.ObjectForm(ops.Sub[i]) != model.ObjectNew {
			prove(ops.Type[i])
		}
		if k == model.OpAddrField {
			if v := a.pointee(a.typeOf(ops.A[i])); a.kind(v) == model.TypeVariant {
				prove(a.b.Types.Elem[v]) // the address of a payload is one inside the value of the enum
			}
		}
	}
	a.pointsEnds(func(i int, e aliasEnd) {
		if e.depth <= 1 { // the result is an address inside the operand (pointsAt)
			prove(a.typeOf(a.operand(i, e.slot)))
		}
	})
}

// inPlace reports whether a value of type t is an aggregate held in place (its origins are the object it is, not
// what it points to): a struct or an array, or a type the body does not state that it proves is a struct.
func (a *fn) inPlace(t model.TypeIx) bool {
	k := a.kind(t)
	return k == model.TypeStruct || k == model.TypeArray || a.org.structs[t]
}

// byValue reports whether a value of type t is an object held by value, never a reference to one: an aggregate held
// in place (inPlace), or a named type whose values are values (TypeNoNil: a struct, an enum, a number, never a
// pointer, an interface, a map, a slice, a channel or a function) in a language whose values may hold cells in place.
func (a *fn) byValue(t model.TypeIx) bool {
	if a.inPlace(t) {
		return true
	}
	k := a.kind(t)
	return (k == model.TypeNamed || k == model.TypeInstance) && a.aggregate(t)
}

// fieldSelects are the op kinds that select a field of their operand A.
var fieldSelects = map[model.OpKind]bool{model.OpFieldRead: true, model.OpFieldWrite: true, model.OpAddrField: true}

// initOf is what object r's cells hold when it enters the function,
// from the op creating it: zero for a new object, an aggregate zero value and a slice made with a length that is not
// the literal 0; written for a map, a channel, an append, a fresh conversion, a local's storage, a closure, a function
// and a slice or array literal whose writes state exactly the indices 0…n−1 (an array's n its length); a copy of
// operand A for an aggregate boxed into an interface; its parents' cells for an interior object; given for an object
// not created here. writes are the element writes of each collection literal (literalWrites).
func (a *fn) initOf(r uint32, writes map[uint32][]uint32) (model.ObjectInit, error) {
	o := a.org.os.rows[r]
	ops := &a.b.Ops
	switch o.kind {
	case model.ObjParam, model.ObjCapture, model.ObjResult, model.ObjRead, model.ObjGlobal:
		return model.InitGiven, nil
	case model.ObjStorage, model.ObjClosure, model.ObjBound, model.ObjFunction, model.ObjUnbound:
		return model.InitWritten, nil
	case model.ObjInterior:
		return model.InitParent, nil
	case model.ObjAlloc:
		i := o.op
		switch k := ops.Kind[i]; k {
		case model.OpConstructObject, model.OpZero:
			return newInit(ops.Flags[i]), nil
		case model.OpChanMake, model.OpAppend:
			return model.InitWritten, nil
		case model.OpConvert:
			switch c := model.ConvertKind(ops.Sub[i]); {
			case freshConversions[c]:
				return model.InitWritten, nil
			case c == model.ConvertToInterface:
				return model.InitOperand, nil
			}
		case model.OpConstructCollection:
			switch model.CollectionForm(ops.Sub[i]) {
			case model.CollectionMapLiteral, model.CollectionMakeMap:
				return model.InitWritten, nil
			case model.CollectionMakeSlice:
				if n, ok := a.intLiteral(ops.A[i]); ok && n == 0 {
					return model.InitWritten, nil
				}
				return model.InitZero, nil
			case model.CollectionSliceLiteral:
				return a.literalInit(writes[i], -1), nil
			case model.CollectionVariadic:
				return model.InitWritten, nil // every element is one of its operands
			case model.CollectionArrayLiteral:
				t := ops.Type[i]
				if a.kind(t) != model.TypeArray {
					return model.InitZero, nil // the length is not stated: a cell may be zero
				}
				return a.literalInit(writes[i], a.b.Types.Len[t]), nil
			case model.CollectionInvalid:
			}
		case model.OpInvalid, model.OpAddrElem, model.OpAddrField, model.OpAddrGlobal, model.OpAddrLocal, model.OpAssign,
			model.OpCall, model.OpCaptureIn, model.OpChanClose, model.OpChanRecv, model.OpChanSend, model.OpClosure,
			model.OpCopyElems, model.OpDefine, model.OpElemRead, model.OpElemWrite, model.OpExtract, model.OpFieldRead,
			model.OpFieldWrite, model.OpFuncRef, model.OpGlobalRead, model.OpGlobalWrite, model.OpInvalidate,
			model.OpIterElem, model.OpIterKey, model.OpIterNext, model.OpIterDerived, model.OpLiteral, model.OpLoad, model.OpMerge,
			model.OpOpaqueCall, model.OpOpaqueStmt, model.OpOpaqueValue, model.OpOperator, model.OpParam, model.OpRecover, model.OpSlice,
			model.OpStore, model.OpTypeAssert, model.OpUse, model.OpCleanup, model.OpAwait, model.OpYield, model.OpCatch, model.OpCopyMembers:
			// no rule: an aggregate literal (OpLiteral) is the one other op that creates an object, and no rule
			// says what its cells hold
		}
		return model.ObjectInitInvalid, fmt.Errorf("%w: object of op %d (%v): no rule says what its cells hold at creation",
			store.ErrCorrupt, i, ops.Kind[i])
	case model.ObjInvalid:
	}
	return model.ObjectInitInvalid, fmt.Errorf("%w: object of op %d has kind %v", store.ErrCorrupt, o.op, o.kind)
}

// literalInit is a collection literal's init from its element writes: written when their indices are literals
// forming exactly 0…n−1 (and n is length, when length is not −1), else zero.
func (a *fn) literalInit(writes []uint32, length int64) model.ObjectInit {
	n := int64(len(writes))
	if length >= 0 && n != length {
		return model.InitZero
	}
	seen := make([]bool, n)
	for _, w := range writes {
		a.w.Add(1)
		x, ok := a.intLiteral(a.b.Ops.B[w])
		if !ok || x < 0 || x >= n || seen[x] {
			return model.InitZero
		}
		seen[x] = true
	}
	return model.InitWritten
}

// intLiteral is the value of operand x when it is an integer literal that fits 64 bits.
func (a *fn) intLiteral(x model.Operand) (int64, bool) {
	if !a.valid(x) || a.b.Ops.Kind[x] != model.OpLiteral {
		return 0, false
	}
	l := &a.b.Lits
	r := uint32(a.b.Ops.A[x])
	if r >= uint32(len(l.Kind)) || l.Kind[r] != model.LitInt {
		return 0, false
	}
	v := int64(l.Bits[r])
	if t := l.Text[r]; t != model.NoStr && a.b.Strings.At(t) != strconv.FormatInt(v, 10) {
		return 0, false // the value does not fit 64 bits
	}
	return v, true
}

// literalWrites are, per slice or array literal op, the element writes through it (OpElemWrite whose operand A is
// the op), in op order.
func (a *fn) literalWrites() map[uint32][]uint32 {
	ops := &a.b.Ops
	out := map[uint32][]uint32{}
	for i, k := range ops.Kind {
		a.w.Add(1)
		if k != model.OpElemWrite || !a.valid(ops.A[i]) {
			continue
		}
		c := uint32(ops.A[i])
		if f := model.CollectionForm(ops.Sub[c]); ops.Kind[c] == model.OpConstructCollection &&
			(f == model.CollectionSliceLiteral || f == model.CollectionArrayLiteral) {
			out[c] = append(out[c], uint32(i))
		}
	}
	return out
}
