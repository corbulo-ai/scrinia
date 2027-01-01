package memgraph

import (
	"cmp"
	"context"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// pastNearest reports whether the question stops before fact f (Desc.nearest): an end was named fewer steps from the start
// than f is. Facts are expanded in the order they were reached, and where calls and returns need not match each step is one
// further, so no fact after f is nearer.
func (r *run) pastNearest(f fact) bool {
	if !r.d.nearest || len(r.res.Ends) == 0 || r.tabulating() {
		return false
	}
	steps := r.routes.steps
	return steps[r.routes.ids[factKey{f.entry, f.node, f.lane, f.read, f.obj}]].Steps > steps[r.routes.cur].Steps
}

// nearestWay is the answer of question d from its one start read for the way to its nearest end alone (query.Written
// NearestWay); nil where the whole question has to decide it: no end is found, or the way goes on from a gap.
func (gr *Graph) nearestWay(ctx context.Context, d *Desc, starts []uint32, code Code) (*query.Section, error) {
	end, err := query.ClaimEnd(d.Claim)
	if err != nil {
		return nil, err
	}
	own := *d
	own.nearest = true
	res, err := gr.runOnce(ctx, &own, starts, code, nil, 0, nil)
	if err != nil {
		return nil, err
	}
	to, err := gr.nearestEnd(ctx, res, end)
	if err != nil || to == nil {
		return nil, err
	}
	way, told := res.routes.way(*to)
	if !told || gr.goesOnFromGap(res, way) {
		return nil, nil
	}
	s := gr.sectionHead(res)
	ch := chargeAnswer(ctx, s)
	s.Query.Starts = gr.nodeIDs(res.Starts)
	for _, n := range way {
		nd, err := gr.place(ctx, n)
		if err != nil {
			return nil, err
		}
		if n == *to {
			nd.Attrs = append(slices.Clip(nd.Attrs), query.Attr{Name: "end", Value: end})
		}
		if err := ch.node(ctx, &nd); err != nil {
			return nil, err
		}
		s.Nodes = append(s.Nodes, nd)
	}
	slices.SortFunc(s.Nodes, func(a, b query.Node) int { return cmp.Compare(a.ID, b.ID) })
	s.Result = []string{gr.NodeID(*to)}
	s.Verdict = &query.Verdict{Claim: d.Claim, Outcome: query.Holds, Witness: []string{}, Reasons: []string{}, Way: gr.nodeIDs(way)}
	return s, nil
}

// nearestEnd is, of the nodes result res names by end, the one the fewest steps from the start; of those equally near the first
// by name, then by place, then by id. Nil: it names none.
func (gr *Graph) nearestEnd(ctx context.Context, res *Result, end string) (*uint32, error) {
	type found struct {
		n     uint32
		steps int64
		at    query.Node
	}
	var first *found
	for n, names := range res.Ends {
		if !slices.Contains(names, end) {
			continue
		}
		nd, err := gr.place(ctx, n)
		if err != nil {
			return nil, err
		}
		f := &found{n: n, steps: res.routes.steps[res.routes.ends[n]].Steps, at: nd}
		if first == nil || cmp.Or(cmp.Compare(f.steps, first.steps), cmp.Compare(f.at.Name, first.at.Name), cmp.Compare(f.at.File, first.at.File),
			cmp.Compare(f.at.Line, first.at.Line), cmp.Compare(f.at.ID, first.at.ID)) < 0 {
			first = f
		}
	}
	if first == nil {
		return nil, nil
	}
	return &first.n, nil
}

// goesOnFromGap reports whether way, a way result res took to an end, leaves a node where the answer has a gap, as cleanEnds
// reads one: but for an open caller set, which adds callers and takes none away.
func (gr *Graph) goesOnFromGap(res *Result, way []uint32) bool {
	return slices.ContainsFunc(res.Breaks, func(b ResBreak) bool {
		at := slices.Index(way, b.At)
		return at >= 0 && at < len(way)-1 && b.Kind != breakOpenCallers
	})
}
