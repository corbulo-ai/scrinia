package store

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// Two writers of one project: a run's sweep keeps another live writer's writes in flight,
// and publications racing for one generation number each get their own.
func TestConcurrentWriters(t *testing.T) {
	root := t.TempDir()
	a, b := Dir{Root: root}, Dir{Root: root}
	pa, err := a.OpenPins("p")
	require.NoError(t, err)
	a.Pins = pa
	f, err := a.tmp("p") // a write of a in flight
	require.NoError(t, err)
	require.NoError(t, f.Close())
	dead := filepath.Join(root, "p", "tmp", "writer-dead")
	require.NoError(t, os.MkdirAll(dead, 0o755)) // left by a killed writer (no lease)
	pb, err := b.OpenPins("p")
	require.NoError(t, err)
	b.Pins = pb
	require.NoError(t, b.Sweep("p"))
	_, err = os.Stat(f.Name())
	require.NoError(t, err, "a live writer's temporary file was swept")
	_, err = os.Stat(dead)
	require.ErrorIs(t, err, os.ErrNotExist, "a dead writer's directory was kept")

	const n = 20
	t.Run("publish", func(t *testing.T) {
		for w, d := range []Dir{a, b} {
			t.Run(fmt.Sprint(w), func(t *testing.T) {
				t.Parallel()
				for i := 0; i < n; i++ {
					_, err := d.Publish(context.Background(), Pointer{Project: "p", Repository: "r", Commit: fmt.Sprintf("c%d-%d", w, i), Manifest: fmt.Sprintf("m%d-%d", w, i)})
					require.NoError(t, err)
				}
			})
		}
	})
	ps, err := a.Pointers(context.Background(), "p", "r")
	require.NoError(t, err)
	require.Len(t, ps, 2*n, "a publication overwrote another")
	seen := map[string]bool{}
	for i, p := range ps {
		require.Equal(t, i+1, p.Generation)
		seen[p.Manifest] = true
	}
	require.Len(t, seen, 2*n)
	require.NoError(t, pa.Close())
	require.NoError(t, pb.Close())
}
