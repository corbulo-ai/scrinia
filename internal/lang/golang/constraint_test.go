package golang

import (
	"fmt"
	"go/build/constraint"
	"path"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/txtar"
)

func testEnv(t *testing.T) *env {
	t.Helper()
	l, err := New()
	require.NoError(t, err)
	return l.env()
}

func TestNameConstraint(t *testing.T) {
	e := testEnv(t)
	tests := []struct{ file, os, arch string }{
		{"a/x_linux.go", "linux", ""},
		{"a/x_linux_arm64.go", "linux", "arm64"},
		{"a/x_amd64_test.go", "", "amd64"},
		{"a/linux.go", "", ""},
		{"a/x_linux_test.go", "linux", ""},
		{"a/x_foo.go", "", ""},
		{"a/windows_amd64.go", "", "amd64"},
	}
	for _, tt := range tests {
		os, arch := nameConstraint(tt.file, e.knownOS, e.knownArch)
		require.Equal(t, tt.os+"/"+tt.arch, os+"/"+arch, tt.file)
	}
}

func TestHeaderConstraint(t *testing.T) {
	tests := []struct {
		name  string
		lines []string
		want  string
	}{
		{"go:build wins over +build", []string{"// +build windows", "//go:build linux"}, "linux"},
		{"+build lines are a conjunction, commas and, spaces or", []string{"// +build linux,amd64 darwin", "// +build cgo"},
			"((linux && amd64) || darwin) && cgo"},
		{"no constraint", []string{"// just a comment"}, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			got, broken := headerConstraint(tt.lines)
			require.Empty(t, broken)
			require.Equal(t, tt.want, got)
		})
	}
	_, broken := headerConstraint([]string{"//go:build linux &&"})
	require.Equal(t, "//go:build linux &&", broken)
}

func TestRequiresTag(t *testing.T) {
	tests := []struct {
		expr, tag string
		want      bool
	}{
		{"tools", "tools", true},
		{"ignore && linux", "ignore", true},
		{"tools || linux", "tools", false},
		{"linux", "tools", false},
		{"", "tools", false},
		{"tools && x", "tools", true},
		{"(tools || a) && !a", "tools", true},
		{"(tools || a) && (a || !a)", "tools", false},
	}
	for _, tt := range tests {
		got, undecided := requiresTag(tt.expr, tt.tag)
		require.Zero(t, undecided, tt.expr)
		require.Equal(t, tt.want, got, tt.expr)
	}
}

// For every expression of a generated corpus over at most 10 custom atoms, the search chooses the configuration the
// build constraint language defines (go/build/constraint's own evaluator, never the index's): of all sets of the
// expression's atoms under which it holds on linux, the smallest, and of those the lexicographically first by
// atom index (atoms sorted) — search.first's stated choice; and none (ok false) exactly when no set satisfies it.
// Hand cases with their answers worked out from the expression text close the corpus.
func TestConstraintSearchMatchesDefinition(t *testing.T) {
	e := testEnv(t)
	names := []string{"a", "b", "c", "d", "e", "f", "g", "h", "i", "j"}
	var corpus []string
	state := uint64(7)
	next := func(n int) int {
		state = state*6364136223846793005 + 1442695040888963407
		return int((state >> 33) % uint64(n))
	}
	var gen func(depth, atoms int) string
	gen = func(depth, atoms int) string {
		if depth == 0 || next(3) == 0 {
			x := names[next(atoms)]
			if next(2) == 0 {
				return "!" + x
			}
			return x
		}
		op := " && "
		if next(2) == 0 {
			op = " || "
		}
		return "(" + gen(depth-1, atoms) + op + gen(depth-1, atoms) + ")"
	}
	for i := 0; i < 400; i++ {
		corpus = append(corpus, gen(1+next(4), 1+next(len(names))))
	}
	unsat := 0
	for _, expr := range corpus {
		want, sat := definedChoice(t, expr)
		got, ok, tripped, err := e.satisfying(facts{Expr: expr})
		require.NoError(t, err, expr)
		require.False(t, tripped, expr)
		require.Equal(t, sat, ok, "%s: satisfiable", expr)
		if !sat {
			unsat++
			continue
		}
		require.Equal(t, "linux", got.GOOS, expr)
		require.Equal(t, want, append([]string{}, got.Tags...), expr)
	}
	require.Positive(t, unsat, "the corpus holds an unsatisfiable expression")

	for _, tt := range []struct {
		expr string
		ok   bool
		tags []string
	}{
		{expr: "linux && a && !b", ok: true, tags: []string{"a"}},
		{expr: "(a || b) && !a", ok: true, tags: []string{"b"}},
		{expr: "a && !a", ok: false},
		{expr: "!a && !b && c", ok: true, tags: []string{"c"}},
		{expr: "!a", ok: true, tags: []string{}},
		{expr: "(a && b) || c", ok: true, tags: []string{"c"}},
		{expr: "(a && c) || (b && c)", ok: true, tags: []string{"a", "c"}},
	} {
		got, ok, tripped, err := e.satisfying(facts{Expr: tt.expr})
		require.NoError(t, err, tt.expr)
		require.False(t, tripped, tt.expr)
		require.Equal(t, tt.ok, ok, tt.expr)
		if tt.ok {
			require.Equal(t, "linux", got.GOOS, tt.expr)
			require.Equal(t, tt.tags, append([]string{}, got.Tags...), tt.expr)
		}
	}
}

