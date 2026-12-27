package store

import (
	"context"
	"os"
	"path/filepath"
	"strconv"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// publishedAt is when generation n of repository r was published: its pointer file's time.
func publishedAt(t *testing.T, d Dir, n int) time.Time {
	t.Helper()
	info, err := os.Stat(filepath.Join(d.genDir("p", "r"), strconv.Itoa(n)+".ptr"))
	require.NoError(t, err)
	return info.ModTime()
}

// An unrecorded generation (its run ended between publishing and recording it) is reclaimed only when no run
// can still be recording it: no live writer lease, no reader holding it, and published before the earliest index run
// still in flight started. A run mid-publish (its generation published after the run started, the run not yet
// recording) keeps it. A reclaimed generation's blobs go at the next collection.
func TestReclaimGeneration(t *testing.T) {
	ctx := context.Background()
	t.Run("reclaimed when no run can be recording it", func(t *testing.T) {
		d, parts := writeGens(t, 3)
		r, err := d.ReclaimGeneration(ctx, "p", "r", 2, time.Time{})
		require.NoError(t, err)
		require.True(t, r.Reclaimed, r.Kept)
		require.Equal(t, []int{1, 3}, generations(t, d))
		_, err = d.GC(ctx, "p", 3, 1<<40)
		require.NoError(t, err)
		require.False(t, blobExists(d, parts[2]), "the next collection sweeps its blobs")
		require.True(t, blobExists(d, parts[1]))
	})
	t.Run("reclaimed when published before every run in flight started", func(t *testing.T) {
		d, _ := writeGens(t, 2)
		r, err := d.ReclaimGeneration(ctx, "p", "r", 2, publishedAt(t, d, 2).Add(time.Second))
		require.NoError(t, err)
		require.True(t, r.Reclaimed, r.Kept)
	})
	t.Run("kept while a run in flight started before it was published (the run mid-publish)", func(t *testing.T) {
		d, _ := writeGens(t, 2) // generation 2 published by a run that started a second before, not yet recorded
		r, err := d.ReclaimGeneration(ctx, "p", "r", 2, publishedAt(t, d, 2).Add(-time.Second))
		require.NoError(t, err)
		require.False(t, r.Reclaimed)
		require.Contains(t, r.Kept, "after the earliest index run of the project still in flight started")
		require.Equal(t, []int{1, 2}, generations(t, d))
	})
	t.Run("kept while a writer lease is live", func(t *testing.T) {
		d, _ := writeGens(t, 2)
		pins, err := d.OpenPins("p")
		require.NoError(t, err)
		r, err := d.ReclaimGeneration(ctx, "p", "r", 2, time.Time{})
		require.NoError(t, err)
		require.False(t, r.Reclaimed)
		require.Contains(t, r.Kept, "writer leases of the project are live")
		require.NoError(t, pins.Close())
		r, err = d.ReclaimGeneration(ctx, "p", "r", 2, time.Time{})
		require.NoError(t, err)
		require.True(t, r.Reclaimed, "the writer's lease released: nothing can be recording it")
	})
	t.Run("kept while a reader holds it", func(t *testing.T) {
		d, _ := writeGens(t, 2)
		_, lease, err := d.LeaseGeneration(ctx, "p", "r", 2)
		require.NoError(t, err)
		defer func() { require.NoError(t, lease.Close()) }()
		r, err := d.ReclaimGeneration(ctx, "p", "r", 2, time.Time{})
		require.NoError(t, err)
		require.False(t, r.Reclaimed)
		require.Equal(t, "a reader lease holds it", r.Kept)
	})
	t.Run("one already gone is nothing", func(t *testing.T) {
		d, _ := writeGens(t, 1)
		r, err := d.ReclaimGeneration(ctx, "p", "r", 7, time.Time{})
		require.NoError(t, err)
		require.False(t, r.Reclaimed)
	})
}
