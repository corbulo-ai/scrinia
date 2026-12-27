package memgraph_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
)

// TestTabulation_answersEachStartAsAlone (ORACLE): on every fixture program of the reader and of the network run,
// value-calls asked from every repository value in one tabulation answers each start what value-calls asked from it
// alone answers: a fact made by one start and reached by another follows the same object, read and entry.
// testdata/tabulation/unread-file.txt names the programs known to differ; each must still differ.
func TestTabulation_answersEachStartAsAlone(t *testing.T) {
	t.Parallel()
	lim, err := capacity.Effective(capacity.MinClaimBytes(), 1)
	require.NoError(t, err)
	var paths []string
	for _, dirs := range []string{"testdata", filepath.Join("testdata", "network")} {
		require.NoError(t, filepath.WalkDir(dirs, func(p string, _ os.DirEntry, err error) error {
			if strings.HasSuffix(p, ".txtar") {
				paths = append(paths, p)
			}
			return err
		}))
	}
	require.NotEmpty(t, paths)
	var total atomic.Int64
	t.Run("fixtures", func(t *testing.T) {
		for _, p := range paths {
			t.Run(filepath.ToSlash(strings.TrimSuffix(p, ".txtar")), func(t *testing.T) {
				t.Parallel()
				h, _ := heldfixture.HoldArchive(t, p)
				mismatches, rows, err := memgraph.TabulationMismatches(context.Background(), h.Graph, "value-calls", lim, t.TempDir())
				require.NoError(t, err)
				require.Empty(t, mismatches)
				total.Add(int64(rows))
			})
		}
	})
	require.Positive(t, total.Load())
	list, err := os.ReadFile(filepath.Join("testdata", "tabulation", "unread-file.txt"))
	require.NoError(t, err)
	unread := 0
	for line := range strings.Lines(string(list)) {
		if strings.HasPrefix(line, "#") {
			continue
		}
		unread++
		name, reader, _ := strings.Cut(strings.TrimSpace(line), " ")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			files := readDir(t, filepath.Join("testdata", "reader-langs", name))
			hold := heldfixture.Hold
			if reader == "jdk" {
				hold = heldfixture.HoldJava
			}
			mismatches, _, err := memgraph.TabulationMismatches(context.Background(), hold(t, files).Graph, "value-calls", lim, t.TempDir())
			require.NoError(t, err)
			require.NotEmpty(t, mismatches, "the tabulation states the unread file: remove %s with its fix", name)
		})
	}
	require.Positive(t, unread)
}
