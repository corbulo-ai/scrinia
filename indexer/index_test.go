package indexer_test

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/scope"
)

// fixedNow is the tests' clock: nothing a run stores depends on it.
func fixedNow() time.Time { return time.Unix(0, 0).UTC() }

// config is a run of the checkout of files under a fresh root, publishing repository r of project p at commit.
func config(t *testing.T, files map[string]string, commit string) indexer.Config {
	t.Helper()
	root := t.TempDir()
	co := filepath.Join(root, "checkout")
	for p, c := range files {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(co, p)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(co, p), []byte(c), 0o644))
	}
	return indexer.Config{Checkout: co, Out: filepath.Join(root, "out"), Cache: filepath.Join(root, "cache"),
		Scratch: filepath.Join(root, "scratch"), Store: filepath.Join(root, "store"), Project: "p", Repository: "r",
		Commit: commit, Claim: 1 << 28, Width: 2, CacheBound: 1 << 40, ScratchBound: 1 << 30, Retain: 1, Now: fixedNow}
}

// recorder keeps every event of a run.
type recorder struct{ events []indexer.Event }

func (r *recorder) Emit(e indexer.Event) { r.events = append(r.events, e) }

func (r *recorder) kinds() map[indexer.EventKind]int {
	out := map[indexer.EventKind]int{}
	for _, e := range r.events {
		out[e.Kind]++
	}
	return out
}

var module = map[string]string{
	"go.mod": "module example.com/m\n\ngo 1.22\n",
	"m.go":   "package m\n\n// F returns n.\nfunc F(n int) int { return n }\n\n// G calls F.\nfunc G() int { return F(1) }\n",
}

// TestIndex publishes the generation of a two-file Go module: the first generation of repository r at the commit
// the run was given, every unit settled, the run's events delivered from opened to closed.
func TestIndex(t *testing.T) {
	ctx := context.Background()
	cfg := config(t, module, "c1")
	rec := &recorder{}
	res, err := indexer.Index(ctx, cfg, indexer.WalkSource(), rec)
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, res.Exit)
	require.NotNil(t, res.Pointer)
	require.Equal(t, 1, res.Pointer.Generation)
	require.Equal(t, "p", res.Pointer.Project)
	require.Equal(t, "r", res.Pointer.Repository)
	require.Equal(t, "c1", res.Pointer.Commit)
	require.Equal(t, "completed", res.Report.Outcome)
	require.Zero(t, res.Report.Failed)
	require.Positive(t, res.Report.Units)
	require.NotEmpty(t, res.Report.Steps)
	require.Contains(t, res.Report.Text, "c1")
	k := rec.kinds()
	require.Equal(t, 1, k[indexer.EventOpened])
	require.Equal(t, 1, k[indexer.EventClosed])
	require.Equal(t, k[indexer.EventStepStarted], k[indexer.EventStepFinished])
	require.Positive(t, k[indexer.EventUnitFinished])
	require.Positive(t, k[indexer.EventNotice], "the catalogue the run loaded is stated")
	require.Equal(t, indexer.EventOpened, rec.events[indexOf(rec.events, indexer.EventOpened)].Kind)
	require.Equal(t, "p/r/c1", rec.events[indexOf(rec.events, indexer.EventOpened)].Run)

	// the same run again reuses every unit: its manifest is the published one, so it names the same generation
	res, err = indexer.Index(ctx, cfg, indexer.WalkSource(), &recorder{})
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, res.Exit)
	require.NotNil(t, res.Pointer)
	require.Equal(t, 1, res.Pointer.Generation)
	require.Zero(t, res.Report.Steps[0].Done)

	// a run stopped at a step publishes nothing
	cfg.Until = "parse"
	res, err = indexer.Index(ctx, cfg, indexer.WalkSource(), &recorder{})
	require.NoError(t, err)
	require.Equal(t, indexer.ExitClean, res.Exit)
	require.Nil(t, res.Pointer)
}

func indexOf(es []indexer.Event, k indexer.EventKind) int {
	for i, e := range es {
		if e.Kind == k {
			return i
		}
	}
	return -1
}

