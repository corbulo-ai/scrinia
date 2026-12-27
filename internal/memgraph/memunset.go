package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// What a callee leaves in a cell of an object it makes and returns that nothing it runs writes on some way to the
// return: the object as its creation left it. A caller's cell reaches it at the exit, where no variable of the cell is
// written, or on the callee's own chains, at its entry: the object has no state before its creation. The value is
// decided where the object is made: the zero value where the creation leaves every unset field zero (InitZero) and the
// language says so (store.LanguageTable.Unset). Everything else is open, never silent: an object handed to other code
// before the return (which may have written the cell by a way the callee's chains do not list), a cell held inside the
// returned object or read as a member of it (the callee's writes of a part are taken in no order), an object a call
// inside the callee gave it, and a language that states no value for an unset field.

// FamUnset is the step from a memory node, a function's entry, to the creation of the object the cell is of, whose
// field nothing set: made by the question (memcall.go cellCallEdges), never stored.
const FamUnset graphaccess.Family = 148

func init() {
	Families = append(Families, FamUnset)
	familyNames[FamUnset] = "unset"
	familyDecls[FamUnset] = famDecl{Fanout: PerSite, Pairs: []pair{{KindMemory, KindValue}}, Slot: true, SlotMeans: "the call site",
		AuxData: "none", Binds: false}
}

// unsetField is what a field of the object value node n creates holds when nothing set it, as n's language states.
func (gr *Graph) unsetField(n uint32) store.UnsetField {
	l, ok := gr.languageOf(n)
	if !ok {
		return store.UnsetInvalid
	}
	return gr.langUnset[l]
}

// unsetEdges is the taker of what a callee left in a fact's cells it wrote nothing into (key: the fact's node and read):
// at, the op of the callee that gave it the object, and why the cell is not known there (ReasonInvalid: at makes the
// object, and what an unset field holds decides). It makes the FamUnset edge to a creation that leaves the zero value,
// and a break (brks) at any other op.
func (r *run) unsetEdges(key [2]uint32, brks *[]ResBreak) unsetTaker {
	return func(c cellKey, at, site uint32, why model.Reason) {
		if why == model.ReasonInvalid && c.hidden && r.gr.unsetField(at) == store.UnsetZero {
			r.cc.unset[key] = append(r.cc.unset[key], r.cc.add(at, FamUnset, site, noRead, model.CompletenessClosedSet))
			return
		}
		b := unsetBreak(key[0], at)
		if why != model.ReasonInvalid {
			b.Reason, b.Detail = why, "a callee returns an object it was given and wrote nothing into: what the object held is not followed"
		}
		*brks = append(*brks, b)
	}
}

// unsetTaker takes one object a callee returns and wrote nothing into (unsetEdges).
type unsetTaker func(c cellKey, at, site uint32, why model.Reason)

// unsetLeft takes each of objects, of cell c over what g returns, that g wrote nothing into: one g made with unset
// fields, one a call in g gave it (what that call's callees left in it is not followed: such a call may give an object
// of another type, whose other members the follow would name), and one g was given or read. An object made with every
// cell written has them on its own chains; one made with no cell that no other code had (hidden) proves that a read of
// it finds nothing (run.none).
func (r *run) unsetLeft(g *fnInfo, c cellKey, objects []uint32, site uint32, take unsetTaker) {
	x := g.x
	for _, m := range objects {
		op := uint32(x.Objects.Op[m])
		if op >= uint32(len(g.b.Ops.Kind)) {
			continue
		}
		why := model.ReasonInvalid
		switch x.Objects.Kind[m] {
		case model.ObjAlloc:
			if x.Objects.Init[m] == model.InitWritten {
				r.none = r.none || c.hidden && madeEmpty(g.b, op)
				continue
			}
			if x.Objects.Init[m] != model.InitZero {
				why = model.ReasonNotBuilt
			}
		case model.ObjResult:
			if why = r.gr.resultEntry(g, op); why == model.ReasonInvalid {
				why = model.ReasonNotBuilt // the callees of that call are not followed for the cell
			}
		case model.ObjParam, model.ObjCapture, model.ObjRead, model.ObjGlobal, model.ObjInterior, model.ObjStorage:
			why = model.ReasonNotBuilt
		case model.ObjInvalid, model.ObjBound, model.ObjClosure, model.ObjFunction, model.ObjUnbound:
			continue // a function: it has no field
		}
		take(c, g.value(op), site, why)
	}
}

// madeEmpty reports whether op makes a list with no element, one InitWritten says every cell of is written: a make of
// length 0, or a literal none of whose elements an op writes.
func madeEmpty(b *model.Body, op uint32) bool {
	if b.Ops.Kind[op] != model.OpConstructCollection {
		return false
	}
	switch model.CollectionForm(b.Ops.Sub[op]) {
	case model.CollectionMakeSlice:
		return true
	case model.CollectionSliceLiteral, model.CollectionArrayLiteral:
		for i, k := range b.Ops.Kind {
			if (k == model.OpElemWrite || k == model.OpCopyElems) && b.Ops.A[i] == model.Operand(op) {
				return false
			}
		}
		return true
	case model.CollectionInvalid, model.CollectionMapLiteral, model.CollectionMakeMap, model.CollectionVariadic:
	}
	return false
}

// unsetBreak is the break at an object's creation made whose field nothing is known to set, met at node n.
func unsetBreak(n, made uint32) ResBreak {
	return ResBreak{At: made, Kind: "state_at_call", Reason: model.ReasonNotBuilt, Far: made, NoneStored: true,
		Detail:     "a field nothing here sets as the object is made: what it holds is not stated",
		Candidates: []ResEdge{{From: n, To: made, Via: "the object as its creation left it", Candidate: true}}}
}
