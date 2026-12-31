package main

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/indexer"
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
func openRepository(ctx context.Context, dir string) (_ *gitRepository, err error) {
	if _, err := exec.LookPath("git"); err != nil {
		return nil, nil
	}
	top, gitDir, err := gitDirOf(dir)
	if err != nil || gitDir == "" {
		return nil, err
	}
	return newRepository(ctx, dir, top, gitDir)
}

// openSubmodule is the repository of the submodule checked out at dir; nil when none is: dir has no .git, or one that
// leads to no repository (a copy made without the git directory of the repository above keeps its submodules there), or
// dir is behind a link. The repository above is never taken for it: it would list the submodule again, and again.
func openSubmodule(ctx context.Context, dir string) (*gitRepository, error) {
	if real, err := filepath.EvalSymlinks(dir); errors.Is(err, os.ErrNotExist) || err == nil && real != dir {
		return nil, nil
	} else if err != nil {
		return nil, err
	}
	top, gitDir, err := gitDirOf(dir)
	if err != nil || top != dir {
		return nil, err
	}
	return newRepository(ctx, dir, top, gitDir)
}

func newRepository(ctx context.Context, dir, top, gitDir string) (*gitRepository, error) {
	own, err := os.MkdirTemp("", "scrinia-git-")
	if err != nil {
		return nil, err
	}
	r := &gitRepository{dir: dir, top: top, own: own}
	if err := r.fill(ctx, gitDir); err != nil {
		return nil, errors.Join(fmt.Errorf("reading the git repository of %s: %w", dir, err), r.Close())
	}
	return r, nil
}

// Close removes our git directory; what it links to stays.
func (r *gitRepository) Close() error { return os.RemoveAll(r.own) }

// gitDirOf finds the repository dir is in as git does: the nearest directory at or above it that holds a .git, which is
// the git directory or a file that names it. A .git directory that is no repository is passed over; at a file that names
// none the search ends with none ("").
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
			if at = under(d, to); !isGitDir(at) {
				return "", "", nil
			}
		}
		if isGitDir(at) {
			return d, at, nil
		}
		if d == filepath.Dir(d) {
			return "", "", nil
		}
	}
}

// isGitDir reports whether git takes dir for a git directory: it has a HEAD, and objects and references of its own or,
// for a linked work tree, the name of the directory that has them.
func isGitDir(dir string) bool {
	has := func(name string) bool {
		_, err := os.Stat(filepath.Join(dir, name))
		return err == nil
	}
	return has("HEAD") && (has("commondir") || has("objects") && has("refs"))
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
func (r *gitRepository) fill(ctx context.Context, gitDir string) error {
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
		if st, err := os.Stat(to); errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		} else if !st.IsDir() && !st.Mode().IsRegular() {
			return fmt.Errorf("%s is neither a file nor a directory", to) // a device, whose reading may never end
		}
		if err := os.Symlink(to, filepath.Join(r.own, name)); err != nil {
			return err
		}
	}
	settings, err := plainSettings(ctx, filepath.Join(common, "config"))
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
	names, err := r.git(ctx, "config", "--null", "--name-only", "--list")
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
	oneWord  = regexp.MustCompile(`^[A-Za-z0-9]*$`)
)

