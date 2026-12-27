package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// How a call row passes the call's values. A call hands its own callee its operands and takes its results. A row of a
// library's call of a method of an operand (EdgeKCallback, its aux the operand's slot) hands that method one value of
// the call, the operand, as its receiver: the arguments are the library's, stated by the call's rule alone
// (libraryPasses), and what the method returns goes to the library. backSlot decides it for a row, and every reader of
// call rows binds by it: rowShape for the rows bound by operand slot, callee for the cells bound by a callee's objects.

// backSlot is the operand slot whose method the library calls by a call row of kind and aux; noSlot for a row naming
// what the call itself runs.
func backSlot(kind model.EdgeKind, aux uint32) uint32 {
	if kind == model.EdgeKCallback {
		return aux
	}
	return noSlot
}

// rowShape is the shape a call row binds by at a call of shape sh: sh itself, or for a method of the operand at back
// the library calls, that operand as the receiver and no argument.
func rowShape(sh callShape, back uint32) callShape {
	if back == noSlot {
		return sh
	}
	return callShape{recv: back, recvOp: model.NoOperand, back: true}
}

// callee is a repository callable with facts a call runs (bindCallees): f; viaSet, it is one of several the call may
// run; back, the operand whose method it is when a library calls it (backSlot).
type callee struct {
	f      *fnInfo
	viaSet bool
	back   uint32
}

// param is c's parameter object the call's operand at slot binds.
func (c callee) param(slot int) (uint32, bool) {
	if c.back != noSlot {
		if slot != int(c.back) {
			return 0, false
		}
		slot = cellbind.SlotB
	}
	return cellbind.BoundParam(c.f.b, c.f.x, slot)
}

// callerSlot is the operand slot of a caller's call that binds the parameter a call of its own would pass at slot
// (paramSlot), where the callee is called as back says; ok is false for an argument the library passes.
func callerSlot(slot, back uint32) (uint32, bool) {
	switch {
	case back == noSlot:
		return slot, true
	case slot == cellbind.SlotB:
		return back, true
	}
	return 0, false
}

// givesResult reports whether what c returns is the call's result.
func (c callee) givesResult() bool { return c.back == noSlot }

// calledAs is how the call at site calls callable t, per row naming it: the operand whose method it is where a library
// calls it (backSlot), noSlot where the call itself does, by its own rows or through a function value.
func (gr *Graph) calledAs(site, t uint32) []uint32 {
	bs := gr.callers.binds(gr, site).of[t]
	if len(bs) == 0 {
		return []uint32{noSlot}
	}
	out := make([]uint32, 0, len(bs))
	for _, b := range bs {
		out = append(out, b.back)
	}
	return out
}

// dispatchedOn is the operand slot whose type chooses what the call at op i of f runs through a node with candidates,
// and whether a library calls it (back: backSlot): the call's own receiver where one of its own rows names such a
// node, else the one operand whose methods the library calls. Where no row's node has a candidate it is the receiver
// of a call whose own row names a callable with no facts. ok is false where there is neither, or the library calls
// methods of several operands: each has its own candidates, and the call's value-flow row states one set.
func (gr *Graph) dispatchedOn(f *fnInfo, i uint32) (slot, back uint32, ok bool) {
	own, ownCands, several := false, false, false
	back = noSlot
	gr.Fwd.Edges(f.value(i), graphaccess.FamLink, func(k uint32) {
		x := gr.Fwd.To[k]
		if !callKinds[gr.Fwd.Kind[k]] || !gr.dispatchNode(x) {
			return
		}
		cands := false
		gr.callRows(&gr.Fwd, x, WithTestCode, func(uint32) { cands = true })
		switch b := backSlot(gr.Fwd.Kind[k], gr.Fwd.Aux[k]); {
		case b == noSlot:
			own, ownCands = true, ownCands || cands
		case !cands:
		case back == noSlot:
			back = b
		case b != back:
			several = true
		}
	})
	if !ownCands && back != noSlot {
		return back, back, !several
	}
	if !own {
		return noSlot, noSlot, false
	}
	sh := shapeOf(f.b, i, false)
	return sh.recv, noSlot, sh.invalid == "" && sh.recv != noSlot
}

// dispatchNodes visits the dispatch nodes the rows of the call at node v name whose operand is back's: the call's own
// (noSlot), or those of the methods a library calls on that operand.
func (gr *Graph) dispatchNodes(v, back uint32, visit func(x uint32)) {
	gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
		if x := gr.Fwd.To[k]; callKinds[gr.Fwd.Kind[k]] && gr.dispatchNode(x) && backSlot(gr.Fwd.Kind[k], gr.Fwd.Aux[k]) == back {
			visit(x)
		}
	})
}

// recordDecides reports whether the value-flow record's dispatch row of the call at node v states what a call row of
// kind and aux runs there: the row's operand is the one the record's row is of (dispatchedOn).
func (gr *Graph) recordDecides(v uint32, kind model.EdgeKind, aux uint32) bool {
	f, i, ok := gr.opOf(v)
	if !ok {
		return false
	}
	_, back, ok := gr.dispatchedOn(f, i)
	return ok && back == backSlot(kind, aux)
}

