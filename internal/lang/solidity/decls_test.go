package solidity

import (
	"bytes"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/txtar"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// TestDeclFixtures compares each declaration fixture's stored fragments (testdata/decls), printed in the translate
// notation, with its hand-written answer ("want decls <file>"); answers are written from the source and the Solidity
// documentation, every layout, linearisation and getter checked with solc (each fixture's why says which version).
func TestDeclFixtures(t *testing.T) {
	t.Parallel()
	names, err := filepath.Glob("testdata/decls/*.txtar")
	require.NoError(t, err)
	require.NotEmpty(t, names)
	l := sharedLanguage(t)
	for _, name := range names {
		t.Run(filepath.Base(name), func(t *testing.T) {
			t.Parallel()
			ar, err := txtar.ParseFile(name)
			require.NoError(t, err)
			files, want := map[string]string{}, map[string]string{}
			for _, f := range ar.Files {
				if rest, ok := strings.CutPrefix(f.Name, "want decls "); ok {
					want[rest] = string(f.Data)
					continue
				}
				files[f.Name] = string(f.Data)
			}
			require.NotEmpty(t, want)
			tr := langtest.Translate(t, l, files, viewRecord)
			require.Empty(t, tr.Errs)
			for path, w := range want {
				f, ok := tr.Files[path]
				require.True(t, ok, "no stored fragment for %s", path)
				var buf bytes.Buffer
				require.NoError(t, translate.PrintFile(&buf, f))
				require.Equal(t, w, buf.String(), "%s: decls %s", filepath.Base(name), path)
			}
		})
	}
}
