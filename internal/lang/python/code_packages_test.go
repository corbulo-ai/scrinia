package python

import (
	"io/fs"
	"strings"
	"testing"
	"testing/fstest"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/codeversion"
)

// edited is src with one function added to its first non-test file: a change of that package's code.
func edited(t *testing.T, src fs.FS) fs.FS {
	t.Helper()
	out := fstest.MapFS{}
	done := false
	names, err := fs.Glob(src, "*.go")
	require.NoError(t, err)
	require.NotEmpty(t, names)
	for _, n := range names {
		b, err := fs.ReadFile(src, n)
		require.NoError(t, err)
		if !done && !strings.HasSuffix(n, "_test.go") {
			done = true
			b = append(b, []byte("\nfunc editedForTheTest() int { return 1 }\n")...)
		}
		out[n] = &fstest.MapFile{Data: b}
	}
	return out
}

// A change of any package the language's units run, the kit it translates through included, moves the language's
// version, so its units are redone; before, the version held the language's own package alone and a kit change
// reused every unit the earlier kit translated.
func TestKitChangeMovesTheVersion(t *testing.T) {
	v, err := codeversion.OfPackages(codePackages...)
	require.NoError(t, err)
	kit := 0
	for i, p := range codePackages {
		changed := append([]codeversion.Package(nil), codePackages...)
		changed[i].Source = edited(t, p.Source)
		w, err := codeversion.OfPackages(changed...)
		require.NoError(t, err)
		require.NotEqual(t, v, w, "a change of %s moves the version", p.Path)
		if p.Path == "internal/kit/front" || p.Path == "internal/kit/lower" || p.Path == "internal/kit/ctree" {
			kit++
		}
	}
	require.Equal(t, 3, kit, "the kit's packages are in the version")
}
