package memgraph

import (
	"context"
	"errors"
	"os"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

func relationLimits(t *testing.T, width int) *capacity.Limits {
	t.Helper()
	lim, err := capacity.Effective(capacity.MinClaimBytes(), width)
	require.NoError(t, err)
	return lim
}

// rowsOfStart are a start's fake answer: three rows derived from it alone.
func rowsOfStart(_ context.Context, s uint32) ([]RelationRow, error) {
	return []RelationRow{{Start: s, Node: s * 3, Text: "end"}, {Start: s, Node: s*3 + 1, Text: "end"},
		{Start: s, Break: true, Node: s, Text: "open_dispatch"}}, nil
}

// collect reads every row of rr.
func collect(t *testing.T, rr *RelationRows) []RelationRow {
	t.Helper()
	var out []RelationRow
	require.NoError(t, rr.Each(func(r RelationRow) error { out = append(out, r); return nil }))
	return out
}

// The relation runner's rows do not depend on width or on the run budget (spilled runs merged k-way), and a spilled
// relation leaves no run file after Close.
func TestRelationOf_widthAndSpillInvariant(t *testing.T) {
	starts := make([]uint32, 200)
	for i := range starts {
		starts[i] = uint32(len(starts) - i)
	}
	dir := t.TempDir()
	one, err := relationOf(context.Background(), relationLimits(t, 1), starts, RelationConfig{Scratch: dir}, rowsOfStart)
	require.NoError(t, err)
	want := collect(t, one)
	require.Len(t, want, 600)
	for i := 1; i < len(want); i++ {
		require.Negative(t, compareRows(want[i-1], want[i]), "rows in row order")
	}
	wide, err := relationOf(context.Background(), relationLimits(t, 8), starts, RelationConfig{Scratch: dir, RunBytes: 100}, rowsOfStart)
	require.NoError(t, err)
	require.Positive(t, wide.SpillBytes)
	require.Greater(t, len(wide.runs), 1, "several runs merged")
	require.Equal(t, want, collect(t, wide))
	require.NoError(t, wide.Close())
	left, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, left, "Close removes the spilled runs")
}

// A cancelled relation stops and returns the context's error, leaving no run file.
func TestRelationOf_cancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	dir := t.TempDir()
	var asked atomic.Int64
	starts := make([]uint32, 1000)
	for i := range starts {
		starts[i] = uint32(i)
	}
	_, err := relationOf(ctx, relationLimits(t, 8), starts, RelationConfig{Scratch: dir, RunBytes: 1},
		func(ctx context.Context, s uint32) ([]RelationRow, error) {
			if asked.Add(1) == 10 {
				cancel()
			}
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			return rowsOfStart(ctx, s)
		})
	require.ErrorIs(t, err, context.Canceled)
	require.Less(t, asked.Load(), int64(len(starts)), "the fan-out stops after the cancellation")
	left, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, left, "a failed relation removes its runs")
}

// A start whose answer panics fails the relation with the recovered panic, never the process, and leaves no run file.
func TestRelationOf_panic(t *testing.T) {
	dir := t.TempDir()
	starts := []uint32{1, 2, 3, 4, 5, 6, 7, 8}
	_, err := relationOf(context.Background(), relationLimits(t, 4), starts, RelationConfig{Scratch: dir, RunBytes: 1},
		func(ctx context.Context, s uint32) ([]RelationRow, error) {
			if s == 5 {
				panic("a broken start")
			}
			return rowsOfStart(ctx, s)
		})
	var pe *capacity.PanicError
	require.True(t, errors.As(err, &pe), "the panic is the relation's error: %v", err)
	left, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.Empty(t, left, "a failed relation removes its runs")
}
