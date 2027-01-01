package memgraph

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestBrkKey_anyOrder: a break met from several places names the same one of them whichever the follow came to first, and keeps
// every candidate that is another.
func TestBrkKey_anyOrder(t *testing.T) {
	t.Parallel()
	met := func(from uint32, via string) ResBreak {
		return ResBreak{At: 1, Kind: "state_at_call", Far: 1, Candidates: []ResEdge{{From: from, To: 1, Via: via, Candidate: true}}}
	}
	breaks := []ResBreak{met(7, "a"), met(5, "a"), met(9, "a"), met(8, "b")}
	var want []ResEdge
	for i := range breaks {
		r := (&Graph{}).newRun(&Desc{})
		for _, b := range slices.Concat(breaks[i:], breaks[:i]) {
			r.brkKey("", b)
		}
		require.Len(t, r.res.Breaks, 1)
		got := r.res.Breaks[0]
		require.Equal(t, len(breaks), got.Paths)
		slices.SortFunc(got.Candidates, func(a, b ResEdge) int { return int(a.From) - int(b.From) })
		if want == nil {
			want = got.Candidates
		}
		require.Equal(t, want, got.Candidates)
	}
	require.Len(t, want, 2)
	require.Equal(t, uint32(5), want[0].From)
}
