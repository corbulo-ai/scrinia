package across

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The static keys of accesses and the memory variables over them. A field is
// keyed by its identity (package, owner type and name); an element, map value, map key or channel element by the
// type of what it reaches, so a slice of an array, a named collection type and a directional channel type reach the
// same cells; a whole cell (what a pointer points at, a local's storage, a package variable) by its type.

// key is the static key of an access: its kind and the field or type key it names.
type key struct {
	kind model.PartitionKind
	of   model.KeyHash
}

// partition is a memory variable: a key with the flavour of accesses it stands for, and its owner: 0 for the
// shared variable, 1 + the index of a private object (private.go) for that object's own.
type partition struct {
	key
	flavor model.PartitionFlavor
	owner  uint32
}

// partitions interns one function's variables in first-use order.
type partitions struct {
	w    *work
	rows []partition
	byP  map[partition]int
}

func newPartitions(w *work) *partitions { return &partitions{w: w, byP: map[partition]int{}} }

func (pt *partitions) intern(p partition) int {
	if i, ok := pt.byP[p]; ok {
		return i
	}
	i := len(pt.rows)
	pt.rows = append(pt.rows, p)
	pt.byP[p] = i
	return i
}

// table is the variables as stored; owner is the stored Objects row of a private variable's owner.
func (pt *partitions) table(owner func(o uint32) uint32) model.AcrossPartitions {
	var t model.AcrossPartitions
	for _, p := range pt.rows {
		pt.w.Add(1)
		o := model.NoIndex
		if p.owner != 0 {
			o = owner(p.owner - 1)
		}
		t.Kind, t.Key = append(t.Kind, p.kind), append(t.Key, p.of)
		t.Flavor, t.Owner = append(t.Flavor, p.flavor), append(t.Owner, o)
	}
	return t
}

func (a *fn) str(x model.StrIx) string {
	if x == model.NoStr {
		return ""
	}
	return a.b.Strings.At(x)
}

// typed is the variable of kind keyed by type t. A collection's elements in a language of model.UnitUntypedElems
// are keyed by no type: every element access of an object reaches the one variable, whatever element type the
// accessing expression gives the collection.
func (a *fn) typed(kind model.PartitionKind, t model.TypeIx) key {
	if kind == model.PartitionElem && a.sem&model.UnitUntypedElems != 0 {
		t = model.NoType
	}
	if kind == model.PartitionMapKey && a.sem&model.UnitIndexedMaps != 0 {
		// a map's keys stored by a subscript (access.go) are typed by the index's own type, read back by an iteration
		// or a keys view typed by the map's key type, which the body rarely states: one variable of keys per map
		t = model.NoType
	}
	return key{kind: kind, of: a.tk.Key(t)}
}

func (a *fn) kind(t model.TypeIx) model.TypeKind {
	if t == model.NoType || int(t) >= len(a.b.Types.Kind) {
		return model.TypeInvalid
	}
	return a.b.Types.Kind[t]
}

// aggregateKinds are the type kinds whose values may have cells below them: a struct or an array, a variant of an
// enum (its payload is in the value), or a type whose underlying type the body does not state (a named type, an
// instance, a type parameter, an unresolved type).
var aggregateKinds = map[model.TypeKind]bool{model.TypeStruct: true, model.TypeArray: true, model.TypeNamed: true,
	model.TypeInstance: true, model.TypeParam: true, model.TypeUnresolved: true, model.TypeVariant: true}

// elemKinds are the collection type kinds whose element type the body states.
var elemKinds = map[model.TypeKind]bool{model.TypeSlice: true, model.TypeArray: true, model.TypeChan: true, model.TypeMap: true}

