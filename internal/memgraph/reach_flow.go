package memgraph

import (
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	irun "github.com/corbulo-ai/scrinia/internal/run"
)

// The reach run reads who calls each function value from the generation's value-flow record (model.ValueFlowRecord), the one relation every reader of value resolution reads: per call through a function
// value (or range over a function) the creations reaching it and the callables it runs, closed or open; per callable
// whether code outside the repository may call it through a value of it (escape).

// valueCalls is who calls each function value, as the reach run reads it from the value-flow record: per creation the
// calls it reaches as their callee (a library call invoking it among them), whether a library call invokes it, and
// the reason it escapes (absent: it does not); per call, the callables it runs, and whether that set is closed.
type valueCalls struct {
	sites   map[uint32][]uint32     // creation → call nodes, ascending
	invoked map[uint32]bool         // creation → a library call invokes it (ValueSiteInvoked): its calls are not all stated
	library map[uint32]bool         // call node → a library call invoking a value it is handed (ValueSiteInvoked)
	escapes map[uint32]model.Reason // creation → why its calls are not all stated: code outside the repository may call it, or a call reading a per-declaration place does
	callees map[uint32][]uint32     // call node → callables its creations make
	closed  map[uint32]bool         // call node → its callee set is closed
	steps   int64                   // the reach from entries' work: nodes taken and nodes whose successors are listed
	members int64                   // the members read: (creation, call) and (call, callable) pairs, escaping and invoked creations
	charged int64                   // what reading the record was charged (capacity.ReachFactCost), returned when the run drops it
}

// flowAbsent is the error of a run (reach, below) whose generation's value-flow record is Absent (the value-flow unit
// failed alone) or not made: the run fails alone with that reason, never answering from anything else.
func flowAbsent(rec *model.ValueFlowRecord, reader string) error {
	if rec == nil {
		return irun.Fail(irun.ClassDeterministic, model.ReasonNotBuilt, "the generation has no value-flow record the %s run reads", reader)
	}
	detail := ""
	if rec.Strings.Len() > 0 {
		detail = ": " + rec.Strings.At(0)
	}
	if rec.Head.Absent == model.ReasonBudget {
		// the value-flow unit stopped at its budget: so does the run reading it (its unit names the limit), and
		// the claim that holds the value-flow unit holds it (the claim step-up)
		return irun.Fail(irun.ClassTransient, model.ReasonBudget, "the generation's value-flow record is Absent (Budget)%s", detail)
	}
	return irun.Fail(irun.ClassDeterministic, rec.Head.Absent, "the generation's value-flow record is Absent (%s)%s", rec.Head.Absent, detail)
}

// flowCallsOf reads record rec (made on this load's generation) as the reach run reads it.
func (gr *Graph) flowCallsOf(rec *model.ValueFlowRecord) (*valueCalls, error) {
	if rec == nil || rec.Head.Absent != model.ReasonInvalid {
		return nil, flowAbsent(rec, "reach")
	}
	node := func(fn uint32, op model.OpIx) (uint32, error) {
		if int(fn) >= len(gr.fns) || gr.fns[fn] == nil || uint32(op) >= gr.fns[fn].n[0] {
			return 0, fmt.Errorf("memgraph: the value-flow record names op %d of callable %d, which this load does not hold", op, fn)
		}
		return gr.fns[fn].value(uint32(op)), nil
	}
	escaped := make(map[uint32]model.Reason, len(rec.EscapeFn))
	for i, c := range rec.EscapeFn {
		escaped[c] = rec.EscapeWhy[i]
	}
	vc := &valueCalls{sites: map[uint32][]uint32{}, invoked: map[uint32]bool{}, library: map[uint32]bool{},
		escapes: map[uint32]model.Reason{}, callees: map[uint32][]uint32{}, closed: map[uint32]bool{}}
	for i := range rec.SiteFn {
		k := rec.SiteKind[i]
		if k != model.ValueSiteCall && k != model.ValueSiteRange && k != model.ValueSiteInvoked {
			continue
		}
		s, err := node(rec.SiteFn[i], rec.SiteOp[i])
		if err != nil {
			return nil, err
		}
		sp := rec.SiteCallees[i]
		vc.callees[s] = append(vc.callees[s], rec.Callee[sp.Off:sp.Off+sp.N]...)
		vc.closed[s] = rec.SiteWhy[i] == model.ReasonInvalid
		if k == model.ValueSiteInvoked {
			vc.library[s] = true
		}
		// a call through a value read from a field's per-declaration place (its base's objects not known) runs what
		// any object's field was ever given: no creation → call row is stored for it, its creations keep an open
		// caller set (NoPointsTo, a value written into a field none of whose readers' objects is known), so no row's
		// count is the field's writers × its readers
		unstored := k == model.ValueSiteCall && rec.SitePerDecl[i] == 1
		why := model.ReasonNoPointsTo
		if set := rec.SiteSet[i]; set != model.NoIndex {
			ms := rec.Sets[set]
			for j := ms.Off; j < ms.Off+ms.N; j++ {
				cr, err := node(rec.MemberFn[j], rec.MemberOp[j])
				if err != nil {
					return nil, err
				}
				if gr.funcCreation(cr) && unstored {
					if was, had := vc.escapes[cr]; !had || escapeBefore(why, was) {
						vc.escapes[cr] = why
					}
				} else if gr.funcCreation(cr) {
					vc.sites[cr] = append(vc.sites[cr], s)
					if k == model.ValueSiteInvoked {
						vc.invoked[cr] = true // the library runs the value it is handed, after its own code
					}
				}
			}
		}
	}
	// a creation escapes when code outside the repository may call a callable it makes through a value of it
	for c := range gr.fns {
		for _, cr := range gr.creations(uint32(c)) {
			gr.createdNodes(cr, func(t uint32) {
				if why, ok := escaped[t]; ok {
					if was, had := vc.escapes[cr]; !had || escapeBefore(why, was) {
						vc.escapes[cr] = why
					}
				}
			})
		}
	}
	members := int64(len(vc.escapes) + len(vc.invoked) + len(vc.library))
	for cr, ss := range vc.sites {
		slices.Sort(ss)
		vc.sites[cr] = slices.Compact(ss)
		members += int64(len(vc.sites[cr]))
	}
	for s, cs := range vc.callees {
		slices.Sort(cs)
		vc.callees[s] = slices.Compact(cs)
		members += int64(len(vc.callees[s])) + 1
	}
	vc.members = members
	// the maps hold an entry per (creation, call), per (call, callee) and per call: a member each
	// (capacity.ReachFactCost), charged as made and returned when the run drops them
	if gr.charge.grow != nil && members > 0 {
		vc.charged = capacity.ReachFactCost(0, members)
		if err := gr.charge.grow(vc.charged); err != nil {
			return nil, err
		}
	}
	return vc, nil
}

