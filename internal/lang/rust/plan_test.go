package rust

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
	"golang.org/x/tools/txtar"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// planOf runs the parse step's units and plans the resolve step over files (the steps as the pipeline drives them).
func planOf(t *testing.T, files map[string]string) (*steps, run.Step) {
	t.Helper()
	st, rs, err := planAt(context.Background(), t, files, 2)
	require.NoError(t, err)
	return st, rs
}

// planAt is planOf at width w under ctx, returning the planning error.
func planAt(ctx context.Context, t *testing.T, files map[string]string, w int) (*steps, run.Step, error) {
	t.Helper()
	l := sharedLanguage(t)
	src := langtest.Src{}
	var lf []lang.File
	for _, p := range sortedNames(files) {
		b := []byte(files[p])
		src[p] = b
		c, err := l.Classify(p, b, src)
		require.NoError(t, err)
		lf = append(lf, lang.File{Path: p, Size: int64(len(b)), Content: sha256.Sum256(b), Class: c.Class, Role: c.Role})
	}
	lim, err := capacity.Effective(4<<30, w)
	require.NoError(t, err)
	st := l.Steps().(*steps)
	ps := st.Parse(lf, src, lim)
	parsed := make([]run.Result, len(ps.Units))
	for i, s := range ps.Units {
		out, err := s.Work(context.Background(), nil, nil)
		require.NoError(t, err)
		parsed[i] = run.Result{ID: s.ID, State: run.StateDone, Output: out}
	}
	rs, err := st.Resolve(ctx, lf, parsed, src, lim)
	return st, rs, err
}

// TestManifestRefused: a Cargo.toml Cargo refuses (TOML that does not parse, a value of the wrong shape, a target
// whose root is missing) is its package's one unit, failing deterministically with ReasonConfiguration, never
// skipped; the package's sources are unreached for that reason, and a source with no Cargo.toml above it for its
// own. A control package beside them plans its units.
func TestManifestRefused(t *testing.T) {
	st, rs := planOf(t, map[string]string{
		"syntax/Cargo.toml": "[package\nname = \"syntax\"\n",
		"syntax/src/lib.rs": "pub fn f() {}\n",
		"shape/Cargo.toml":  "[package]\nname = \"shape\"\nedition = 2021\n",
		"shape/src/lib.rs":  "pub fn f() {}\n",
		"nobin/Cargo.toml":  "[package]\nname = \"nobin\"\nedition = \"2021\"\n\n[[bin]]\nname = \"absent\"\n",
		"nobin/src/main.rs": "fn main() {}\n",
		"ok/Cargo.toml":     "[package]\nname = \"ok\"\nedition = \"2021\"\n",
		"ok/src/lib.rs":     "pub fn f() {}\n",
		"loose/stray.rs":    "fn s() {}\n",
	})
	var names []string
	for _, u := range rs.Units {
		names = append(names, u.ID.Name)
	}
	require.ElementsMatch(t, []string{"nobin/Cargo.toml", "shape/Cargo.toml", "syntax/Cargo.toml", "ok/lib", "ok/lib#test"}, names)
	// A refused package's unit names the package's sources as its files: its failure leaves them absent (a failure
	// naming no file is an absence of the generation as a whole).
	refusedFiles := map[string][]string{"syntax/Cargo.toml": {"syntax/src/lib.rs"}, "shape/Cargo.toml": {"shape/src/lib.rs"},
		"nobin/Cargo.toml": {"nobin/src/main.rs"}}
	for i, u := range rs.Units {
		if u.ID.Name == "ok/lib" || u.ID.Name == "ok/lib#test" {
			continue
		}
		_, err := u.Work(context.Background(), nil, nil)
		var ue *run.UnitError
		require.True(t, errors.As(err, &ue), u.ID.Name)
		require.Equal(t, run.ClassDeterministic, ue.Class, u.ID.Name)
		require.Equal(t, model.ReasonConfiguration, ue.Reason, u.ID.Name)
		files, err := st.UnitFiles(i)
		require.NoError(t, err, u.ID.Name)
		require.Equal(t, refusedFiles[u.ID.Name], files, u.ID.Name)
	}
	var unreached []string
	for _, r := range st.plan.unreached {
		unreached = append(unreached, st.plan.files[r.file].Path+" "+r.reason)
	}
	require.ElementsMatch(t, []string{"syntax/src/lib.rs package-refused", "shape/src/lib.rs package-refused",
		"nobin/src/main.rs package-refused", "loose/stray.rs no-package"}, unreached)
	lines, err := st.Coverage(nil)
	require.NoError(t, err)
	got := map[string]int64{}
	for _, l := range lines {
		got[l.Label] = l.N
	}
	require.Equal(t, int64(3), got["Rust packages refused (Configuration)"])
	require.Equal(t, int64(3), got["Rust files no target reaches: package-refused"])
	require.Equal(t, int64(1), got["Rust files no target reaches: no-package"])
}