// aggregate reports whether a value of type t may have cells below it.
// No value does in a language of model.UnitReferenceObjects: its objects are reached through references.
// A named type or an instance whose stored flags say its values may be nil (no TypeNoNil: its underlying type is an
// interface, a pointer, a map, a slice, a channel or a function) holds no cells in place, nor does one whose flags
// say its values have no members (TypeNoMembers: a named string or number, an enumeration).
func (a *fn) aggregate(t model.TypeIx) bool {
	if a.sem&model.UnitReferenceObjects != 0 {
		return false
	}
	k := a.kind(t)
	if k == model.TypeNamed || k == model.TypeInstance {
		if f := a.b.Types.Flags[t]; f&model.TypeNoNil == 0 || f&model.TypeNoMembers != 0 {
			return false
		}
	}
	return aggregateKinds[k]
}

// elem is the element type of collection type t (through a pointer to an array); NoType when the body does not
// state it (a named collection type).
func (a *fn) elem(t model.TypeIx) model.TypeIx {
	k := a.kind(t)
	if elemKinds[k] {
		return a.b.Types.Elem[t]
	}
	if k == model.TypePointer {
		return a.elem(a.b.Types.Elem[t])
	}
	return model.NoType
}

// pointee is the type a pointer type points at; NoType for any other type.
func (a *fn) pointee(t model.TypeIx) model.TypeIx {
	if a.kind(t) != model.TypePointer {
		return model.NoType
	}
	return a.b.Types.Elem[t]
}

// unknown reports whether t is a type that could not be established and that the body gives no name: the one row
// every such value of the body shares, whatever its type really is.
func (a *fn) unknown(t model.TypeIx) bool {
	return a.kind(t) == model.TypeUnresolved && a.b.Types.Sym[t] == model.NoSym
}

// unknownBase reports whether access x reaches its cell through a value of unknown type: the value may be the object
// or point to it (a copy of it may or may not share its cells), so no write through it is a definite definition and
// every read through it is Open (MissingType). A member read link narrowed (Calls.Narrowed: its base parameter is an
// instance of the classes a library rule passes it) is through a value of those classes.
func (a *fn) unknownBase(x access) bool {
	if a.narrowed[model.OpIx(x.op)] && a.b.Ops.Kind[x.op] == model.OpFieldRead {
		return false
	}
	return x.form != formPlace && x.base != model.NoOperand && a.unknown(a.typeOf(x.base))
}

// madeAtBase reports whether the base of access x is the op that makes the object ({timeout: 5}, given to a call whose parameter
// types are not known): it is that object, whatever its type, in a language of model.UnitReferenceObjects.
func (a *fn) madeAtBase(x access) bool {
	return a.sem&model.UnitReferenceObjects != 0 && a.valid(x.base) && a.b.Ops.Kind[x.base] == model.OpConstructObject
}

// ofUnknown reports whether what read r finds of write d is Open for want of a type.
func (a *fn) ofUnknown(r, d access) bool { return a.unknownBase(r) || a.unknownBase(d) }

// givenOfUnknown is ofUnknown for a library call's read of a declared cell for its own use (model.EndRead). Of an object made
// where the call is given it, that read finds what was written there: nothing ran between that is not shown. A read of the
// program's own may come after code an operation ran without a call that shows it (t + 1 runs valueOf), which is not stored
// as a write.
func (a *fn) givenOfUnknown(r, d access) bool {
	return a.unknownBase(r) && !a.madeAtBase(r) || a.unknownBase(d) && !a.madeAtBase(d)
}

// onlyRead reports whether r is a library call's read below an object made where the call is given it, and the call does
// nothing with the object but read declared cells of it for its own use: {timeout: 5}, never the {ids} a promise is
// resolved with, which goes on to code that reads below it through types no better known than before.
func (a *fn) onlyRead(r access) bool {
	if a.b.Ops.Kind[r.op] != model.OpCall || !a.madeAtBase(r) {
		return false
	}
	rows, only := a.libRows, false
	for n := sort.Search(len(rows), func(n int) bool { return uint32(rows[n].call) >= r.op }); n < len(rows) && uint32(rows[n].call) == r.op; n++ {
		a.w.Add(1)
		if rows[n].from != r.slot {
			continue
		}
		if rows[n].end != model.EndRead {
			return false
		}
		only = true
	}
	return only
}

