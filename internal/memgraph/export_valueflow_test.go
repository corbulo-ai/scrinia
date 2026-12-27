package memgraph

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// ValueFlowClosedWithNothing runs the value-flow run on gr and names each site its record leaves closed that runs no
// callable and names no make although its watched value is not nil alone: none may exist (valueflow_empty.go).
func ValueFlowClosedWithNothing(ctx context.Context, gr *Graph) ([]string, error) {
	vf, r, _, err := gr.valueFlowRun(ctx)
	if err != nil {
		return nil, err
	}
	sites, err := ValueFlowSites(ctx, gr, r)
	if err != nil {
		return nil, err
	}
	// the record's sites are vf's (no conversion) in (callable, op) order
	at := map[[2]uint32]int32{}
	for si := range vf.sites {
		if s := &vf.sites[si]; s.kind != model.ValueSiteInvalid {
			at[[2]uint32{gr.Owner[s.v], s.i}] = int32(si)
		}
	}
	var bad []string
	for i, s := range sites {
		if s.Why != model.ReasonInvalid || len(s.Callees) > 0 || len(s.Makes) > 0 {
			continue
		}
		si, ok := at[[2]uint32{r.SiteFn[i], uint32(r.SiteOp[i])}]
		if !ok || !vf.onlyNil(vf.vars[vf.sites[si].on].set) {
			bad = append(bad, fmt.Sprintf("%s %s", s.At, s.Kind))
		}
	}
	return bad, nil
}

// ValueFlowEscapes runs the value-flow run on gr and names the callables its record says code outside the repository
// may call through a value of them (EscapeFn), ascending by name.
func ValueFlowEscapes(ctx context.Context, gr *Graph) ([]string, error) {
	_, r, _, err := gr.valueFlowRun(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(r.EscapeFn))
	for _, c := range r.EscapeFn {
		_, _, name, err := gr.callableNames(ctx, c)
		if err != nil {
			return nil, err
		}
		out = append(out, name)
	}
	slices.Sort(out)
	return out, nil
}

// ValueFlowEscapeReasons runs the value-flow run on gr and states, per callable its record says escapes (EscapeFn),
// "<name> <reason>", ascending.
func ValueFlowEscapeReasons(ctx context.Context, gr *Graph) ([]string, error) {
	_, r, _, err := gr.valueFlowRun(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]string, 0, len(r.EscapeFn))
	for i, c := range r.EscapeFn {
		_, _, name, err := gr.callableNames(ctx, c)
		if err != nil {
			return nil, err
		}
		out = append(out, name+" "+r.EscapeWhy[i].String())
	}
	slices.Sort(out)
	return out, nil
}

// ValueFlowRecordOrdered runs the value-flow run on gr adding the callables' constraints in the order callables
// makes of their node order (nil: node order) and taking the solver's next var at the worklist index pick states.
func ValueFlowRecordOrdered(ctx context.Context, gr *Graph, callables func(nodes []uint32) []uint32, pick func(n int) int, rowsReversed bool) (*model.ValueFlowRecord, error) {
	var order []uint32
	if callables != nil {
		nodes := make([]uint32, len(gr.fns))
		for c := range nodes {
			nodes[c] = uint32(c)
		}
		order = callables(nodes)
	}
	_, r, _, err := gr.valueFlowRunOrdered(ctx, order, pick, rowsReversed)
	return r, err
}

// CallableNamed is the node of the one callable named name (its last name part).
func CallableNamed(ctx context.Context, gr *Graph, name string) (uint32, error) {
	found := []uint32{}
	for c := range gr.fns {
		if gr.fns[c] == nil {
			continue
		}
		_, _, n, err := gr.callableNames(ctx, uint32(c))
		if err != nil {
			return 0, err
		}
		if n[strings.LastIndex(n, ".")+1:] == name {
			found = append(found, uint32(c))
		}
	}
	if len(found) != 1 {
		return 0, fmt.Errorf("%d callables are named %s", len(found), name)
	}
	return found[0], nil
}
