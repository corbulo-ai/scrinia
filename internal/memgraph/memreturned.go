package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A call's result that is a package variable's address (a C++ `T& f() { return g; }`, Go's `func f() *T { return
// &g }`): the object the caller's result names is the variable's storage, not an object from outside the function.
// The caller's own rows cannot state it (derive across reads no callee's facts); its callees' stored return rows do
// (AcrossReturns: every returned value of the slot is that one variable's storage). The reader composes them into
// the function's object index (cellbind.NewIndexSame) where the function names the variable itself: a write
// through the result and a read of the variable then name one object, proven, never alias_unknown.

// returnedGlobals are the pairs (result object, package variable object) of f: an ObjResult object of a plain call
// that is not fresh (a by-value result is a copy the call makes, never the variable), whose call rows are all closed
// static rows into repository callables with facts, every one of whose return rows of the slot holds exactly the
// storage of one package variable, the same declaration for all, which f names by an ObjGlobal object.
func (gr *Graph) returnedGlobals(f *fnInfo) [][2]uint32 {
	x, b := f.x, f.b
	globals := map[uint32]uint32{} // declaration → f's object of it
	for m, k := range x.Objects.Kind {
		if k == model.ObjGlobal {
			if d, ok := gr.globalDecl(f, uint32(m)); ok {
				globals[d] = uint32(m)
			}
		}
	}
	if len(globals) == 0 {
		return nil
	}
	var out [][2]uint32
	for m, k := range x.Objects.Kind {
		if k != model.ObjResult || x.Objects.Flags[m]&model.ObjFresh != 0 {
			continue
		}
		op := x.Objects.Op[m]
		if uint32(op) >= uint32(len(b.Ops.Kind)) {
			continue
		}
		call := resultCallOf(b, op)
		if call == model.NoIndex {
			continue
		}
		slot := uint32(0)
		if b.Ops.Kind[op] == model.OpExtract {
			slot = uint32(b.Ops.B[op])
		}
		if d, ok := gr.returnedDecl(f, call, slot); ok {
			if g, named := globals[d]; named {
				out = append(out, [2]uint32{uint32(m), g})
			}
		}
	}
	return out
}

// resultCallOf is the plain call whose result op op names (the call, or the call an OpExtract takes a slot of);
// NoIndex for any other op.
func resultCallOf(b *model.Body, op model.OpIx) uint32 {
	c := uint32(op)
	if b.Ops.Kind[op] == model.OpExtract {
		c = uint32(b.Ops.A[op])
	}
	if c >= uint32(len(b.Ops.Kind)) || b.Ops.Kind[c] != model.OpCall || model.CallMode(b.Ops.Sub[c]) != model.CallPlain {
		return model.NoIndex
	}
	return c
}

// returnedDecl is the package variable declaration every callee of call c of f returns the storage of in slot:
// false when a call row is not a closed static row into a repository callable with facts, or some callee's return
// rows of the slot are not exactly that one variable's storage.
func (gr *Graph) returnedDecl(f *fnInfo, c, slot uint32) (uint32, bool) {
	if _, gap := gapReason(f.x, c); gap {
		return 0, false
	}
	site := f.value(c)
	if gr.Flags[site]&FlagIndirect != 0 || gr.hasFallback(site) {
		return 0, false
	}
	decl, some, all := uint32(0), false, true
	gr.Fwd.Edges(site, graphaccess.FamLink, func(e uint32) {
		if !callKinds[gr.Fwd.Kind[e]] || !all {
			return
		}
		t := gr.Fwd.To[e]
		if gr.Fwd.Kind[e] != model.EdgeKStatic || gr.openCallRow(e) || !gr.Fn(t) || gr.fns[t].absent {
			all = false
			return
		}
		d, ok := gr.slotGlobal(gr.fns[t], slot)
		if !ok || some && d != decl {
			all = false
			return
		}
		decl, some = d, true
	})
	return decl, some && all
}

// slotGlobal is the declaration of the one package variable whose storage every return row of g's slot holds,
// alone: false when g has no such row, or a row's set is Open or holds anything else.
func (gr *Graph) slotGlobal(g *fnInfo, slot uint32) (uint32, bool) {
	y := g.x
	decl, some := uint32(0), false
	for r := range y.Returns.Slot {
		if y.Returns.Slot[r] != slot {
			continue
		}
		s := y.Returns.Set[r]
		if y.Sets.Reason[s] != model.ReasonInvalid {
			return 0, false
		}
		ms := cellbind.Members(y, s)
		if len(ms) != 1 || y.Objects.Kind[ms[0]] != model.ObjGlobal {
			return 0, false
		}
		d, ok := gr.globalDecl(g, ms[0])
		if !ok || some && d != decl {
			return 0, false
		}
		decl, some = d, true
	}
	return decl, some
}