func or(t, fallback model.TypeIx) model.TypeIx {
	if t == model.NoType {
		return fallback
	}
	return t
}

func (a *fn) extra(i int) []model.Operand {
	sp := a.b.Ops.Extra[i]
	return a.b.Operands[sp.Off : sp.Off+sp.N]
}

// valid reports whether operand x names a value of the body.
func (a *fn) valid(x model.Operand) bool { return x != model.NoOperand && int(x) < len(a.b.Ops.Kind) }

func (a *fn) typeOf(x model.Operand) model.TypeIx {
	if !a.valid(x) {
		return model.NoType
	}
	return a.b.Ops.Type[x]
}

// elemType is the element type of op i's collection: from the collection's type or, for a named collection type,
// from the op's own types.
func (a *fn) elemType(i int) model.TypeIx {
	e := a.elem(a.typeOf(a.b.Ops.A[i]))
	if f, ok := elemTypes[a.b.Ops.Kind[i]]; ok {
		e = f(a, i, e)
	}
	return e
}

func (a *fn) elemKey(i int) key { return a.typed(model.PartitionElem, a.elemType(i)) }

// elemTypes give an element op its element type from its own types when its collection's type does not state it.
var elemTypes = map[model.OpKind]func(a *fn, i int, e model.TypeIx) model.TypeIx{
	model.OpElemRead: func(a *fn, i int, e model.TypeIx) model.TypeIx { return or(e, a.b.Ops.Type[i]) },
	model.OpIterElem: func(a *fn, i int, _ model.TypeIx) model.TypeIx {
		return or(a.elem(a.typeOf(a.b.Ops.A[a.b.Ops.A[i]])), a.b.Ops.Type[i])
	},
	model.OpElemWrite:  func(a *fn, i int, e model.TypeIx) model.TypeIx { return or(e, a.typeOf(a.b.Ops.C[i])) },
	model.OpAppend:     func(a *fn, i int, e model.TypeIx) model.TypeIx { return or(a.elem(a.b.Ops.Type[i]), e) },
	model.OpCopyElems:  func(a *fn, i int, e model.TypeIx) model.TypeIx { return or(e, a.elem(a.typeOf(a.b.Ops.B[i]))) },
	model.OpAddrElem:   func(a *fn, i int, e model.TypeIx) model.TypeIx { return or(e, a.pointee(a.b.Ops.Type[i])) },
	model.OpInvalidate: func(_ *fn, _ int, e model.TypeIx) model.TypeIx { return e },
}

// mapType is the type of op i's map: its own operand, or for an iteration op the iterated value.
func (a *fn) mapType(i int) model.TypeIx {
	o := &a.b.Ops
	if k := o.Kind[i]; k == model.OpIterKey || k == model.OpIterElem {
		return a.typeOf(o.A[o.A[i]])
	}
	return a.typeOf(o.A[i])
}

func (a *fn) mapValType(i int) model.TypeIx {
	o := &a.b.Ops
	t := model.NoType
	if mt := a.mapType(i); a.kind(mt) == model.TypeMap {
		t = a.b.Types.Elem[mt]
	}
	switch k := o.Kind[i]; {
	case k == model.OpElemWrite:
		return or(t, a.typeOf(o.C[i]))
	case k == model.OpIterElem || k == model.OpElemRead && model.ElemAccess(o.Sub[i]) != model.ElemMapIndexOk:
		return or(t, o.Type[i])
	}
	return t
}

func (a *fn) mapVal(i int) key { return a.typed(model.PartitionMapVal, a.mapValType(i)) }

