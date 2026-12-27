package discover

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The third-party files of a language are the rows the run's scope withholds as third-party; the rows its own tool
// rule ignores and classes vendored are listed apart (a language that reads them as library code asks for them): a
// tool-ignored row of another class, a row of another language and an indexed vendored row are in neither.
func TestCensus_thirdPartyAndToolVendored(t *testing.T) {
	t.Parallel()
	const a, b model.LanguageID = 1, 2
	c := &Census{Rows: []Row{
		{Path: "deps/x/a.src", Lang: a, Class: model.CodeClassVendored, Role: lang.RoleSource, Skip: SkipIgnoredByTool},
		{Path: "deps/x/manifest", Lang: a, Class: model.CodeClassVendored, Role: lang.RoleManifest, Skip: SkipIgnoredByTool},
		{Path: "out/b.src", Lang: a, Class: model.CodeClassSource, Role: lang.RoleSource, Skip: SkipIgnoredByTool},
		{Path: "other/c.src", Lang: b, Class: model.CodeClassVendored, Role: lang.RoleSource, Skip: SkipIgnoredByTool},
		{Path: "src/d.src", Lang: a, Class: model.CodeClassSource, Role: lang.RoleSource, Skip: SkipNone},
		{Path: "vendor/e.src", Lang: a, Class: model.CodeClassVendored, Role: lang.RoleSource, Skip: SkipNone},
		{Path: "vendor/f.src", Lang: a, Class: model.CodeClassVendored, Role: lang.RoleSource, Skip: model.SkipScopeThirdParty},
	}}
	paths := func(fs []lang.File) []string {
		var out []string
		for _, f := range fs {
			out = append(out, f.Path)
		}
		return out
	}
	require.Equal(t, []string{"vendor/f.src"}, paths(c.ThirdParty(a)))
	require.Equal(t, []string{"deps/x/a.src", "deps/x/manifest"}, paths(c.ToolVendored(a)))
	require.Equal(t, []string{"other/c.src"}, paths(c.ToolVendored(b)))
	require.Equal(t, lang.RoleManifest, c.ToolVendored(a)[1].Role)
}

// A symbolic link is never followed: its census row is skipped as a symlink with where it leads — inside the
// checkout, whose target is read at its own path (src/lib → shared/lib: the shared code is listed once, under
// shared/), or outside it, which is not read — and the coverage counts each. The file and List sources read the same
// targets.
func TestCensus_symlinksStateWhereTheyLead(t *testing.T) {
	t.Parallel()
	root := t.TempDir()
	write(t, root, "shared/lib/a.src", "a")
	write(t, root, "src/main.src", "m")
	require.NoError(t, os.Symlink("../shared/lib", filepath.Join(root, "src", "lib")))
	require.NoError(t, os.Symlink("../../elsewhere/x.src", filepath.Join(root, "src", "up.src")))
	require.NoError(t, os.Symlink("/etc/hosts", filepath.Join(root, "hosts")))
	lim, err := capacity.Effective(capacity.MinClaimBytes(), 1)
	require.NoError(t, err)
	want := map[string]string{
		"src/lib":    "links to shared/lib, inside the checkout: not followed; the target is read at its own path",
		"src/up.src": "links to ../../elsewhere/x.src, outside the checkout: not read",
		"hosts":      "links to /etc/hosts, outside the checkout: not read",
	}
	for name, src := range map[string]FileSource{"walk": Walk{Root: root},
		"list": List{Root: root, Paths: []string{"hosts", "shared/lib/a.src", "src/lib", "src/main.src", "src/up.src"}}} {
		l, err := Scan(context.Background(), src, nil, nil, nil, lim)
		require.NoError(t, err, name)
		b, err := l.census(context.Background())
		require.NoError(t, err, name)
		c, err := Decode(b)
		require.NoError(t, err, name)
		got := map[string]string{}
		for _, r := range c.Rows {
			if r.Skip == SkipSymlink {
				got[r.Path] = r.Message
			}
		}
		require.Equal(t, want, got, name)
		counts := map[string]int64{}
		for _, n := range c.Coverage() {
			counts[n.Label] = n.N
		}
		require.Equal(t, int64(3), counts["entries skipped: symlink"], name)
		require.Equal(t, int64(1), counts["entries skipped: symlink, target inside the checkout (read at its own path)"], name)
		require.Equal(t, int64(2), counts["entries skipped: symlink, target outside the checkout (not read)"], name)
	}
}

// The bundled-file classifier's choice (a file the language classes minified or bundled is read only as library
// code) is counted in the coverage, so each run shows how many files it took out of repository source.
func TestCensus_minifiedIsCounted(t *testing.T) {
	t.Parallel()
	c := &Census{Rows: []Row{
		{Path: "dist/app.min.src", Lang: 1, Class: model.CodeClassSource, Role: lang.RoleSource, Skip: model.SkipMinified},
		{Path: "src/app.src", Lang: 1, Class: model.CodeClassSource, Role: lang.RoleSource, Skip: SkipNone},
	}}
	counts := map[string]int64{}
	for _, n := range c.Coverage() {
		counts[n.Label] = n.N
	}
	require.Equal(t, int64(1), counts["entries skipped: minified"])
}
