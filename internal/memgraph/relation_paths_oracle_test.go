package memgraph_test

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/txtar"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
)

// networkFixtures are the programs the network run is graded on (e2e testdata/network) and the reader-langs programs
// sending requests, by name.
func networkFixtures(t *testing.T) map[string]map[string]string {
	t.Helper()
	out := map[string]map[string]string{}
	paths, err := filepath.Glob(filepath.Join("testdata", "network", "*.txtar"))
	require.NoError(t, err)
	require.NotEmpty(t, paths)
	for _, p := range paths {
		ar, err := txtar.ParseFile(p)
		require.NoError(t, err)
		files := map[string]string{}
		for _, f := range ar.Files {
			files[f.Name] = string(f.Data)
		}
		out[strings.TrimSuffix(filepath.Base(p), ".txtar")] = files
	}
	root := filepath.Join("testdata", "reader-langs")
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	for _, e := range entries {
		if dir := e.Name(); e.IsDir() && (strings.HasPrefix(dir, "payload-http-") || strings.HasPrefix(dir, "http-builder-")) {
			out[dir] = readDir(t, filepath.Join(root, dir))
		}
	}
	return out
}

// TestRelationPaths_equalAnswerPaths (ORACLE): on every network fixture, endpoint-origins asked from every repository
// value as one relation for its paths (width 8, every row spilled, starts reversed) reads back, per start, the ends and
// the paths with their entered-site lists that the start's own answer gives (ansEnds), with and without the stop at a
// call making a request.
func TestRelationPaths_equalAnswerPaths(t *testing.T) {
	t.Parallel()
	lim, err := capacity.Effective(capacity.MinClaimBytes(), 8)
	require.NoError(t, err)
	var total atomic.Int64
	t.Run("fixtures", func(t *testing.T) {
		for name, files := range networkFixtures(t) {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				h := heldfixture.Hold(t, files)
				for _, stop := range []bool{false, true} {
					mismatches, rows, err := memgraph.RelationPathMismatches(context.Background(), h.Graph, "endpoint-origins", stop, lim, t.TempDir())
					require.NoError(t, err)
					require.Empty(t, mismatches)
					total.Add(int64(rows))
				}
			})
		}
	})
	require.Positive(t, total.Load())
}

// TestRelationAnswers_equalAnswers: on every network fixture, endpoint-parts and origins asked
// from every repository value as one relation for its answers (width 8, every row spilled, starts reversed) read back,
// per start, the nodes, edges, crossings, ends and breaks the start's own answer gives.
func TestRelationAnswers_equalAnswers(t *testing.T) {
	t.Parallel()
	lim, err := capacity.Effective(capacity.MinClaimBytes(), 8)
	require.NoError(t, err)
	var total atomic.Int64
	t.Run("fixtures", func(t *testing.T) {
		for name, files := range networkFixtures(t) {
			t.Run(name, func(t *testing.T) {
				t.Parallel()
				h := heldfixture.Hold(t, files)
				for _, q := range []string{"endpoint-parts", "origins"} {
					mismatches, rows, err := memgraph.RelationAnswerMismatches(context.Background(), h.Graph, q, lim, t.TempDir())
					require.NoError(t, err)
					require.Empty(t, mismatches, q)
					total.Add(int64(rows))
				}
			})
		}
	})
	require.Positive(t, total.Load())
}