func (a *fn) mapKeyType(i int) model.TypeIx {
	o := &a.b.Ops
	t := model.NoType
	if mt := a.mapType(i); a.kind(mt) == model.TypeMap {
		t = a.b.Types.Key[mt]
	}
	if k := o.Kind[i]; k == model.OpElemWrite {
		t = or(t, a.typeOf(o.B[i]))
	} else if k == model.OpIterKey {
		t = or(t, o.Type[i])
	}
	return t
}

func (a *fn) mapKey(i int) key { return a.typed(model.PartitionMapKey, a.mapKeyType(i)) }

func (a *fn) chanElemType(i int) model.TypeIx {
	o := &a.b.Ops
	t := a.elem(a.typeOf(o.A[i]))
	switch k := o.Kind[i]; {
	case k == model.OpChanSend:
		return or(t, a.typeOf(o.B[i]))
	case k == model.OpChanRecv && model.RecvForm(o.Sub[i]) == model.RecvPlain:
		return or(t, o.Type[i])
	}
	return t
}

// iterSource is what the iteration op i (an IterKey or IterElem: its IterNext's sub) iterates.
func (a *fn) iterSource(i int) model.IterSource {
	n := a.b.Ops.A[i]
	if !a.valid(n) {
		return model.IterInvalid
	}
	return model.IterSource(a.b.Ops.Sub[n])
}

// freshConversions are the conversions that copy their operand into a fresh collection, whose elements are computed
// from it.
var freshConversions = map[model.ConvertKind]bool{model.ConvertStringToBytes: true, model.ConvertStringToRunes: true,
	model.ConvertSliceToArray: true}

// operand is op i's operand in slot s: 0, 1, 2 for A, B, C, 3+k for Extra[k]; for a call past its arguments, an
// element of the slice it packs (model.PackedSlot); NoOperand for a slot that names nothing.
func (a *fn) operand(i int, s uint32) model.Operand {
	o := &a.b.Ops
	if o.Kind[i] == model.OpCall {
		if v, ok := a.b.CallOperand(model.OpIx(i), s); ok {
			return v
		}
		return model.NoOperand
	}
	switch s {
	case 0:
		return o.A[i]
	case 1:
		return o.B[i]
	case 2:
		return o.C[i]
	}
	if xs := a.extra(i); int(s-3) < len(xs) {
		return xs[s-3]
	}
	return model.NoOperand
}

// pointerLike reports whether a value of type t may hold a pointer: a pointer, a reference type, an interface, a
// class object, a type whose underlying type the body does not state (a named type, an instance, a type parameter,
// an unresolved type, a type member selected on a type, no type), a basic type admitting any value or any object
// (and an unsafe pointer), or a type of terms (a union, an intersection, a tuple) with such a term.
func (a *fn) pointerLike(t model.TypeIx) bool {
	k := a.kind(t)
	switch {
	case pointerKinds[k]:
		return true
	case k == model.TypeBasic:
		return pointerBasics[a.b.Types.Basic[t]]
	case termKinds[k]:
		ty := &a.b.Types
		sp := ty.Members[t]
		for m := sp.Off; m < sp.Off+sp.N; m++ {
			a.w.Add(1)
			if a.pointerLike(a.b.TypeMembers.Type[m]) {
				return true
			}
		}
	}
	return false
}

// pointerKinds are the type kinds whose values may hold a pointer (an invalid kind: the body states no type).
var pointerKinds = map[model.TypeKind]bool{model.TypePointer: true, model.TypeSlice: true, model.TypeMap: true,
	model.TypeChan: true, model.TypeFunc: true, model.TypeInterface: true, model.TypeNamed: true, model.TypeInstance: true,
	model.TypeParam: true, model.TypeUnresolved: true, model.TypeInvalid: true, model.TypeMeta: true, model.TypeMemberType: true}

// pointerBasics are the basic kinds whose values may hold a pointer: an unsafe pointer, any value (checked or not),
// any non-primitive value.
var pointerBasics = map[model.BasicKind]bool{model.BasicUnsafePointer: true, model.BasicAny: true, model.BasicUnknown: true,
	model.BasicObject: true}