// TestIndex_refusesItsConfiguration: a configuration error is the configuration class, before any run opens.
func TestIndex_refusesItsConfiguration(t *testing.T) {
	tests := []struct {
		name   string
		change func(*indexer.Config)
	}{
		{"relative store", func(c *indexer.Config) { c.Store = "store" }},
		{"no clock", func(c *indexer.Config) { c.Now = nil }},
		{"part of the clang toolchain", func(c *indexer.Config) { c.ClangCC = "/usr/bin/clang" }},
		{"an unknown step", func(c *indexer.Config) { c.Until = "publish" }},
		{"from without its mode", func(c *indexer.Config) { c.From = "parse" }},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			cfg := config(t, module, "c1")
			tt.change(&cfg)
			res, err := indexer.Index(context.Background(), cfg, indexer.WalkSource(), &recorder{})
			require.Error(t, err)
			require.Equal(t, indexer.ExitConfig, res.Exit)
			require.Empty(t, res.Report.Text)
		})
	}
}

// TestCompose joins two repositories' checkouts under one root: a root go.work using both modules, the file list of
// both repositories' files and the generated one, and a composite commit naming both commits.
func TestCompose(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(root, rel), []byte(content), 0o644))
	}
	write("b/go.mod", "module example.com/b\n\ngo 1.22\n")
	write("b/b.go", "package b\n")
	write("a/go.mod", "module example.com/a\n\ngo 1.21\n")
	cos := []indexer.Checkout{
		{Name: "b", Dir: filepath.Join(root, "b"), Commit: "2", Files: []string{"go.mod", "b.go"}},
		{Name: "a", Dir: filepath.Join(root, "a"), Commit: "1", Files: []string{"go.mod"}},
	}
	comp, err := indexer.Compose(root, "p", cos, nil)
	require.NoError(t, err)
	require.Equal(t, []string{"go.work"}, comp.Generated)
	require.Equal(t, []string{"a/go.mod", "b/go.mod", "b/b.go", "go.work"}, comp.Source.Paths())
	list, err := os.ReadFile(comp.FileList)
	require.NoError(t, err)
	require.Equal(t, "a/go.mod\nb/go.mod\nb/b.go\ngo.work\n", string(list))
	work, err := os.ReadFile(filepath.Join(root, "go.work"))
	require.NoError(t, err)
	require.Contains(t, string(work), "use (\n\t./a\n\t./b\n)\n")

	again, err := indexer.Compose(root, "p", []indexer.Checkout{cos[1], cos[0]}, nil)
	require.NoError(t, err)
	require.Equal(t, comp.Commit, again.Commit, "the composite commit does not depend on the order checkouts come in")
	cos[0].Commit = "3"
	changed, err := indexer.Compose(root, "p", cos, nil)
	require.NoError(t, err)
	require.NotEqual(t, comp.Commit, changed.Commit)

	_, err = indexer.Compose(root, "p", []indexer.Checkout{{Name: "a", Dir: filepath.Join(root, "elsewhere"), Commit: "1"}}, nil)
	require.ErrorContains(t, err, "not at")
}

