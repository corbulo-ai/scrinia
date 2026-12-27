package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A Go range over a function (spec 5 row 25) calls the iterator with the loop's yield function: the loop body. A call
// in the iterator of its first parameter is a yield call when every call of the iterator is such a range — its
// caller set closed as the reach run states it (callerSetOpen) and every one of its known calls (callerSites, and the
// calls the reach record finds its values reach: FamCreationCall) a range over a function. What a yield call passes
// goes to the ranges' loop targets: the FamYield rows (control.go) and, for a range over a function value resolved
// only across functions, the question's FamYield edges out of the argument (yieldIntoTargets). The code a yield call
// runs is the loop body, no callable: the held attribute yieldCall says so, and an argument handed to it breaks at
// no open dispatch (reach.json, value-calls.json). The body reads the iterator's state at the yield call: a forward
// follow hands a written cell there to each range's state after its range op (callersAfter, as a callee's exit state
// to its caller) and takes no break at the call for a cell its operands do not hold (calleesEntered). What the body
// writes is no callee's: a call decision at a yield call (belowAt) stays a call through a function value resolved
// across functions (OpenDispatch).

// yieldCallMarks are the yield calls of the held graph (value nodes), made at load and again when a publication load
// holds the reach record (JoinReach): the callers of an iterator through its values are the record's.
func (gr *Graph) yieldCallMarks() map[uint32]bool {
	out := map[uint32]bool{}
	for c, f := range gr.fns {
		if f == nil || f.absent {
			continue
		}
		y, ok := f.params[0]
		if !ok {
			continue
		}
		calls := gr.callsOf(f, y)
		if len(calls) == 0 {
			continue
		}
		if _, ranged := gr.rangeSites(uint32(c)); !ranged {
			continue
		}
		for _, call := range calls {
			out[f.value(call)] = true
		}
	}
	return out
}

// rangeSites are the known calls of callable g (callerSites, and the calls its values reach by the creation → call
// rows), and whether g is only ever called by a range over a function: one call at least, each a range, and a caller
// set the reach run closes (callerSetOpen).
func (gr *Graph) rangeSites(g uint32) (sites []uint32, ranged bool) {
	seen := map[uint32]bool{}
	ranged = !gr.callerSetOpen(g)
	add := func(s uint32) {
		if seen[s] {
			return
		}
		seen[s] = true
		sites = append(sites, s)
		ranged = ranged && gr.iteratesFunction(s)
	}
	gr.callerSites(g, func(cs callerSite) { add(cs.site) })
	gr.Rev.Edges(g, graphaccess.FamLink, func(k uint32) {
		v := gr.Rev.To[k]
		if !callKinds[gr.Rev.Kind[k]] || callFlags(gr.Rev.Kind[k], gr.Rev.Aux[k])&model.AuxCreation == 0 || gr.Kinds[v] != KindValue {
			return
		}
		gr.Fwd.Edges(v, FamCreationCall, func(e uint32) { add(gr.Fwd.To[e]) })
	})
	return sites, ranged && len(sites) > 0
}

// loopTargets visits the loop targets of range site s at yield position p: its IterKey (p 0) or IterElem (p 1) ops of
// that position (the op's B, the yield parameter's position).
func (gr *Graph) loopTargets(s, p uint32, visit func(t uint32)) {
	gr.Fwd.Edges(s, graphaccess.FamOperand, func(e uint32) {
		t := gr.Fwd.To[e]
		if gr.Kinds[t] != KindValue || gr.Op[t] != model.OpIterKey && gr.Op[t] != model.OpIterElem || gr.Fwd.Slot[e] != 0 {
			return
		}
		if f, i, ok := gr.opOf(t); ok && uint32(f.b.Ops.B[i]) == p {
			visit(t)
		}
	})
}

// yieldIntoTargets: argument n of a yield call (the argument at position p, operand slot 3+p, p 0 or 1) → the loop
// target at position p of each range calling the iterator whose ranged value is resolved only across functions
// (FlagIndirect: a range resolved in its function has the stored FamYield rows), sited at the range op. The edges are
// closed: a yield call's iterator is called by these ranges alone (rangeSites).
func (r *run) yieldIntoTargets(n uint32, add func(to, site, aux uint32, closed bool)) {
	gr := r.gr
	gr.Fwd.Edges(n, graphaccess.FamOperand, func(e uint32) {
		call, slot := gr.Fwd.To[e], gr.Fwd.Slot[e]
		if slot < 3 || slot > 4 || !gr.yieldCalls[call] {
			return
		}
		sites, _ := gr.rangeSites(gr.Owner[call])
		for _, s := range sites {
			if gr.Flags[s]&FlagIndirect == 0 {
				continue
			}
			gr.loopTargets(s, slot-3, func(t uint32) { add(t, s, 0, true) })
		}
	})
}
