package indexer

import (
	"bufio"
	"bytes"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

// Submodules are the commits git records for the submodules of a checkout: each submodule's path in the checkout
// (slash-separated) and its commit. Git keeps them in its tree and in no file, so a list of files does not say which
// code a submodule left unfetched holds: git runs in the caller, which hands them to the run (Config.Submodules).
type Submodules map[string]string

// gitCommit is a commit id in full: 40 hexadecimal digits (SHA-1).
var gitCommit = regexp.MustCompile(`^[0-9a-f]{40}$`)

// validate reports a path that is not a clean path inside the checkout, or a commit that is no full commit id.
func (s Submodules) validate() error {
	var errs []error
	for _, p := range s.paths() {
		if p == "" || p == "." || path.IsAbs(p) || path.Clean(p) != p || p == ".." || strings.HasPrefix(p, "../") {
			errs = append(errs, fmt.Errorf("submodule %q is not a clean path inside the checkout", p))
		}
		if !gitCommit.MatchString(s[p]) {
			errs = append(errs, fmt.Errorf("submodule %s is at %q, which is no commit id in full", p, s[p]))
		}
	}
	return errors.Join(errs...)
}

func (s Submodules) paths() []string {
	out := make([]string, 0, len(s))
	for p := range s {
		out = append(out, p)
	}
	sort.Strings(out)
	return out
}

// gitlinkMode is the mode of a submodule's entry in git's index and trees.
const gitlinkMode = "160000"

// Gitlinks reads the submodules out of the output of `git ls-files --stage -z` for one repository: its entries
// "<mode> <object> <stage>\t<path>" of a submodule's mode.
func Gitlinks(stage []byte) (Submodules, error) {
	out := Submodules{}
	for _, entry := range bytes.Split(stage, []byte{0}) {
		if len(entry) == 0 {
			continue
		}
		meta, p, ok := strings.Cut(string(entry), "\t")
		f := strings.Fields(meta)
		if !ok || len(f) != 3 {
			return nil, fmt.Errorf("%q is not a git index entry", entry)
		}
		if f[0] == gitlinkMode {
			out[p] = f[1]
		}
	}
	return out, nil
}

// ErrNotCheckedOut is what the git a caller gives SubmodulesOf returns for a submodule's directory that has a .git and no
// repository to go with it. What the submodule holds is then not known, as of one that was never fetched.
var ErrNotCheckedOut = errors.New("the submodule is not checked out")

// SubmodulesOf are the submodules of the repository checked out at dir, those of its checked-out submodules
// included (their files are the checkout's, so what they leave unfetched is the checkout's too). git runs git with
// args in a directory and returns its output: the caller's.
func SubmodulesOf(dir string, git func(dir string, args ...string) ([]byte, error)) (Submodules, error) {
	stage, err := git(dir, "ls-files", "--stage", "-z")
	if err != nil {
		return nil, fmt.Errorf("listing the submodules of %s: %w", dir, err)
	}
	links, err := Gitlinks(stage)
	if err != nil {
		return nil, fmt.Errorf("listing the submodules of %s: %w", dir, err)
	}
	out := Submodules{}
	for _, p := range links.paths() {
		if path.Clean(p) == "." {
			continue // dir is itself a submodule's place, in the repository above
		}
		out[p] = links[p]
		sub := filepath.Join(dir, filepath.FromSlash(p))
		if _, err := os.Lstat(filepath.Join(sub, ".git")); errors.Is(err, fs.ErrNotExist) {
			continue // not checked out: git holds nothing of it here
		} else if err != nil {
			return nil, fmt.Errorf("submodule %s: %w", p, err)
		}
		nested, err := SubmodulesOf(sub, git)
		if errors.Is(err, ErrNotCheckedOut) {
			continue
		}
		if err != nil {
			return nil, err
		}
		for q, commit := range nested {
			out[p+"/"+q] = commit
		}
	}
	return out, nil
}

// submodulesFileName is the root's file of its repositories' submodules.
const submodulesFileName = ".scrinia-submodules"

// write writes s, one submodule per line in path order: its commit and its path, quoted.
func (s Submodules) write(w io.Writer) error {
	for _, p := range s.paths() {
		if _, err := fmt.Fprintf(w, "%s %s\n", s[p], strconv.Quote(p)); err != nil {
			return err
		}
	}
	return nil
}

// ReadSubmodules reads a composition's file of submodules (Composition.SubmodulesFile); none for "".
func ReadSubmodules(file string) (_ Submodules, err error) {
	if file == "" {
		return nil, nil
	}
	f, err := os.Open(file)
	if err != nil {
		return nil, fmt.Errorf("reading the submodules: %w", err)
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	out := Submodules{}
	sc := bufio.NewScanner(f)
	for n := 1; sc.Scan(); n++ {
		commit, quoted, _ := strings.Cut(sc.Text(), " ")
		p, err := strconv.Unquote(quoted)
		if err != nil {
			return nil, fmt.Errorf("reading the submodules: %s:%d is not <commit> <quoted path>", file, n)
		}
		out[p] = commit
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("reading the submodules: %s: %w", file, err)
	}
	if err := out.validate(); err != nil {
		return nil, fmt.Errorf("reading the submodules: %s: %w", file, err)
	}
	return out, nil
}

// writeSubmodules joins the repositories' submodules into the root's, each under its repository's name, and writes
// the root's file of them; with none it removes an earlier run's file and returns "".
func writeSubmodules(root string, cos []Checkout) (string, error) {
	file := filepath.Join(root, submodulesFileName)
	all := Submodules{}
	for _, co := range cos {
		for p, commit := range co.Submodules {
			all[co.Name+"/"+p] = commit
		}
	}
	if len(all) == 0 {
		if err := os.Remove(file); err != nil && !errors.Is(err, fs.ErrNotExist) {
			return "", err
		}
		return "", nil
	}
	if err := all.validate(); err != nil {
		return "", err
	}
	var b bytes.Buffer
	if err := all.write(&b); err != nil {
		return "", err
	}
	return file, os.WriteFile(file, b.Bytes(), 0o644)
}
