package golang

import (
	"bytes"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/txtar"

	fx "github.com/corbulo-ai/scrinia/internal/fixture"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// fixture is one construct-row fixture: the rows and ledger rows it carries, the source, and the expected
// translation of named callables, files' declarations and the unit.
type fixture struct {
	name   string
	rows   []string
	ledger []string
	files  map[string]string
	want   map[string]string // "f", "T.M", "f.func1", "init:p.go", "decls p.go", "unit"
}

func readFixture(t *testing.T, path string) fixture {
	t.Helper()
	ar, err := txtar.ParseFile(path)
	require.NoError(t, err)
	out := fixture{name: filepath.Base(path), files: map[string]string{"go.mod": "module p\n\ngo 1.25\n"}, want: map[string]string{}}
	for _, line := range strings.Split(string(ar.Comment), "\n") {
		if rest, ok := strings.CutPrefix(line, "rows:"); ok {
			out.rows = strings.Fields(rest)
		}
		if rest, ok := strings.CutPrefix(line, "ledger:"); ok {
			out.ledger = strings.Fields(rest)
		}
	}
	require.NotEmpty(t, out.rows, "%s: no rows line", path)
	for _, f := range ar.Files {
		if rest, ok := strings.CutPrefix(f.Name, "want "); ok {
			out.want[rest] = string(f.Data)
			continue
		}
		out.files[f.Name] = string(f.Data)
	}
	return out
}

func render(t *testing.T, tr *translated, what string) string {
	t.Helper()
	var buf bytes.Buffer
	switch {
	case what == "unit":
		require.Len(t, tr.units, 1)
		require.NoError(t, translate.PrintUnit(&buf, tr.units[0]))
	case strings.HasPrefix(what, "decls "):
		f, ok := tr.files[strings.TrimPrefix(what, "decls ")]
		require.True(t, ok, "no file fragment for %s", what)
		require.NoError(t, translate.PrintFile(&buf, f))
	default:
		t.Fatalf("%s is not a file's declarations or the unit", what)
	}
	return buf.String()
}

func keys[V any](m map[string]V) []string {
	var out []string
	for k := range m {
		out = append(out, k)
	}
	return out
}

// translatedFixture is a fixture with its translation, computed once per test binary and shared by the tests that
// read it (one parse, type-check and translation per fixture).
type translatedFixture struct {
	fx fixture
	tr *translated
}

var (
	fixturesOnce sync.Once
	fixturesDone []translatedFixture
)

func allFixtures(t *testing.T) []translatedFixture {
	t.Helper()
	fixturesOnce.Do(func() {
		paths, err := filesIn("testdata/rows")
		require.NoError(t, err)
		require.NotEmpty(t, paths)
		for _, p := range paths {
			f := readFixture(t, p)
			fixturesDone = append(fixturesDone, translatedFixture{f, translateAll(t, f.files)})
		}
	})
	require.NotEmpty(t, fixturesDone, "the fixture pass failed in an earlier test")
	return fixturesDone
}

// TestRows translates every construct-row fixture and checks it against the hand-written answers: a body's
// answers are assertions anchored at source spans (langtest.RowFacts); a file's declarations and the unit fragment are
// compared in the printers' notation.
func TestRows(t *testing.T) {
	for _, tf := range allFixtures(t) {
		fixt, tr := tf.fx, tf.tr
		t.Run(fixt.name, func(t *testing.T) {
			require.Empty(t, tr.errs)
			for what, want := range fixt.want {
				if what == "unit" || strings.HasPrefix(what, "decls ") {
					require.Equal(t, want, render(t, tr, what), "%s: %s", fixt.name, what)
					continue
				}
				b, ok := tr.bodies[what]
				require.True(t, ok, "no body %s (have %v)", what, keys(tr.bodies))
				o := tr.origin[what]
				facts, anchors, err := langtest.RowFacts(fx.NewSource([]byte(fixt.files[o.Path])), o.Start, b)
				require.NoError(t, err)
				require.Empty(t, fx.Check(strings.Split(want, "\n"), nil, facts, anchors), "%s: %s", fixt.name, what)
			}
		})
	}
}

// TestRowsCovered checks that every construct-table row has a fixture naming it and fires there (TR2).
func TestRowsCovered(t *testing.T) {
	named := map[string]bool{}
	fired := map[uint16]bool{}
	for _, tf := range allFixtures(t) {
		for _, r := range tf.fx.rows {
			named[r] = true
		}
		for _, rec := range tf.tr.recs {
			if rec.Translate == nil {
				continue
			}
			for no := range rec.Translate.Rows {
				fired[no] = true
			}
		}
	}
	for _, r := range table {
		require.True(t, named[r.ID], "row %s (%s) has no fixture", r.ID, r.Name)
		require.True(t, fired[r.No] || r.Unrecognized, "row %s (%s) never fired in the fixtures", r.ID, r.Name)
	}
}