// candidateOfRecord reports whether callable t, which a library calls at the call at site, is a candidate of the set
// the value-flow record's dispatch row states there (dispatchedOn).
func (gr *Graph) candidateOfRecord(site, t uint32) bool {
	f, i, ok := gr.opOf(site)
	if !ok {
		return false
	}
	_, back, ok := gr.dispatchedOn(f, i)
	if !ok || back == noSlot {
		return false
	}
	found := false
	gr.dispatchNodes(site, back, func(x uint32) {
		gr.callRows(&gr.Fwd, x, WithTestCode, func(r uint32) { found = found || gr.Fwd.To[r] == t })
	})
	return found
}

// callsBackItself reports whether a row of the call at site names callable t itself as a method a library calls there,
// not a dispatch node t is a candidate of.
func (gr *Graph) callsBackItself(site, t uint32) bool {
	found := false
	gr.Fwd.Edges(site, graphaccess.FamLink, func(k uint32) {
		found = found || gr.Fwd.Kind[k] == model.EdgeKCallback && gr.Fwd.To[k] == t
	})
	return found
}

// callsBackFlags sets FlagCallsBackOpen on the results of f's calls it holds of, each result apart: the call's callee
// is one function its rule states whole, open only for what it calls back (callsBackOpen), and every row into the
// result makes it or copies an operand to it (givenWhole). The call of several results has the flag where one of them
// has it: the values taking the others keep the call's openness as their own.
func (gr *Graph) callsBackFlags(f *fnInfo) {
	const other = FlagIndirect | FlagBodilessCandidate | FlagGap
	l := &f.x.Library
	given := map[[2]uint32]bool{} // (call op, result slot) → whether every row into it gives it whole
	for n, end := range l.End {
		if end != model.EndResult && end != model.EndCallbackResult || l.To[n] == model.NoIndex ||
			l.Flags[n]&(model.LibToMemory|model.LibBelowResult) != 0 {
			continue
		}
		r := [2]uint32{uint32(l.Call[n]), l.To[n]}
		whole, seen := given[r]
		given[r] = givenWhole(l, n) && (whole || !seen)
	}
	open := func(i uint32) bool {
		v := f.value(i)
		return f.b.Ops.Kind[i] == model.OpCall && gr.Flags[v]&(FlagOpenDispatch|other) == FlagOpenDispatch && gr.callsBackOpen(v)
	}
	taken := map[uint32]bool{} // the calls whose results values of their own take
	for i, k := range f.b.Ops.Kind {
		if k != model.OpExtract {
			continue
		}
		c := uint32(f.b.Ops.A[i])
		if c >= uint32(len(f.b.Ops.Kind)) || f.b.Ops.Kind[c] != model.OpCall {
			continue
		}
		taken[c] = true
		if given[[2]uint32{c, uint32(f.b.Ops.B[i])}] && open(c) {
			gr.Flags[f.value(uint32(i))] |= FlagCallsBackOpen
			gr.Flags[f.value(c)] |= FlagCallsBackOpen
		}
	}
	for r, whole := range given {
		if whole && r[1] == 0 && !taken[r[0]] && open(r[0]) {
			gr.Flags[f.value(r[0])] |= FlagCallsBackOpen
		}
	}
}

// givenWhole reports whether library row n gives the result it leads to whole: the library makes it, or it is an
// operand. A result computed from operands may hold what a method called back wrote or returned (Rust's to_string
// computes it from the receiver through the receiver's Display::fmt).
func givenWhole(l *model.AcrossLibrary, n int) bool {
	return l.End[n] == model.EndResult && (l.Pass[n] == model.PassMade || l.Pass[n] == model.PassValue && l.How[n] == model.HowCopy) &&
		l.Flags[n]&(model.LibPartElem|model.LibPartKey) == 0
}

// callsBackOpen reports whether the callee of v is one library function its rule states, and every row of v that names
// a set of candidates is of what that function calls back: only what it calls back is not known.
func (gr *Graph) callsBackOpen(v uint32) bool {
	f, i, ok := gr.opOf(v)
	if !ok || gr.directFallback(v) {
		return false
	}
	if lo, hi := cellbind.LibRows(f.x, i); lo == hi {
		return false // no rule states what the call gives
	}
	back, other := false, false
	gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
		switch k := gr.Fwd.Kind[e]; {
		case !callKinds[k]:
		case k == model.EdgeKCallback:
			back = true
		case k != model.EdgeKStatic || gr.candidateNode(gr.Fwd.To[e]):
			other = true
		}
	})
	return back && !other
}

// candidateNode reports whether call-layer node x stands for a set of candidates, not for one function.
func (gr *Graph) candidateNode(x uint32) bool {
	k := gr.cl.Nodes.Kind[x]
	return k == model.LinkUnitDispatch || k == model.LinkUnitFallback
}