// definedChoice is the tag set the constraint language picks for expr on linux by definition: every set of expr's
// atoms (all custom here) is evaluated with go/build/constraint, and of the sets under which expr holds the
// smallest is chosen, ties going to the lexicographically first by sorted-atom index. sat is false when none holds.
func definedChoice(t *testing.T, expr string) (want []string, sat bool) {
	t.Helper()
	x, err := constraint.Parse("//go:build " + expr)
	require.NoError(t, err, expr)
	seen := map[string]bool{}
	x.Eval(func(tag string) bool { seen[tag] = true; return false })
	var atoms []string
	for a := range seen {
		atoms = append(atoms, a)
	}
	sort.Strings(atoms)
	var best []int
	for mask := 0; mask < 1<<len(atoms); mask++ {
		var idx []int
		in := map[string]bool{"linux": true}
		for i, a := range atoms {
			if mask&(1<<i) != 0 {
				idx = append(idx, i)
				in[a] = true
			}
		}
		if !x.Eval(func(tag string) bool { return in[tag] }) {
			continue
		}
		if !sat || len(idx) < len(best) || len(idx) == len(best) && lexLess(idx, best) {
			best, sat = idx, true
		}
	}
	if !sat {
		return nil, false
	}
	want = []string{}
	for _, i := range best {
		want = append(want, atoms[i])
	}
	return want, true
}

func lexLess(a, b []int) bool {
	for i := range a {
		if a[i] != b[i] {
			return a[i] < b[i]
		}
	}
	return false
}

