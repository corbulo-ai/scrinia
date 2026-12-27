package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestWiringRootsDeepChain: a chain of a million routers, each mounted under the one before it, walks without
// recursion and every item's one root is the chain's first router, Exact. Control: a router mounted under
// itself folds to itself and is marked a cycle.
func TestWiringRootsDeepChain(t *testing.T) {
	t.Parallel()
	const n = 1 << 20
	on := make([][]uint32, n)
	onC := make([]model.Completeness, n)
	onR := make([]model.Reason, n)
	onK := make([]string, n)
	mounts := make([][]uint32, n)
	served := make([]uint8, n)
	maker := make([]bool, n)
	nowhere := make([]model.Completeness, n)
	nowhereR := make([]model.Reason, n)
	nowhereK := make([]string, n)
	for i := range n {
		maker[i], nowhere[i] = true, model.CompletenessExact
		if i > 0 {
			mounts[i] = []uint32{uint32(i - 1)}
		}
	}
	roots := (&Graph{}).wiringRoots(n, 0, on, onC, onR, onK, mounts, served, maker, nowhere, nowhereR, nowhereK)
	for i, rt := range roots {
		require.Equal(t, []uint32{0}, rt.to, "item %d", i)
		require.Equal(t, model.CompletenessExact, rt.compl, "item %d", i)
		require.Zero(t, rt.cycle, "item %d", i)
	}

	self := (&Graph{}).wiringRoots(1, 0, [][]uint32{nil}, []model.Completeness{model.CompletenessInvalid}, []model.Reason{0}, []string{""},
		[][]uint32{{0}}, []uint8{0}, []bool{true}, []model.Completeness{model.CompletenessExact}, []model.Reason{0}, []string{""})
	require.Equal(t, []uint32{0}, self[0].to)
	require.Equal(t, uint8(1), self[0].cycle)
}
