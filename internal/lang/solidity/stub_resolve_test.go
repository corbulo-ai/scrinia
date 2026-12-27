package solidity

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestStubArtifactOfAnotherLayoutLoads: the stub artifact's header blobs are read by the names it records, not by this
// build's layout. Under names whose header record has no Pragmas.Line column (as a build before that column
// wrote it) every package's headers still decode, and that column reads empty (zero lines); under the artifact's own
// names it holds what was written. Before, the loader refused any artifact of another shape, layout or format.
func TestStubArtifactOfAnotherLayoutLoads(t *testing.T) {
	a, err := stubArtifact()
	require.NoError(t, err)
	require.NotEmpty(t, a.Header.Names, "the artifact records the names its blobs are written in")
	names := []byte(strings.Replace(a.Header.Names, "\nc Pragmas.Line 4\n", "\nc Pragmas.LineGone 4\n", 1))
	require.NotEqual(t, a.Header.Names, string(names))
	lines := 0
	for _, p := range a.Header.Packages {
		own, err := decodeStubRecord(a.Data(&p), []byte(a.Header.Names))
		require.NoError(t, err, p.Name)
		for _, h := range own {
			for _, pr := range h.Pragmas {
				lines += int(pr.Line)
			}
		}
		other, err := decodeStubRecord(a.Data(&p), names)
		require.NoError(t, err, p.Name)
		require.Len(t, other, len(own))
		for unit, h := range other {
			require.Len(t, h.Pragmas, len(own[unit].Pragmas), unit)
			for _, pr := range h.Pragmas {
				require.Zero(t, pr.Line, "%s: a column the names do not state reads empty", unit)
			}
		}
	}
	require.Positive(t, lines, "read by the artifact's own names, the column holds what was written")
}
