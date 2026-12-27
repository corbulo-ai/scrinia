package across

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Privacy decided before the first solve. Privacy is decided from the solve
// in which every access uses the other-code variable, and a second planning and solve apply it. For one kind of
// object the first solve's sets do not depend on whether its accesses are its own: a literal (an object a
// ConstructObject or ConstructCollection op makes) whose cells, at every depth, hold no value with origins (no
// pointer, reference or object: numbers, booleans, text). What any access writes into such a cell or reads out of it
// is no origin, through its own variables or the ones it shares, so every set, flag and exposure of the first solve is
// the same whichever variables its accesses touch. Such a literal is assumed private up front (literalsFirst): the
// first planning gives each access whose base is exactly the literal its own variables. When the exposure the first
// solve decides is the assumed one (firstHolds: the same private objects, every access with the same owner, every read
// exposed as planned), the first solve is the second's: the plan the second planning would make is the one made, and
// the second is not run. A generated table of constant rows (each row's literal only copied into the table) is then
// planned and solved once. Otherwise the second planning and solve run as before, from sets the assumption left
// unchanged.

// firstPrivate is the privacy assumed before the first solve: the literals, indexed, and per literal's op its index.
type firstPrivate struct {
	priv map[objKey]uint32
	ops  map[uint32]uint32 // the literal's op → its index in priv
}

// literalsFirst are the literals whose cells hold no origins at any depth (firstPrivate: by their type, or for a type
// whose members the body does not state by what is written into them, flatWrites), and whose value is used only
// as the base of an element or field access or as the value an element or field write copies into an aggregate (any
// other use may expose it, which firstHolds would refute: the assumption is only made where it is likely to hold);
// nil when there is none.
func (a *fn) literalsFirst() *firstPrivate {
	ops := &a.b.Ops
	other := map[uint32]bool{}          // the values some use other than those reads
	read := map[uint32]bool{}           // the values some element or field read reads through
	stored := map[uint32][]model.OpIx{} // per value, the values element and field writes through it store
	for i := range ops.Kind {
		a.w.Add(1)
		if !a.live[i] {
			continue
		}
		k := ops.Kind[i]
		write := k == model.OpElemWrite || k == model.OpFieldWrite
		model.ValueOperands(a.b, i, func(v model.OpIx, slot uint32) {
			a.w.Add(1)
			switch {
			case slot == 0 && write:
			case slot == 0 && (k == model.OpElemRead || k == model.OpFieldRead):
				read[uint32(v)] = true
			case slot == 2 && write:
				stored[uint32(ops.A[i])] = append(stored[uint32(ops.A[i])], v)
			default:
				other[uint32(v)] = true
			}
		})
	}
	flat := map[uint32]bool{} // the literals decided: their cells hold no origins
	var holdsNone func(i uint32) bool
	holdsNone = func(i uint32) bool {
		if f, ok := flat[i]; ok {
			return f
		}
		flat[i] = false // a literal stored into itself holds itself: never flat
		k := ops.Kind[i]
		f := a.live[i] && (k == model.OpConstructObject || k == model.OpConstructCollection) && !other[i]
		if f && !a.noOrigins(ops.Type[i], map[model.TypeIx]bool{}) {
			f = a.flatWrites(i, read[i], stored[i], holdsNone)
		}
		flat[i] = f
		return f
	}
	var fp *firstPrivate
	for i, k := range ops.Kind {
		a.w.Add(1)
		if k != model.OpConstructObject && k != model.OpConstructCollection || !holdsNone(uint32(i)) {
			continue
		}
		if fp == nil {
			fp = &firstPrivate{priv: map[objKey]uint32{}, ops: map[uint32]uint32{}}
		}
		p := uint32(len(fp.priv))
		fp.priv[objKey{kind: model.ObjAlloc, op: uint32(i)}] = p
		fp.ops[uint32(i)] = p
	}
	return fp
}

// flatWrites reports whether literal i, of an aggregate type the body does not state the members of (a named type,
// an instance: C's and C++'s records), holds no origins at any depth by what is written into it: it is created with
// its cells zero or unset, nothing reads through it (a read of an aggregate member is that member's object, which a
// write through it could fill), and every value an element or field write stores through it is of a type holding
// no origins or is itself such a literal (holdsNone). A cell no write names keeps its zero value.
func (a *fn) flatWrites(i uint32, read bool, stored []model.OpIx, holdsNone func(uint32) bool) bool {
	ops := &a.b.Ops
	if read || len(stored) == 0 {
		return false
	}
	if k := a.kind(ops.Type[i]); k != model.TypeNamed && k != model.TypeInstance && k != model.TypeArray {
		return false
	}
	for _, v := range stored {
		a.w.Add(1)
		if !a.flatCell(ops.Type[v], map[model.TypeIx]bool{}) && !holdsNone(uint32(v)) {
			return false
		}
	}
	return true
}

