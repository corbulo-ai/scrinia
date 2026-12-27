package query

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestBreakSet_oneAsSameBreakTells: a break is held once as SameBreak tells breaks apart, so a candidate differing
// only in a field CompareEdge does not compare is the same break, and one differing in a compared field is another.
func TestBreakSet_oneAsSameBreakTells(t *testing.T) {
	cand := Edge{From: "a", To: "b", Kind: "k", Evidence: Exact}
	b := Break{At: "x", Kind: "absent", Far: FarCandidates, FarKey: "x", Candidates: []Edge{cand}}
	uncompared := b
	uncompared.Candidates = []Edge{{From: "a", To: "b", Kind: "k", Evidence: Exact, Creation: true, Template: true}}
	compared := b
	compared.Candidates = []Edge{{From: "a", To: "b", Kind: "k", Evidence: Exact, Made: true}}
	longer := b
	longer.Candidates = []Edge{cand, cand}
	s := NewBreakSet([]Break{b})
	require.Equal(t, SameBreak(b, uncompared), !s.Add(uncompared))
	require.False(t, s.Add(b))
	require.True(t, s.Add(compared))
	require.False(t, s.Add(compared))
	require.True(t, s.Add(longer))
	other := b
	other.Paths = 2
	require.True(t, s.Add(other))
}

// TestCombine_eachBreakOnce: the union of two incomplete answers of n breaks each, half of them shared, holds each
// break once, at 2,000 and at 8,000 breaks (the sizes at which the list scan BreakSet replaced was quadratic).
func TestCombine_eachBreakOnce(t *testing.T) {
	answer := func(from, n int) *Section {
		s := &Section{Query: Query{Generation: "g"}, Result: []string{}, Nodes: []Node{}, Frontier: []Frontier{}}
		for i := from; i < from+n; i++ {
			at := fmt.Sprintf("node-%08d", i)
			s.Nodes = append(s.Nodes, Node{ID: at, Attrs: []Attr{}})
			s.Breaks = append(s.Breaks, Break{At: at, Kind: "absent", Reason: "unresolved", Far: FarCandidates, FarKey: at,
				Candidates: []Edge{{From: at, To: at + "-far", Kind: "k", Evidence: Exact}}})
		}
		return s
	}
	for _, n := range []int{2000, 8000} {
		a, b := answer(0, n), answer(n/2, n)
		u, err := Combine(AskUnion, a, b)
		require.NoError(t, err)
		require.Len(t, u.Breaks, n+n/2, "each break once")
	}
}
