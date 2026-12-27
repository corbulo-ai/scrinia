package store

import (
	"context"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
)

// storeFiles lists the project's pointer and blob files (its lease directory aside).
func storeFiles(t *testing.T, d Dir) []string {
	t.Helper()
	var out []string
	root := filepath.Join(d.Root, "p")
	require.NoError(t, filepath.WalkDir(root, func(path string, e os.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, path)
		if err != nil {
			return err
		}
		if e.IsDir() && rel == "lease" {
			return filepath.SkipDir
		}
		if !e.IsDir() {
			out = append(out, rel)
		}
		return nil
	}))
	sort.Strings(out)
	return out
}

// Two collections of one project at once (a run's post-publish sweep and the node disk eviction) both succeed
// and leave the store as one collection does: they run one after the other under the project's sweep lease, and
// together they remove exactly what one removes.
func TestGCOfOneProjectAtOnce(t *testing.T) {
	ctx := context.Background()
	ref, _ := writeGens(t, 6)
	want, err := ref.GC(ctx, "p", 2, 1<<40)
	require.NoError(t, err)
	for round := range 4 {
		t.Run(strconv.Itoa(round), func(t *testing.T) {
			d, _ := writeGens(t, 6)
			results := make([]GCResult, 2)
			errs := make([]error, 2)
			var wg sync.WaitGroup
			for i := range 2 {
				wg.Add(1)
				go func() {
					defer wg.Done()
					results[i], errs[i] = d.GC(ctx, "p", 2, 1<<40)
				}()
			}
			wg.Wait()
			require.NoError(t, errs[0])
			require.NoError(t, errs[1])
			require.Equal(t, storeFiles(t, ref), storeFiles(t, d), "the store is what one collection leaves")
			require.Equal(t, want.Pointers, results[0].Pointers+results[1].Pointers)
			require.Equal(t, want.Blobs, results[0].Blobs+results[1].Blobs)
			require.Equal(t, want.Bytes, results[0].Bytes+results[1].Bytes)
			require.Equal(t, []int{5, 6}, generations(t, d))
		})
	}
}

// A blob already gone when a collection removes it counts as removed (removed by hand, or by a collection of another
// process that did not take the sweep lease); a pointer is removed the same way.
func TestGCCountsAGoneBlobAsRemoved(t *testing.T) {
	ctx := context.Background()
	d, parts := writeGens(t, 3)
	gcBeforeDelete = func(a Addr) {
		if a == parts[1] {
			require.NoError(t, os.Remove(d.blobPath("p", a)))
		}
	}
	t.Cleanup(func() { gcBeforeDelete = nil })
	res, err := d.GC(ctx, "p", 1, 1<<40)
	require.NoError(t, err)
	require.Equal(t, []int{3}, generations(t, d))
	require.False(t, blobExists(d, parts[1]))
	require.False(t, blobExists(d, parts[2]))
	require.Equal(t, 2, res.Pointers)
}

// The sweep lease is held for the whole collection and by one collection at a time: while one holds it, the lease
// file's lock cannot be taken, and once released it can.
func TestSweepLeaseIsExclusive(t *testing.T) {
	d, _ := writeGens(t, 2)
	release, err := d.sweepLease(context.Background(), "p")
	require.NoError(t, err)
	f, err := os.Open(filepath.Join(d.leaseDir("p"), sweepLeaseName))
	require.NoError(t, err)
	defer func() { require.NoError(t, f.Close()) }()
	held, err := leaseHeld(f)
	require.NoError(t, err)
	require.True(t, held, "a second taker finds it held")
	require.NoError(t, release())
	held, err = leaseHeld(f)
	require.NoError(t, err)
	require.False(t, held, "released, it is free")
	require.NoError(t, unlockLease(f))
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = d.GC(ctx, "p", 1, 1<<40)
	require.ErrorIs(t, err, context.Canceled, "a collection whose context ended takes no lease")
}
