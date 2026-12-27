package capacity

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// Store blobs read onto the heap hold claim bytes: a fan-out started while they are held admits its units against
// what they leave of its step's budget (a unit costing more than that runs alone, the rest wait), and a holding
// placed beside them spills its arrays. Not parallel: it holds the process's heap-read charge.
func TestHeapHeld_leavesBudgetsTheRest(t *testing.T) {
	l := limits(t, MinClaimBytes()+64<<20, 2)
	budget := l.Value(ResolveMemory)
	require.Equal(t, budget, config(l, ResolveMemory, "test").Weight, "nothing held: the whole budget")
	c := NewClaim(l)
	held := budget/2 + 1
	require.NoError(t, HoldHeap(held))
	require.Equal(t, budget-held, config(l, ResolveMemory, "test").Weight, "the heap-read blobs' bytes are off the budget")
	var over []int
	err := DAG(context.Background(), l, ResolveMemory, "test", []Unit{{Name: "a", Cost: budget / 2}}, [][]int{nil},
		func(i int, cost, budget int64) { over = append(over, i) }, func(context.Context, int, Memory) error { return nil })
	require.NoError(t, err)
	require.Equal(t, []int{0}, over, "a unit that fit the step's budget costs more than what the blobs leave: it runs alone")
	require.Positive(t, c.Budget())
	p, err := c.Place("g", c.Budget(), 1<<10)
	require.NoError(t, err)
	require.True(t, p.Spill, "a holding that fits the claim alone spills beside the heap-read blobs")
	require.NoError(t, c.Release("g"))
	require.NoError(t, HoldHeap(budget))
	require.Equal(t, int64(1), config(l, ResolveMemory, "test").Weight, "blobs above the budget leave one byte: every unit runs alone")
	require.NoError(t, ReleaseHeap(budget))
	require.NoError(t, ReleaseHeap(held))
	require.Error(t, ReleaseHeap(1), "nothing more is held")
	require.Error(t, HoldHeap(0))
	require.GreaterOrEqual(t, HeapHeldPeak(), budget+held)
	require.Equal(t, budget, config(l, ResolveMemory, "test").Weight, "released: the budget is whole again")
}
