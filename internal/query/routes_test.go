package query

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestRouteLengthOverFrames: a route's length is the sum over the frames it leaves on its way. Each frame's own count
// fits its number here; where their sum does not, the route is not told, and Len, Why and Edges say so alike.
func TestRouteLengthOverFrames(t *testing.T) {
	t.Parallel()
	// a start's frame of outer steps, a function entered from its last state, and inner steps in there
	routes := func(outer, inner int64) *Routes {
		return &Routes{
			States: []RouteStep{
				{Prev: NoRoute, Edge: NoRoute, Root: 0, Exit: NoRoute, Push: NoRoute},
				{Prev: 0, Edge: 0, Root: 0, Exit: NoRoute, Push: NoRoute, Steps: outer},
				{Prev: 1, Edge: 1, Root: 2, Exit: NoRoute, Push: NoRoute},
				{Prev: 2, Edge: 2, Root: 2, Exit: NoRoute, Push: NoRoute, Steps: inner},
			},
			Ends: map[string]uint32{"end": 3, "entry": 2},
		}
	}
	for _, c := range []struct {
		name         string
		outer, inner int64
		n            int
		why          Untold
	}{
		{name: "one step each", outer: 1, inner: 1, n: 3},
		{name: "the longest a number counts", outer: math.MaxInt64 - 2, inner: 1, n: math.MaxInt64},
		{name: "one more: the entry's edge leaves the range", outer: math.MaxInt64, inner: 0, why: UntoldLength},
		{name: "two frames each just below the limit", outer: math.MaxInt64 - 1, inner: math.MaxInt64 - 1, why: UntoldLength},
	} {
		r := routes(c.outer, c.inner)
		n, ok := r.Len("end")
		require.Equal(t, c.why == 0, ok, c.name)
		require.Equal(t, c.n, n, c.name)
		require.Equal(t, c.why, r.Why("end"), c.name)
		if c.why != 0 {
			require.Empty(t, r.Edges("end", 0, 10), c.name)
		}
	}
	// a row of the same answer whose own route is short enough stays told
	r := routes(math.MaxInt64-1, math.MaxInt64-1)
	n, ok := r.Len("entry")
	require.True(t, ok)
	require.Equal(t, math.MaxInt64, n)
	require.Zero(t, r.Why("entry"))
}

// TestStopOf: a break is found in the answer that kept its routes by what it states, not by its place in the list, and
// not by the number of paths it counts, which the question that made no routes may count otherwise. One the answer has
// not is at no state, and so is one whose route is not told, whatever breaks stand beside it.
func TestStopOf(t *testing.T) {
	t.Parallel()
	open := func(at, detail, candidate string, paths int) Break {
		b := Break{At: at, Kind: "open_dispatch", Reason: "OpenDispatch", Detail: detail, Paths: paths, Far: FarCandidates, FarKey: at}
		if candidate != "" {
			b.Candidates = []Edge{{From: at, To: candidate, Handle: candidate}}
		}
		return b
	}
	breaks := []Break{open("a", "one", "f", 1), open("a", "one", "g", 7), open("a", "two", "", 1), open("b", "one", "f", 1), open("c", "one", "", 1), open("d", "one", "", 1)}
	s := &Section{Breaks: breaks, Routes: &Routes{
		States: []RouteStep{{Prev: NoRoute, Edge: NoRoute}, {Edge: 0, Steps: 1}, {Edge: 1, Steps: 1}, {Edge: 2, Steps: 1}, {Edge: 3, Steps: 1}, {Edge: 4, Untold: UntoldSeveralCallers}},
		Stops:  []uint32{0, 1, 2, 3, 5, NoRoute},
	}}
	Order(s)
	for i, b := range []Break{open("a", "one", "f", 4), open("a", "one", "g", 2), open("a", "two", "", 9), open("b", "one", "f", 1)} {
		require.Equal(t, uint32(i), s.StopOf(b), "%+v", b)
	}
	for _, b := range []Break{open("c", "one", "", 1), open("d", "one", "", 1), open("a", "one", "", 1), open("a", "one", "h", 1), open("a", "three", "f", 1), open("b", "one", "g", 1), open("e", "one", "f", 1)} {
		require.Equal(t, uint32(NoRoute), s.StopOf(b), "%+v", b)
	}
	require.Equal(t, uint32(NoRoute), (&Section{Breaks: breaks}).StopOf(breaks[0]), "an answer that kept no routes")
}
