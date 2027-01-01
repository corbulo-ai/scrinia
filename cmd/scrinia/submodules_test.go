package main

import (
	"bytes"
	"context"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/indexer"
	"github.com/corbulo-ai/scrinia/internal/local"
	"github.com/corbulo-ai/scrinia/internal/testexec"
)

// asSubmodule makes the repository at dir/name a submodule of the one at dir, and returns its commit.
func asSubmodule(t *testing.T, dir, name string) string {
	t.Helper()
	runIn(t, dir, "git", "-c", "advice.addEmbeddedRepo=false", "add", name)
	runIn(t, dir, "git", "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "submodule")
	return runIn(t, filepath.Join(dir, name), "git", "rev-parse", "HEAD")
}

// TestSubmoduleWithoutItsRepository: a copy of a checkout can lack the git directories of its submodules. Git looks for
// a repository upwards, and the one above lists the submodule again: it is not taken for the submodule's own. A
// submodule that leads back to the repository it is in ends too.
func TestSubmoduleWithoutItsRepository(t *testing.T) {
	files := map[string]string{"a.go": "package a\n"}
	dotGit := func(dir, text string) {
		require.NoError(t, os.RemoveAll(filepath.Join(dir, ".git")))
		require.NoError(t, os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: "+text+"\n"), 0o644))
	}
	for name, set := range map[string]func(t *testing.T, dir string) indexer.Submodules{
		"its .git leads nowhere": func(t *testing.T, dir string) indexer.Submodules {
			repo(t, filepath.Join(dir, "sub"), files)
			at := asSubmodule(t, dir, "sub")
			dotGit(filepath.Join(dir, "sub"), "../.git/modules/sub")
			return indexer.Submodules{"sub": at}
		},
		"its .git is empty": func(t *testing.T, dir string) indexer.Submodules {
			repo(t, filepath.Join(dir, "sub"), files)
			at := asSubmodule(t, dir, "sub")
			require.NoError(t, os.RemoveAll(filepath.Join(dir, "sub", ".git")))
			require.NoError(t, os.Mkdir(filepath.Join(dir, "sub", ".git"), 0o755))
			return indexer.Submodules{"sub": at}
		},
		"one deeper": func(t *testing.T, dir string) indexer.Submodules {
			mid := repo(t, filepath.Join(dir, "lib", "mid"), files)
			repo(t, filepath.Join(mid, "in", "low"), files)
			low := asSubmodule(t, mid, "in/low")
			at := asSubmodule(t, dir, "lib/mid")
			dotGit(filepath.Join(mid, "in", "low"), "../../.git/modules/low")
			return indexer.Submodules{"lib/mid": at, "lib/mid/in/low": low}
		},
		"all of three levels": func(t *testing.T, dir string) indexer.Submodules {
			mid := repo(t, filepath.Join(dir, "mid"), files)
			repo(t, filepath.Join(mid, "low"), files)
			asSubmodule(t, mid, "low")
			at := asSubmodule(t, dir, "mid")
			dotGit(filepath.Join(mid, "low"), "../../.git/modules/mid/modules/low")
			dotGit(mid, "../.git/modules/mid")
			return indexer.Submodules{"mid": at}
		},
		"a circle by its .git": func(t *testing.T, dir string) indexer.Submodules {
			sub := repo(t, filepath.Join(dir, "sub"), files)
			repo(t, filepath.Join(sub, "sub"), files)
			at := asSubmodule(t, dir, "sub")
			dotGit(filepath.Join(sub, "sub"), "../../.git")
			dotGit(sub, "../.git")
			return indexer.Submodules{"sub": at, "sub/sub": at, "sub/sub/sub": at}
		},
		"a circle by a link": func(t *testing.T, dir string) indexer.Submodules {
			repo(t, filepath.Join(dir, "sub"), files)
			at := asSubmodule(t, dir, "sub")
			require.NoError(t, os.RemoveAll(filepath.Join(dir, "sub")))
			require.NoError(t, os.Symlink(".", filepath.Join(dir, "sub")))
			return indexer.Submodules{"sub": at}
		},
		"a circle by a link above it": func(t *testing.T, dir string) indexer.Submodules {
			repo(t, filepath.Join(dir, "lib", "sub"), files)
			at := asSubmodule(t, dir, "lib/sub")
			require.NoError(t, os.RemoveAll(filepath.Join(dir, "lib")))
			require.NoError(t, os.Symlink("..", filepath.Join(dir, "lib")))
			return indexer.Submodules{"lib/sub": at}
		},
	} {
		t.Run(name, func(t *testing.T) {
			ctx, stop := context.WithTimeout(t.Context(), 30*time.Second)
			defer stop()
			dir := repo(t, filepath.Join(t.TempDir(), "sub"), files)
			want := set(t, dir)
			co, err := open(ctx, dir)
			require.NoError(t, err)
			require.Equal(t, want, co.submodules)
			require.Contains(t, co.files, "a.go")
			require.True(t, strings.HasPrefix(co.commit, runIn(t, dir, "git", "rev-parse", "HEAD")), co.commit)
		})
	}
}

// TestIndexOfASubmoduleWithoutItsRepository: the submodule's directory given by itself is one outside git.
func TestIndexOfASubmoduleWithoutItsRepository(t *testing.T) {
	for name, set := range map[string]func(dir string) error{
		"leads nowhere": func(dir string) error {
			return os.WriteFile(filepath.Join(dir, ".git"), []byte("gitdir: ../none\n"), 0o644)
		},
		"empty": func(dir string) error { return os.Mkdir(filepath.Join(dir, ".git"), 0o755) },
		"none":  func(string) error { return nil },
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv(local.EnvHome, t.TempDir())
			dir := repo(t, filepath.Join(t.TempDir(), "g"), map[string]string{"a.go": "package a\n"})
			sub := repo(t, filepath.Join(dir, "sub"), api)
			asSubmodule(t, dir, "sub")
			require.NoError(t, os.RemoveAll(filepath.Join(sub, ".git")))
			require.NoError(t, set(sub))
			ctx, stop := context.WithTimeout(t.Context(), 60*time.Second)
			defer stop()
			var out, errs bytes.Buffer
			require.Equal(t, exitOK, run(ctx, streams{&out, &errs}, with("index", "-offline", sub)), errs.String())
			require.Contains(t, out.String(), "commit none")
			require.Contains(t, functionsOf(t, sub), "find main.go:12")
		})
	}
}