// The search costs under 4·n² work units for n custom tags in the shapes real constraints use (a conjunction, a
// tag with negated alternatives) up to n = 64; a crafted shape whose search is exponential trips the fuse and the
// file is recorded in no configuration, reason the fuse.
func TestConstraintCostGrowth(t *testing.T) {
	e := testEnv(t)
	cost := func(expr string) uint64 {
		tags, err := atoms(expr)
		require.NoError(t, err)
		s, err := newSearch(expr, tags)
		require.NoError(t, err)
		ok := s.first(func([]string) bool { return true })
		require.True(t, ok, expr)
		return s.work
	}
	for _, n := range []int{8, 16, 32, 64} {
		var conj, neg []string
		for i := 0; i < n; i++ {
			conj = append(conj, fmt.Sprintf("t%02d", i))
			if i > 0 {
				neg = append(neg, fmt.Sprintf("!t%02d", i))
			}
		}
		chain := "t00 && " + strings.Join(neg, " && ")
		for _, expr := range []string{strings.Join(conj, " && "), chain} {
			w := cost(expr)
			require.LessOrEqual(t, w, uint64(4*n*n), "n=%d: %d work units", n, w)
		}
	}
	// One of each of 24 pairs of tags: no set of fewer than 24 tags satisfies it, and the search examines them all
	// before it reaches that size.
	defer func(v uint64) { constraintWork = v }(constraintWork)
	constraintWork = 1 << 12
	var parts []string
	for i := 0; i < 24; i++ {
		parts = append(parts, fmt.Sprintf("(x%02d || y%02d)", i, i))
	}
	crafted := strings.Join(parts, " && ")
	files := []coverFile{{path: "p/base.go"}, {path: "p/crafted.go", facts: facts{Expr: crafted}}}
	_, _, unc := e.cover(files)
	require.Equal(t, []Uncovered{{Path: "p/crafted.go", Reason: uncoveredBudget, Expr: crafted}}, unc)
	// Whether it requires the tools tag is undecided too (the same fuse): classification never guesses.
	_, undecided := requiresTag("tools || "+crafted, "tools")
	require.Equal(t, uncoveredBudget, undecided)
	_, _, unc = e.cover([]coverFile{{path: "p/t.go", facts: facts{Expr: "tools || " + crafted}}})
	require.Equal(t, []Uncovered{{Path: "p/t.go", Reason: uncoveredBudget, Expr: "tools || " + crafted}}, unc)
}

// A file whose build constraint line does not parse is in no configuration: Uncovered, reason ParseRecovery, a
// typed per-file row (never classified or placed by a guess).
func TestBrokenConstraintUncovered(t *testing.T) {
	e := testEnv(t)
	files := []coverFile{{path: "p/a.go"}, {path: "p/broken.go", facts: facts{ExprBroken: "//go:build linux &&"}}}
	configs, assign, unc := e.cover(files)
	require.Len(t, configs, 1)
	require.Equal(t, []int{0, -1}, assign)
	require.Equal(t, []Uncovered{{Path: "p/broken.go", Reason: uncoveredParse}}, unc)
	_, undecided := requiresTag("linux &&", "tools")
	require.Equal(t, uncoveredParse, undecided)
}

// TestCoverFixtures checks the configuration covering on hand-written fixtures (testdata/constraints).
func TestCoverFixtures(t *testing.T) {
	e := testEnv(t)
	files, err := filesIn("testdata/constraints")
	require.NoError(t, err)
	require.NotEmpty(t, files)
	for _, name := range files {
		t.Run(path.Base(name), func(t *testing.T) {
			ar, err := txtar.ParseFile(name)
			require.NoError(t, err)
			var cf []coverFile
			var want []string
			for _, f := range ar.Files {
				if f.Name == "want" {
					want = nonEmptyLines(string(f.Data))
					continue
				}
				h := readHeader(f.Name, f.Data, e)
				require.Empty(t, h.ParseError, f.Name)
				cf = append(cf, coverFile{path: f.Name, facts: h.Facts})
			}
			sort.Slice(cf, func(i, j int) bool { return cf[i].path < cf[j].path })
			configs, assign, unc := e.cover(cf)
			require.NoError(t, err)
			var got []string
			for i, c := range configs {
				got = append(got, fmt.Sprintf("config %d %s", i, c))
			}
			for i, f := range cf {
				if assign[i] >= 0 {
					got = append(got, fmt.Sprintf("file %s %d", f.path, assign[i]))
				}
			}
			for _, u := range unc {
				got = append(got, "uncovered "+u.Path+" "+map[uncoveredReason]string{uncoveredUnsatisfiable: "unsatisfiable", uncoveredBudget: "budget"}[u.Reason])
			}
			require.Equal(t, want, got)
		})
	}
}

func nonEmptyLines(s string) []string {
	var out []string
	for _, l := range strings.Split(s, "\n") {
		if strings.TrimSpace(l) != "" {
			out = append(out, strings.TrimSpace(l))
		}
	}
	return out
}
