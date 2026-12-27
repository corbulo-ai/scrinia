package main

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

// envHome names the directory Scrinia keeps everything in.
const envHome = "SCRINIA_HOME"

// home is where Scrinia keeps its files:
//
//	indexes/   one JSON file per indexed checkout: its name, its path
//	store/     the published graphs
//	cache/     what makes the next run of a checkout short; may be deleted at any time
//	runs/      the last runs' reports
//	scratch/   files of a run in progress
//	libraries/ the sources of the libraries each checkout uses
//	groups/    the joint checkouts of `scrinia index -as`
type home string

// openHome is $SCRINIA_HOME, else $XDG_DATA_HOME/scrinia, else ~/.local/share/scrinia.
func openHome() (home, error) {
	dir := os.Getenv(envHome)
	if dir == "" {
		if data := os.Getenv("XDG_DATA_HOME"); data != "" {
			dir = filepath.Join(data, "scrinia")
		} else {
			user, err := os.UserHomeDir()
			if err != nil {
				return "", usage("no home directory (%w): set %s", err, envHome)
			}
			dir = filepath.Join(user, ".local", "share", "scrinia")
		}
	}
	if !filepath.IsAbs(dir) {
		return "", usage("%s=%s: want an absolute path", envHome, dir)
	}
	dir = filepath.Clean(dir)
	for _, d := range []string{"indexes", "store", "cache", "runs", "scratch", "libraries", "groups"} {
		// the graphs hold source text: they are the user's alone
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return "", fmt.Errorf("making Scrinia's directory: %w", err)
		}
	}
	return home(dir), nil
}

func (h home) dir(parts ...string) string {
	return filepath.Join(append([]string{string(h)}, parts...)...)
}

// index is one indexed checkout, or several indexed as one (Members).
type index struct {
	ID      string   `json:"id"`      // the project its graphs are stored under
	Name    string   `json:"name"`    // what lists show and -in takes
	Path    string   `json:"path"`    // the checkout; for a group the joint one under groups/
	Members []string `json:"members"` // the checkouts of a group, else none
	// Unread says which languages of the checkout the last run could not read, and what each needs. No answer covers
	// their files: every command that reads the graph repeats it.
	Unread []string `json:"unread,omitempty"`
}

// repository is the store's name for the one repository of an index.
const repository = "main"

// newIndex is the index of the checkout at path. Its id is made of the path: two checkouts of one name have an index each.
func newIndex(name, path string) index {
	sum := sha256.Sum256([]byte(path))
	return index{ID: plain(name) + "-" + hex.EncodeToString(sum[:6]), Name: name, Path: path}
}

// plain is name with only the characters every file system takes.
func plain(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, name)
}

// save writes the index's entry in one step.
func (h home) save(x index) error {
	b, err := json.MarshalIndent(x, "", "  ")
	if err != nil {
		return fmt.Errorf("writing the entry of %s: %w", x.Name, err)
	}
	p := h.dir("indexes", x.ID+".json")
	tmp := fmt.Sprintf("%s.%d.tmp", p, os.Getpid())
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return fmt.Errorf("writing the entry of %s: %w", x.Name, err)
	}
	if err := os.Rename(tmp, p); err != nil {
		return fmt.Errorf("writing the entry of %s: %w", x.Name, errors.Join(err, os.Remove(tmp)))
	}
	return nil
}

// indexes are all entries, by name and then path.
func (h home) indexes() ([]index, error) {
	files, err := filepath.Glob(h.dir("indexes", "*.json"))
	if err != nil {
		return nil, fmt.Errorf("listing the indexes: %w", err)
	}
	var out []index
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("listing the indexes: %w", err)
		}
		var x index
		if err := json.Unmarshal(b, &x); err != nil {
			return nil, fmt.Errorf("reading %s: %w", f, err)
		}
		out = append(out, x)
	}
	slices.SortFunc(out, func(a, b index) int {
		return strings.Compare(a.Name+"\x00"+a.Path, b.Name+"\x00"+b.Path)
	})
	return out, nil
}

// byID is the index with this id.
func (h home) byID(id string) (index, error) {
	all, err := h.indexes()
	if err != nil {
		return index{}, err
	}
	for _, x := range all {
		if x.ID == id {
			return x, nil
		}
	}
	return index{}, usage("the index was removed")
}

// find is the index that named means: a name, or a path in an indexed checkout ("" is the current directory). The innermost checkout
// that holds the path is meant.
func (h home) find(named string) (index, error) {
	all, err := h.indexes()
	if err != nil {
		return index{}, err
	}
	var byName []index
	for _, x := range all {
		if named != "" && x.Name == named {
			byName = append(byName, x)
		}
	}
	if len(byName) == 1 {
		return byName[0], nil
	}
	path, err := realPath(named)
	switch {
	case errors.Is(err, fs.ErrNotExist) && len(byName) == 0:
		return index{}, usage("nothing is indexed under the name or path %q (scrinia list shows what is)", named)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return index{}, err
	case err == nil:
		var best index
		for _, x := range all {
			if len(x.Members) == 0 && within(x.Path, path) && len(x.Path) > len(best.Path) {
				best = x
			}
		}
		if best.ID != "" {
			return best, nil
		}
	}
	if len(byName) > 1 {
		return index{}, usage("%d checkouts are called %q: give the path (scrinia list shows them)", len(byName), named)
	}
	return index{}, usage("%s is not indexed yet: run `scrinia index` there", path)
}

// realPath is path absolute and with its links followed ("" is the current directory).
func realPath(path string) (string, error) {
	abs, err := filepath.Abs(path)
	if err != nil {
		return "", fmt.Errorf("finding %s: %w", path, err)
	}
	resolved, err := filepath.EvalSymlinks(abs)
	if err != nil {
		return "", fmt.Errorf("finding %s: %w", path, err)
	}
	return resolved, nil
}

// within reports whether path is dir or below it.
func within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