// callsOfValues is who calls each function value as the sync and persist runs read it from record rec (flowCallsOf),
// charged as read (drop returns it); nil where there is no record or it is Absent, or the load holds no reach record
// (its run failed alone: every caller set is then open, callerSetOpen, and who calls a value decides nothing): a
// function value made is then called where the index does not see (callSitesOf).
func (gr *Graph) callsOfValues(rec *model.ValueFlowRecord) (*valueCalls, error) {
	if rec == nil || rec.Head.Absent != model.ReasonInvalid || gr.reach == nil || gr.reachLost() != model.ReasonInvalid {
		return nil, nil
	}
	return gr.flowCallsOf(rec)
}

// drop returns what reading vc was charged (nil: nothing).
func (vc *valueCalls) drop(gr *Graph) error {
	if vc == nil || vc.charged == 0 {
		return nil
	}
	err := gr.charge.shrink(vc.charged)
	vc.charged = 0
	return err
}

// store fills rr's Creations, CreationClosed, CreationCalls, CallSites, Sites and SiteClosed: per creation of a callable
// taken as a value (in node order), whether every call running it is stated (it does not escape and no library call
// invokes it), and the calls through a function value that run it (a call whose arity admits it, mayCall), each
// closed when the value-flow record closes it.
func (vc *valueCalls) store(gr *Graph, rr *model.ReachRecord) error {
	var made []uint32
	for c := range gr.fns {
		made = append(made, gr.creations(uint32(c))...)
	}
	slices.Sort(made)
	made = slices.Compact(made)
	row := map[uint32]uint32{}
	sites := model.NewInterner(&rr.Sites)
	creations := model.NewInterner(&rr.Creations)
	for _, cr := range made {
		creations.Intern(gr.NodeID(cr))
		closed := uint8(0)
		if _, broke := vc.escapes[cr]; !broke && !vc.invoked[cr] {
			closed = 1
		}
		rr.CreationClosed = append(rr.CreationClosed, closed)
		var rows []uint32
		for _, s := range vc.sites[cr] {
			if gr.Kinds[s] != KindValue || gr.Flags[s]&FlagIndirect == 0 || gr.Op[s] != model.OpCall && !gr.iteratesFunction(s) || !gr.mayCall(cr, s, vc.closed[s]) {
				continue
			}
			r, ok := row[s]
			if !ok {
				r = uint32(len(row))
				row[s] = r
				sites.Intern(gr.NodeID(s))
				site := uint8(0)
				if vc.closed[s] {
					site = 1
				}
				rr.SiteClosed = append(rr.SiteClosed, site)
			}
			rows = append(rows, r)
		}
		slices.Sort(rows)
		off, err := u32(len(rr.CallSites))
		if err != nil {
			return err
		}
		rr.CallSites = append(rr.CallSites, rows...)
		rr.CreationCalls = append(rr.CreationCalls, model.Span{Off: off, N: uint32(len(rows))})
	}
	return nil
}

// funcCreation reports whether value node v makes a function value: a creation row names the callable it is of.
func (gr *Graph) funcCreation(v uint32) bool {
	made := false
	gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
		made = made || callKinds[gr.Fwd.Kind[e]] && callFlags(gr.Fwd.Kind[e], gr.Fwd.Aux[e])&model.AuxCreation != 0
	})
	return made
}

// createdNodes visits the call-layer nodes creation v's creation rows name: the callable taken as a value, a dispatch
// node (a method value over an interface), an external function. The reach record states its facts on them, as a
// call's rows name them; a dispatch node's candidates are its rows.
func (gr *Graph) createdNodes(v uint32, visit func(c uint32)) {
	gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
		if t := gr.Fwd.To[e]; callKinds[gr.Fwd.Kind[e]] && callFlags(gr.Fwd.Kind[e], gr.Fwd.Aux[e])&model.AuxCreation != 0 && gr.Kinds[t] == KindCallable {
			visit(t)
		}
	})
}
