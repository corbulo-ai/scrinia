package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestBuildFilesAreReadInTheCheckoutAlone: a build file can be a link: to a device that never ends, or to a file of the
// machine. Both are left, one to a file of the checkout is followed.
func TestBuildFilesAreReadInTheCheckoutAlone(t *testing.T) {
	clang := program(t, "clang-14")
	t.Setenv(envHome, t.TempDir())
	const database = `[{"directory":"/b","file":"/b/a.c","arguments":["cc","-DWORD=\"told\"","-c","a.c"]}]`
	outside := filepath.Join(t.TempDir(), "outside.json")
	require.NoError(t, os.WriteFile(outside, []byte(database), 0o644))
	for _, c := range []struct {
		to   string
		told bool
	}{{"/dev/zero", false}, {outside, false}, {"build/real.json", true}} {
		t.Run(filepath.Base(c.to), func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "c")
			write(t, dir, map[string]string{"a.c": "#ifndef WORD\n#define WORD \"\"\n#endif\nconst char *w(void) { return WORD; }\n", "build/real.json": database})
			require.NoError(t, os.Symlink(c.to, filepath.Join(dir, "compile_commands.json")))
			dir = repo(t, dir, nil)
			_, errs, code := scrinia(t, with("index", "-offline", "-clang", clang, dir)...)
			require.Contains(t, []int{exitOK, exitPartial}, code, errs)
			out, errs, code := scrinia(t, with("ask", "-in", dir, "-json", `{ uses(literal: "told") { rows { place } } }`)...)
			require.Equal(t, exitOK, code, errs)
			require.Equal(t, c.told, strings.Contains(out, `"a.c:`), out)
		})
	}
}
