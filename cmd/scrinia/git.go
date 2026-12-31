package main

import (
	"bytes"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
)

// gitRepository is a git repository to look at, and nothing in it can name a program. Git takes the programs it runs from
// the settings of the repository (.git/config: the monitor of its files, their filters, hooks, the remote it fetches
// missing objects from, and more in each release), and they are the checkout's text. So git is given a git directory of
// ours in place of the repository's: it links to what is data there (objects, references, index), and its settings are
// written here. The user's own settings are read as ever, but for the filters.
type gitRepository struct {
	dir string // the directory asked for: git's answers are about it, relative to it
	top string // the work tree it is in
	own string // our git directory
}

// openRepository is the repository dir is in; nil when it is in none, or there is no git to read it with. Close it.
func openRepository(dir string) (_ *gitRepository, err error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, nil
	}
	top, gitDir, err := gitDirOf(dir)
	if err != nil || gitDir == "" {
		return nil, err
	}
	own, err := os.MkdirTemp("", "scrinia-git-")
	if err != nil {
		return nil, err
	}
	r := &gitRepository{dir: dir, top: top, own: own}
	if err := r.fill(gitDir); err != nil {
		return nil, errors.Join(fmt.Errorf("reading the git repository of %s: %w", dir, err), r.Close())
	}
	return r, nil
}

// Close removes our git directory; what it links to stays.
func (r *gitRepository) Close() error { return os.RemoveAll(r.own) }

// gitDirOf finds the repository dir is in as git does: the nearest directory at or above it that holds a .git, which is
// the git directory or a file that names it. A .git that is no repository is passed over.
func gitDirOf(dir string) (top, gitDir string, err error) {
	for d := dir; ; d = filepath.Dir(d) {
		at := filepath.Join(d, ".git")
		if st, err := os.Stat(at); err == nil && !st.IsDir() {
			text, err := oneLine(at)
			if err != nil {
				return "", "", err
			}
			to, ok := strings.CutPrefix(text, "gitdir: ")
			if !ok {
				return "", "", fmt.Errorf("%s names no git directory", at)
			}
			at = under(d, to)
		}
		if st, err := os.Stat(filepath.Join(at, "HEAD")); err == nil && st.Mode().IsRegular() {
			return d, at, nil
		}
		if d == filepath.Dir(d) {
			return "", "", nil
		}
	}
}

func under(dir, p string) string {
	if filepath.IsAbs(p) {
		return filepath.Clean(p)
	}
	return filepath.Join(dir, p)
}

