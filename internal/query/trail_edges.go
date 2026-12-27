package query

import (
	"fmt"
	"slices"
)

// trailEdges are the edges answer s states with its trails listed (Materialize), one trail group's members at a
// time and in the answer's edge order: the answer's own edges, ordered, merged with each group's member edges. What
// they hold at once is the answer's edges and one group's members, where Materialize holds every trail's members
// together: E ends over N path nodes are up to E×N member edges (trails.go), and naming such an answer by its
// encoding (AnswerHash, a detector's evidence) materialized them all. On a large project's generation one detector run
// (bounds/possibly-empty-builder-index) held 8.6 GB of member edges in query.Materialize beside an 8.8 GB
// generation, and the graph service holding it was killed at its 44 GiB limit (2026-12-11).
type trailEdges struct {
	s      *Section // the answer, its edges ordered
	groups []string // the trail groups, in order
	trails map[string][]trailOf
	edge   int // the next of s's own edges
	group  int // the next group whose members are not yet read
	queued []Edge
}

// trailOf is one trail and the index of its answer's paths it is read from.
type trailOf struct {
	x   *TrailIndex
	end TrailEnd
}

// newTrailEdges checks every trail of ordered answer s as Materialize does (its index, its end and start, its
// group a node of the answer) before any edge is read, so an answer that cannot be listed is refused whole.
func newTrailEdges(s *Section) (*trailEdges, error) {
	idx := map[string]*TrailIndex{}
	nodes := make(map[string]bool, len(s.Nodes))
	for i := range s.Nodes {
		nodes[s.Nodes[i].ID] = true
	}
	te := &trailEdges{s: s, trails: map[string][]trailOf{}}
	for _, t := range s.Trails {
		x := idx[t.By]
		if x == nil {
			var err error
			if x, err = NewTrailIndex(s, t.By); err != nil {
				return nil, err
			}
			idx[t.By] = x
		}
		end, err := x.trailEnd(t)
		if err != nil {
			return nil, err
		}
		if !nodes[t.Group] {
			return nil, fmt.Errorf("query: trail %s names no group node of the answer", t.Group)
		}
		if _, ok := te.trails[t.Group]; !ok {
			te.groups = append(te.groups, t.Group)
		}
		te.trails[t.Group] = append(te.trails[t.Group], trailOf{x: x, end: end})
	}
	slices.Sort(te.groups)
	return te, nil
}

// next is the next edge in order; false when every edge has been read.
func (te *trailEdges) next() (Edge, bool) {
	for len(te.queued) == 0 && te.group < len(te.groups) &&
		(te.edge == len(te.s.Edges) || te.groups[te.group] <= te.s.Edges[te.edge].From) {
		te.queued = te.membersOf(te.groups[te.group])
		te.group++
	}
	switch {
	case len(te.queued) > 0 && (te.edge == len(te.s.Edges) || CompareEdge(te.queued[0], te.s.Edges[te.edge]) <= 0):
		e := te.queued[0]
		te.queued = te.queued[1:]
		return e, true
	case te.edge < len(te.s.Edges):
		e := te.s.Edges[te.edge]
		te.edge++
		return e, true
	}
	return Edge{}, false
}

// membersOf are group g's member edges, ordered: every member of each of its trails, as Materialize lists them.
// Each trail's members come in the answer's node order, which is by id (s is ordered), so one trail's are ordered as
// they are and several trails' are ordered by their ids alone; the edges, alike but for the member, are made once
// at their full count. Sorted as edges and grown an edge at a time, a path answer's members were most of naming it
// (on EF, semaphore-not-released's three undecided candidates spent 44 s of a 65 s run naming their path answers).
func (te *trailEdges) membersOf(g string) []Edge {
	ts := te.trails[g]
	lists := make([][]string, len(ts))
	n := 0
	for i, t := range ts {
		lists[i] = t.x.members(t.end)
		n += len(lists[i])
	}
	ms := lists[0]
	if len(lists) > 1 {
		ms = make([]string, 0, n)
		for _, l := range lists {
			ms = append(ms, l...)
		}
		slices.Sort(ms)
	}
	out := make([]Edge, len(ms))
	for i, m := range ms {
		out[i] = Edge{From: g, To: m, Kind: FamilyMember, Family: FamilyMember, Evidence: Exact}
	}
	return out
}