// noOrigins reports whether an aggregate held in place of type t holds, at every depth, only values with no origins:
// an array of them or a struct of such fields, down to basic types admitting no pointer. inPath holds the aggregates
// being checked above t: a type that holds itself in place (which no valid aggregate does) is not assumed flat.
func (a *fn) noOrigins(t model.TypeIx, inPath map[model.TypeIx]bool) bool {
	if t == model.NoType || inPath[t] {
		return false
	}
	inPath[t] = true
	defer delete(inPath, t)
	a.w.Add(1)
	switch a.kind(t) {
	case model.TypeArray:
		return a.flatCell(a.b.Types.Elem[t], inPath)
	case model.TypeStruct:
		sp := a.b.Types.Members[t]
		for m := sp.Off; m < sp.Off+sp.N; m++ {
			a.w.Add(1)
			if a.b.TypeMembers.Kind[m] == model.MemberField && !a.flatCell(a.b.TypeMembers.Type[m], inPath) {
				return false
			}
		}
		return true
	case model.TypeInvalid, model.TypeBasic, model.TypeChan, model.TypeFunc, model.TypeInstance, model.TypeInterface,
		model.TypeIntersection, model.TypeLiteral, model.TypeMap, model.TypeMemberType, model.TypeMeta, model.TypeNamed,
		model.TypeParam, model.TypePointer, model.TypeSlice, model.TypeTuple, model.TypeUnion, model.TypeUnresolved,
		model.TypeVariant:
		return false // not an aggregate held in place
	}
	return false
}

// flatCell reports whether a cell of type t holds no origins: a basic type admitting no pointer, or an aggregate held
// in place holding none.
func (a *fn) flatCell(t model.TypeIx, inPath map[model.TypeIx]bool) bool {
	if t == model.NoType {
		return false
	}
	if a.kind(t) == model.TypeBasic {
		return !pointerBasics[a.b.Types.Basic[t]]
	}
	return a.noOrigins(t, inPath)
}

// firstOwner is 1 + the assumed private literal access x's base is exactly (its creation, or an access through the
// literal's own value); 0 for none.
func (a *fn) firstOwner(x access) uint32 {
	fp := a.first
	if fp == nil || x.under > 0 || x.form == formPlace {
		return 0
	}
	op := model.NoIndex
	switch {
	case x.base == model.NoOperand:
		op = x.op // the op's own value: a creation's access
	case a.valid(x.base):
		op = uint32(x.base)
	}
	if p, ok := fp.ops[op]; ok {
		return p + 1
	}
	return 0
}

// firstHolds reports whether the exposure e the first solve decided is the one its planning assumed (firstPrivate):
// the same private objects, each access owned by the same one, each read exposed as planned (a write's exposure
// places nothing in the plan: a write uses the other-code variable for its position whatever its base), and no
// private object a returned value's origins name (the planning read none). It then makes e the recorded exposure in
// the planning's numbering and gives each write its decided exposure, which the recorded rows read.
func (a *fn) firstHolds(e *exposure) bool {
	fp := a.first
	if len(e.priv) != len(fp.priv) {
		return false
	}
	byIndex := make([]objKey, len(e.priv))
	for k, p := range e.priv {
		a.w.Add(1)
		if _, ok := fp.priv[k]; !ok {
			return false
		}
		byIndex[p] = k
	}
	firstKeys := make([]objKey, len(fp.priv))
	for k, p := range fp.priv {
		a.w.Add(1)
		firstKeys[p] = k
	}
	for i, xs := range a.m.acc {
		a.w.Add(1)
		for xi, x := range xs {
			a.w.Add(1)
			if !a.live[i] {
				continue
			}
			planned, decided := x.owner, e.owner[i][xi]
			if (planned == 0) != (decided == 0) || planned != 0 && firstKeys[planned-1] != byIndex[decided-1] {
				return false
			}
			if !x.write && x.exposed != e.at[i][xi] {
				return false
			}
		}
	}
	for _, r := range a.returnedPrivate() {
		a.w.Add(1)
		if r {
			return false
		}
	}
	for i, xs := range a.m.acc {
		a.w.Add(1)
		for xi := range xs {
			a.w.Add(1)
			if a.live[i] && xs[xi].write {
				xs[xi].exposed = e.at[i][xi]
			}
			e.owner[i][xi] = xs[xi].owner
		}
	}
	e.priv = fp.priv
	return true
}
