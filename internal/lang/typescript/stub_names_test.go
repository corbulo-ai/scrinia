package typescript

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang/typescript/stubs"
)

// TestArtifactReadsUnderAnotherLayout: a stub record is read by the names its artifact records, not by this build's
// layout. Under names whose FileFragment has no LineStarts column (as a build before that column wrote it)
// every fragment, surface and declaration of every package still loads, and that column reads empty.
func TestArtifactReadsUnderAnotherLayout(t *testing.T) {
	a, err := stubs.Load()
	require.NoError(t, err)
	require.NotEmpty(t, a.Header.Names, "the artifact records the names its records are written in")
	names := []byte(strings.Replace(a.Header.Names, "\nc LineStarts 4\n", "\nc LineStartsGone 4\n", 1))
	require.NotEqual(t, a.Header.Names, string(names))
	lines := 0
	for _, p := range a.Header.Packages {
		_, data, ok := a.Package(p.Name)
		require.True(t, ok)
		own, err := stubFragments(data, []byte(a.Header.Names))
		require.NoError(t, err, p.Name)
		for _, f := range own {
			lines += len(f.LineStarts)
		}
		frags, err := stubFragments(data, names)
		require.NoError(t, err, p.Name)
		require.Len(t, frags, len(own))
		for _, f := range frags {
			require.Empty(t, f.LineStarts, "%s: a column the names do not state reads empty", p.Name)
		}
		_, err = indexRecord(data, names)
		require.NoError(t, err, p.Name)
		_, err = decodeStubSurfaces(data, names)
		require.NoError(t, err, p.Name)
	}
	require.Positive(t, lines, "read by the artifact's own names, the column holds what was written")
}
