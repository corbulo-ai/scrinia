package main

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/local"
)

// TestBuildFilesAreReadInTheCheckoutAlone: a build file can be a link: to a device that never ends, or to a file of the
// machine. Both are left, one to a file of the checkout is followed.
func TestBuildFilesAreReadInTheCheckoutAlone(t *testing.T) {
	clang := program(t, "clang-14")
	t.Setenv(local.EnvHome, t.TempDir())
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

// TestJoinedWithoutTheOneThatLeadsOut: of checkouts joined as one, that with a manifest that is a link out of it is left
// out and named; the others are indexed.
func TestJoinedWithoutTheOneThatLeadsOut(t *testing.T) {
	t.Setenv(local.EnvHome, t.TempDir())
	outside := filepath.Join(t.TempDir(), "outside.mod")
	require.NoError(t, os.WriteFile(outside, []byte("module example.com/secret\n"), 0o644))
	good := repo(t, filepath.Join(t.TempDir(), "good"), api)
	also := repo(t, filepath.Join(t.TempDir(), "also"), map[string]string{"go.mod": "module example.com/also\n\ngo 1.22\n", "a.go": "package also\n\nfunc Also() {}\n"})
	dir := filepath.Join(t.TempDir(), "bad")
	write(t, dir, map[string]string{"b.go": "package bad\n\nfunc Bad() {}\n"})
	require.NoError(t, os.Symlink(outside, filepath.Join(dir, "go.mod")))
	bad := repo(t, dir, nil)
	_, errs, code := scrinia(t, with("index", "-offline", "-as", "all", good, bad, also)...)
	require.Equal(t, exitPartial, code, errs)
	require.Contains(t, errs, "bad is left out: reading bad/go.mod: ")
	require.Contains(t, errs, "leads out of the checkout")
	require.NotContains(t, errs, "secret")
	out, errs, code := scrinia(t, with("ask", "-in", "all", "-json", `{ functions { rows(first: 100) { place } } }`)...)
	require.Equal(t, exitOK, code)
	require.Contains(t, out, `"good/main.go:12"`)
	require.Contains(t, out, `"also/a.go:3"`)
	require.NotContains(t, out, `"bad/`)
	require.Contains(t, out+errs, "bad is left out")

	_, errs, code = scrinia(t, with("index", "-offline", "-as", "alone", bad, func() string {
		other := filepath.Join(t.TempDir(), "bad2")
		require.NoError(t, os.MkdirAll(other, 0o755))
		require.NoError(t, os.Symlink(outside, filepath.Join(other, "go.mod")))
		return repo(t, other, nil)
	}())...)
	require.Equal(t, exitFault, code, errs)
	require.Contains(t, errs, "leads out of the checkout")
}
