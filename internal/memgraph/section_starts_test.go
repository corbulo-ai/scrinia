package memgraph

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

// oneHopFromStarts is the result of a one-hop read from n starts (nodes 0..n-1), each reaching a node of its own
// (n..2n-1) and all of them one shared node (2n): a detector's operands of every field write, asked at once.
func oneHopFromStarts(n int) *Result {
	res := &Result{}
	for i := range n {
		res.Starts = append(res.Starts, uint32(i))
		res.Edges = append(res.Edges, ResEdge{From: uint32(i), To: uint32(n + i)}, ResEdge{From: uint32(i), To: uint32(2 * n)})
	}
	return res
}

func startOfFirst(n int) func(uint32) (int, bool) {
	return func(v uint32) (int, bool) { return int(v), int(v) < n }
}

// TestStartTags: every node carries exactly the starts that reach it, ascending.
func TestStartTags(t *testing.T) {
	t.Parallel()
	tags := startTags(oneHopFromStarts(3), startOfFirst(3))
	require.Equal(t, map[uint32][]int{0: {0}, 1: {1}, 2: {2}, 3: {0}, 4: {1}, 5: {2}, 6: {0, 1, 2}}, tags)
	chain := &Result{Starts: []uint32{0, 1}, Edges: []ResEdge{{From: 0, To: 1}, {From: 1, To: 2}, {From: 2, To: 1}}}
	require.Equal(t, map[uint32][]int{0: {0}, 1: {0, 1}, 2: {0, 1}}, startTags(chain, startOfFirst(2)))
}

// TestStartTags_linearInStarts: the bytes the tags take grow with the (node, start) pairs reached, not with nodes
// times starts. A bit set of every start per node held, on a large project's operand reads from every field write, tens
// of gigabytes in the graph service's detector run, which was killed for memory (2026-12-10). Bound: 2.5x per
// doubling of the starts (the growth matrix's bound).
func TestStartTags_linearInStarts(t *testing.T) {
	alloc := func(n int) uint64 {
		res := oneHopFromStarts(n)
		var before, after runtime.MemStats
		runtime.GC()
		runtime.ReadMemStats(&before)
		tags := startTags(res, startOfFirst(n))
		runtime.ReadMemStats(&after)
		require.Len(t, tags[uint32(2*n)], n)
		return after.TotalAlloc - before.TotalAlloc
	}
	small, large := alloc(20000), alloc(40000)
	t.Logf("bytes allocated: %d from 20000 starts, %d from 40000", small, large)
	require.LessOrEqual(t, float64(large), 2.5*float64(small), "doubling the starts took the tags from %d to %d bytes", small, large)
}

// convergingStarts is the result of an answer from n starts (nodes 0..n-1) that all reach one chain of m nodes
// (n..n+m-1): origins asked of n values that share their sources, every chain node reached from every start.
func convergingStarts(n, m int) *Result {
	res := &Result{}
	for i := range n {
		res.Starts = append(res.Starts, uint32(i))
		res.Edges = append(res.Edges, ResEdge{From: uint32(i), To: uint32(n)})
	}
	for j := range m - 1 {
		res.Edges = append(res.Edges, ResEdge{From: uint32(n + j), To: uint32(n + j + 1)})
	}
	return res
}

// TestStartTags_holdsOnlyTheTags: tagging takes the bytes of the tags it states (one int per (node, start) pair,
// with their slices' growth), and no second set of the pairs beside them. A set of every pair reached held three
// times the tags: on the large project's exposure/secret-to-log origins (every argument of a log call asked at
// once) the tagging held 2.1 GB of a 3.6 GB answer.
func TestStartTags_holdsOnlyTheTags(t *testing.T) {
	const n, m = 200, 500
	res := convergingStarts(n, m)
	var before, after runtime.MemStats
	runtime.GC()
	runtime.ReadMemStats(&before)
	tags := startTags(res, startOfFirst(n))
	runtime.ReadMemStats(&after)
	require.Len(t, tags[uint32(n+m-1)], n)
	pairs := n + n*m
	perPair := float64(after.TotalAlloc-before.TotalAlloc) / float64(pairs)
	t.Logf("%d pairs, %.1f bytes allocated per pair", pairs, perPair)
	require.LessOrEqual(t, perPair, 24.0, "bytes allocated per (node, start) pair")
}
