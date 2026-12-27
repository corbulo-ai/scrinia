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

// TestHeldAttrOracle: on every reader-langs fixture program, each node's returnOrigin, induction, region,
// regionFlags, predicate rows, noReturn, callableRole and opType, read through the rows held by block and op, the roles
// map and the type-key column, equal what the table scans they replaced read.
func TestHeldAttrOracle(t *testing.T) {
	t.Parallel()
	root := filepath.Join("testdata", "reader-langs")
	entries, err := os.ReadDir(root)
	require.NoError(t, err)
	var holding atomic.Int64
	t.Run("fixtures", func(t *testing.T) {
		for _, e := range entries {
			if !e.IsDir() {
				continue
			}
			dir := e.Name()
			t.Run(dir, func(t *testing.T) {
				t.Parallel()
				h := heldfixture.Hold(t, readDir(t, filepath.Join(root, dir)))
				mismatches, n := memgraph.HeldAttrMismatches(h.Graph)
				require.Empty(t, mismatches)
				holding.Add(int64(n))
			})
		}
	})
	require.Positive(t, holding.Load(), "some fixture node holds one of the attributes")
}
