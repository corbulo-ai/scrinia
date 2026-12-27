package memgraph

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The publication's one load: the reach run reads the generation without its reach record (it computes
// it); the runs after it read the generation as any reader's load holds it, with the record. Two of the load's
// steps read the record, and only these, so a publication load (LoadPublication) is joined with the record once it
// is stored by redoing exactly them, with the code a fresh load runs (JoinReach):
//   - the called-indirectly flags (calledIndirectlyFlags);
//   - the creation → call rows the record states (creationCallRows; the rows inside a function are kept).
// The callables an indirect call resolved across functions calls (valueCalledUnbound: their parameter objects'
// entry decisions are Open) are made again too: the questions read them when they decide a cell at an entry.
// Every other join reads no record: the call layer, the stored rows, the value-flow and invoke joins are the load's.
// The below run's record (below_held.go), stored after the reach record, is held by the join too: no join reads it.

// reachJoin is what a publication load keeps for JoinReach: the callables the record can make unbound (cand: those
// whose values are taken, the only callables an indirect call can be found to call, that no call binds already).
// A callable outside the repository is one too: a value of a library function (parseInt, a package function of a
// dependency) is taken and called through a function value like any other (the reach run asks every created
// call-layer node, newReachTab).
type reachJoin struct {
	cand map[uint32]bool
}

// keepCandidates keeps, on a publication load, the callables JoinReach may find unbound (reachJoin): every call-layer
// node the reach run asks (created), repository or external, that no call binds already.
func (gr *Graph) keepCandidates() {
	js := gr.join
	js.cand = map[uint32]bool{}
	for c := range gr.cl.Nodes.Unit {
		if !gr.unbound[uint32(c)] && gr.created(uint32(c)) {
			js.cand[uint32(c)] = true
		}
	}
}

// JoinReach holds the generation's reach record, stored since this publication load (LoadPublication) was made, as a
// load made now holds it: it reads the record and redoes the joins that read it (see above), in place. It returns
// how many callables the record makes unbound. Once joined the graph is any reader's load; a graph that is no
// publication load, or one already joined, is refused. A failure leaves the graph unusable: it fails every later
// JoinReach, and the caller must not read it.
func (gr *Graph) JoinReach(ctx context.Context) (int, error) {
	return gr.joinReach(ctx, nil, nil, nil, false)
}

// JoinReachRecords is JoinReach with the value-flow record flow, the reach record rr and the below record below made on
// this load and not stored
// (index-build -publish-record: every whole-generation unit run in order on one load, as publication runs them, its
// records never stored).
func (gr *Graph) JoinReachRecords(ctx context.Context, flow *model.ValueFlowRecord, rr *model.ReachRecord, below *model.BelowRecord) (int, error) {
	return gr.joinReach(ctx, flow, rr, below, true)
}

func (gr *Graph) joinReach(ctx context.Context, flow *model.ValueFlowRecord, rr *model.ReachRecord, below *model.BelowRecord, given bool) (int, error) {
	js := gr.join
	if js == nil {
		return 0, errors.New("memgraph: JoinReach on a graph that is no publication load (or is joined already)")
	}
	if gr.spilled != nil {
		return 0, errors.New("memgraph: JoinReach on a spilled graph")
	}
	gr.join = nil
	if !given {
		var err error
		if rr, _, err = gr.g.Reach(ctx, reachCode); err != nil {
			return 0, err
		}
		if flow, err = gr.loadFlow(ctx); err != nil {
			return 0, err
		}
	}
	if err := gr.holdFlow(flow); err != nil {
		return 0, err
	}
	if err := gr.holdReach(rr); err != nil {
		return 0, err
	}
	if err := gr.holdDispatchDecisions(); err != nil {
		return 0, err
	}
	gr.dropCondensation() // the reach record's rows are call rows the condensation reads
	before := gr.unbound
	gr.unbound = gr.valueCalledUnbound()
	again := 0
	for c := range before {
		if !gr.unbound[c] {
			return 0, fmt.Errorf("memgraph: callable %s is bound before the reach record and not with it", gr.NodeID(c))
		}
	}
	for c := range gr.unbound {
		if before[c] {
			continue
		}
		if !js.cand[c] {
			return 0, fmt.Errorf("memgraph: the reach record makes %s unbound, whose value is not taken", gr.NodeID(c))
		}
		again++
	}
	gr.calledIndirectlyFlags()
	// the below run's record, stored after the reach record and before any run that joins (pipeline: reach, below,
	// wiring), held as a fresh load holds it
	if !given {
		var err error
		if below, err = gr.loadBelow(ctx); err != nil {
			return 0, err
		}
	}
	gr.holdReachCalls()
	calls := append(heldRows(&gr.Fwd, FamCreationCall), gr.creationCallRows()...) // the local rows, then the record's
	fams := map[graphaccess.Family]bool{FamCreationCall: true}
	gr.Fwd = replaceFamilies(&gr.Fwd, fams, calls, false)
	gr.Rev = replaceFamilies(&gr.Rev, fams, calls, true)
	gr.Stats.Edges[FamCreationCall] = len(calls)
	gr.yieldCalls = gr.yieldCallMarks() // the iterators' callers through their values are the record's (yield.go)
	// control flow through the calls the record closes (cflow_value.go), as a fresh load holds it
	gr.holdClosedCallees()
	valueFlow, err := gr.valueCallCflowRows()
	if err != nil {
		return 0, err
	}
	valueFlow = append(valueFlow, gr.holdInline(valueFlow, func(c uint32, visit func(p uint32)) {
		gr.Fwd.Edges(c, FamLexicalParent, func(k uint32) { visit(gr.Fwd.To[k]) })
	})...) // a modifier's run of the body it wraps (cflow_inline.go)
	vfams := map[graphaccess.Family]bool{FamCflowValueCall: true, FamCflowValueRet: true, FamCflowInline: true}
	gr.Fwd = replaceFamilies(&gr.Fwd, vfams, valueFlow, false)
	gr.Rev = replaceFamilies(&gr.Rev, vfams, valueFlow, true)
	gr.Stats.Edges[FamCflowValueCall], gr.Stats.Edges[FamCflowValueRet], gr.Stats.Edges[FamCflowInline] = 0, 0, 0
	for _, r := range valueFlow {
		gr.Stats.Edges[r.fam]++
	}
	if err := gr.HoldBelow(below); err != nil {
		return 0, err
	}
	gr.forgetFileRoles() // a file's roles read the call labels and dispatch the join changes
	gr.forgetKept()
	gr.forgetCallerSites() // the join replaced families of the adjacency callers are read from
	gr.forgetKeyIndexes()  // and the call facts the key indexes read (start_keys.go)
	return again, nil
}

