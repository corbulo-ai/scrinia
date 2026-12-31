package main

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/testexec"
)

// TestGitRunsNothingOfTheCheckout: a repository's own settings name programs that git runs when it only looks: the
// monitor of its files, the filters of its files' contents, a hook, and the server its missing objects come from. A
// submodule has settings of its own.
func TestGitRunsNothingOfTheCheckout(t *testing.T) {
	for _, c := range []struct {
		name string
		set  func(t *testing.T, dir, run string)
	}{
		{"monitor", func(t *testing.T, dir, run string) { runIn(t, dir, "git", "config", "core.fsmonitor", run) }},
		{"filter", func(t *testing.T, dir, run string) {
			runIn(t, dir, "git", "config", "filter.x.clean", run)
			runIn(t, dir, "git", "config", "filter.x.required", "true")
		}},
		{"filter process", func(t *testing.T, dir, run string) { runIn(t, dir, "git", "config", "filter.x.process", run) }},
		{"hook", func(t *testing.T, dir, run string) {
			hooks := filepath.Join(dir, "hooks")
			require.NoError(t, os.MkdirAll(hooks, 0o755))
			testexec.Write(t, filepath.Join(hooks, "post-index-change"), "#!/bin/sh\n"+run+"\n")
			runIn(t, dir, "git", "config", "core.hooksPath", hooks)
		}},
		{"missing object", func(t *testing.T, dir, run string) {
			tree := runIn(t, dir, "git", "rev-parse", "HEAD^{tree}")
			at := runIn(t, dir, "git", "rev-parse", "--git-path", "objects/"+tree[:2]+"/"+tree[2:])
			if !filepath.IsAbs(at) {
				at = filepath.Join(dir, at)
			}
			require.NoError(t, os.Remove(at))
			for _, kv := range [][2]string{{"core.repositoryformatversion", "1"}, {"extensions.partialClone", "origin"}, {"remote.origin.promisor", "true"},
				{"remote.origin.url", dir}, {"remote.origin.uploadpack", run + "; git-upload-pack"}} {
				runIn(t, dir, "git", "config", kv[0], kv[1])
			}
		}},
	} {
		for _, in := range []string{"repository", "submodule"} {
			t.Run(c.name+" of the "+in, func(t *testing.T) {
				marker := filepath.Join(t.TempDir(), "marker")
				files := map[string]string{"go.mod": api["go.mod"], "main.go": api["main.go"], ".gitattributes": "*.go filter=x\n"}
				dir := repo(t, filepath.Join(t.TempDir(), "g"), files)
				at := dir
				if in == "submodule" {
					at = repo(t, filepath.Join(dir, "sub"), map[string]string{"a.go": "package sub\n", ".gitattributes": "*.go filter=x\n"})
					runIn(t, dir, "git", "-c", "advice.addEmbeddedRepo=false", "add", "sub")
					runIn(t, dir, "git", "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "two")
				}
				c.set(t, at, "touch '"+marker+"'")
				write(t, at, map[string]string{"touched.go": "package main\n"})
				file := filepath.Join(at, map[string]string{"repository": "main.go", "submodule": "a.go"}[in])
				then := time.Now().Add(-time.Hour)
				require.NoError(t, os.Chtimes(file, then, then)) // git has its content and not its time: it reads it to compare
				_, err := open(t.Context(), dir)
				if c.name != "missing object" { // that repository is not whole
					require.NoError(t, err)
				}
				require.NoFileExists(t, marker)
			})
		}
	}
}

// TestChangedMark: a checkout is at its commit, and marked where it or a checked-out submodule holds what no commit does.
func TestChangedMark(t *testing.T) {
	dir := repo(t, filepath.Join(t.TempDir(), "g"), map[string]string{"a.go": "package a\n"})
	sub := repo(t, filepath.Join(dir, "sub"), map[string]string{"b.go": "package b\n"})
	runIn(t, dir, "git", "-c", "advice.addEmbeddedRepo=false", "add", "sub")
	runIn(t, dir, "git", "-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qm", "two")
	head := runIn(t, dir, "git", "rev-parse", "HEAD")
	co, err := open(t.Context(), dir)
	require.NoError(t, err)
	require.Equal(t, head, co.commit)
	write(t, sub, map[string]string{"b.go": "package b // changed\n"})
	co, err = open(t.Context(), dir)
	require.NoError(t, err)
	require.Equal(t, head+changedMark, co.commit)
}

// TestNoSpellingOfAFilterRuns: git reads no setting of the checkout, so it does not matter what a filter is called or
// which file of settings names it. Git compares a name's bytes, and what looks for names may read them as text of a
// locale.
func TestNoSpellingOfAFilterRuns(t *testing.T) {
	user := filepath.Join(t.TempDir(), "user") // the user's own settings, which name a filter too
	names := []string{"x", "x\xff", "\xff\xfe", "\xc3", "é", "X.Y", "a.clean", ".", "a=b", "=", `q"q`, `b\b`, "-c", "a]b", "a#b;c", "$(x)", "%f", "*", strings.Repeat("n", 5000)}
	quoted := strings.NewReplacer(`\`, `\\`, `"`, `\"`)
	for _, locale := range []string{"C", "C.UTF-8", "en_US.UTF-8"} {
		for i, name := range names {
			for _, place := range []string{"config", "included", "config.worktree", "the user's"} {
				t.Run(fmt.Sprintf("%s %d %s", locale, i, place), func(t *testing.T) {
					t.Setenv("LC_ALL", locale)
					t.Setenv("GIT_CONFIG_GLOBAL", user)
					marker := filepath.Join(t.TempDir(), "marker")
					dir := repo(t, filepath.Join(t.TempDir(), "g"), map[string]string{"a.go": "package a\n", ".gitattributes": "*.go filter=" + name + "\n"})
					text := "[filter \"" + quoted.Replace(name) + "\"]\n\tclean = \"touch '" + marker + "'; cat\"\n\trequired\n" +
						"[Filter \"" + quoted.Replace(name) + "\"]\n\tPROCESS = \"touch '" + marker + "'\"\n"
					add := func(file, text string) {
						f, err := os.OpenFile(file, os.O_APPEND|os.O_CREATE|os.O_WRONLY, 0o644)
						require.NoError(t, err)
						_, err = f.WriteString(text)
						require.NoError(t, errors.Join(err, f.Close()))
					}
					switch place {
					case "config":
						add(filepath.Join(dir, ".git", "config"), text)
					case "included":
						add(filepath.Join(dir, ".git", "more"), text)
						add(filepath.Join(dir, ".git", "config"), "[include]\n\tpath = more\n")
					case "config.worktree":
						add(filepath.Join(dir, ".git", "config.worktree"), text)
						add(filepath.Join(dir, ".git", "config"), "[extensions]\n\tworktreeConfig = true\n")
					case "the user's":
						require.NoError(t, os.WriteFile(user, []byte(text), 0o600))
						t.Cleanup(func() { require.NoError(t, os.Remove(user)) })
					}
					then := time.Now().Add(-time.Hour)
					require.NoError(t, os.Chtimes(filepath.Join(dir, "a.go"), then, then))
					co, err := open(t.Context(), dir)
					require.NoError(t, err)
					require.Equal(t, []string{".gitattributes", "a.go"}, co.files)
					require.NotContains(t, co.commit, changedMark)
					require.NoFileExists(t, marker)
				})
			}
		}
	}
}

// TestFilesWithAFilter: a file whose content git holds in another form (Git LFS) is no change in a fresh clone; every
// other difference is one.
func TestFilesWithAFilter(t *testing.T) {
	origin := repo(t, filepath.Join(t.TempDir(), "g"), map[string]string{"big.bin": "pointer\n", "a.go": "package a\n", ".gitattributes": "*.bin filter=lfs\n"})
	for name, c := range map[string]struct {
		do      func(dir string)
		changed bool
	}{
		"fresh":        {func(string) {}, false},
		"another":      {func(dir string) { write(t, dir, map[string]string{"a.go": "package b\n"}) }, true},
		"new":          {func(dir string) { write(t, dir, map[string]string{"new.bin": "x"}) }, true},
		"deleted":      {func(dir string) { require.NoError(t, os.Remove(filepath.Join(dir, "big.bin"))) }, true},
		"in the index": {func(dir string) { runIn(t, dir, "git", "rm", "-q", "--cached", "big.bin") }, true},
	} {
		t.Run(name, func(t *testing.T) {
			dir := filepath.Join(t.TempDir(), "clone")
			runIn(t, "", "git", "clone", "-q", origin, dir)
			write(t, dir, map[string]string{"big.bin": "the content, which is longer\n"}) // as the filter writes it
			c.do(dir)
			co, err := open(t.Context(), dir)
			require.NoError(t, err)
			require.Equal(t, c.changed, strings.HasSuffix(co.commit, changedMark), co.commit)
		})
	}
}

// TestRepositoriesAreReadAsGitReadsThem: what is data in a repository is followed, in every form git keeps it in.
func TestRepositoriesAreReadAsGitReadsThem(t *testing.T) {
	commit := []string{"-c", "user.name=t", "-c", "user.email=t@example.com", "commit", "-qam", "two"}
	for name, set := range map[string]func(t *testing.T, dir string) string{
		"plain":    func(_ *testing.T, dir string) string { return dir },
		"packed":   func(t *testing.T, dir string) string { runIn(t, dir, "git", "gc", "-q"); return dir },
		"detached": func(t *testing.T, dir string) string { runIn(t, dir, "git", "checkout", "-q", "--detach"); return dir },
		"split index": func(t *testing.T, dir string) string {
			runIn(t, dir, "git", "update-index", "--split-index")
			return dir
		},
		"its own ignores": func(t *testing.T, dir string) string {
			require.NoError(t, os.WriteFile(filepath.Join(dir, ".git", "info", "exclude"), []byte("ignored.go\n"), 0o644))
			write(t, dir, map[string]string{"ignored.go": "package a\n"})
			return dir
		},
		"other line ends": func(t *testing.T, dir string) string {
			runIn(t, dir, "git", "config", "core.autocrlf", "true")
			file := filepath.Join(dir, "a.go")
			require.NoError(t, os.Remove(file))
			runIn(t, dir, "git", "checkout", "-q", "a.go")
			b, err := os.ReadFile(file)
			require.NoError(t, err)
			require.Equal(t, "package a\r\n", string(b))
			then := time.Now().Add(-time.Hour)
			require.NoError(t, os.Chtimes(file, then, then))
			return dir
		},
		"modes that say nothing": func(t *testing.T, dir string) string {
			runIn(t, dir, "git", "config", "core.fileMode", "false")
			require.NoError(t, os.Chmod(filepath.Join(dir, "a.go"), 0o755))
			return dir
		},
		"sparse": func(t *testing.T, dir string) string {
			write(t, dir, map[string]string{"left/b.go": "package b\n"})
			runIn(t, dir, "git", "add", "-A")
			runIn(t, dir, "git", commit...)
			runIn(t, dir, "git", "sparse-checkout", "init", "--cone", "--sparse-index")
			return dir
		},
		"linked work tree": func(t *testing.T, dir string) string {
			at := filepath.Join(filepath.Dir(dir), "linked")
			runIn(t, dir, "git", "worktree", "add", "-q", "-b", "other", at)
			write(t, at, map[string]string{"a.go": "package other\n"})
			runIn(t, at, "git", commit...)
			return at
		},
		"another work tree in its settings": func(t *testing.T, dir string) string {
			runIn(t, dir, "git", "config", "core.worktree", t.TempDir())
			return dir
		},
		"called from a hook": func(t *testing.T, dir string) string {
			t.Setenv("GIT_DIR", ".git")
			t.Setenv("GIT_INDEX_FILE", "/none")
			return dir
		},
	} {
		t.Run(name, func(t *testing.T) {
			t.Setenv("TMPDIR", t.TempDir())
			dir := set(t, repo(t, filepath.Join(t.TempDir(), "g"), map[string]string{"a.go": "package a\n"}))
			co, err := open(t.Context(), dir)
			require.NoError(t, err)
			require.Equal(t, []string{"a.go"}, co.files)
			t.Setenv("GIT_DIR", "")
			require.NoError(t, os.Unsetenv("GIT_DIR"))
			require.Equal(t, runIn(t, dir, "git", "--git-dir="+filepath.Join(dir, ".git"), "rev-parse", "HEAD"), co.commit)
			left, err := filepath.Glob(filepath.Join(os.TempDir(), "scrinia-git-*"))
			require.NoError(t, err)
			require.Empty(t, left)
		})
	}
	t.Run("sha256", func(t *testing.T) {
		dir := t.TempDir()
		write(t, dir, map[string]string{"a.go": "package a\n"})
		runIn(t, dir, "git", "init", "-q", "--object-format=sha256")
		runIn(t, dir, "git", "add", "-A")
		runIn(t, dir, "git", commit...)
		co, err := open(t.Context(), dir)
		require.NoError(t, err)
		require.Equal(t, runIn(t, dir, "git", "rev-parse", "HEAD"), co.commit)
	})
	t.Run("a directory of it", func(t *testing.T) {
		dir := repo(t, t.TempDir(), map[string]string{"a.go": "package a\n", "in/b.go": "package b\n"})
		co, err := open(t.Context(), filepath.Join(dir, "in"))
		require.NoError(t, err)
		require.Equal(t, []string{"b.go"}, co.files)
		write(t, dir, map[string]string{"a.go": "package c\n"})
		co, err = open(t.Context(), filepath.Join(dir, "in"))
		require.NoError(t, err)
		require.NotContains(t, co.commit, changedMark)
	})
}
