package typescript

import (
	"context"
	"crypto/sha256"
	"maps"
	"os"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// A plan over a held directory that was planned before parses side by side what the one before loaded, and is the same as
// the plan of a language that never saw the directory, at every width: the library files, what of each is kept, and why
// one does not parse. A held file that is gone since is no failure.
func TestReadAheadChangesNothing(t *testing.T) {
	held := t.TempDir()
	for p, text := range map[string]string{
		"npm/a/@v/1.0.0/VERIFIED":     "sha512-a\n",
		"npm/a/@v/1.0.0/package.json": `{"name": "a", "version": "1.0.0", "types": "index.d.ts"}`,
		"npm/a/@v/1.0.0/index.d.ts":   "export * from \"./more\";\nimport { B } from \"b\";\nexport interface A { b: B; unused: string }\nexport declare function other(): void;\n",
		"npm/a/@v/1.0.0/more.d.ts":    "export declare function make(): import(\"./index\").A;\nexport declare const never: number;\n",
		"npm/b/@v/2.0.0/VERIFIED":     "sha512-b\n",
		"npm/b/@v/2.0.0/package.json": `{"name": "b", "version": "2.0.0", "types": "index.d.ts"}`,
		"npm/b/@v/2.0.0/index.d.ts":   "export { B } from \"./b\";\nexport * from \"./gone\";\n",
		"npm/b/@v/2.0.0/b.d.ts":       "export interface B { n: number }\nexport interface C { m: number }\n",
		"npm/b/@v/2.0.0/gone.d.ts":    "export declare const late: number;\n",
	} {
		p = filepath.Join(held, filepath.FromSlash(p))
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, []byte(text), 0o644))
	}
	repo := map[string]string{
		"package.json":  `{"name": "app", "dependencies": {"a": "1.0.0"}}`,
		"tsconfig.json": `{"compilerOptions": {"strict": true}}`,
		"package-lock.json": `{"name": "app", "lockfileVersion": 3, "packages": {"": {"name": "app", "dependencies": {"a": "1.0.0"}},
			"node_modules/a": {"version": "1.0.0", "integrity": "sha512-a", "dependencies": {"b": "2.0.0"}},
			"node_modules/b": {"version": "2.0.0", "integrity": "sha512-b"}}}`,
		"main.ts": "import { make } from \"a\";\nexport const n = make().b.n;\n",
	}
	language := func() *Language {
		l, err := New()
		require.NoError(t, err)
		return l
	}
	planned := func(l *Language, width int) *plan {
		p := planAt(t, l.WithLibraries(&lang.Libraries{Held: held}).(*Language), repo, width)
		require.Greater(t, len(p.files), p.census+3)
		return p
	}
	type file struct {
		path, failed string
		hash         [32]byte
		wiped        []span
	}
	of := func(p *plan) (out []file) {
		for f := p.census; f < len(p.files); f++ {
			out = append(out, file{p.files[f].Path, p.failed[f], p.libHash[f], p.libWipes[f]})
			require.Equal(t, p.failed[f] == "", p.headers[f] != nil)
		}
		return out
	}
	l := language()
	first := of(planned(l, 1))
	require.Len(t, l.seen.files, len(first))
	for _, width := range []int{1, 8} {
		require.Equal(t, first, of(planned(l, width)), "planned again at width %d", width)
		require.Equal(t, first, of(planned(language(), width)), "planned first at width %d", width)
	}
	require.NoError(t, os.Remove(filepath.Join(held, "npm/b/@v/2.0.0/gone.d.ts")))
	require.Equal(t, of(planned(language(), 1)), of(planned(l, 8)))
}

// planAt plans the resolve step of repo with l at width.
func planAt(t *testing.T, l *Language, repo map[string]string, width int) *plan {
	t.Helper()
	src := langtest.Src{}
	var files []lang.File
	for _, p := range slices.Sorted(maps.Keys(repo)) {
		b := []byte(repo[p])
		src[p] = b
		c, err := l.Classify(p, b, src)
		require.NoError(t, err)
		files = append(files, lang.File{Path: p, Size: int64(len(b)), Content: sha256.Sum256(b), Class: c.Class, Role: c.Role})
	}
	lim, err := capacity.Effective(4<<30, width)
	require.NoError(t, err)
	st := l.Steps()
	var parsed []run.Result
	for _, s := range st.Parse(files, src, lim).Units {
		out, err := s.Work(context.Background(), nil, nil)
		require.NoError(t, err)
		parsed = append(parsed, run.Result{ID: s.ID, State: run.StateDone, Output: out})
	}
	_, err = st.Resolve(context.Background(), files, parsed, src, lim)
	require.NoError(t, err)
	return st.(*steps).plan
}

// A cancelled plan ends with the context's error while it reads ahead.
func TestReadAheadCancelled(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	lim, err := capacity.Effective(4<<30, 4)
	require.NoError(t, err)
	disk := filepath.Join(t.TempDir(), "a.d.ts")
	require.NoError(t, os.WriteFile(disk, []byte("export declare const a: number;\n"), 0o644))
	l.seen.held = "held"
	for range 50 {
		l.seen.files = append(l.seen.files, seenFile{path: "a.d.ts", disk: disk, size: 32})
	}
	p := &plan{lang: l, lim: lim, m: &manifests{lib: &libraries{held: "held"}}}
	require.NoError(t, p.readAhead(context.Background()))
	require.Len(t, p.ahead, 1)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	require.ErrorIs(t, p.readAhead(ctx), context.Canceled)
}
