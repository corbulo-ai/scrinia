package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Control flow through calls of function values whose callee set the reach record states closed
// (model.ReachRecord SiteClosed): the call enters each callable of the creations the record's stored rows name, as a
// plain call enters its callee. Load joins over stored rows, no decision; their own families, so that a publication
// load joined with the record (JoinReach) adds them as a fresh load holds them:
//   - FamCflowValueCall: such a call → the start of each callee's entry block (FamCflowCall's shape, Kind
//     EdgeKFuncValue, Exact for one callee, ClosedSet for several);
//   - FamCflowValueRet: a callee's Return exit (or raise) → the call's continuation, as FamCflowRet.
//
// A call the record states open, or a generation whose record has no SiteClosed, keeps its open_dispatch break.
const (
	FamCflowValueCall graphaccess.Family = 120 + iota
	FamCflowValueRet
)

func init() {
	Families = append(Families, FamCflowValueCall, FamCflowValueRet)
	familyNames[FamCflowValueCall] = "cflow-value-call"
	familyNames[FamCflowValueRet] = "cflow-value-ret"
	familyDecls[FamCflowValueCall] = familyDecls[FamCflowCall]
	familyDecls[FamCflowValueRet] = familyDecls[FamCflowRet]
}

// valueCallCflowRows are the FamCflowValueCall and FamCflowValueRet rows of every callable with a call the held
// record closes (closedCallees), in callable order.
func (gr *Graph) valueCallCflowRows() ([]row, error) {
	if len(gr.closedCallees) == 0 {
		return nil, nil
	}
	with := map[uint32]bool{}
	for s := range gr.closedCallees {
		with[gr.Owner[s]] = true
	}
	var out []row
	for _, c := range mapsKeys(with) {
		f := gr.fns[c]
		if f == nil {
			continue
		}
		var err error
		if out, err = gr.cflowRowsOf(out, c, f, nil, true); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// holdClosedCallees holds closedCallees from the held reach record: per site it states closed (SiteClosed), the
// callables of the creations whose stored rows name it, through each creation's link row. A site whose creation or
// callable this load does not hold (a per-scope load) is not resolved: it stays open.
func (gr *Graph) holdClosedCallees() {
	gr.holdReachCalls()
	gr.closedCallees = nil
	rr := gr.reach
	if rr == nil || len(rr.SiteClosed) != rr.Sites.Len() {
		return // no record, or one written before SiteClosed was stored: every site open
	}
	callees := map[uint32]map[uint32]bool{}
	missing := map[uint32]bool{}
	for i := range rr.Creations.Spans {
		sp := rr.CreationCalls[i]
		c, err := gr.NodeOf(rr.Creations.At(model.StrIx(i)))
		var fns []uint32
		if err == nil {
			gr.Fwd.Edges(c, graphaccess.FamLink, func(k uint32) {
				t := gr.Fwd.To[k]
				if callKinds[gr.Fwd.Kind[k]] && gr.Fwd.Aux[k]&model.AuxCreation != 0 && gr.Kinds[t] == KindCallable {
					fns = append(fns, t)
				}
			})
		}
		for _, x := range rr.CallSites[sp.Off : sp.Off+sp.N] {
			if rr.SiteClosed[x] != 1 {
				continue
			}
			s := gr.reachSites[x]
			if s == model.NoIndex {
				continue
			}
			if err != nil || len(fns) == 0 {
				missing[s] = true
				continue
			}
			if callees[s] == nil {
				callees[s] = map[uint32]bool{}
			}
			for _, t := range fns {
				if !gr.Fn(t) {
					missing[s] = true
				}
				callees[s][t] = true
			}
		}
	}
	gr.closedCallees = map[uint32][]uint32{}
	for s, ts := range callees {
		if !missing[s] {
			gr.closedCallees[s] = mapsKeys(ts)
		}
	}
}

// The held attribute valueCallClosed, on a call through a function value from outside its function (FlagIndirect):
// yes where control flow enters its callees (the reach record states its callee set closed: holdClosedCallees),
// no where it does not (its open_dispatch break stands). Control flow steps over only an open one.
func init() {
	registerAttrs(&heldAttr{Name: "valueCallClosed", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
		if gr.Kinds[n] != KindValue || gr.Flags[n]&FlagIndirect == 0 {
			return
		}
		entered := false
		gr.Fwd.Edges(n, FamCflowValueCall, func(uint32) { entered = true })
		if entered {
			visit("yes")
			return
		}
		visit("no")
	}})
}
