package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
)

// TestReachCodeIsTheCodeItRuns: the records the held graph computes (reach, below, wiring, network, sync,
// similarity) are named by the code they run (codePackages: this package and every package of this module it
// imports but the stored format, the runtime and the catalogue), so a change to the link or derive
// code a record is computed through names another record, and a change to model or store names none.
func TestReachCodeIsTheCodeItRuns(t *testing.T) {
	t.Parallel()
	v, err := codeversion.OfPackages(codePackages...)
	require.NoError(t, err)
	require.Equal(t, v, ReachCode())
	require.Equal(t, v, BelowCode())
	require.Equal(t, v, SyncCode())
	require.Equal(t, v, WiringCode())
	own, err := codeversion.Of(ownSource)
	require.NoError(t, err)
	require.NotEqual(t, own, v, "the version holds more than this package's own sources")
	paths := map[string]bool{}
	for _, p := range codePackages {
		paths[p.Path] = true
	}
	for _, p := range []string{"internal/memgraph", "internal/link", "internal/derive", "internal/query"} {
		require.True(t, paths[p], "the records' code includes %s", p)
	}
	require.False(t, paths["internal/model"] || paths["internal/store"], "the stored format names no record")
}
