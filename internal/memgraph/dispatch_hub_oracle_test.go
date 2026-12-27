package memgraph_test

import (
	"os"
	"path/filepath"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
)

// TestDispatchHubs_rowsAsHeld (ORACLE): on every reader-langs fixture program and the dispatch-hubs programs (each
// binding rule the held rows had: extracted results, elements of a variadic or rest parameter, spread arguments), the
// FamArg and FamRet rows a reader steps at each node through a dispatch node's hub, forward and reverse, are the rows
// held per site and candidate before the hubs (export_test.go heldDispatchRows): the same rows with the same site, kind, completeness, reason,
// decision and Aux, none missing and none more.
func TestDispatchHubs_rowsAsHeld(t *testing.T) {
	t.Parallel()
	root := filepath.Join("testdata", "reader-langs")
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	var total, fixtures atomic.Int64
	t.Run("fixtures", func(t *testing.T) {
		for _, e := range entries {
			dir := e.Name()
			if !e.IsDir() {
				continue
			}
			files := readDir(t, filepath.Join(root, dir))
			t.Run(dir, func(t *testing.T) {
				t.Parallel()
				h := heldfixture.Hold(t, files)
				mismatches, rows := memgraph.DispatchRowMismatches(h.Graph)
				require.Empty(t, mismatches)
				total.Add(int64(rows))
				if rows > 0 {
					fixtures.Add(1)
				}
			})
		}
	})
	t.Run("shapes", func(t *testing.T) {
		paths, err := filepath.Glob(filepath.Join("testdata", "dispatch-hubs", "*.txtar"))
		require.NoError(t, err)
		require.NotEmpty(t, paths)
		for _, p := range paths {
			t.Run(filepath.Base(p), func(t *testing.T) {
				t.Parallel()
				h, _ := heldfixture.HoldArchive(t, p)
				mismatches, rows := memgraph.DispatchRowMismatches(h.Graph)
				require.Empty(t, mismatches)
				require.Positive(t, rows, "the program dispatches")
				total.Add(int64(rows))
				fixtures.Add(1)
			})
		}
	})
	t.Logf("%d dispatch rows on %d fixtures", total.Load(), fixtures.Load())
	require.Positive(t, total.Load(), "some fixture dispatches")
}
