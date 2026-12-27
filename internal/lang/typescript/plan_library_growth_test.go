package typescript

import (
	"context"
	"crypto/sha256"
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// projectsSharingALibrary is a checkout of n TypeScript projects (packages/p<i>, each its own tsconfig.json) whose
// sources import the same installed package lib whole; lib's entry imports its own inner module whole and
// re-exports it, so what the repository selects from lib is needed of inner too. Each project's source holds its
// own identifiers: the repository's identifiers grow with n.
func projectsSharingALibrary(n int) (repo, libs map[string]string) {
	repo, libs = map[string]string{}, map[string]string{
		"node_modules/lib/package.json": `{"name": "lib", "version": "1.0.0", "types": "index.d.ts"}`,
		"node_modules/lib/index.d.ts":   "import * as inner from \"./inner\";\nexport { inner };\nexport declare function x(): inner.T;\n",
		"node_modules/lib/inner.d.ts":   "export interface T { a: string }\nexport declare function y(): T;\n",
	}
	for i := range n {
		var b strings.Builder
		b.WriteString("import * as lib from \"lib\";\n\n")
		for j := range 20 {
			fmt.Fprintf(&b, "export const v%d_%d = lib.x().a + lib.inner.y().a;\n", i, j)
		}
		dir := fmt.Sprintf("packages/p%d", i)
		repo[dir+"/tsconfig.json"] = `{"compilerOptions": {"strict": true}, "include": ["src"]}`
		repo[dir+"/src/a.ts"] = b.String()
	}
	return repo, libs
}

// planOf plans the resolve step of repo with libs as the checkout's library files, as a run's resolve plan does
// (pipeline.PlanLibraries), and returns the plan.
func planOf(t *testing.T, repo, libs map[string]string) *plan {
	t.Helper()
	l, err := New()
	require.NoError(t, err)
	src := langtest.Src{}
	files := func(m map[string]string) []lang.File {
		paths := make([]string, 0, len(m))
		for p := range m {
			paths = append(paths, p)
		}
		sort.Strings(paths)
		var out []lang.File
		for _, p := range paths {
			b := []byte(m[p])
			src[p] = b
			c, err := l.Classify(p, b, src)
			require.NoError(t, err)
			out = append(out, lang.File{Path: p, Size: int64(len(b)), Content: sha256.Sum256(b), Class: c.Class, Role: c.Role})
		}
		return out
	}
	lf, cf := files(repo), files(libs)
	lim, err := capacity.Effective(4<<30, 2)
	require.NoError(t, err)
	st := l.WithCheckoutLibraries(cf).Steps()
	ctx := context.Background()
	ps := st.Parse(lf, src, lim)
	parsed := make([]run.Result, len(ps.Units))
	for i, s := range ps.Units {
		out, err := s.Work(ctx, nil, nil)
		require.NoError(t, err)
		parsed[i] = run.Result{ID: s.ID, State: run.StateDone, Output: out}
	}
	_, err = st.Resolve(ctx, lf, parsed, src, lim)
	require.NoError(t, err)
	return st.(*steps).plan
}

// TestLibraryNeedsGrowth: the needs a resolve plan passes to library files cost the repository's identifiers once per
// library file, not once per project that resolves it. Each configuration resolves the shared library's entry again,
// and its whole import of inner wanted every identifier of the repository of inner again: n projects, each adding
// identifiers, cost n² (on cal.com, 80% of a 6.6-minute TypeScript plan). Doubling the projects at most 2.5x's the
// names wanted, and the library's declarations are kept as before: x, y and T, through the re-exported namespace.
func TestLibraryNeedsGrowth(t *testing.T) {
	wants := map[int]int64{}
	sizes := []int{8, 16, 32, 64}
	for _, n := range sizes {
		repo, libs := projectsSharingALibrary(n)
		p := planOf(t, repo, libs)
		wants[n] = p.needs.wants
		var kept []string
		for f := p.census; f < len(p.files); f++ {
			for _, pc := range p.needs.pieces[f] {
				if !pc.kept {
					continue
				}
				names := pc.names
				for _, part := range pc.parts { // an import or export clause: its specifiers kept
					if part.kept {
						names = append(names, part.names...)
					}
				}
				kept = append(kept, p.files[f].Path+": "+strings.Join(names, ","))
			}
		}
		sort.Strings(kept)
		require.Equal(t, []string{
			"node_modules/lib/index.d.ts: inner", "node_modules/lib/index.d.ts: inner", "node_modules/lib/index.d.ts: x",
			"node_modules/lib/inner.d.ts: T", "node_modules/lib/inner.d.ts: y",
		}, kept, "n=%d: the pieces kept", n)
		t.Logf("n=%d projects: %d names wanted of library files", n, wants[n])
	}
	for _, n := range sizes[1:] {
		require.LessOrEqual(t, wants[n], 5*wants[n/2]/2, "names wanted by projects: %v (doubling the projects at most 2.5x's them)", wants)
	}
}
