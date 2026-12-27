package query

import (
	"fmt"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestTrailCounts: TrailIndex.Counts and Crosses equal what listing every trajectory's members gives (Trajectories),
// over random answers with cycles, several starts, results inside paths and both keys: the counts a group answer
// ranks its trails by are the members' counts, never listed.
func TestTrailCounts(t *testing.T) {
	rng := &lcg{x: 1098}
	for round := range 200 {
		n := 2 + rng.IntN(40)
		var edges [][2]string
		for range rng.IntN(3 * n) {
			edges = append(edges, [2]string{fmt.Sprintf("n%02d", rng.IntN(n)), fmt.Sprintf("n%02d", rng.IntN(n))})
		}
		starts := []string{"n00"}
		if rng.IntN(2) == 0 {
			starts = append(starts, fmt.Sprintf("n%02d", 1+rng.IntN(n-1)))
		}
		var result []string
		for i := range n {
			if rng.IntN(5) == 0 {
				result = append(result, fmt.Sprintf("n%02d", i))
			}
		}
		var nodes []string
		for i := range n {
			nodes = append(nodes, fmt.Sprintf("n%02d", i))
		}
		s := pathSection(edges, slices.Compact(starts), result, nodes...)
		broken := map[string]bool{}
		for i := range n {
			if rng.IntN(7) == 0 {
				broken[fmt.Sprintf("n%02d", i)] = true
			}
		}
		for _, by := range []string{GroupEnd, GroupStartEnd} {
			ts, err := Trajectories(s, by)
			require.NoError(t, err)
			x, err := NewTrailIndex(s, by)
			require.NoError(t, err)
			require.Len(t, x.Ends, len(ts))
			counts, crosses := x.Counts(), x.Crosses(broken)
			for j, tr := range ts {
				require.Equal(t, tr.End, x.Ends[j].End, "round %d", round)
				require.Equal(t, len(tr.Members), counts[j], "round %d %s %s>%s", round, by, tr.Start, tr.End)
				require.Equal(t, slices.ContainsFunc(tr.Members, func(id string) bool { return broken[id] }), crosses[j],
					"round %d %s %s>%s", round, by, tr.Start, tr.End)
				ms, err := x.Members(Trail{By: by, Start: tr.Start, End: tr.End, Group: "g"})
				require.NoError(t, err)
				require.Equal(t, tr.Members, ms)
			}
		}
	}
}

// TestTrailsHoldThePathsOnce: many ends sharing one long prefix. A start runs a chain of L nodes, then fans out to E
// ends: listing every trajectory lists E×(L+1) members. The index holds the answer's nodes and edges once and counts
// every trajectory without listing one (its listed members stay 0); a trail answer materialised lists exactly the
// E×(L+1) member edges, and listing one trail lists that trail's L+1.
func TestTrailsHoldThePathsOnce(t *testing.T) {
	const L, E = 600, 600
	var edges [][2]string
	for i := range L - 1 {
		edges = append(edges, [2]string{fmt.Sprintf("p%05d", i), fmt.Sprintf("p%05d", i+1)})
	}
	for j := range E {
		edges = append(edges, [2]string{fmt.Sprintf("p%05d", L-1), fmt.Sprintf("q%05d", j)})
	}
	s := pathSection(edges, []string{"p00000"}, nil)
	x, err := NewTrailIndex(s, GroupEnd)
	require.NoError(t, err)
	require.Len(t, x.Ends, E)
	held := len(x.ix)
	for _, a := range x.fwd {
		held += len(a)
	}
	for _, a := range x.rev {
		held += len(a)
	}
	require.Equal(t, (L+E)+2*(L-1+E), held, "the index holds the nodes and each edge both ways, once")
	for _, c := range x.Counts() {
		require.Equal(t, L+1, c)
	}
	// a group answer of trails: the group nodes, each a trail, no member edge held
	g := *s
	g.Nodes, g.Edges = slices.Clone(s.Nodes), slices.Clone(s.Edges)
	for j, e := range x.Ends {
		id := fmt.Sprintf("grp1:%05d", j)
		g.Nodes = append(g.Nodes, Node{ID: id, Kind: NodeGroup})
		g.Result = append(g.Result, id)
		g.Trails = append(g.Trails, Trail{Group: id, By: GroupEnd, End: e.End})
	}
	members := func(s *Section) int {
		n := 0
		for _, e := range s.Edges {
			if e.Family == FamilyMember {
				n++
			}
		}
		return n
	}
	require.Zero(t, members(&g), "a trail holds no member edge")
	one, err := TrailMembers(&g, "grp1:00007")
	require.NoError(t, err)
	require.Len(t, one, L+1)
	m, err := Materialized(&g)
	require.NoError(t, err)
	require.Equal(t, E*(L+1), members(m), "listed, the trails are every member")
	require.Empty(t, m.Trails)
	require.Zero(t, members(&g), "materializing a copy leaves the answer as it was")
}

// lcg is a fixed pseudo-random sequence (a linear congruential generator): the same answers every run.
type lcg struct{ x uint64 }

// IntN is the next number of the sequence below n.
func (r *lcg) IntN(n int) int {
	r.x = r.x*6364136223846793005 + 1442695040888963407
	return int((r.x >> 33) % uint64(n))
}

// TestStartsOver: a node holds the starts that lead to it over the edges taken, a loop's nodes the same ones; a node
// only an edge not taken leads to is absent. Starts that meet before a long way are carried along it once: twice the
// starts and twice the way allocate about twice as much.
func TestStartsOver(t *testing.T) {
	node := func(id string) Node { return Node{ID: id} }
	s := &Section{Query: Query{Starts: []string{"a", "b"}}, Nodes: []Node{node("a"), node("b"), node("m"), node("l"), node("e"), node("x")},
		Edges: []Edge{{From: "a", To: "m"}, {From: "m", To: "l"}, {From: "l", To: "m"}, {From: "l", To: "e"}, {From: "b", To: "e"}, {From: "e", To: "x", Evidence: Candidate}}}
	got := map[string]string{}
	for id, set := range StartsOver(s, func(e Edge) bool { return e.Evidence != Candidate }) {
		got[id] = set.Text(2)
	}
	require.Equal(t, map[string]string{"a": "1", "b": "10", "m": "1", "l": "1", "e": "11"}, got)

	allocs := func(n int) float64 {
		s := &Section{}
		for i := range n {
			start, way := fmt.Sprintf("s%d", i), fmt.Sprintf("w%d", i)
			s.Query.Starts = append(s.Query.Starts, start)
			s.Nodes = append(s.Nodes, node(start), node(way))
			s.Edges = append(s.Edges, Edge{From: start, To: "w0"}, Edge{From: way, To: fmt.Sprintf("w%d", i+1)})
		}
		return testing.AllocsPerRun(1, func() { StartsOver(s, func(Edge) bool { return true }) })
	}
	require.Less(t, allocs(1024), 2.5*allocs(512))
}
