package rust

import (
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/txtar"

	fx "github.com/corbulo-ai/scrinia/internal/fixture"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
)

// TestBodyFixtures checks every body fixture (testdata/bodies) against its hand-written answers: facts anchored at
// source spans (langtest.RowFacts), with subset semantics; every stored body passed model.Validate
// when the harness read it back. "want <callable>" names a callable by its name in the unit.
func TestBodyFixtures(t *testing.T) {
	t.Parallel()
	names, err := filepath.Glob("testdata/bodies/*.txtar")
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
				if rest, ok := strings.CutPrefix(f.Name, "want "); ok {
					want[rest] = string(f.Data)
					continue
				}
				files[f.Name] = string(f.Data)
			}
			require.NotEmpty(t, want)
			tr := langtest.Translate(t, l, files, viewRecord)
			require.Empty(t, tr.Errs)
			for callable, w := range want {
				b, ok := tr.Bodies[callable]
				if !ok {
					var have []string
					for k := range tr.Bodies {
						have = append(have, k)
					}
					sort.Strings(have)
					t.Fatalf("no body %s (have %s)", callable, strings.Join(have, ", "))
				}
				o := tr.Origin[callable]
				facts, anchors, err := langtest.RowFacts(fx.NewSource([]byte(files[o.Path])), o.Start, b)
				require.NoError(t, err)
				require.Empty(t, fx.Check(strings.Split(strings.TrimSpace(w), "\n"), nil, facts, anchors), "%s", callable)
			}
		})
	}
}
