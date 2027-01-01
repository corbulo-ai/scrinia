package memgraph

import (
	"context"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// outcome is the verdict of run res, a claim question's whole run, as its answer states it (pathAnswer), without the
// answer: how the claim is decided, and whether that rests on an assumption (query.Verdict Assumed is not empty). A
// question that decides a claim for each of its starts reads nothing else of each start's run, and an answer's nodes
// placed, its rows ordered and its trajectories listed cost several times the run they are made of.
//
// The rule is query.Decide's and cleanEnds', asked of the run's own rows: the breaks and the frontier the answer would
// hold (its in predicates' answers' among them), the nodes the run named with the claim's end, and those of them a path
// reaches crossing no break.
func (gr *Graph) outcome(ctx context.Context, res *Result) (outcome string, assumes bool, err error) {
	d := res.Desc
	end, err := query.ClaimEnd(d.Claim)
	if err != nil {
		return "", false, err
	}
	s := gr.sectionHead(res)
	mk := &mask{nodes: map[uint32]bool{}, edges: map[maskEdge]bool{}}
	add := func(n uint32) (string, error) {
		mk.nodes[n] = true
		return gr.NodeID(n), nil
	}
	for _, n := range res.Starts {
		mk.nodes[n] = true
	}
	for _, n := range res.pathNodes() {
		mk.nodes[n] = true
	}
	for _, e := range res.pathEdges() {
		mk.nodes[e.From], mk.nodes[e.To] = true, true
		mk.edges[maskEdgeOf(e)] = true
	}
	for n, names := range res.Ends {
		mk.nodes[n] = true
		if slices.Contains(names, end) {
			s.Nodes = append(s.Nodes, query.Node{ID: gr.NodeID(n), Attrs: []query.Attr{{Name: "end", Value: end}}})
		}
	}
	breaks, err := gr.shownBreaks(ctx, res)
	if err != nil {
		return "", false, err
	}
	for _, b := range breaks {
		mk.nodes[b.At] = true
		if res.on == nil || res.on.mask.node(b.Far) {
			mk.nodes[b.Far] = true
		}
		s.Breaks = append(s.Breaks, gr.sectionBreak(b))
	}
	for _, f := range res.Frontier {
		mk.nodes[f.At] = true
		s.Frontier = append(s.Frontier, query.Frontier{At: gr.NodeID(f.At)})
	}
	if res.on != nil {
		if err := gr.carryEarlier(s, res.on.earlier, add); err != nil {
			return "", false, err
		}
	}
	if _, err := gr.carryIn(s, d, add); err != nil {
		return "", false, err
	}
	premise := gr.premise(res, d.Assume)
	clean, ran, err := gr.cleanEnds(ctx, res, s, mk, end, gr.passed(res, d.Assume))
	if err != nil {
		return "", false, err
	}
	// an end's trajectory is one group of the answer: here it stands for itself
	ends := make(map[string][]string, len(res.Ends))
	for n := range res.Ends {
		id := gr.NodeID(n)
		ends[id] = []string{id}
	}
	v, err := gr.decide(d.Claim, s, ends, clean, premise, d.Assume)
	if err != nil {
		return "", false, err
	}
	if v.Here != "" && d.Here {
		return query.HereGroup(v.Here), true, nil
	}
	assumed := gr.assumedAt(res, s, d.Assume, len(clean) > 0)
	switch {
	case v.Outcome == query.Unresolved || len(assumed) == 0:
		return v.Outcome, len(assumed) > 0, nil
	case slices.ContainsFunc(assumed, func(a query.AssumedAt) bool { return a.Kind == query.AssumedStart }):
		return v.Outcome, true, nil // taken at the start: every path rests on it
	}
	// an assumption taken on a path the verdict rests on: the way to each clean end, or every path to an end
	on := map[uint32]bool{}
	switch {
	case len(clean) == 0 && d.Claim != query.ClaimEveryPath:
		return v.Outcome, true, nil // no path reaches the claim's end: the verdict names no path, and lists them all
	case len(clean) == 0:
		on = res.toEnds(nil)
	}
	for _, id := range clean {
		n, err := gr.NodeOf(id)
		if err != nil {
			return "", false, err
		}
		way, told := ran.routes.way(n)
		if !told {
			maps.Copy(on, res.toEnds(&n)) // any path to it
		}
		for _, m := range way {
			on[m] = true
		}
	}
	for _, a := range assumed {
		n, err := gr.NodeOf(a.At)
		if err != nil {
			return "", false, err
		}
		if on[n] {
			return v.Outcome, true, nil
		}
	}
	return v.Outcome, false, nil
}

// toEnds are the nodes on a path the run took from a start to an end: to end, when given, else to any end of its
// trajectories (query.TrailIndex: a node it named, or one no edge leaves).
func (res *Result) toEnds(end *uint32) map[uint32]bool {
	fwd, rev := map[uint32][]uint32{}, map[uint32][]uint32{}
	for _, e := range res.pathEdges() {
		fwd[e.From], rev[e.To] = append(fwd[e.From], e.To), append(rev[e.To], e.From)
	}
	closure := func(from []uint32, next map[uint32][]uint32) map[uint32]bool {
		got := map[uint32]bool{}
		for len(from) > 0 {
			n := from[len(from)-1]
			from = from[:len(from)-1]
			if !got[n] {
				got[n] = true
				from = append(from, next[n]...)
			}
		}
		return got
	}
	reached := closure(slices.Clone(res.Starts), fwd)
	var ends []uint32
	if end != nil {
		ends = []uint32{*end}
	} else {
		for n := range reached {
			if _, named := res.Ends[n]; named || len(fwd[n]) == 0 {
				ends = append(ends, n)
			}
		}
	}
	back := closure(ends, rev)
	for n := range back {
		if !reached[n] {
			delete(back, n)
		}
	}
	return back
}