// TestCompose_scopes joins the repositories' scopes into the root's: each repository's entries under its name, so a
// pattern of one decides no file of another; the root's scope file holds it for the indexing command. A repository
// given no scope has none in the root's.
func TestCompose_scopes(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(root, rel), []byte(content), 0o644))
	}
	write("web/package.json", `{"name": "web"}`)
	write("web/build/app.js", "export const a = 1;\n")
	write("server/go.mod", "module example.com/server\n\ngo 1.22\n")
	write("server/api/build/build.go", "package build\n")
	write("docs/readme.go", "package docs\n")
	webScope := scope.Repository{Components: []scope.Component{{Path: ".", Language: "node"}},
		Excluded: []scope.Entry{{Pattern: "build/", Kind: scope.KindBuildOutput, Origin: scope.OriginDetection, Component: "."}}}
	serverScope := scope.Repository{Name: "server", Components: []scope.Component{{Path: ".", Language: "go"}},
		Excluded: []scope.Entry{{Pattern: "third_party/", Kind: scope.KindThirdParty, Origin: scope.OriginDefault}}}
	cos := []indexer.Checkout{
		{Name: "web", Dir: filepath.Join(root, "web"), Commit: "1", Files: []string{"package.json", "build/app.js"}, Scope: &webScope},
		{Name: "server", Dir: filepath.Join(root, "server"), Commit: "2", Files: []string{"go.mod", "api/build/build.go"}, Scope: &serverScope},
		{Name: "docs", Dir: filepath.Join(root, "docs"), Commit: "3", Files: []string{"readme.go"}},
	}
	comp, err := indexer.Compose(root, "p", cos, nil)
	require.NoError(t, err)
	require.NotNil(t, comp.Scope)
	var names []string
	for _, r := range comp.Scope.Repositories {
		names = append(names, r.Name)
	}
	require.ElementsMatch(t, []string{"web", "server"}, names)
	m, err := scope.Compile(*comp.Scope)
	require.NoError(t, err)
	d, ok := m.Decide("web/build/app.js")
	require.True(t, ok)
	require.Equal(t, scope.KindBuildOutput, d.Kind)
	_, ok = m.Decide("server/api/build/build.go")
	require.False(t, ok, "the web repository's build output pattern decides no file of the server")
	_, ok = m.Decide("docs/readme.go")
	require.False(t, ok)

	file, err := os.Open(comp.ScopeFile)
	require.NoError(t, err)
	stored, err := scope.Read(file)
	require.NoError(t, file.Close())
	require.NoError(t, err)
	require.Equal(t, comp.Scope.Digest(), stored.Digest())

	// a scope given under another repository's name is refused
	other := scope.Repository{Name: "server"}
	_, err = indexer.Compose(root, "p", []indexer.Checkout{{Name: "web", Dir: filepath.Join(root, "web"), Commit: "1", Scope: &other}}, nil)
	require.ErrorContains(t, err, "server")

	// with no scope given, the root has none, and an earlier run's scope file is gone
	for i := range cos {
		cos[i].Scope = nil
	}
	plain, err := indexer.Compose(root, "p", cos, nil)
	require.NoError(t, err)
	require.Nil(t, plain.Scope)
	require.Empty(t, plain.ScopeFile)
	_, err = os.Stat(comp.ScopeFile)
	require.ErrorIs(t, err, os.ErrNotExist)
}

// TestCompose_notesReachTheRunCoverage: what composing the checkouts decided and left out is noted — a module two
// repositories declare, left out of the root workspace, and a repository given no scope — and the run given
// those notes states each in its coverage.
func TestCompose_notesReachTheRunCoverage(t *testing.T) {
	root := t.TempDir()
	write := func(rel, content string) {
		require.NoError(t, os.MkdirAll(filepath.Dir(filepath.Join(root, rel)), 0o755))
		require.NoError(t, os.WriteFile(filepath.Join(root, rel), []byte(content), 0o644))
	}
	write("a/go.mod", "module example.com/x\n\ngo 1.22\n")
	write("a/x.go", "package x\n")
	write("b/go.mod", "module example.com/x\n\ngo 1.22\n")
	sc := scope.Repository{Components: []scope.Component{{Path: ".", Language: "go"}}}
	cos := []indexer.Checkout{
		{Name: "a", Dir: filepath.Join(root, "a"), Commit: "1", Files: []string{"go.mod", "x.go"}, Scope: &sc},
		{Name: "b", Dir: filepath.Join(root, "b"), Commit: "2", Files: []string{"go.mod"}},
	}
	comp, err := indexer.Compose(root, "p", cos, nil)
	require.NoError(t, err)
	excluded := "go example.com/x is declared by a, b: left out of the root workspace, so its imports stay unresolved (-prefer a repository to choose)"
	unscoped := "repository b is given no scope: every file is read by its language's own rules"
	require.Equal(t, []string{excluded, unscoped}, comp.Notes)

	cfg := config(t, module, "c1")
	cfg.CompositionNotes = comp.Notes
	res, err := indexer.Index(context.Background(), cfg, indexer.WalkSource(), &recorder{})
	require.NoError(t, err)
	require.Contains(t, res.Report.Text, "composition: "+excluded)
	require.Contains(t, res.Report.Text, "composition: "+unscoped)
}