// termKinds are the type kinds whose values are one of, all of or several of their member types' values.
var termKinds = map[model.TypeKind]bool{model.TypeUnion: true, model.TypeIntersection: true, model.TypeTuple: true}

// tracked reports whether a value of type t has origins: it may hold a pointer or is an aggregate held in place.
func (a *fn) tracked(t model.TypeIx) bool { return a.pointerLike(t) || a.inPlace(t) }

// elementLike reports whether a key's cells are many per object (a collection's elements, a map's values or keys,
// a channel's elements): a write to one is never the only write to the cell a read reads.
func elementLike(k key) bool {
	switch k.kind {
	case model.PartitionElem, model.PartitionMapVal, model.PartitionMapKey, model.PartitionChanElem:
		return true
	case model.PartitionInvalid, model.PartitionField, model.PartitionDeref, model.PartitionPointerStore,
		model.PartitionFieldStore, model.PartitionOtherCode, model.PartitionPartWrite, model.PartitionWholeWrite:
	}
	return false
}

// objectType is the type key of what object o is, where the body's facts say it, else the zero key and why not
// (model.ObjectTable.Type): what a creation makes and a local's storage (createdType); for an object a value names
// (a parameter, a capture, a result, a state read) what the value's type points at, or that type itself for a
// collection, a function or a named value; an interior object's own aggregate type; a package variable's type; a
// closure's, function's or method value's function type. Not known: what an interface holds (a named type whose
// values may be nil is taken for one), a type parameter, a type that could not be established, no type.
func (a *fn) objectType(o object) (model.KeyHash, model.Reason) {
	t := a.objectOf(o)
	if k := a.kind(t); k == model.TypeInvalid || k == model.TypeInterface || k == model.TypeParam || k == model.TypeUnresolved {
		return model.KeyHash{}, model.ReasonMissingType
	}
	return a.tk.Key(t), model.ReasonInvalid
}

// objectOf is the type objectType names, as the body states it; NoType when it states none.
func (a *fn) objectOf(o object) model.TypeIx {
	ops := &a.b.Ops
	t := model.NoType
	switch o.kind {
	case model.ObjAlloc, model.ObjStorage:
		t, _ = a.createdType(o)
	case model.ObjParam, model.ObjCapture, model.ObjResult, model.ObjClosure, model.ObjFunction, model.ObjBound, model.ObjUnbound:
		t = a.pointed(ops.Type[o.op])
	case model.ObjRead, model.ObjInterior:
		// the address of a declared cell (pointsAt), or a shared object under one (sharedElem): what it holds is not
		// typed in the body (t stays NoType)
		cellObj := o.kind == model.ObjInterior && a.cellObjs[o.key]
		if k := ops.Kind[o.op]; !cellObj && (k == model.OpAddrField || k == model.OpAddrElem) {
			t = a.pointee(ops.Type[o.op])
		} else if x, ok := a.readOf(int(o.op)); ok && !cellObj {
			t = x.cell
			if o.kind == model.ObjRead {
				t = a.pointed(t)
			}
		}
	case model.ObjGlobal:
		if k := ops.Kind[o.op]; k == model.OpAddrGlobal {
			t = a.pointee(ops.Type[o.op])
		} else if k == model.OpGlobalWrite {
			t = a.typeOf(ops.B[o.op])
		} else {
			t = ops.Type[o.op]
		}
	case model.ObjInvalid:
	}
	return t
}

// pointed is what a value of type t names as an object: what a pointer points at, else the type itself; no type
// for a named type or instance whose values may be nil (the body does not state its underlying type: it may be an
// interface, whose values name objects of any type).
func (a *fn) pointed(t model.TypeIx) model.TypeIx {
	if k := a.kind(t); (k == model.TypeNamed || k == model.TypeInstance) && a.b.Types.Flags[t]&model.TypeNoNil == 0 {
		return model.NoType
	}
	return or(a.pointee(t), t)
}