// oneLine is the text of a file that git keeps one line in, without its line end.
func oneLine(name string) (_ string, err error) {
	if st, err := os.Stat(name); err != nil {
		return "", err
	} else if !st.Mode().IsRegular() {
		return "", fmt.Errorf("%s is no file", name)
	}
	f, err := os.Open(name)
	if err != nil {
		return "", err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	b, err := io.ReadAll(io.LimitReader(f, 64<<10))
	return strings.TrimRight(string(b), "\r\n"), err
}

// fill makes our git directory from the repository's.
func (r *gitRepository) fill(gitDir string) error {
	common := gitDir // a linked work tree has the repository's git directory beside its own
	if text, err := oneLine(filepath.Join(gitDir, "commondir")); err == nil {
		common = under(gitDir, text)
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	head, err := oneLine(filepath.Join(gitDir, "HEAD"))
	if err != nil {
		return err
	}
	links := map[string]string{"index": filepath.Join(gitDir, "index")}
	for _, name := range []string{"objects", "refs", "packed-refs", "reftable", "shallow"} {
		links[name] = filepath.Join(common, name)
	}
	shared, err := filepath.Glob(filepath.Join(escaped(gitDir), "sharedindex.*")) // the parts of a split index
	if err != nil {
		return err
	}
	for _, p := range shared {
		links[filepath.Base(p)] = p
	}
	if err := os.Mkdir(filepath.Join(r.own, "info"), 0o700); err != nil {
		return err
	}
	for _, name := range []string{"exclude", "attributes"} {
		links[filepath.Join("info", name)] = filepath.Join(common, "info", name)
	}
	for name, to := range links {
		if _, err := os.Stat(to); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		if err := os.Symlink(to, filepath.Join(r.own, name)); err != nil {
			return err
		}
	}
	settings, err := r.plainSettings(filepath.Join(common, "config"))
	if err != nil {
		return err
	}
	if strings.Contains(settings, "refstorage = reftable") && common != gitDir {
		return errors.New("a linked work tree of a repository that keeps its references in tables is not read: index the repository itself")
	}
	// no monitor and no hook, whatever the user's settings say: a monitor would stay behind, watching for us
	settings += "[core]\n\tbare = false\n\tfsmonitor =\n\thooksPath = " + os.DevNull + "\n"
	write := func() error {
		return os.WriteFile(filepath.Join(r.own, "config"), []byte(settings), 0o600)
	}
	if err := errors.Join(os.WriteFile(filepath.Join(r.own, "HEAD"), []byte(head+"\n"), 0o600), write()); err != nil {
		return err
	}
	// The filters left are the user's. Git runs them in the checkout, where a script of a version manager would let a
	// file of the checkout choose the program: they are turned off too.
	names, err := r.git("config", "--null", "--name-only", "--list")
	if err != nil {
		return err
	}
	for _, key := range strings.Split(string(names), "\x00") {
		name, ok := strings.CutPrefix(key, "filter.")
		if dot := strings.LastIndexByte(name, '.'); ok && dot >= 0 {
			settings += "[filter \"" + strings.NewReplacer(`\`, `\\`, `"`, `\"`).Replace(name[:dot]) + "\"]\n\tclean =\n\tprocess =\n\trequired = false\n"
		}
	}
	return write()
}

func escaped(p string) string {
	return strings.NewReplacer(`\`, `\\`, `*`, `\*`, `?`, `\?`, `[`, `\[`).Replace(p)
}

// followed are the settings of a repository that are followed: how its objects, references and files are written. Each is
// one word; no other setting is asked for.
var (
	followed = `^(core\.(filemode|ignorecase|precomposeunicode|symlinks|autocrlf|eol|trustctime|checkstat)|extensions\.(objectformat|refstorage))$`
	oneWord  = regexp.MustCompile(`^[A-Za-z0-9]+$`)
)

// plainSettings are those the settings file at name states, as a settings file. The file is read as data, by a git that
// is in no repository.
func (r *gitRepository) plainSettings(name string) (string, error) {
	if st, err := os.Stat(name); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	} else if !st.Mode().IsRegular() {
		return "", fmt.Errorf("%s is no file", name)
	}
	out, err := runGit(nil, "config", "--file", name, "--no-includes", "--null", "--get-regexp", followed)
	if exit := (*exec.ExitError)(nil); errors.As(err, &exit) && exit.ExitCode() == 1 {
		return "", nil // it states none
	}
	if err != nil {
		return "", err
	}
	text, version := "", 0
	for _, kv := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		key, value, ok := strings.Cut(kv, "\n")
		if !ok {
			value = "true" // a name alone
		}
		if !oneWord.MatchString(value) {
			return "", fmt.Errorf("%s states %q for %s", name, value, key)
		}
		section, setting, _ := strings.Cut(key, ".")
		if section == "extensions" {
			version = 1
		}
		text += fmt.Sprintf("[%s]\n\t%s = %s\n", section, setting, value)
	}
	return text + fmt.Sprintf("[core]\n\trepositoryformatversion = %d\n", version), nil
}

// git runs git on the repository, to look only.
func (r *gitRepository) git(args ...string) ([]byte, error) { return r.gitAt(r.dir, nil, args...) }

func (r *gitRepository) gitAt(dir string, stdin []byte, args ...string) ([]byte, error) {
	return runGit(stdin, append([]string{"-C", dir, "--git-dir=" + r.own, "--work-tree=" + r.top, "--no-optional-locks"}, args...)...)
}

// gitSettings are the variables of the environment that say where git and the user's settings are. Every other one of git's
// is left out: they name another repository, or settings of the process that started this one (a hook's).
var gitSettings = []string{"GIT_EXEC_PATH", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM"}

// runGit starts git in the root directory and not where scrinia was started, which may be the checkout: a version
// manager's git is chosen by a file of the directory. It connects to nothing.
func runGit(stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.Command("git", args...)
	cmd.Dir = string(filepath.Separator)
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); !strings.HasPrefix(name, "GIT_") || slices.Contains(gitSettings, name) {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_ALLOW_PROTOCOL=", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0")
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stderr = bytes.NewReader(stdin), &stderr
	out, err := cmd.Output()
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// gitIn runs git once in the repository at dir.
func gitIn(dir string, args ...string) (_ []byte, err error) {
	r, err := openRepository(dir)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, fmt.Errorf("%s is in no git repository", dir)
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	return r.git(args...)
}

// changed reports whether dir holds what git has in no commit. A submodule counts by the commit it is at: what is
// changed in it is asked of itself. A file with a filter (Git LFS) that differs from what git holds is not counted: only
// the filter, a program, could say whether it is changed.
func (r *gitRepository) changed() (bool, error) {
	out, err := r.git("status", "--porcelain", "-z", "--no-renames", "--ignore-submodules=dirty", "--", ".")
	if err != nil {
		return false, err
	}
	var differ []byte
	files := 0
	for _, e := range strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") {
		if e == "" {
			return false, nil
		}
		p, ok := strings.CutPrefix(e, " M ")
		if !ok {
			return true, nil
		}
		differ = append(append(differ, p...), 0)
		files++
	}
	if out, err = r.gitAt(r.top, differ, "check-attr", "-z", "--stdin", "filter"); err != nil {
		return false, err
	}
	fields := strings.Split(strings.TrimSuffix(string(out), "\x00"), "\x00") // path, "filter", value
	if len(fields) != 3*files {
		return false, fmt.Errorf("git check-attr answers %d fields for %d files", len(fields), files)
	}
	for i := 2; i < len(fields); i += 3 {
		if fields[i] == "unspecified" || fields[i] == "unset" || fields[i] == "set" {
			return true, nil // it has no filter
		}
	}
	return false, nil
}
