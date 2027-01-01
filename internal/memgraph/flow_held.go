package memgraph

import (
	"context"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The value-flow record as a question reads it: the one relation every reader of value
// resolution reads. Per call through a function value (and range over one) the creations its callee value can be;
// per dispatch call the callables it runs; per (call, callee, parameter) the closed set an argument passes there (one
// level of context: a question entered through that call refines the parameter's value by it).

// flowHeld is the held value-flow record: per call value node its call, dispatch or range-over-a-function row (a call
// the record also states another kind of site at, a library call invoking a value, keeps its call row), per (call,
// callee, position) its argument row;
// absent is why the generation has none (NotBuilt: none stored this build reads; else its Absent reason).
type flowHeld struct {
	rec    *model.ValueFlowRecord
	site   map[uint32]int
	arg    map[flowArgKey]int
	absent model.Reason
	fields *fieldCalls // the calls through a field by the values they run (field_calls.go)
}

// flowArgKey is an argument row's call node, callee and parameter position (model.NoIndex: the receiver).
type flowArgKey struct {
	call, callee, pos uint32
}

// loadFlow reads the generation's stored value-flow record this build names (nil when there is none).
func (gr *Graph) loadFlow(ctx context.Context) (*model.ValueFlowRecord, error) {
	rec, ok, err := gr.g.ValueFlow(ctx, ValueFlowCode())
	if err != nil || !ok {
		return nil, err
	}
	return rec, nil
}

// holdFlow holds value-flow record rec (nil: the generation has none) for the questions.
func (gr *Graph) holdFlow(rec *model.ValueFlowRecord) error {
	gr.flow = flowHeld{}
	switch {
	case rec == nil:
		gr.flow.absent = model.ReasonNotBuilt
		return nil
	case rec.Head.Absent != model.ReasonInvalid:
		gr.flow.absent = rec.Head.Absent
		return nil
	}
	node := func(fn uint32, op model.OpIx) (uint32, bool) {
		if int(fn) >= len(gr.fns) || gr.fns[fn] == nil || uint32(op) >= gr.fns[fn].n[0] {
			return 0, false // a callable this load does not hold (a per-scope load)
		}
		return gr.fns[fn].value(uint32(op)), true
	}
	h := flowHeld{rec: rec, fields: &fieldCalls{}, site: make(map[uint32]int, len(rec.SiteFn)), arg: make(map[flowArgKey]int, len(rec.ArgFn))}
	for i := range rec.SiteFn {
		if k := rec.SiteKind[i]; k != model.ValueSiteCall && k != model.ValueSiteDispatch && k != model.ValueSiteRange {
			continue // a channel op, a library call invoking a value: no callee query is asked of them
		}
		s, ok := node(rec.SiteFn[i], rec.SiteOp[i])
		if !ok {
			continue
		}
		if _, dup := h.site[s]; dup {
			return fmt.Errorf("memgraph: the value-flow record states call %s twice", gr.NodeID(s))
		}
		h.site[s] = i
	}
	for i := range rec.ArgFn {
		s, ok := node(rec.ArgFn[i], rec.ArgOp[i])
		if !ok {
			continue
		}
		h.arg[flowArgKey{s, rec.ArgCallee[i], rec.ArgPos[i]}] = i
	}
	gr.flow = h
	return nil
}

// flowAnswer is the callee query's answer at call node n read from the held value-flow record, under entry e (the
// entry of the fact being expanded; rootEntry: none): at a call through a function value the function values (Made)
// its callee value can be and the callables they make (Named), closed when the record closes the site (a closed
// empty set is only nil: the call panics, a literal end); at a dispatch call the callables it runs (Named), closed
// when the record closes the site. Under an entry whose sites entered n's callable, a callee value that is only that
// callable's parameters is the values the entering sites pass, open where the record leaves one of those arguments open
// (byEntry). A call the record has no row for, or a generation without the record, is open for that reason.
func (r *run) flowAnswer(n uint32, e entryKey) (a *SubAnswer, byEntry bool) {
	gr := r.gr
	a = &SubAnswer{Ends: map[string]bool{}, Named: map[uint32]bool{}, Made: map[uint32]bool{}, Sites: map[uint32]bool{}}
	open := func(why model.Reason) {
		a.Broke, a.Why, a.BreakKind, a.BreakWhy = true, why, "open_dispatch", why
	}
	h := &gr.flow
	if h.rec == nil {
		why := h.absent
		if why == model.ReasonInvalid {
			why = model.ReasonNotBuilt // a load that holds no value-flow record (a publication load before its join)
		}
		open(why)
		return a, false
	}
	i, ok := h.site[n]
	if !ok {
		open(model.ReasonNotBuilt)
		return a, false
	}
	rec := h.rec
	// a question of production code reads what production code runs: a creation in test code (a test's closure, a
	// test's fake) is no value of a call in production code, as a step into test code is left out (leftOut)
	prod := r.candidateCode() == ProductionCode && !gr.testCode(n)
	// a function that requires more arguments than the call passes is none that it runs (mayCall), as it is none where the
	// callers are read (reach_flow.go, field_calls.go)
	fits, unfit := func(mv uint32) bool {
		return rec.SiteKind[i] != model.ValueSiteCall || gr.mayCall(mv, n, rec.SiteWhy[i] == model.ReasonInvalid)
	}, false
	members := func(set uint32) {
		if set == model.NoIndex {
			return
		}
		sp := rec.Sets[set]
		for j := sp.Off; j < sp.Off+sp.N; j++ {
			fn, op := rec.MemberFn[j], rec.MemberOp[j]
			if int(fn) < len(gr.fns) && gr.fns[fn] != nil {
				if mv := gr.fns[fn].value(uint32(op)); prod && gr.testCode(mv) {
					continue
				} else if !fits(mv) {
					unfit = true
				} else {
					a.Made[mv] = true
				}
			}
		}
	}
	why := rec.SiteWhy[i]
	if rec.SiteKind[i] == model.ValueSiteDispatch && e != rootEntry && r.entered(n, e) {
		if named, ewhy, ok := r.flowDispatchByEntry(n, e); ok {
			for _, t := range named {
				a.Named[t] = true
			}
			if ewhy != model.ReasonInvalid {
				open(ewhy) // an entering site passes a receiver the record leaves open: its known candidates, open
				return a, true
			}
			a.Closed = true
			if len(named) > 0 {
				a.Ends["allocation"], a.CreatedOnly = true, true
			}
			return a, true
		}
	}
	if rec.SiteKind[i] != model.ValueSiteDispatch && e != rootEntry && r.entered(n, e) {
		if made, ewhy, ok := r.flowByEntry(n, e, 0); ok {
			for _, mv := range made {
				if !fits(mv) {
					unfit = true
					continue
				}
				a.Made[mv] = true
				gr.creationTargets(mv, func(t uint32, _ bool) { a.Named[t] = true })
			}
			if ewhy == model.ReasonInvalid && unfit && len(a.Made) == 0 {
				ewhy = model.ReasonUncheckedType // what is known to come here does not fit the call: something else does
			}
			if ewhy != model.ReasonInvalid {
				// an entering site passes a value the record leaves open: what this entry's sites pass is the
				// known part, never the values other entries pass
				open(ewhy)
				return a, true
			}
			a.Closed = true
			a.Ends[endFunction] = len(a.Made) > 0
			if len(a.Made) == 0 {
				delete(a.Ends, endFunction)
				a.Ends["literal"] = true
			}
			return a, true
		}
	}
	members(rec.SiteSet[i])
	sp := rec.SiteCallees[i]
	dispatch := rec.SiteKind[i] == model.ValueSiteDispatch
	for _, t := range rec.Callee[sp.Off : sp.Off+sp.N] {
		switch {
		case dispatch && !gr.candidateRunsAt(n, t, r.candidateCode()):
			// a candidate the question's code does not run (a test's fake, a type only tests make)
		case !dispatch && prod && gr.testCode(t):
		default:
			a.Named[t] = true
		}
	}
	if why == model.ReasonInvalid && unfit && len(a.Made) == 0 {
		why = model.ReasonUncheckedType
	}
	if why != model.ReasonInvalid {
		// an open set's known members are some of what the call runs: a question steps them as Open edges, and the
		// call keeps its open_dispatch break, which names the call
		open(why)
		if r.entryInput(n, dispatch) {
			a.Ends["entry_input"] = true // what an entry's callers outside the repository supply
		}
		return a, false
	}
	a.Closed = true
	switch {
	case dispatch && len(a.Named) == 0:
		// the receiver is only nil: closed and empty, the call panics and yields no value
	case dispatch:
		a.Ends["allocation"] = true
		a.CreatedOnly = true // the receiver is only objects made in the program, of the types that run Named
	case len(a.Made) == 0:
		a.Ends["literal"] = true // only nil: the call panics
	default:
		a.Ends[endFunction] = true
	}
	return a, false
}

// flowByEntry are the creations operand slot of call n (0: its callee value) can be under entry e, whose entering
// sites name n's callable: when the operand is only that callable's parameters (paramOriginsAt) and the record states
// every entering site's argument to each of them, the union of those arguments' sets, open (why: the first reason
// in reasonBefore's order) where an argument is; ok is false otherwise (the record's own answer for n holds).
func (r *run) flowByEntry(n uint32, e entryKey, slot uint32) (made []uint32, why model.Reason, ok bool) {
	gr := r.gr
	params, ok := gr.paramOriginsAt(n, slot)
	if !ok {
		return nil, model.ReasonInvalid, false
	}
	rec, h := gr.flow.rec, &gr.flow
	callee := gr.Owner[n]
	seen := map[uint32]bool{}
	for _, in := range r.inc[e] {
		for _, p := range params {
			pos, isParam := paramPos(gr.fns[callee], gr.Local(p))
			if !isParam {
				return nil, model.ReasonInvalid, false
			}
			x, held := h.arg[flowArgKey{in.site, callee, pos}]
			if !held {
				return nil, model.ReasonInvalid, false
			}
			if w := rec.ArgWhy[x]; w != model.ReasonInvalid && (why == model.ReasonInvalid || reasonBefore(w, why)) {
				why = w
			}
			if set := rec.ArgSet[x]; set != model.NoIndex {
				sp := rec.Sets[set]
				for j := sp.Off; j < sp.Off+sp.N; j++ {
					fn, op := rec.MemberFn[j], rec.MemberOp[j]
					if int(fn) < len(gr.fns) && gr.fns[fn] != nil {
						if mv := gr.fns[fn].value(uint32(op)); !seen[mv] {
							seen[mv] = true
							made = append(made, mv)
						}
					}
				}
			}
		}
	}
	return made, why, true
}

// flowDispatchAt are the callables dispatch call n runs, when the held value-flow record closes it; closed is false
// otherwise (no record, no dispatch row, an open one).
func (gr *Graph) flowDispatchAt(n uint32) (callees []uint32, closed bool) {
	h := &gr.flow
	if h.rec == nil {
		return nil, false
	}
	i, ok := h.site[n]
	if !ok || h.rec.SiteKind[i] != model.ValueSiteDispatch || h.rec.SiteWhy[i] != model.ReasonInvalid {
		return nil, false
	}
	sp := h.rec.SiteCallees[i]
	return h.rec.Callee[sp.Off : sp.Off+sp.N], true
}

// recordValueFlow is the sub-query record (common.json subQueries' "record") the held value-flow record answers.
const recordValueFlow = "value-flow"

// calleeQuery reports whether q is answered by the held value-flow record (common.json "callee-query": "record":
// "value-flow"): the written questions ask it, and flowAnswer answers it.
func calleeQuery(q *SubQuery) bool { return q.Record == recordValueFlow }

// candidateRunsAt reports whether dispatch call site runs callable t for code: a candidate row of one of the call's
// dispatch nodes into t that runs for code (callRows), or t named by the call's own call rows.
func (gr *Graph) candidateRunsAt(site, t uint32, code Code) bool {
	runs := false
	gr.Fwd.Edges(site, graphaccess.FamLink, func(e uint32) {
		x := gr.Fwd.To[e]
		if runs || !callKinds[gr.Fwd.Kind[e]] {
			return
		}
		if x == t {
			runs = true
			return
		}
		if gr.dispatchNode(x) {
			gr.callRows(&gr.Fwd, x, code, func(r uint32) { runs = runs || gr.Fwd.To[r] == t })
		}
	})
	return runs
}

// flowDispatchByEntry are the candidates dispatch call n runs under entry e, whose entering sites name n's callable:
// when the receiver is only that callable's parameters and the record states every entering site's argument to each
// (flowByEntry), the candidates of n's dispatch nodes whose implementer type is a stated type of one of those creations
// (createdTypes), filtered by the question's code, open for why where an argument is; ok is false otherwise, or where a
// creation states no type or no candidate is stored for its type (the record's own answer for n holds).
func (r *run) flowDispatchByEntry(n uint32, e entryKey) (named []uint32, why model.Reason, ok bool) {
	gr := r.gr
	f := gr.fns[gr.Owner[n]]
	slot, back, ok := gr.dispatchedOn(f, gr.Local(n))
	if !ok {
		return nil, model.ReasonInvalid, false
	}
	made, why, ok := r.flowByEntry(n, e, slot)
	if !ok {
		return nil, model.ReasonInvalid, false
	}
	var types []model.KeyHash
	for _, c := range made {
		ts, ok := gr.createdTypes(c)
		if !ok {
			return nil, model.ReasonInvalid, false
		}
		types = append(types, ts...)
	}
	seen := map[uint32]bool{}
	gr.dispatchNodes(n, back, func(x uint32) {
		gr.callRows(&gr.Fwd, x, r.candidateCode(), func(row uint32) {
			t := gr.Fwd.To[row]
			if seen[t] {
				return
			}
			for _, k := range gr.candRecv[[2]uint32{x, t}] {
				if slices.Contains(types, k) {
					seen[t] = true
					named = append(named, t)
					return
				}
			}
		})
	})
	if len(named) == 0 && len(made) > 0 {
		return nil, model.ReasonInvalid, false // a creation of a type no candidate is stored for: the record's answer decides
	}
	sortNodes(named)
	return named, why, true
}

// entryInput reports whether the callee value of call n (dispatch: its receiver) can be a parameter of an entry of the
// repository: its operand's origins are only parameters of n's callable, which code outside the repository calls
// (an entry): what those callers supply, the end origins name entry_input.
func (r *run) entryInput(n uint32, dispatch bool) bool {
	gr := r.gr
	slot := uint32(0)
	if dispatch {
		on, _, ok := gr.dispatchedOn(gr.fns[gr.Owner[n]], gr.Local(n))
		if !ok {
			return false
		}
		slot = on
	}
	if _, ok := gr.paramOriginsAt(n, slot); !ok {
		return false
	}
	return gr.cl.Nodes.Flags[gr.Owner[n]]&EntryFlags != 0
}
