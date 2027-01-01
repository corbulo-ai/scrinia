package indexer_test

import (
	"context"
	"maps"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/libfetch"
)

// rustWorkspace is a Cargo workspace of two members locked by one Cargo.lock: app depends on serde_json, on rand
// 0.8 under another name (rand08 = { package = "rand" }), on a git crate and on the member util by path; tool depends
// on rand 0.9. The lock names each importer's selection in its dependencies list ("rand 0.8.5" where two versions
// of rand are locked).
var rustWorkspace = map[string]string{
	"Cargo.toml": "[workspace]\nmembers = [\"app\", \"tool\", \"util\"]\n",
	"app/Cargo.toml": "[package]\nname = \"app\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\nserde_json = \"1\"\n" +
		"rand08 = { package = \"rand\", version = \"0.8\" }\ngitdep = { git = \"https://example.test/gitdep\" }\nutil = { path = \"../util\" }\n",
	"app/src/lib.rs":  "pub fn run() -> u32 { util::one() }\n",
	"tool/Cargo.toml": "[package]\nname = \"tool\"\nversion = \"0.1.0\"\nedition = \"2021\"\n\n[dependencies]\nrand = \"0.9\"\n",
	"tool/src/lib.rs": "pub fn two() -> u32 { 2 }\n",
	"util/Cargo.toml": "[package]\nname = \"util\"\nversion = \"0.1.0\"\nedition = \"2021\"\n",
	"util/src/lib.rs": "pub fn one() -> u32 { 1 }\n",
	"Cargo.lock": "version = 4\n\n" +
		"[[package]]\nname = \"app\"\nversion = \"0.1.0\"\ndependencies = [\n \"gitdep\",\n \"rand 0.8.5\",\n \"serde_json\",\n \"util\",\n]\n\n" +
		"[[package]]\nname = \"gitdep\"\nversion = \"0.2.0\"\nsource = \"git+https://example.test/gitdep#0123456789abcdef0123456789abcdef01234567\"\n\n" +
		"[[package]]\nname = \"rand\"\nversion = \"0.8.5\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\nchecksum = \"" + strings.Repeat("8", 64) + "\"\n\n" +
		"[[package]]\nname = \"rand\"\nversion = \"0.9.1\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\nchecksum = \"" + strings.Repeat("9", 64) + "\"\n\n" +
		"[[package]]\nname = \"serde_json\"\nversion = \"1.0.140\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\nchecksum = \"" + strings.Repeat("a", 64) + "\"\n\n" +
		"[[package]]\nname = \"tool\"\nversion = \"0.1.0\"\ndependencies = [\n \"rand 0.9.1\",\n]\n\n" +
		"[[package]]\nname = \"util\"\nversion = \"0.1.0\"\n",
}

// TestPlanLibraries_rust: the plan of a Rust checkout names, per package, the registry dependency versions its
// Cargo.lock selects for that package (rand 0.8.5 for app's rand08, rand 0.9.1 for tool's rand), each with its lock
// checksum; a dependency from git is listed not fetchable, saying why (a commit is not fetched); a path dependency on
// a member of the checkout plans nothing. A held version is planned held; one held with another hash is not.
func TestPlanLibraries_rust(t *testing.T) {
	cfg := config(t, rustWorkspace, "c1")
	held := filepath.Join(t.TempDir(), "held")
	require.NoError(t, os.MkdirAll(held, 0o755))
	cfg.Libraries = held
	plan := func() []libfetch.Planned {
		got, exit, err := indexer.PlanLibraries(context.Background(), cfg, indexer.WalkSource(), &recorder{})
		require.NoError(t, err)
		require.Equal(t, indexer.ExitClean, exit)
		return got
	}
	git := planned("crates.io", "gitdep", "0.2.0", "", false)
	git.NotFetchable = "its lock entry takes it from git+https://example.test/gitdep#0123456789abcdef0123456789abcdef01234567, which is no registry: a git commit is not fetched"
	rand8, rand9 := planned("crates.io", "rand", "0.8.5", strings.Repeat("8", 64), false), planned("crates.io", "rand", "0.9.1", strings.Repeat("9", 64), false)
	sj := planned("crates.io", "serde_json", "1.0.140", strings.Repeat("a", 64), false)
	require.Equal(t, []libfetch.Planned{git, rand8, rand9, sj}, plan())
	list, err := libfetch.Plan(plan(), held)
	require.NoError(t, err)
	require.Equal(t, []string{
		"crates.io rand 0.8.5 " + strings.Repeat("8", 64),
		"crates.io rand 0.9.1 " + strings.Repeat("9", 64),
		"crates.io serde_json 1.0.140 " + strings.Repeat("a", 64),
		"# not fetchable: crates.io gitdep 0.2.0: " + git.NotFetchable,
	}, list.Lines())

	hold(t, held, "crates.io", "rand", "0.8.5", strings.Repeat("8", 64), map[string]string{"Cargo.toml": "[package]\nname = \"rand\"\nversion = \"0.8.5\"\n", "src/lib.rs": "pub fn random() -> u32 { 4 }\n"})
	hold(t, held, "crates.io", "serde_json", "1.0.140", strings.Repeat("0", 64), map[string]string{"Cargo.toml": "[package]\nname = \"serde_json\"\nversion = \"1.0.140\"\n"})
	rand8.Held = true
	require.Equal(t, []libfetch.Planned{git, rand8, rand9, sj}, plan(), "rand 0.8.5 held; serde_json held with another hash is not")
}

// TestPlanLibraries_rustRaisedVersion: a release raised the versions of the workspace's crates and did not write
// Cargo.lock, which still names them at the version before. Cargo builds with the library versions of that lock, and so
// does the plan.
func TestPlanLibraries_rustRaisedVersion(t *testing.T) {
	files := maps.Clone(rustWorkspace)
	for _, p := range []string{"app/Cargo.toml", "tool/Cargo.toml", "util/Cargo.toml"} {
		files[p] = strings.Replace(files[p], "version = \"0.1.0\"", "version = \"0.2.0\"", 1)
	}
	plan := func(files map[string]string) []libfetch.Planned {
		got, exit, err := indexer.PlanLibraries(context.Background(), config(t, files, "c1"), indexer.WalkSource(), &recorder{})
		require.NoError(t, err)
		require.Equal(t, indexer.ExitClean, exit)
		return got
	}
	want := plan(rustWorkspace)
	require.Len(t, want, 4)
	require.Equal(t, want, plan(files))
}