// TestInheritedEditionRefused: `edition.workspace = true` in a manifest Cargo refuses is its package's one unit,
// failing deterministically with ReasonConfiguration and Cargo's own reason. Checked with cargo 1.99.1 (cargo
// metadata on these manifests): a package below a workspace root that does not list it as a member is refused
// ("current package believes it's in a workspace when it's not"), though that root states an edition; a member of
// a workspace whose [workspace.package] states no edition is refused ("`workspace.package.edition` was not
// defined"). Control: a member of a workspace that states the edition takes it (2021).
func TestInheritedEditionRefused(t *testing.T) {
	inherit := "version.workspace = true\nedition.workspace = true\n"
	_, rs := planOf(t, map[string]string{
		"a/Cargo.toml":          "[workspace]\nmembers = [\"member\"]\nresolver = \"2\"\n\n[workspace.package]\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"a/member/Cargo.toml":   "[package]\nname = \"member\"\n" + inherit,
		"a/member/src/lib.rs":   "pub fn f() {}\n",
		"a/outsider/Cargo.toml": "[package]\nname = \"outsider\"\n" + inherit,
		"a/outsider/src/lib.rs": "pub fn f() {}\n",
		"b/Cargo.toml":          "[workspace]\nmembers = [\"unstated\"]\nresolver = \"2\"\n\n[workspace.package]\nversion = \"0.1.0\"\n",
		"b/unstated/Cargo.toml": "[package]\nname = \"unstated\"\n" + inherit,
		"b/unstated/src/lib.rs": "pub fn f() {}\n",
	})
	want := map[string]string{
		"a/outsider/Cargo.toml": "the package is a member of no workspace",
		"b/unstated/Cargo.toml": "workspace.package.edition is not defined",
	}
	var names []string
	for _, u := range rs.Units {
		names = append(names, u.ID.Name)
		reason, refused := want[u.ID.Name]
		if !refused {
			continue
		}
		_, err := u.Work(context.Background(), nil, nil)
		var ue *run.UnitError
		require.True(t, errors.As(err, &ue), u.ID.Name)
		require.Equal(t, run.ClassDeterministic, ue.Class, u.ID.Name)
		require.Equal(t, model.ReasonConfiguration, ue.Reason, u.ID.Name)
		require.Contains(t, err.Error(), reason, u.ID.Name)
	}
	require.ElementsMatch(t, []string{"a/outsider/Cargo.toml", "b/unstated/Cargo.toml", "member/lib", "member/lib#test"}, names)
	recs := langtest.Translate(t, sharedLanguage(t), map[string]string{
		"Cargo.toml":        "[workspace]\nmembers = [\"member\"]\nresolver = \"2\"\n\n[workspace.package]\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"member/Cargo.toml": "[package]\nname = \"member\"\n" + inherit,
		"member/src/lib.rs": "pub fn f() {}\n",
	}, viewRecord).Recs
	require.Contains(t, recordLines(t, recs), "unit member/lib lib member/src/lib.rs edition=2021")
}

