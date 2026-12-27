package memgraph

import (
	"context"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// verdictGroups answers a claim follow with trajectories verdict (query.GroupVerdict): the claim decided for each start alone — the question run from that start, as asking it from that start
// decides it — and the starts grouped by outcome, smallest group first (the outliers), ties by outcome. Each start
// is one question, so a start's verdict reads only its own paths' breaks. The answer is complete when no start is
// unresolved and no start's verdict rests on an assumption (Verdict.Assumed); an unresolved start's reasons are in
// the question from it. alone answers the question from start i alone (oneStart; a per-start in binds start i's own
// answer, perStart). The starts are decided side by side (questionWidth): each question reads the held graph and
// its own start alone, only its outcome outlives it, and the outcomes are taken in the starts' order.
func (gr *Graph) verdictGroups(ctx context.Context, d *Desc, starts []uint32, alone func(context.Context, int) (*Result, error)) (*query.Section, error) {
	by := map[string][]string{}
	out := &query.Section{Query: query.Query{Ask: d.Ask, Name: d.Name, Hash: d.Hash, Starts: []string{},
		Generation: gr.g.Pointer.Manifest, Group: &query.GroupSpec{By: query.GroupVerdict}},
		Nodes: []query.Node{}, Edges: []query.Edge{}, Result: []string{}, Breaks: []query.Break{}, Frontier: []query.Frontier{},
		Complete: true}
	type decided struct {
		start   query.Node
		outcome string
		open    bool // unresolved, or resting on an assumption
	}
	units := make([]capacity.Unit, len(starts))
	for i, st := range starts {
		units[i].Name = "the claim from " + gr.NodeID(st)
	}
	lim, err := gr.questionWidth(ctx)
	if err != nil {
		return nil, err
	}
	err = capacity.Ordered(ctx, lim, capacity.QuestionMemory, "claim starts", units, nil, func(ctx context.Context, i int) (decided, error) {
		if err := ctx.Err(); err != nil {
			return decided{}, err
		}
		res, err := alone(ctx, i)
		if err != nil {
			return decided{}, err
		}
		outcome, assumes, err := gr.outcome(ctx, res)
		if err != nil {
			return decided{}, fmt.Errorf("memgraph: the claim from %s: %w", gr.NodeID(starts[i]), err)
		}
		n, err := gr.place(ctx, starts[i])
		// a verdict resting on an assumption (the start's own outside-only call, or one the asker stated) is
		// not decided by stored facts alone: the grouping is not complete
		return decided{start: n, outcome: outcome, open: outcome == query.Unresolved || assumes}, err
	}, func(_ int, v decided) error {
		out.Nodes = append(out.Nodes, v.start)
		out.Query.Starts = append(out.Query.Starts, v.start.ID)
		by[v.outcome] = append(by[v.outcome], v.start.ID)
		out.Complete = out.Complete && !v.open
		return nil
	})
	if err != nil {
		return nil, err
	}
	var ordered []*grouping
	for outcome, members := range by {
		ordered = append(ordered, &grouping{key: groupKey{id: outcome, text: outcome}, members: members})
	}
	sort.Slice(ordered, func(i, j int) bool {
		if len(ordered[i].members) != len(ordered[j].members) {
			return len(ordered[i].members) < len(ordered[j].members)
		}
		return ordered[i].key.text < ordered[j].key.text
	})
	if err := gr.addGroups(ctx, out, query.GroupVerdict, 1, ordered); err != nil {
		return nil, err
	}
	query.Order(out) // as every answer is: a group's members by node id, never by the order the starts were decided in
	return out, nil
}

// oneStart runs claim question d from starts[i] alone, its trajectories grouped by end.
func (gr *Graph) oneStart(d *Desc, starts []uint32, code Code) func(context.Context, int) (*Result, error) {
	one := *d
	one.Trajectories = query.GroupEnd
	return func(ctx context.Context, i int) (*Result, error) {
		return gr.RunCode(ctx, &one, []uint32{starts[i]}, code)
	}
}

// questionWidth is the limits the parts of one question run side by side under: those the graph was loaded with, or one
// at a time where the question's answers are charged to a unit's share (capacity.WithMeter): the share is sized for one
// answer being written, and a part waiting for room only another part of the same question could give would wait for ever.
func (gr *Graph) questionWidth(ctx context.Context) (*capacity.Limits, error) {
	if capacity.MeterOf(ctx) != nil {
		return gr.lim.Narrowed(1, "its answers are charged to one share")
	}
	return gr.lim, nil
}

// ownStarts are the start nodes question d states (StartKinds, StartWhen), as its run picks them: the run of d with no
// rule, end or break, which visits only its starts.
func (gr *Graph) ownStarts(ctx context.Context, d *Desc, code Code) ([]uint32, error) {
	only := *d
	only.Rules, only.Ends, only.Breaks = nil, nil, nil
	res, err := gr.RunCode(ctx, &only, nil, code)
	if err != nil {
		return nil, err
	}
	return res.Starts, nil
}
