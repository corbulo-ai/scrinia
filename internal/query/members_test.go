package query

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// membersFixture is a group answer of two groups: ga (key a) has members x and y (x twice), gb (key b) member z.
// Breaks are at x, at z and at o (a call joining no group); the frontier is at y and at o; x calls y and y calls z.
func membersFixture() *Section {
	member := func(g, m string) Edge { return Edge{From: g, To: m, Kind: FamilyMember, Family: FamilyMember} }
	call := func(a, b string) Edge { return Edge{From: a, To: b, Kind: "call"} }
	return &Section{Query: Query{Ask: AskGroup, Generation: "gen"},
		Nodes: []Node{
			{ID: "ga", Kind: NodeGroup, Attrs: []Attr{{Name: GroupAttrKey, Value: "a"}}},
			{ID: "gb", Kind: NodeGroup, Attrs: []Attr{{Name: GroupAttrKey, Value: "b"}}},
			{ID: "o", Kind: "op"}, {ID: "x", Kind: "op"}, {ID: "y", Kind: "op"}, {ID: "z", Kind: "op"},
		},
		Edges: []Edge{member("ga", "x"), call("x", "y"), member("gb", "z"), member("ga", "y"), member("ga", "x"),
			call("y", "z"), call("o", "x")},
		Result:   []string{"ga", "gb"},
		Breaks:   []Break{{At: "z", Kind: "k1"}, {At: "o", Kind: "k2"}, {At: "x", Kind: "k3"}},
		Frontier: []Frontier{{At: "o", Handle: "h1"}, {At: "y", Handle: "h2"}},
	}
}

func ids(ns []Node) []string {
	out := make([]string, 0, len(ns))
	for _, n := range ns {
		out = append(out, n.ID)
	}
	return out
}

// TestMembersIndex_Of: a group's members in edge order each once; with own, only the breaks and frontier at them;
// without, all of g's, and every node a carried break or frontier is at; the edges between the nodes kept.
func TestMembersIndex_Of(t *testing.T) {
	x, err := NewMembersIndex(membersFixture(), "h")
	require.NoError(t, err)

	own, err := x.Of("a", true)
	require.NoError(t, err)
	require.Equal(t, []string{"x", "y"}, own.Result)
	require.Equal(t, []Break{{At: "x", Kind: "k3"}}, own.Breaks)
	require.Equal(t, []Frontier{{At: "y", Handle: "h2"}}, own.Frontier)
	require.False(t, own.Complete)
	require.Equal(t, []string{"x", "y"}, ids(own.Nodes))
	require.Equal(t, []Edge{{From: "x", To: "y", Kind: "call"}}, own.Edges)
	require.Equal(t, []string{"h"}, own.Query.Of)

	all, err := x.Of("a", false)
	require.NoError(t, err)
	require.Len(t, all.Breaks, 3)
	require.Len(t, all.Frontier, 2)
	require.Equal(t, []string{"o", "x", "y", "z"}, ids(all.Nodes))
	require.Equal(t, []Edge{{From: "x", To: "y", Kind: "call"}, {From: "y", To: "z", Kind: "call"},
		{From: "o", To: "x", Kind: "call"}}, all.Edges)

	b, err := x.Of("b", true)
	require.NoError(t, err)
	require.Equal(t, []string{"z"}, b.Result)
	require.Equal(t, []Break{{At: "z", Kind: "k1"}}, b.Breaks)
	require.Empty(t, b.Frontier)
	require.NotNil(t, b.Frontier, "a filtered frontier is a list, as before")
	require.Empty(t, b.Edges)

	_, err = x.Of("c", true)
	require.ErrorContains(t, err, `no group "c"; the groups are a, b`)

	_, err = NewMembersIndex(&Section{Query: Query{Ask: AskFollow}}, "h")
	require.Error(t, err)
}

// TestMembersIndex_groupCostIsTheGroups: asking the members of one group of an indexed answer costs that group, not the
// answer. A relations page asks 500 file pairs of an answer of 22,056; re-reading the whole answer per pair made each
// page cost about 80 s. Measured without a clock: one group's lookup allocates the same in an answer of 200 groups as
// in one of 20,000 (re-reading the answer per lookup allocates in proportion to it).
func TestMembersIndex_groupCostIsTheGroups(t *testing.T) {
	const members = 5
	answer := func(groups int) *Section {
		g := &Section{Query: Query{Ask: AskGroup}}
		for i := range groups {
			id := fmt.Sprintf("g%d", i)
			g.Nodes = append(g.Nodes, Node{ID: id, Kind: NodeGroup, Attrs: []Attr{{Name: GroupAttrKey, Value: fmt.Sprint(i)}}})
			g.Result = append(g.Result, id)
			for j := range members {
				m := fmt.Sprintf("m%d.%d", i, j)
				g.Nodes = append(g.Nodes, Node{ID: m, Kind: "op"})
				g.Edges = append(g.Edges, Edge{From: id, To: m, Family: FamilyMember})
				g.Breaks = append(g.Breaks, Break{At: m})
			}
		}
		return g
	}
	allocs := func(groups int) float64 {
		x, err := NewMembersIndex(answer(groups), "h")
		require.NoError(t, err)
		return testing.AllocsPerRun(50, func() {
			s, err := x.Of("7", true)
			require.NoError(t, err)
			require.Len(t, s.Result, members)
			require.Len(t, s.Breaks, members)
		})
	}
	small, large := allocs(200), allocs(20000)
	require.Equal(t, small, large, "one group's lookup allocates %v in an answer of 200 groups and %v in one of 20,000", small, large)
}
