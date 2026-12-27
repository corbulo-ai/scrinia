package memgraph

import (
	"fmt"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The below run's calls through a function value resolved across functions (FlagIndirect: no call-layer row names
// their callees; model.BelowRecord ValueNode, ValueOp, ValueCalls, ValueCallee). What runs below such a call is what
// runs at or below its callees, so the run states its callee set before any other reader of the record needs it:
// the reach run's forward follow passes a call by the record (a call whose callee set is not known is OpenDispatch
// there, and that mark is carried to every caller).
//
// The callee sets are the generation's value-flow record's (model.ValueFlowRecord), the
// one relation every reader of value resolution reads: a call's set is closed when value flow closes its site (no
// reason more may reach it) and names some callable; any other call is open. The value-flow run reads no below
// record, so the sets are decided before the below run starts and the run makes its record in one pass.

// valuesHeld is the held record's closed calls through a function value: per call value node its callees, per
// callable the callees of its calls (ascending), and per callee the callables whose calls name it (ascending).
type valuesHeld struct {
	at      map[uint32][]uint32
	by      map[uint32][]uint32
	callers map[uint32][]uint32
}

// holdValueCalls holds the closed calls through a function value of below record rec (nil: none). A callable this
// load does not hold has no call here (a per-scope load): its calls are open.
func (gr *Graph) holdValueCalls(rec *model.BelowRecord) {
	before := gr.values.by
	defer func() {
		// the condensation runs below the closed calls through a function value: other callee sets, another one
		if !maps.EqualFunc(before, gr.values.by, slices.Equal[[]uint32]) {
			gr.dropCondensation()
		}
	}()
	gr.values = valuesHeld{}
	if rec == nil || len(rec.ValueNode) == 0 {
		return
	}
	gr.values = valuesHeld{at: map[uint32][]uint32{}, by: map[uint32][]uint32{}, callers: map[uint32][]uint32{}}
	for i, c := range rec.ValueNode {
		if int(c) >= len(gr.fns) || gr.fns[c] == nil || gr.fns[c].absent {
			continue
		}
		sp := rec.ValueCalls[i]
		ts := rec.ValueCallee[sp.Off : sp.Off+sp.N]
		gr.values.at[gr.fns[c].value(rec.ValueOp[i])] = ts
		gr.values.by[c] = mergeSorted(gr.values.by[c], ts)
		for _, t := range ts {
			if cs := gr.values.callers[t]; len(cs) == 0 || cs[len(cs)-1] != c {
				gr.values.callers[t] = append(cs, c) // the rows are in node order
			}
		}
	}
}

// valueResolved reports whether call value site, a call through a function value resolved across functions, has a
// callee set the held record closes.
func (gr *Graph) valueResolved(site uint32) bool {
	_, ok := gr.values.at[site]
	return ok
}

// valueCalled visits the callees of callable x's closed calls through a function value.
func (gr *Graph) valueCalled(x uint32, visit func(t uint32)) {
	for _, t := range gr.values.by[x] {
		visit(t)
	}
}

// belowSuccs visits what runs below call-layer node x: its call rows (every candidate; spawn rows only when spawns)
// and the callees of its closed calls through a function value.
func (gr *Graph) belowSuccs(x uint32, spawns bool, visit func(t uint32)) {
	gr.callRows(&gr.Fwd, x, WithTestCode, func(e uint32) {
		if spawns || gr.Fwd.Aux[e]&model.AuxSpawn == 0 {
			visit(gr.Fwd.To[e])
		}
	})
	gr.valueCalled(x, visit)
}

// belowPreds visits the call-layer nodes x runs below: the callers of its call rows that are no spawn, and the
// callables whose closed calls through a function value name it.
func (gr *Graph) belowPreds(x uint32, visit func(t uint32)) {
	gr.callRows(&gr.Rev, x, WithTestCode, func(e uint32) {
		if gr.Rev.Aux[e]&model.AuxSpawn == 0 {
			visit(gr.Rev.To[e])
		}
	})
	for _, c := range gr.values.callers[x] {
		visit(c)
	}
}

// calleeSet is one call's assumed callee set: its callees (call-layer nodes, ascending) and whether it is open.
type calleeSet struct {
	callees []uint32
	open    bool
}

// calleeSets are the assumed callee sets, per call value node.
type calleeSets map[uint32]*calleeSet

// columns writes the closed sets of vc into rec's value call columns, in (node, op) order.
func (vc calleeSets) columns(gr *Graph, rec *model.BelowRecord) {
	sites := make([]uint32, 0, len(vc))
	for s, c := range vc {
		if !c.open {
			sites = append(sites, s)
		}
	}
	slices.SortFunc(sites, func(a, b uint32) int {
		if c := int(gr.Owner[a]) - int(gr.Owner[b]); c != 0 {
			return c
		}
		return int(gr.Local(a)) - int(gr.Local(b))
	})
	for _, s := range sites {
		ts := vc[s].callees
		rec.ValueNode, rec.ValueOp = append(rec.ValueNode, gr.Owner[s]), append(rec.ValueOp, gr.Local(s))
		rec.ValueCalls = append(rec.ValueCalls, model.Span{Off: uint32(len(rec.ValueCallee)), N: uint32(len(ts))})
		rec.ValueCallee = append(rec.ValueCallee, ts...)
	}
}

// flowValueCalls are the callee sets of every call through a function value resolved across functions, read from
// the value-flow record rec made on this load's generation: a call value flow closes with some callee is closed on its
// callees; one it leaves open, or names no callable at, or has no site row for, is open.
func (gr *Graph) flowValueCalls(rec *model.ValueFlowRecord) (calleeSets, error) {
	if rec == nil || rec.Head.Absent != model.ReasonInvalid {
		return nil, flowAbsent(rec, "below")
	}
	vc := calleeSets{}
	for _, f := range gr.fns {
		if f == nil || f.absent {
			continue
		}
		for i, k := range f.b.Ops.Kind {
			if v := f.value(uint32(i)); k == model.OpCall && gr.Flags[v]&FlagIndirect != 0 {
				vc[v] = &calleeSet{open: true}
			}
		}
	}
	for i, fn := range rec.SiteFn {
		if rec.SiteKind[i] != model.ValueSiteCall {
			continue
		}
		if int(fn) >= len(gr.fns) || gr.fns[fn] == nil || uint32(rec.SiteOp[i]) >= gr.fns[fn].n[0] {
			return nil, fmt.Errorf("memgraph: the value-flow record names op %d of callable %d, which this load does not hold", rec.SiteOp[i], fn)
		}
		c, ok := vc[gr.fns[fn].value(uint32(rec.SiteOp[i]))]
		if !ok {
			continue // a call through a function value resolved within its function: the call layer's rows name its callees
		}
		sp := rec.SiteCallees[i]
		if rec.SiteWhy[i] == model.ReasonInvalid && sp.N > 0 {
			c.callees, c.open = slices.Clone(rec.Callee[sp.Off:sp.Off+sp.N]), false
		}
	}
	return vc, nil
}