// holdDispatchDecisions puts the held reach record's candidate decisions on the held rows that carry one, in place, as a
// fresh load builds them: a publication load built them before the record existed, each with the flag reachPending
// (load.go: the call layer's rows from a dispatch node, and the rows built from them that carry their flag on:
// dispatchCandidates, fnCflowRows). The record decides a candidate by its callable alone (dispatchDecisions: by the
// receiver type it is a method of), so each pending row takes the decision of the candidate at its end
// (candidateOfRow); the call rows and the control-flow rows also take its undecided reason, as they carry it.
func (gr *Graph) holdDispatchDecisions() error {
	rr, e := gr.reach, &gr.cl.Fwd
	decided := rr != nil && len(rr.Dispatch) == len(e.To) // else (no record, or one without decisions) the rows are
	// undecided by it, as a fresh load holds them (flag 0)
	type decision struct {
		flag model.CandidateReach
		why  model.Reason
	}
	of := map[uint32]decision{}
	for c := 0; decided && c+1 < len(e.Off); c++ {
		if gr.cl.Nodes.Flags[c]&model.CallableNode == 0 {
			continue
		}
		for r := e.Off[c]; r < e.Off[c+1]; r++ {
			if e.Aux[r]&model.AuxCreation != 0 {
				continue
			}
			d := decision{rr.Dispatch[r], rr.DispatchWhy[r]}
			if old, ok := of[e.To[r]]; ok && old != d {
				return fmt.Errorf("memgraph: the reach record decides candidate %s two ways", gr.NodeID(e.To[r]))
			}
			of[e.To[r]] = d
		}
	}
	for _, a := range []*Adj{&gr.Fwd, &gr.Rev} {
		for n := 0; n+1 < len(a.Off); n++ {
			for k := a.Off[n]; k < a.Off[n+1]; k++ {
				if a.Flag[k] != reachPending || !carriesDecision[a.Fam[k]] {
					continue
				}
				if !decided {
					a.Flag[k] = 0
					continue
				}
				from, to := uint32(n), a.To[k]
				if a == &gr.Rev {
					from, to = to, from
				}
				t := gr.candidateOfRow(a.Fam[k], from, to)
				d, ok := of[t]
				if !ok {
					return fmt.Errorf("memgraph: a pending %s row of %s names no candidate the reach record decides", familyNames[a.Fam[k]], gr.NodeID(uint32(n)))
				}
				a.Flag[k] = uint8(d.flag)
				if a.Fam[k] == graphaccess.FamCall || a.Fam[k] == FamCflowCall || a.Fam[k] == FamCflowRet {
					a.Reason[k] = d.why
				}
			}
		}
	}
	return nil
}

// carriesDecision are the families whose held rows carry a dispatch candidate's decision (candidateRuns). The FamArg
// and FamRet rows binding a candidate carry it too, read from the call layer's row when a reader steps them
// (dispatch_hub.go): none is held.
var carriesDecision = map[graphaccess.Family]bool{graphaccess.FamCall: true, FamBinds: true, FamCflowCall: true, FamCflowRet: true}

// candidateOfRow is the candidate callable a decision-carrying row (from → to, family fam) enters or leaves: the call
// row's target; the callable owning the block a call enters; the callable owning the block a row leaves; a binding
// row's parameter declaration's parameter's callable.
func (gr *Graph) candidateOfRow(fam graphaccess.Family, from, to uint32) uint32 {
	switch fam {
	case graphaccess.FamCall:
		return to
	case FamCflowRet:
		return gr.Owner[from]
	case FamBinds:
		if gr.Owner[to] != model.NoIndex {
			return gr.Owner[to]
		}
		t := model.NoIndex
		gr.Rev.Edges(to, FamParamDecl, func(k uint32) { t = gr.Owner[gr.Rev.To[k]] })
		return t
	}
	return gr.Owner[to]
}