// TestModules: the workspace fixture's module portion, written from its manifests and lockfile: its two packages
// (versions inherited from [workspace.package] included), its root, which is no package, the one serde version Cargo.lock selects (its
// checksum), and one requirement per dependency entry, at the manifest line that states it and the lock entry that
// pins it; tool's path dependency names core-lib's repository row under the name corelib.
func TestModules(t *testing.T) {
	ar, err := txtar.ParseFile("testdata/resolve/workspace_path_dep.txtar")
	require.NoError(t, err)
	files := map[string]string{}
	for _, f := range ar.Files {
		if f.Name != "want" {
			files[f.Name] = string(f.Data)
		}
	}
	st, _ := planOf(t, files)
	mf, err := st.Modules()
	require.NoError(t, err)
	s := func(x model.StrIx) string {
		if x == model.NoStr {
			return "-"
		}
		return mf.Strings.At(x)
	}
	m := &mf.Modules
	row := func(i uint32) string {
		return fmt.Sprintf("%v %s %s %s %s %s %s %v", m.Kind[i], s(m.Ecosystem[i]), s(m.Name[i]), s(m.Version[i]), s(m.Manifest[i]),
			s(m.Location[i]), s(m.Integrity[i]), m.Compl[i])
	}
	var mods []string
	for i := range m.Kind {
		mods = append(mods, row(uint32(i)))
	}
	require.ElementsMatch(t, []string{
		"Repository crates.io - - Cargo.toml - - Exact", // the workspace: how its members are built is stated there
		"Repository crates.io core-lib 0.2.0 crates/core-lib/Cargo.toml - - Exact",
		"Repository crates.io tool 0.2.0 crates/tool/Cargo.toml - - Exact",
		"Dependency crates.io serde 1.0.197 - - 3fb1c873e1b9b056a4dc4c0c198b24c3ffa059243875552b2bd0933b1aee4ce2 Exact",
	}, mods)
	q := &mf.Requirements
	var reqs []string
	for i := range q.From {
		reqs = append(reqs, fmt.Sprintf("%s -> %s as=%s req=%s %v %v groups=%d %v site=%s:%d lock=%s:%d %v", s(m.Name[q.From[i]]),
			s(m.Name[q.To[i]]), s(q.AsName[i]), s(q.Requested[i]), q.Form[i], q.Source[i], q.Groups[i], q.Relation[i],
			s(q.SiteFile[i]), q.SiteLine[i], s(q.LockFile[i]), q.LockLine[i], q.Compl[i]))
	}
	sort.Strings(reqs)
	require.Equal(t, []string{
		"core-lib -> serde as=- req=1.0 Range ReqRegistry groups=1 Inherited site=crates/core-lib/Cargo.toml:7 lock=Cargo.lock:10 Exact",
		"tool -> core-lib as=corelib req=../core-lib Path ReqPath groups=1 Direct site=crates/tool/Cargo.toml:7 lock=-:0 Exact",
		"tool -> serde as=- req=1 Range ReqRegistry groups=1 Direct site=crates/tool/Cargo.toml:8 lock=Cargo.lock:10 Exact",
	}, reqs)
}

// TestModulesPatched: the patch fixture's requirement of core "0.3" (app/Cargo.toml line 7) goes to the checkout's
// core package (its repository row), Source Replaced, the replacing line the root's [patch.crates-io] core entry
// (Cargo.toml line 5); no crates.io dependency row of core exists.
func TestModulesPatched(t *testing.T) {
	ar, err := txtar.ParseFile("testdata/resolve/patch_path.txtar")
	require.NoError(t, err)
	files := map[string]string{}
	for _, f := range ar.Files {
		if f.Name != "want" {
			files[f.Name] = string(f.Data)
		}
	}
	st, _ := planOf(t, files)
	mf, err := st.Modules()
	require.NoError(t, err)
	m, q := &mf.Modules, &mf.Requirements
	for _, k := range m.Kind {
		require.Equal(t, model.ModuleRepository, k)
	}
	require.Len(t, q.From, 1)
	s := mf.Strings.At
	require.Equal(t, []string{"app", "core", "0.3", "app/Cargo.toml", "Cargo.toml"}, []string{s(m.Name[q.From[0]]), s(m.Name[q.To[0]]),
		s(q.Requested[0]), s(q.SiteFile[0]), s(q.ReplaceFile[0])})
	require.Equal(t, []uint32{7, 5}, []uint32{q.SiteLine[0], q.ReplaceLine[0]})
	require.Equal(t, model.ReqReplaced, q.Source[0])
	require.Equal(t, model.CompletenessExact, q.Compl[0])
}

