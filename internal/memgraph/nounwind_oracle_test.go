package memgraph_test

import (
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
)

// TestNoUnwindOracle (ORACLE): on every reader-langs fixture program of the recover, library callback, spawn and async
// shapes, the callees no call
// lets unwind, read from derive across's stored NoUnwind rows, equal what was computed at load from the library rows
// and the operand uses before the rows were stored. time.AfterFunc's function (recover-callback-go) is one such callee.
func TestNoUnwindOracle(t *testing.T) {
	t.Parallel()
	total := 0
	root := filepath.Join("testdata", "reader-langs")
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	for _, e := range entries {
		dir := e.Name()
		if !e.IsDir() || !slices.ContainsFunc([]string{"recover-", "libcb-", "spawn-helper-", "callbacks", "async"}, func(p string) bool {
			return strings.Contains(dir, p)
		}) {
			continue
		}
		t.Run(dir, func(t *testing.T) {
			h := heldfixture.Hold(t, readDir(t, filepath.Join(root, dir)))
			mismatches, nonEmpty := memgraph.NotUnwindingMismatches(h.Graph)
			require.Empty(t, mismatches)
			total += nonEmpty
		})
	}
	require.Positive(t, total, "some fixture has a callee no call lets unwind")
}

// readDir is the files under root by their slash paths relative to it.
func readDir(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	require.NoError(t, filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		out[filepath.ToSlash(rel)] = string(b)
		return err
	}))
	return out
}
