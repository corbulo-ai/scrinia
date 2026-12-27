// Package testexec writes the executables a test runs (a stub tool on PATH, a wrapper that records its calls) so that
// running one never fails with "text file busy" (ETXTBSY).
//
// An executable cannot be run while any process holds it open for writing. A file a test writes itself is open for
// writing in the test binary until it is closed, and a fork another test of the same binary makes in that moment (to
// run any command) inherits the descriptor until its exec closes it: running the file then fails with ETXTBSY (Go
// issue 22315). Writing the file under a temporary name and renaming it does not help: the inherited descriptor is
// the same file's. Here the executable is written by a child process (install(1)) from a non-executable copy, so the
// test binary never holds a write descriptor to it.
package testexec

import (
	"os"
	"os/exec"
	"testing"

	"github.com/stretchr/testify/require"
)

// Write writes an executable file at path (mode 0755) holding content and returns path.
func Write(t testing.TB, path, content string) string {
	t.Helper()
	src := path + ".source"
	require.NoError(t, os.WriteFile(src, []byte(content), 0o644))
	out, err := exec.Command("install", "-m", "0755", src, path).CombinedOutput()
	require.NoError(t, err, "install %s: %s", path, out)
	require.NoError(t, os.Remove(src))
	return path
}
