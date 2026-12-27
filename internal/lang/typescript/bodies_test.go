package typescript

import (
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/txtar"

	fx "github.com/corbulo-ai/scrinia/internal/fixture"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
)

// bodyFixtureDir holds the TL1 fixtures of body translation: true answers written from the source.
const bodyFixtureDir = "testdata/bodies"

// bodyFixture is one body fixture with its translation.
type bodyFixture struct {
	name  string
	rows  []string
	files map[string]string
	want  map[string]string // callable name → its anchored answer lines
	tr    *langtest.Translated[counts]
}

var (
	bodyOnce     sync.Once
	bodyFixtures []bodyFixture
)

func loadBodyFixtures(t *testing.T) []bodyFixture {
	t.Helper()
	bodyOnce.Do(func() {
		l, err := New()
		require.NoError(t, err)
		names, err := filepath.Glob(filepath.Join(bodyFixtureDir, "*.txtar"))
		require.NoError(t, err)
		for _, name := range names {
			ar, err := txtar.ParseFile(name)
			require.NoError(t, err)
			fx := bodyFixture{name: filepath.Base(name), files: map[string]string{}, want: map[string]string{}}
			for _, line := range strings.Split(string(ar.Comment), "\n") {
				if rest, ok := strings.CutPrefix(line, "rows:"); ok {
					fx.rows = strings.Fields(rest)
				}
			}
			require.NotEmpty(t, fx.rows, "%s: no rows line", name)
			for _, f := range ar.Files {
				if rest, ok := strings.CutPrefix(f.Name, "want "); ok {
					fx.want[rest] = string(f.Data)
					continue
				}
				fx.files[f.Name] = string(f.Data)
			}
			fx.tr = langtest.Translate(t, l, fx.files, decodeCounts)
			bodyFixtures = append(bodyFixtures, fx)
		}
	})
	require.NotEmpty(t, bodyFixtures)
	return bodyFixtures
}

// TestBodyFixtures checks every body fixture's callables against their hand-written answers: assertions anchored at
// source spans (langtest.RowFacts); every stored body passed model.Validate when the harness read it
// back.
func TestBodyFixtures(t *testing.T) {
	for _, f := range loadBodyFixtures(t) {
		t.Run(f.name, func(t *testing.T) {
			require.Empty(t, f.tr.Errs)
			for name, want := range f.want {
				b, ok := f.tr.Bodies[name]
				if !ok {
					var have []string
					for k := range f.tr.Bodies {
						have = append(have, k)
					}
					sort.Strings(have)
					t.Fatalf("%s: no body %s (have %s)", f.name, name, strings.Join(have, ", "))
				}
				o := f.tr.Origin[name]
				facts, anchors, err := langtest.RowFacts(fx.NewSource([]byte(f.files[o.Path])), o.Start, b)
				require.NoError(t, err)
				require.Empty(t, fx.Check(strings.Split(want, "\n"), nil, facts, anchors), "%s: %s", f.name, name)
			}
		})
	}
}