// TestIndexStopsInEveryGitCall: a run that is told to stop does so whichever git it waits for, also when what it
// started holds on to the output, and leaves nothing behind.
func TestIndexStopsInEveryGitCall(t *testing.T) {
	real := program(t, "git")
	dir := repo(t, filepath.Join(t.TempDir(), "g"), api)
	repo(t, filepath.Join(dir, "sub"), map[string]string{"a.go": "package a\n"})
	asSubmodule(t, dir, "sub")
	then := time.Now().Add(-time.Hour)
	write(t, dir, map[string]string{"main.go": api["main.go"] + "\n"})
	require.NoError(t, os.Chtimes(filepath.Join(dir, "main.go"), then, then))
	bin := t.TempDir()
	testexec.Write(t, filepath.Join(bin, "git"), "#!/bin/sh\necho x >> \"$CALLS\"\nif [ $(wc -l < \"$CALLS\") -eq \"$HANGS\" ]; then : > \"$CALLS.hangs\"; sleep 20; exit 1; fi\nexec '"+real+"' \"$@\"\n")
	t.Setenv("PATH", bin+":"+os.Getenv("PATH"))
	calls := 0
	for n := 1; ; n++ {
		calls = n - 1
		t.Setenv(local.EnvHome, t.TempDir())
		t.Setenv("TMPDIR", t.TempDir())
		at := filepath.Join(t.TempDir(), "calls")
		t.Setenv("CALLS", at)
		t.Setenv("HANGS", fmt.Sprint(n))
		ctx, stop := context.WithCancel(t.Context())
		done := make(chan int, 1)
		var out, errs bytes.Buffer
		go func() { done <- run(ctx, streams{&out, &errs}, with("index", "-offline", dir)) }()
		hangs := func() bool { _, err := os.Stat(at + ".hangs"); return err == nil }
		code, ended := 0, false
		for !ended && !hangs() {
			select {
			case code = <-done:
				ended = true
			case <-time.After(5 * time.Millisecond):
			}
		}
		stop()
		if ended { // it made fewer calls than n
			require.Equal(t, exitOK, code, errs.String())
			break
		}
		select {
		case code = <-done:
		case <-time.After(10 * time.Second):
			require.Fail(t, "the run goes on", "git call %d", n)
		}
		require.Equal(t, exitCancelled, code, "git call %d: %s", n, errs.String())
		left, err := filepath.Glob(filepath.Join(os.Getenv("TMPDIR"), "*"))
		require.NoError(t, err)
		require.Empty(t, left, "git call %d", n)
	}
	require.Greater(t, calls, 8)
}

// TestEndlessFilesInARepository: a file of a prepared .git can be a link to a device that never ends.
func TestEndlessFilesInARepository(t *testing.T) {
	for _, name := range []string{"info/attributes", "info/exclude", "objects/info/alternates", "packed-refs", "shallow", "index", "HEAD", "config", "commondir", "refs/heads/BRANCH"} {
		for _, in := range []string{".", "sub", "embedded"} { // a submodule, and a repository git lists as a new directory
			t.Run(name+" in "+in, func(t *testing.T) {
				dir := repo(t, filepath.Join(t.TempDir(), "g"), map[string]string{"a.go": "package a\n"})
				repo(t, filepath.Join(dir, "sub"), map[string]string{"a.go": "package a\n"})
				asSubmodule(t, dir, "sub")
				repo(t, filepath.Join(dir, "embedded"), map[string]string{"a.go": "package a\n"})
				at := filepath.Join(dir, in)
				branch := runIn(t, at, "git", "symbolic-ref", "--short", "HEAD")
				file := filepath.Join(at, ".git", strings.Replace(name, "BRANCH", branch, 1))
				require.NoError(t, os.MkdirAll(filepath.Dir(file), 0o755))
				require.NoError(t, os.RemoveAll(file))
				require.NoError(t, os.Symlink("/dev/zero", file))
				ctx, stop := context.WithTimeout(t.Context(), 20*time.Second)
				defer stop()
				_, err := open(ctx, dir)
				require.NoError(t, ctx.Err(), "%v", err)
			})
		}
	}
}
