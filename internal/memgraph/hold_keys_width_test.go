package memgraph_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
)

// TestHoldKeysWidthIdentical: the load names its callables and declarations in ranges at the run's width, and holds
// at every width what one pass in order holds: the same identity keys, file classes, declaration places, field names
// and memberOf rows in the same order. The fixture has methods, a struct and its fields, an external callee
// (sync.Mutex.Lock) and more nodes than the narrower widths' ranges.
func TestHoldKeysWidthIdentical(t *testing.T) {
	t.Parallel()
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "held", "per-source.txtar"))
	want := memgraph.HeldKeysText(h.Graph)
	require.Contains(t, want, "memberOf", "control: the fixture holds memberOf rows")
	require.Contains(t, want, "field ", "control: the fixture holds field names")
	for _, width := range []int{1, 3, 16} {
		gr, err := memgraph.Reload(context.Background(), h.Graph, width)
		require.NoError(t, err)
		require.Equal(t, want, memgraph.HeldKeysText(gr), "width %d", width)
	}
}