// A path written in a workspace's members is a member even when its exclude names a directory above it (Cargo's
// WorkspaceRootConfig::is_excluded: excluded only when no members entry is a prefix of the manifest's path). mirrord
// lists mirrord/sessions-manager/client and mirrord/sessions-manager/protocol in members and mirrord/sessions-manager
// in exclude; both inherit from the workspace. Before, exclude won and both packages failed "member of no
// workspace"; a package only under the excluded directory is still a member of none.
func TestWorkspaceExplicitMemberOverridesExclude(t *testing.T) {
	inherit := "version.workspace = true\nedition.workspace = true\n"
	_, rs := planOf(t, map[string]string{
		"Cargo.toml": "[workspace]\nmembers = [\"m/sm/client\", \"m/sm/protocol\"]\nexclude = [\"m/sm\"]\nresolver = \"2\"\n\n" +
			"[workspace.package]\nversion = \"0.1.0\"\nedition = \"2021\"\n",
		"m/sm/client/Cargo.toml":   "[package]\nname = \"client\"\n" + inherit,
		"m/sm/client/src/lib.rs":   "pub fn f() {}\n",
		"m/sm/protocol/Cargo.toml": "[package]\nname = \"protocol\"\n" + inherit,
		"m/sm/protocol/src/lib.rs": "pub fn f() {}\n",
		"m/sm/other/Cargo.toml":    "[package]\nname = \"other\"\n" + inherit,
		"m/sm/other/src/lib.rs":    "pub fn f() {}\n",
	})
	var names []string
	for _, u := range rs.Units {
		names = append(names, u.ID.Name)
	}
	require.ElementsMatch(t, []string{"client/lib", "client/lib#test", "protocol/lib", "protocol/lib#test", "m/sm/other/Cargo.toml"}, names)
}

// A written bin target whose root the checkout holds as a file the index does not read as a source (a symbolic link:
// links are not followed, the census records it Symlink) is no target of the index, and the package's other targets
// stand. Sui's move-package writes [[bin]] mock-resolver-2 at src/mocks/mock-resolver-2.rs, a link to
// mock-resolver.rs; before, the package failed "bin target mock-resolver-2 has no root file". A root the checkout does
// not hold at all is still the manifest's error.
func TestTargets_aWrittenTargetAtALinkIsNoTarget(t *testing.T) {
	m := readManifest("Cargo.toml", []byte(`[package]
name = "move-package"
edition = "2021"

[[bin]]
name = "mock-resolver"
path = "src/mocks/mock-resolver.rs"

[[bin]]
name = "mock-resolver-2"
path = "src/mocks/mock-resolver-2.rs"
`))
	require.Empty(t, m.err)
	src := files{"src/lib.rs": true, "src/mocks/mock-resolver.rs": true}
	link := func(p string) bool { return p == "src/mocks/mock-resolver-2.rs" }
	got, err := m.targets("2021", src, link, false)
	require.NoError(t, err)
	var names []string
	for _, tg := range got {
		names = append(names, kindNames[tg.kind]+" "+tg.name)
	}
	require.Equal(t, []string{"lib move_package", "bin mock-resolver"}, names)
	_, err = m.targets("2021", src, func(string) bool { return false }, false)
	require.ErrorContains(t, err, "bin target mock-resolver-2 has no root file")
}
