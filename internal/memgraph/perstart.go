package memgraph

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// A per-start in predicate (query.Written In): in {answer, per: "start"} names an earlier answer that
// is a follow from the same starts as the question, in the same order, and tests each start's paths against what
// that answer reaches from that start alone. A follow names no start on its facts, so the question is answered start
// by start, as asking it from that start answers it: the answer from start i is bound to what the earlier answer
// reaches from its own start i (startsAnswer), and the start is keyed by its own cohort. A question with a
// per-start in states trajectories cohort: its answer is the starts grouped by key, smallest group first, each start
// keyed once; a start keyed incomplete carries the breaks of its question.

// perStartNames are the answers d's per-start in predicates name.
func perStartNames(d *Desc) []string {
	var out []string
	for _, p := range inPreds(d) {
		if p.PerStart && !slices.Contains(out, p.Answer) {
			out = append(out, p.Answer)
		}
	}
	return out
}

// perStartCohorts answers w, whose query d names per-start in predicates (names), start by start.
func (r *reader) perStartCohorts(ctx context.Context, w query.Written, d *Desc, names []string) (*query.Section, error) {
	_, cohort := query.CohortKey(d.Trajectories)
	if !cohort {
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: a per-start in groups the starts by cohort "+
			"or by verdict: state trajectories %s or %s", d.Name, query.GroupCohort, query.GroupVerdict))
	}
	gr := r.gr
	out := &query.Section{Query: query.Query{Ask: d.Ask, Name: d.Name, Hash: d.Hash, Starts: []string{},
		Generation: gr.g.Pointer.Manifest, Group: &query.GroupSpec{By: d.Trajectories}},
		Nodes: []query.Node{}, Edges: []query.Edge{}, Result: []string{}, Breaks: []query.Break{}, Frontier: []query.Frontier{},
		Complete: true}
	by := map[string][]string{}
	alone, err := r.perStart(w, d.Name, names, "")
	if err != nil {
		return nil, err
	}
	for i, h := range w.Starts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		res, err := alone(ctx, i)
		if err != nil {
			return nil, err
		}
		s, err := gr.answer(ctx, res, true)
		if err != nil {
			return nil, err
		}
		st := s.Query.Starts[0]
		key := ""
		for _, g := range s.Result {
			for _, e := range s.Edges {
				if e.From == g && e.To == st && e.Family == query.FamilyMember {
					key = groupKeyOf(s, g)
				}
			}
		}
		if key == "" {
			return nil, fmt.Errorf("memgraph: the cohort question from %s keys no group with its start", h)
		}
		n, err := gr.place(ctx, res.Starts[0])
		if err != nil {
			return nil, err
		}
		out.Nodes = append(out.Nodes, n)
		out.Query.Starts = append(out.Query.Starts, n.ID)
		by[key] = append(by[key], n.ID)
		if key == query.CohortIncomplete {
			out.Complete = false
			out.Breaks = append(out.Breaks, s.Breaks...)
			out.Frontier = append(out.Frontier, s.Frontier...)
		}
	}
	var ordered []*grouping
	for key, members := range by {
		ordered = append(ordered, &grouping{key: groupKey{id: key, text: key}, members: members})
	}
	sort.Slice(ordered, func(i, j int) bool {
		if len(ordered[i].members) != len(ordered[j].members) {
			return len(ordered[i].members) < len(ordered[j].members)
		}
		return ordered[i].key.text < ordered[j].key.text
	})
	if err := gr.addGroups(ctx, out, d.Trajectories, 1, ordered); err != nil {
		return nil, err
	}
	query.Order(out) // as every answer is: a group's members by node id
	return out, nil
}

// groupKeyOf is group node g's key in answer s.
func groupKeyOf(s *query.Section, g string) string {
	for i := range s.Nodes {
		if s.Nodes[i].ID != g {
			continue
		}
		for _, a := range s.Nodes[i].Attrs {
			if a.Name == query.GroupAttrKey {
				return a.Value
			}
		}
	}
	return ""
}

