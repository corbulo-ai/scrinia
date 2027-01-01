package heldfixture

import (
	"os"
	osexec "os/exec"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestLibs: the folder is there and absolute, in whatever way the test was built.
func TestLibs(t *testing.T) {
	libs := Libs(t)
	require.True(t, filepath.IsAbs(libs), libs)
	modules, err := os.ReadDir(libs)
	require.NoError(t, err)
	require.NotEmpty(t, modules)
}

// TestLibs_trimpath runs TestLibs as built with -trimpath, where runtime.Caller names no folder. Working copies share
// what they compile only when they are built that way.
func TestLibs_trimpath(t *testing.T) {
	out, err := osexec.CommandContext(t.Context(), "go", "test", "-trimpath", "-count=1", "-run", "^TestLibs$", ".").CombinedOutput()
	require.NoError(t, err, string(out))
}

// TestLibsAbove: from a package's folder up to the checkout's, and an error that names the folder where there is none.
func TestLibsAbove(t *testing.T) {
	root := t.TempDir()
	want := filepath.Join(root, "internal", "heldfixture", "libs")
	deep := filepath.Join(root, "gql", "callertest")
	require.NoError(t, os.MkdirAll(want, 0o750))
	require.NoError(t, os.MkdirAll(deep, 0o750))
	for _, from := range []string{deep, root} {
		got, err := libsAbove(from)
		require.NoError(t, err)
		require.Equal(t, want, got)
	}
	outside := t.TempDir()
	_, err := libsAbove(outside)
	require.ErrorContains(t, err, outside)
}