// plainSettings are those the settings file at name states, as a settings file. The file is read as data, by a git that
// is in no repository.
func plainSettings(ctx context.Context, name string) (string, error) {
	if st, err := os.Stat(name); errors.Is(err, os.ErrNotExist) {
		return "", nil
	} else if err != nil {
		return "", err
	} else if !st.Mode().IsRegular() {
		return "", fmt.Errorf("%s is no file", name)
	}
	out, err := runGit(ctx, nil, nil, "config", "--file", name, "--no-includes", "--null", "--get-regexp", followed)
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
		if key == "extensions.refstorage" && value == "files" {
			continue // the form that every git reads and an older one knows no name for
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
func (r *gitRepository) git(ctx context.Context, args ...string) ([]byte, error) {
	return r.gitAt(ctx, r.dir, nil, args...)
}

func (r *gitRepository) gitAt(ctx context.Context, dir string, stdin []byte, args ...string) ([]byte, error) {
	return runGit(ctx, stdin, []string{"-C", dir, "--git-dir=" + r.own, "--work-tree=" + r.top, "--no-optional-locks"}, args...)
}

// gitSettings are the variables of the environment that say where git and the user's settings are. Every other one of git's
// is left out: they name another repository, or settings of the process that started this one (a hook's).
var gitSettings = []string{"GIT_EXEC_PATH", "GIT_CONFIG_GLOBAL", "GIT_CONFIG_SYSTEM", "GIT_CONFIG_NOSYSTEM"}

// gitAllocBytes is the most git may take in one piece. It reads references, lists of alternate object directories and the
// like whole, however long they are, and one that is a link to an endless device has no end. The largest it reads so in
// a sound repository is a file whose line ends it converts: 100 MiB at GitHub's limit, in a buffer that grows by half.
const gitAllocBytes = 256 << 20

// runGit runs git with args, after the options at. It ends with ctx. It starts git in the root directory and not where scrinia was started, which may be the checkout: a version
// manager's git is chosen by a file of the directory. It connects to nothing.
func runGit(ctx context.Context, stdin []byte, at []string, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, "git", append(slices.Clone(at), args...)...)
	cmd.WaitDelay = time.Second // for what a version manager's git started, which may hold the output open
	cmd.Dir = string(filepath.Separator)
	for _, kv := range os.Environ() {
		if name, _, _ := strings.Cut(kv, "="); !strings.HasPrefix(name, "GIT_") || slices.Contains(gitSettings, name) {
			cmd.Env = append(cmd.Env, kv)
		}
	}
	cmd.Env = append(cmd.Env, "GIT_ALLOW_PROTOCOL=", "GIT_NO_LAZY_FETCH=1", "GIT_TERMINAL_PROMPT=0",
		"GIT_ALLOC_LIMIT="+strconv.Itoa(gitAllocBytes))
	var stderr bytes.Buffer
	cmd.Stdin, cmd.Stderr = bytes.NewReader(stdin), &stderr
	out, err := cmd.Output()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if err != nil {
		return nil, fmt.Errorf("git %s: %w: %s", strings.Join(args, " "), err, strings.TrimSpace(stderr.String()))
	}
	return out, nil
}

// gitIn runs git once in the repository at dir.
func gitIn(ctx context.Context, dir string, args ...string) (_ []byte, err error) {
	r, err := openRepository(ctx, dir)
	if err != nil {
		return nil, err
	}
	if r == nil {
		return nil, fmt.Errorf("%s is in no git repository", dir)
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	return r.git(ctx, args...)
}

// submodules are the submodules of r, and those of its checked-out submodules.
func (r *gitRepository) submodules(ctx context.Context) (indexer.Submodules, error) {
	return indexer.SubmodulesOf(r.dir, func(dir string, args ...string) (_ []byte, err error) {
		if dir == r.dir {
			return r.git(ctx, args...)
		}
		sub, err := openSubmodule(ctx, dir)
		if err != nil {
			return nil, err
		}
		if sub == nil {
			return nil, indexer.ErrNotCheckedOut
		}
		defer func() { err = errors.Join(err, sub.Close()) }()
		return sub.git(ctx, args...)
	})
}

// changed reports whether dir holds what git has in no commit. A submodule counts by the commit it is at: what is
// changed in it is asked of itself. A file with a filter (Git LFS) that differs from what git holds is not counted: only
// the filter, a program, could say whether it is changed.
func (r *gitRepository) changed(ctx context.Context) (bool, error) {
	out, err := r.git(ctx, "status", "--porcelain", "-z", "--no-renames", "--ignore-submodules=dirty", "--", ".")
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
	if out, err = r.gitAt(ctx, r.top, differ, "check-attr", "-z", "--stdin", "filter"); err != nil {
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
