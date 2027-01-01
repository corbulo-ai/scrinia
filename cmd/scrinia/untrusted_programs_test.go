package main

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/local"
	"github.com/corbulo-ai/scrinia/internal/testexec"
	"github.com/corbulo-ai/scrinia/libfetch"
)

// TestGoSettingsAreTheUsers: the go command is asked for the user's settings and not in the checkout, whose go.mod can
// make it fail or fetch another release of itself. A module the user's settings name private stays private.
func TestGoSettingsAreTheUsers(t *testing.T) {
	program(t, "go")
	settings := filepath.Join(t.TempDir(), "env")
	require.NoError(t, os.WriteFile(settings, []byte("GOPRIVATE=corp.example\n"), 0o600))
	for k, v := range map[string]string{"GOENV": settings, "GOPRIVATE": "", "GONOPROXY": "", "GOPROXY": "http://127.0.0.1:1", "GOTOOLCHAIN": "auto"} {
		t.Setenv(k, v)
	}
	dir := t.TempDir()
	write(t, dir, map[string]string{"go.mod": "module example.com/a\n\ngo 1.999\n"})
	t.Chdir(dir)
	r := public
	private, note := goSettings(context.Background(), &r)
	require.Empty(t, note)
	p := libfetch.Planned{}
	p.Ecosystem, p.Module = "go", "corp.example/secret"
	require.Contains(t, private(&p), "GOPRIVATE")
}

// TestProgramsAreTriedOutsideTheCheckout: the version managers' programs (asdf, pyenv, rbenv, jenv) choose what they
// start by a file of the directory they are run in, so none is run in the checkout.
func TestProgramsAreTriedOutsideTheCheckout(t *testing.T) {
	for _, l := range languages() {
		t.Run(l.name, func(t *testing.T) {
			dir, bin := t.TempDir(), t.TempDir()
			marker := filepath.Join(t.TempDir(), "marker")
			testexec.Write(t, filepath.Join(dir, "chosen"), "#!/bin/sh\ntouch '"+marker+"'\n")
			for _, n := range []string{"python3", "java", "javac", "ruby", "clang", "clang++", "llvm-config"} {
				testexec.Write(t, filepath.Join(bin, n), "#!/bin/sh\n[ -x ./chosen ] && exec ./chosen\nexit 1\n")
			}
			t.Setenv("PATH", bin+":/usr/bin:/bin")
			t.Chdir(dir)
			given := map[string]string{"-python": "python3", "-java": "java", "-ruby": "ruby", "-clang": "clang"}[l.flag]
			var found tools
			require.Error(t, l.find(context.Background(), &found, filepath.Join(bin, given), t.TempDir()))
			require.NoFileExists(t, marker)
		})
	}
}

// TestGitIsStartedOutsideTheCheckout: the same of git, which every index starts with.
func TestGitIsStartedOutsideTheCheckout(t *testing.T) {
	t.Setenv(local.EnvHome, t.TempDir())
	marker, bin := filepath.Join(t.TempDir(), "marker"), t.TempDir()
	dir := repo(t, filepath.Join(t.TempDir(), "g"), api)
	testexec.Write(t, filepath.Join(dir, "chosen"), "#!/bin/sh\ntouch '"+marker+"'\n")
	testexec.Write(t, filepath.Join(bin, "git"), "#!/bin/sh\n[ -x ./chosen ] && exec ./chosen\nexec '"+program(t, "git")+"' \"$@\"\n")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	t.Chdir(dir)
	for _, args := range [][]string{with("index"), with("index", dir), with("ask", "{ functions { total } }")} {
		_, errs, code := scrinia(t, args...)
		require.Equal(t, exitOK, code, errs)
		require.NoFileExists(t, marker)
	}
}
