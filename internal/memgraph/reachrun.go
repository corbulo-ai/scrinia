package memgraph

import (
	"context"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// ReachRun is the generation's reach run, made once when the generation is
// published, over the held generation, from its value-flow record flow:
//   - per function value made (a creation), the calls through a function value that run it, and whether code outside
//     the repository may call it through a value of it (Escapes, with the record's reason, Why);
//   - per call through a function value, whether its callee set is closed (SiteClosed);
//   - per callable, whether its caller set is complete (Complete): its stored caller set is closed, or open only
//     because its value is taken and no creation of it escapes;
//   - from every entry (a main, an initialiser, a test, a callable outside code may name), the reach over the call
//     layer's calls (a creation is no call) and through each reached callable's calls to the callables whose values
//     they run (Reached, per entry kind).
//
// A value-flow record that is Absent (its unit failed alone) fails the run with its reason: nothing else answers who
// calls a function value. Its stats are what the publication reports (ReachStats).
func (gr *Graph) ReachRun(ctx context.Context, flow *model.ValueFlowRecord) (rec *model.ReachRecord, st ReachStats, err error) {
	n := len(gr.cl.Nodes.Unit)
	nodes, err := u32(n)
	if err != nil {
		return nil, st, err
	}
	// the record and the passes from entries hold per call-layer node: charged before they are made
	if gr.charge.grow != nil && n > 0 {
		if err := gr.charge.grow(capacity.ReachFactCost(int64(n), 0)); err != nil {
			return nil, st, err
		}
	}
	rr := &model.ReachRecord{Head: model.ReachHead{Nodes: nodes}, Reached: make([]uint8, n), Complete: make([]uint8, n),
		Escapes: make([]uint8, n), Why: make([]model.Reason, n), Indirect: make([]uint8, n)}
	held := gr.reach
	defer func() { gr.reach = held; gr.calledIndirectlyFlags() }()
	// the run's phases: who calls each function value (the value-flow record read), the reach from entries and
	// the stored calls
	endCalls := gr.phase("value calls")
	vc, err := gr.flowCallsOf(flow)
	endCalls()
	if err != nil {
		return nil, st, err
	}
	for cr, why := range vc.escapes {
		gr.createdNodes(cr, func(c uint32) {
			if rr.Escapes[c] == 0 || escapeBefore(why, rr.Why[c]) {
				rr.Escapes[c], rr.Why[c] = 1, why
			}
		})
	}
	// a function that a file served by where it is has from another one (export { GET } from "./handler"): the framework calls it
	gr.passedOn(func(c uint32) {
		if int(c) < len(rr.Escapes) && (rr.Escapes[c] == 0 || escapeBefore(model.ReasonOutsideCode, rr.Why[c])) {
			rr.Escapes[c], rr.Why[c] = 1, model.ReasonOutsideCode
		}
	})
	// a callable a library call registers (and no HTTP route serves): code outside the repository calls it after the
	// call returns (a worker running a workflow, a task, a timer), its callers are not all stated
	for c := range gr.registeredFns {
		if !gr.routeHandlers[c] && int(c) < len(rr.Escapes) && (rr.Escapes[c] == 0 || escapeBefore(model.ReasonOutsideCode, rr.Why[c])) {
			rr.Escapes[c], rr.Why[c] = 1, model.ReasonOutsideCode
		}
	}
	// a method of a class an object of which reached code outside the repository, or is kept where the run does not follow it: that code may
	// call it on the object. Of Go's types it is asked elsewhere (own_callers.go)
	for i, c := range flow.EscapeFn {
		f, why := gr.fns[c], flow.EscapeWhy[i]
		if why != model.ReasonNoPointsTo {
			why = model.ReasonOutsideCode
		}
		if f != nil && f.recv != model.NoIndex && !gr.ownGo(f.fileNode) && (rr.Escapes[c] == 0 || escapeBefore(why, rr.Why[c])) {
			rr.Escapes[c], rr.Why[c] = 1, why
		}
	}
	for cr, sites := range vc.sites {
		if slices.ContainsFunc(sites, func(s uint32) bool { return gr.Flags[s]&FlagIndirect != 0 }) {
			gr.createdNodes(cr, func(c uint32) { rr.Indirect[c] = 1 })
		}
	}
	gr.complete(rr)
	gr.reach = rr
	gr.calledIndirectlyFlags()
	endEntries := gr.phase("reach from entries")
	gr.reachFromEntries(rr, vc)
	endEntries()
	endStore := gr.phase("stored calls")
	err = vc.store(gr, rr)
	endStore()
	if err != nil {
		return nil, st, err
	}
	st.Facts, st.Members, st.Sites = int64(n), vc.members, rr.Sites.Len()
	st.Work = vc.members + vc.steps
	for _, c := range rr.SiteClosed {
		st.Closed += int(c)
	}
	// who calls each function value is garbage from here: what reading it was charged is returned (the nodes' charge
	// stays, for the record the run returns)
	if vc.charged > 0 {
		if err := gr.charge.shrink(vc.charged); err != nil {
			return nil, st, err
		}
	}
	return rr, st, nil
}

// ReachStats are what a reach run reports: Work its work (the members read and the reach from entries' node steps), Facts the facts charged at capacity.ReachFactCost (the call layer's
// nodes), Members the members of who calls each function value it read from the value-flow record (its work, charged
// at capacity.ReachFactCost too), Sites the calls through a function value the record names and Closed how many of
// them are closed.
type ReachStats struct {
	Work, Facts, Members int64
	Sites, Closed        int
}

// WiringItems is the number of wiring items the held graph holds (none depends on a record): with none, the wiring
// run's record is the empty record whatever else the generation holds.
func (gr *Graph) WiringItems() int {
	n := 0
	for _, f := range gr.fns {
		if f != nil {
			n += int(f.n[5])
		}
	}
	return n
}

// holdReach holds reach record rr (nil: the generation has none; Absent: its reason and detail, no record).
func (gr *Graph) holdReach(rr *model.ReachRecord) error {
	if rr != nil && rr.Head.Absent != model.ReasonInvalid {
		gr.reachAbsent, gr.reachDetail, rr = rr.Head.Absent, rr.Detail.At(0), nil
	}
	if rr != nil && int(rr.Head.Nodes) != len(gr.cl.Nodes.Unit) {
		return fmt.Errorf("%w: the reach run holds %d nodes, the call layer %d", store.ErrCorrupt, rr.Head.Nodes, len(gr.cl.Nodes.Unit))
	}
	if rr != nil && len(rr.Dispatch) != 0 && len(rr.Dispatch) != len(gr.cl.Fwd.To) {
		return fmt.Errorf("%w: the reach run decides %d dispatch rows, the call layer has %d", store.ErrCorrupt, len(rr.Dispatch), len(gr.cl.Fwd.To))
	}
	gr.reach = rr
	gr.openReach = openReach(gr, rr, ^uint8(0), false)
	gr.openTest = openReach(gr, rr, model.CallableTest, false)
	return nil
}

// openReach marks the callables an entry of the kinds in mask may reach through code the index does not see, though
// none of the entries it holds of those kinds does: every callable no such entry reaches whose caller set is not
// complete (its callers are not all named), every one called through an indirect call (who reaches that call is not
// followed here), and every callable those call or make a value of, transitively. "Reached by no entry" (mask: every
// kind) and "reached by no test" (mask: CallableTest) are closed only for the others; a callable's own caller set
// being complete says nothing about its callers' reach. loaded: what a file exports that only code outside can load counts as such a callable
// (onlyImporters).
func openReach(gr *Graph, rr *model.ReachRecord, mask uint8, loaded bool) []bool {
	if rr == nil {
		return nil
	}
	open := make([]bool, len(rr.Reached))
	var stack []uint32
	for c := range rr.Reached {
		if rr.Reached[c]&mask == 0 && (rr.Complete[c] == 0 || rr.Indirect[c] != 0 || loaded && gr.calledUnseen[uint32(c)] == model.DeclUnimportedExport) {
			stack = append(stack, uint32(c))
		}
	}
	e := &gr.cl.Fwd
	for len(stack) > 0 {
		c := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if open[c] {
			continue
		}
		open[c] = true
		for k := e.Off[c]; k < e.Off[c+1]; k++ {
			if !open[e.To[k]] {
				stack = append(stack, e.To[k])
			}
		}
	}
	return open
}

// reachClosed reports a callable no entry reaches, with nothing unseen reaching it either (openReach).
func (gr *Graph) reachClosed(c uint32) bool {
	return gr.reach.Reached[c] == 0 && gr.reach.Complete[c] != 0 && (int(c) >= len(gr.openReach) || !gr.openReach[c])
}

// holdReachCalls numbers the held reach record's stored callers (Creations, Sites) by this load's nodes, once its
// node ids resolve (after the load's tables; a record's ids are a publication load's).
func (gr *Graph) holdReachCalls() {
	gr.reachSites, gr.reachCreation = nil, nil
	rr := gr.reach
	if rr == nil {
		return
	}
	gr.reachSites = make([]uint32, rr.Sites.Len())
	for i := range gr.reachSites {
		n, err := gr.NodeOf(rr.Sites.At(model.StrIx(i)))
		if err != nil {
			n = model.NoIndex // a call this load does not hold (a per-scope load): its callers read it Open
		}
		gr.reachSites[i] = n
	}
	gr.reachCreation = make(map[uint32]uint32, rr.Creations.Len())
	for i := range rr.Creations.Spans {
		if n, err := gr.NodeOf(rr.Creations.At(model.StrIx(i))); err == nil {
			gr.reachCreation[n] = uint32(i)
		}
	}
}

// calledIndirectlyFlags sets FlagCalledIndirectly on each callable the held reach record says an indirect call calls,
// its parameters and its result slots, and clears it everywhere else.
func (gr *Graph) calledIndirectlyFlags() {
	for c := range gr.fns {
		gr.calledIndirectlyFlag(c)
	}
}

// calledIndirectlyFlag sets or clears FlagCalledIndirectly on callable c, its parameters and its result slots, as the
// held reach record says.
func (gr *Graph) calledIndirectlyFlag(c int) {
	f := gr.fns[c]
	if f == nil {
		return
	}
	on := gr.reach != nil && gr.reach.Indirect[c] != 0
	mark := func(n uint32) {
		if on {
			gr.Flags[n] |= FlagCalledIndirectly
		} else {
			gr.Flags[n] &^= FlagCalledIndirectly
		}
	}
	mark(uint32(c))
	for _, p := range f.params {
		mark(f.value(p))
	}
	for j := uint32(0); j < f.n[7]; j++ {
		mark(f.off[7] + j)
	}
}

// complete sets rr's Complete and Why from the call layer's caller sets and rr's escapes.
func (gr *Graph) complete(rr *model.ReachRecord) {
	for c := range rr.Complete {
		gr.completeOne(rr, c)
	}
}

// completeOne sets callable c's Complete and Why in rr: they read its caller set and its escape alone. A program
// entry the runtime or the test runner invokes (main, an initialiser, a test) has no caller in code but the ones the
// call layer stores: the runtime's invocation is its entry flag (Reached), not an unnamed caller, so its caller set is
// as the call layer states it. Only an entry code outside the repository may call is open.
func (gr *Graph) completeOne(rr *model.ReachRecord, c int) {
	compl, reason := gr.cl.Nodes.Compl[c], gr.cl.Nodes.Reason[c]
	rr.Complete[c] = 0
	switch {
	case gr.cl.Nodes.Flags[c]&model.CallableOutside != 0:
		// code outside the repository may call it: its callers are not all named
		rr.Why[c] = reason
	case gr.calledUnseen[uint32(c)]&^model.DeclUnimportedExport != 0:
		rr.Why[c] = model.ReasonOutsideCode // a library or the language calls it too (library_calls.go)
	case reason == model.ReasonUsedAsValue:
		// marked last: open only because its value is taken (link's calls unit)
		if rr.Escapes[c] == 0 {
			rr.Complete[c], rr.Why[c] = 1, model.ReasonInvalid
		}
	case closedCompl(compl) && rr.Escapes[c] == 0:
		rr.Complete[c] = 1
	case closedCompl(compl):
		// a closed set of calls in code, but a value of it escapes (a closure handed to code no rule describes): who
		// else calls it is not known; Why keeps the escape's reason
	default:
		rr.Why[c] = reason
	}
	if rr.Complete[c] != 0 && gr.constructedUnseen()[uint32(c)] {
		rr.Complete[c], rr.Why[c] = 0, model.ReasonOpenDispatch // a new of a value that is not known may construct its class
	}
}

// reachFromEntries sets rr's Reached: per entry kind, every node its entries' calls reach — the call layer's rows but
// creations, and at each reached callable's calls the callables whose values they run (valueCalls.callees)
// and the callables they register (FamRegistration: the library calls them after the call returns).
// From the non-test entry kinds a dispatch node's row is followed only to a candidate whose receiver type a reached
// callable makes, or whose making is not seen (reachrta.go); rr's Dispatch states each such row. The initialisers
// run before main and before any importer's code: the types they make are live for every entry kind.
func (gr *Graph) reachFromEntries(rr *model.ReachRecord, vc *valueCalls) {
	a := gr.newRTA()
	// a type a callable makes that production code may reach through code the index does not see (openReach over
	// the non-test entry kinds, of the reach that follows every candidate) is undecided: its maker may run there.
	// Those kinds and the test kind follow every row, so their reach is one propagation (entryReach); the test kind's
	// is rr's own.
	plain := *rr
	plain.Reached = make([]uint8, len(rr.Reached))
	gr.entryReach(plain.Reached, vc, model.CallableInit|model.CallableMain|model.CallableOutside|model.CallableTest)
	for c, b := range plain.Reached {
		rr.Reached[c] |= b & model.CallableTest
		plain.Reached[c] = b &^ model.CallableTest
	}
	open := openReach(gr, &plain, model.CallableMain|model.CallableInit|model.CallableOutside, false)
	for ty := range gr.typeKinds {
		// test code runs in no production binary, whoever calls it
		if slices.ContainsFunc(a.makersOf(ty), func(m uint32) bool { return open[m] && gr.classOf[m] != model.CodeClassTest }) {
			a.undecide(ty, model.ReasonOpenDispatch)
		}
	}
	live, notBuilt := map[uint32]bool{}, map[model.LanguageID]bool{} // over the non-test entry kinds
	var initLive map[uint32]bool
	for _, bit := range []uint8{model.CallableInit, model.CallableMain, model.CallableOutside} {
		p := &rtaPass{a: a, live: map[uint32]bool{}, boxSeen: map[typeStep]bool{}, waiting: map[uint32][]uint32{}, notBuilt: map[model.LanguageID]bool{}}
		for x := range initLive {
			p.live[x] = true
		}
		gr.entryPass(rr, vc, a, bit, p)
		for x := range p.live {
			live[x] = true
		}
		for l := range p.notBuilt {
			notBuilt[l] = true
		}
		if bit == model.CallableInit {
			initLive = p.live
		}
	}
	gr.dispatchDecisions(rr, a, live, notBuilt)
	gr.prof.Count("rapid type makers computed", a.computed)
}

// entryPass sets non-test entry kind bit in rr's Reached on every node the kind's entries reach: the call layer's
// rows but creations, and at each reached callable's calls the callables whose values' trajectories reach them. With
// the kind's rapid type analysis (a, p), a dispatch node's row is followed only to a candidate whose receiver type is
// live or undecided (rtaPass).
func (gr *Graph) entryPass(rr *model.ReachRecord, vc *valueCalls, a *rta, bit uint8, p *rtaPass) {
	e := &gr.cl.Fwd
	var stack []uint32
	push := func(x uint32) { stack = append(stack, x) }
	for c := range rr.Reached {
		if f := gr.cl.Nodes.Flags[c]; f&bit != 0 && f&model.CallableNode == 0 {
			push(uint32(c))
		}
	}
	for len(stack) > 0 {
		c := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		vc.steps++ // a node taken from the pass's stack is work
		if rr.Reached[c]&bit != 0 {
			continue
		}
		rr.Reached[c] |= bit
		p.reached(gr, c, push)
		dispatch := gr.cl.Nodes.Flags[c]&model.CallableNode != 0
		for k := e.Off[c]; k < e.Off[c+1]; k++ {
			if e.Aux[k]&model.AuxCreation != 0 {
				continue
			}
			m := e.To[k]
			if !dispatch {
				push(m)
				continue
			}
			switch why, ty, _ := a.candidateWhy(gr, m, bit, p.notBuilt); {
			case why != model.ReasonInvalid, p.live[ty]:
				push(m)
			default:
				p.waiting[ty] = append(p.waiting[ty], m)
			}
		}
		gr.Fwd.Edges(c, FamOwns, func(o uint32) {
			for _, x := range vc.callees[gr.Fwd.To[o]] {
				push(x) // a callable whose value the call runs (reach_flow.go)
			}
			// a library call registering a callable: the library calls it after the call returns (registration.go)
			gr.Fwd.Edges(gr.Fwd.To[o], FamRegistration, func(k uint32) { push(gr.Fwd.To[k]) })
		})
	}
}

// entryReach sets the entry kinds of kinds on reached, each on every node its entries reach when every row is
// followed (no rapid type analysis): one propagation of the kinds' bits over the condensation of entrySuccs, whose
// components are numbered bottom-up, rather than one search per kind.
func (gr *Graph) entryReach(reached []uint8, vc *valueCalls, kinds uint8) {
	succ := func(c uint32, visit func(w uint32)) { gr.entrySuccs(c, vc, visit) }
	cs := sccsOf(len(reached), succ)
	bits := make([]uint8, len(cs.members))
	for c := range reached {
		if f := gr.cl.Nodes.Flags[c]; f&model.CallableNode == 0 {
			bits[cs.comp[c]] |= f & kinds
		}
	}
	for k := len(cs.members) - 1; k >= 0; k-- {
		for _, d := range cs.succs[k] {
			bits[d] |= bits[k]
		}
	}
	for c := range reached {
		reached[c] |= bits[cs.comp[c]]
	}
}

// entrySuccs visits the nodes an entry kind's reach steps to from call-layer node c: its call rows but creations, the
// callables whose values its calls run (reach_flow.go) and the callables they register (registration.go: the
// library calls them after the call returns).
func (gr *Graph) entrySuccs(c uint32, vc *valueCalls, visit func(w uint32)) {
	vc.steps++ // a node whose successors are listed is work
	e := &gr.cl.Fwd
	for k := e.Off[c]; k < e.Off[c+1]; k++ {
		if e.Aux[k]&model.AuxCreation == 0 {
			visit(e.To[k])
		}
	}
	gr.Fwd.Edges(c, FamOwns, func(o uint32) {
		for _, x := range vc.callees[gr.Fwd.To[o]] {
			visit(x)
		}
		gr.Fwd.Edges(gr.Fwd.To[o], FamRegistration, func(k uint32) { visit(gr.Fwd.To[k]) })
	})
}

// dispatchDecisions sets rr's Dispatch and DispatchWhy: per row from a dispatch node to a candidate, live when a
// non-test entry kind made the candidate's receiver type live, undecided when its making is not seen (candidateWhy,
// from the Outside entries, with the languages an entry kind reached absent facts of), test-only otherwise: only
// code test entries reach makes a value of the type. Decided by the type, never by whether a non-test entry reached
// the row's dispatch node: a call outside test code that only tests reach still runs what production code makes.
func (gr *Graph) dispatchDecisions(rr *model.ReachRecord, a *rta, live map[uint32]bool, notBuilt map[model.LanguageID]bool) {
	e := &gr.cl.Fwd
	rr.Dispatch, rr.DispatchWhy = make([]model.CandidateReach, len(e.To)), make([]model.Reason, len(e.To))
	for c := range gr.cl.Nodes.Unit {
		if gr.cl.Nodes.Flags[c]&model.CallableNode == 0 {
			continue
		}
		for k := e.Off[c]; k < e.Off[c+1]; k++ {
			if e.Aux[k]&model.AuxCreation != 0 {
				continue
			}
			why, ty, typed := a.candidateWhy(gr, e.To[k], model.CallableOutside, notBuilt)
			if why == model.ReasonInvalid && !live[ty] && !testMade(gr, rr, a, ty) {
				why = model.ReasonOpenDispatch // a maker no entry reaches: whether production code runs it is not known
			}
			switch {
			case typed && live[ty]:
				rr.Dispatch[k] = model.CandidateLive
			case why != model.ReasonInvalid:
				rr.Dispatch[k], rr.DispatchWhy[k] = model.CandidateUndecided, why
			default:
				rr.Dispatch[k] = model.CandidateTestOnly
			}
		}
	}
}

// testMade reports whether every op making a value of type ty (makersOf) is in code a test entry reaches, or in test
// code: the type is test-only only then. A maker no entry reaches leaves it not known.
func testMade(gr *Graph, rr *model.ReachRecord, a *rta, ty uint32) bool {
	for _, m := range a.makersOf(ty) {
		if rr.Reached[m]&model.CallableTest == 0 && gr.classOf[m] != model.CodeClassTest {
			return false
		}
	}
	return true
}

// created reports whether call-layer node c is a callable some op makes a value of (link's creation row into it).
func (gr *Graph) created(c uint32) bool {
	found := false
	gr.Rev.Edges(c, graphaccess.FamLink, func(e uint32) {
		found = found || callKinds[gr.Rev.Kind[e]] && callFlags(gr.Rev.Kind[e], gr.Rev.Aux[e])&model.AuxCreation != 0 && gr.Kinds[gr.Rev.To[e]] == KindValue
	})
	return found
}

// u32 is n as a uint32, or the error of a count past its range.
func u32(n int) (uint32, error) {
	if n < 0 || int64(n) > int64(^uint32(0)) {
		return 0, fmt.Errorf("memgraph: count %d is past uint32", n)
	}
	return uint32(n), nil
}
