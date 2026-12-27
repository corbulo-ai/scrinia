package indexer_test

import (
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/indexer"
)

// gitIn runs git in dir as a caller of SubmodulesOf does.
func gitIn(dir string, args ...string) ([]byte, error) {
	return exec.Command("git", append([]string{"-C", dir, "-c", "user.email=t@example.com", "-c", "user.name=t"}, args...)...).Output()
}

func commitOf(digit string) string { return strings.Repeat(digit, 40) }

// SubmodulesOf names every submodule git records and its commit: one the checkout does not hold (lib/forge-std), one
// it holds (governance), and the one that one leaves unfetched (governance/lib/solmate). Moving a submodule changes
// its commit and nothing else.
func TestSubmodulesOf(t *testing.T) {
	root := t.TempDir()
	git := func(dir string, args ...string) {
		t.Helper()
		out, err := gitIn(dir, args...)
		require.NoError(t, err, "git %v: %s", args, out)
	}
	link := func(dir, commit, path string) {
		git(dir, "update-index", "--add", "--cacheinfo", "160000,"+commit+","+path)
	}
	held := filepath.Join(root, "governance")
	require.NoError(t, os.MkdirAll(held, 0o755))
	require.NoError(t, os.WriteFile(filepath.Join(root, "foundry.toml"), []byte("[profile.default]\n"), 0o644))
	git(root, "init", "-q")
	git(root, "add", "foundry.toml")
	git(held, "init", "-q")
	link(held, commitOf("3"), "lib/solmate")
	link(root, commitOf("1"), "lib/forge-std")
	link(root, commitOf("2"), "governance")

	got, err := indexer.SubmodulesOf(root, gitIn)
	require.NoError(t, err)
	want := indexer.Submodules{"lib/forge-std": commitOf("1"), "governance": commitOf("2"), "governance/lib/solmate": commitOf("3")}
	require.Equal(t, want, got)

	link(root, commitOf("4"), "lib/forge-std")
	got, err = indexer.SubmodulesOf(root, gitIn)
	require.NoError(t, err)
	want["lib/forge-std"] = commitOf("4")
	require.Equal(t, want, got)
}

// A composition's submodules are each repository's under its name, written at the root and read back as they were, a
// path with a line break included; with none there is no file, and an earlier run's is gone.
func TestCompose_submodules(t *testing.T) {
	root := t.TempDir()
	cos := []indexer.Checkout{
		{Name: "a", Dir: filepath.Join(root, "a"), Commit: "1", Submodules: indexer.Submodules{"lib/x": commitOf("a"), "odd\npath": commitOf("b")}},
		{Name: "b", Dir: filepath.Join(root, "b"), Commit: "2", Submodules: indexer.Submodules{"lib/x": commitOf("c")}},
	}
	comp, err := indexer.Compose(root, "p", cos, nil)
	require.NoError(t, err)
	got, err := indexer.ReadSubmodules(comp.SubmodulesFile)
	require.NoError(t, err)
	require.Equal(t, indexer.Submodules{"a/lib/x": commitOf("a"), "a/odd\npath": commitOf("b"), "b/lib/x": commitOf("c")}, got)
	require.NotContains(t, comp.Source.Paths(), filepath.Base(comp.SubmodulesFile), "the file is none of the root's sources")

	file := comp.SubmodulesFile
	cos[0].Submodules, cos[1].Submodules = nil, nil
	comp, err = indexer.Compose(root, "p", cos, nil)
	require.NoError(t, err)
	require.Empty(t, comp.SubmodulesFile)
	require.NoFileExists(t, file)
}

// A commit that is not one in full, or a path outside the checkout, is refused: read as one, it would name other code.
func TestReadSubmodules_refused(t *testing.T) {
	for name, line := range map[string]string{
		"a short commit":            `abc1234 "lib/x"`,
		"a branch":                  `main "lib/x"`,
		"a path above the checkout": commitOf("a") + ` "../x"`,
		"an absolute path":          commitOf("a") + ` "/x"`,
		"a path not quoted":         commitOf("a") + ` lib/x`,
		"no path":                   commitOf("a"),
	} {
		t.Run(name, func(t *testing.T) {
			file := filepath.Join(t.TempDir(), "submodules")
			require.NoError(t, os.WriteFile(file, []byte(line+"\n"), 0o644))
			_, err := indexer.ReadSubmodules(file)
			require.Error(t, err)
		})
	}
	none, err := indexer.ReadSubmodules("")
	require.NoError(t, err)
	require.Empty(t, none)
}
