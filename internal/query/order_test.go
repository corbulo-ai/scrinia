package query

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestOrder_NoTies: items that differ only in a field an earlier comparator skipped (a break's reason, paths or
// candidates; an edge's Made or Handle; a candidate's kind) sort the same whatever order they arrive in. Control:
// items equal in every field stay equal.
func TestOrder_NoTies(t *testing.T) {
	brk := func(reason string, paths int, cand ...Edge) Break {
		return Break{At: "a", Kind: "open_dispatch", Reason: reason, Detail: "d", Paths: paths, Far: FarCandidates, FarKey: "a", Candidates: cand}
	}
	edges := []Edge{
		{From: "a", To: "b", Kind: "k", Evidence: Exact, Made: true},
		{From: "a", To: "b", Kind: "k", Evidence: Exact},
		{From: "a", To: "b", Kind: "k", Evidence: Candidate, Handle: "h2"},
		{From: "a", To: "b", Kind: "k", Evidence: Candidate, Handle: "h1"},
	}
	breaks := []Break{
		brk("OutsideCode", 1),
		brk("OpenDispatch", 1),
		brk("OpenDispatch", 2),
		brk("OpenDispatch", 1, Edge{From: "a", To: "c", Kind: "y", Evidence: Candidate}, Edge{From: "a", To: "c", Kind: "x", Evidence: Candidate}),
	}
	one := &Section{Edges: append([]Edge(nil), edges...), Breaks: append([]Break(nil), breaks...)}
	rev := &Section{}
	for i := len(edges) - 1; i >= 0; i-- {
		rev.Edges = append(rev.Edges, edges[i])
	}
	for i := len(breaks) - 1; i >= 0; i-- {
		b := breaks[i]
		b.Candidates = append([]Edge(nil), b.Candidates...)
		for l, r := 0, len(b.Candidates)-1; l < r; l, r = l+1, r-1 {
			b.Candidates[l], b.Candidates[r] = b.Candidates[r], b.Candidates[l]
		}
		rev.Breaks = append(rev.Breaks, b)
	}
	Order(one)
	Order(rev)
	require.Equal(t, one.Edges, rev.Edges)
	require.Equal(t, one.Breaks, rev.Breaks)
	require.Equal(t, "x", one.Breaks[2].Candidates[0].Kind, "a break's candidates are ordered by every field")
	require.Equal(t, "OpenDispatch", one.Breaks[0].Reason)
}