// startsAnswer is an answer read once for what each of its starts reaches (from): its rows by the node they stand at.
type startsAnswer struct {
	a                       *query.Section
	nodes                   map[string]int
	edges, breaks, frontier map[string][]int
}

func newStartsAnswer(a *query.Section) *startsAnswer {
	x := &startsAnswer{a: a, nodes: make(map[string]int, len(a.Nodes)), edges: map[string][]int{}, breaks: map[string][]int{}, frontier: map[string][]int{}}
	for i, n := range a.Nodes {
		x.nodes[n.ID] = i
	}
	for i, e := range a.Edges {
		x.edges[e.From] = append(x.edges[e.From], i)
	}
	for i, b := range a.Breaks {
		x.breaks[b.At] = append(x.breaks[b.At], i)
	}
	for i, f := range a.Frontier {
		x.frontier[f.At] = append(x.frontier[f.At], i)
	}
	return x
}

// from is what the answer reaches from its start st over its own edges: those nodes (its result), the edges among
// them, and the breaks and frontier at them, each in the answer's order; complete when none of the last two is there.
func (x *startsAnswer) from(st string) *query.Section {
	a := x.a
	reached := map[string]bool{st: true}
	var nodes, edges, breaks, frontier []int
	for queue := []string{st}; len(queue) > 0; queue = queue[1:] {
		n := queue[0]
		if i, ok := x.nodes[n]; ok && a.Nodes[i].Kind != query.NodeGroup {
			nodes = append(nodes, i)
		}
		breaks, frontier = append(breaks, x.breaks[n]...), append(frontier, x.frontier[n]...)
		edges = append(edges, x.edges[n]...) // each leads to a node reached
		for _, i := range x.edges[n] {
			if m := a.Edges[i].To; !reached[m] {
				reached[m] = true
				queue = append(queue, m)
			}
		}
	}
	out := &query.Section{Query: a.Query, Nodes: inOrder(a.Nodes, nodes), Edges: inOrder(a.Edges, edges), Result: make([]string, 0, len(nodes)),
		Breaks: inOrder(a.Breaks, breaks), Frontier: inOrder(a.Frontier, frontier), Complete: len(breaks)+len(frontier) == 0}
	out.Query.Starts = []string{st}
	for i := range out.Nodes {
		out.Result = append(out.Result, out.Nodes[i].ID)
	}
	return out
}

// inOrder are the rows at positions at, in the rows' order.
func inOrder[R any](rows []R, at []int) []R {
	slices.Sort(at)
	out := make([]R, 0, len(at))
	for _, i := range at {
		out = append(out, rows[i])
	}
	return out
}

// perStart answers w start by start (the per-start in predicates names bound to each start's own answer): start i's
// run (name is the question's, for a refusal). as, when set, replaces the question's trajectories (a verdict question runs
// each start grouped by end).
func (r *reader) perStart(w query.Written, name string, names []string, as string) (func(context.Context, int) (*Result, error), error) {
	for _, n := range names {
		if got := len(w.In[n].Query.Starts); got != len(w.Starts) {
			return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: per-start answer %q has %d starts, "+
				"the question %d: it is a follow from the same starts, in order", name, n, got, len(w.Starts)))
		}
	}
	earlier := make(map[string]*startsAnswer, len(names))
	for _, n := range names {
		earlier[n] = newStartsAnswer(w.In[n])
	}
	return func(ctx context.Context, i int) (*Result, error) {
		one := w
		one.Starts = []string{w.Starts[i]}
		one.In = maps.Clone(w.In)
		for _, n := range names {
			one.In[n] = earlier[n].from(w.In[n].Query.Starts[i])
		}
		di, starts, short, err := r.prepare(ctx, one)
		if err != nil {
			return nil, err
		}
		if len(short) > 0 {
			return nil, short[0].refusal()
		}
		if as != "" {
			cp := *di
			cp.Trajectories = as
			di = &cp
		}
		var record recording
		if w.Routes {
			di, record = di.plain(), recordRoutes
		}
		return r.gr.runRec(ctx, di, starts, codeOf(one), nil, record, nil)
	}, nil
}
