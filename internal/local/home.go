package local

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

// EnvHome names the directory Scrinia keeps everything in.
const EnvHome = "SCRINIA_HOME"

// Home is where Scrinia keeps its files:
//
//	indexes/   one JSON file per indexed checkout: its name, its path
//	store/     the published graphs
//	cache/     what makes the next run of a checkout short; may be deleted at any time
//	runs/      the last runs' reports
//	scratch/   files of a run in progress
//	libraries/ the sources of the libraries each checkout uses
//	groups/    the joint checkouts of `scrinia index -as`
type Home string

// OpenHome is $SCRINIA_HOME, else $XDG_DATA_HOME/scrinia, else ~/.local/share/scrinia.
func OpenHome() (Home, error) {
	dir := os.Getenv(EnvHome)
	if dir == "" {
		if data := os.Getenv("XDG_DATA_HOME"); data != "" {
			dir = filepath.Join(data, "scrinia")
		} else {
			user, err := os.UserHomeDir()
			if err != nil {
				return "", refuse("no home directory (%w): set %s", err, EnvHome)
			}
			dir = filepath.Join(user, ".local", "share", "scrinia")
		}
	}
	if !filepath.IsAbs(dir) {
		return "", refuse("%s=%s: want an absolute path", EnvHome, dir)
	}
	dir = filepath.Clean(dir)
	for _, d := range []string{"indexes", "store", "cache", "runs", "scratch", "libraries", "groups"} {
		// the graphs hold source text: they are the user's alone
		if err := os.MkdirAll(filepath.Join(dir, d), 0o700); err != nil {
			return "", fmt.Errorf("making Scrinia's directory: %w", err)
		}
	}
	return Home(dir), nil
}

// Dir is the path of what it keeps under these names.
func (h Home) Dir(parts ...string) string {
	return filepath.Join(append([]string{string(h)}, parts...)...)
}

// Index is one indexed checkout, or several indexed as one (Members).
type Index struct {
	ID      string   `json:"id"`      // the project its graphs are stored under
	Name    string   `json:"name"`    // what lists show and -in takes
	Path    string   `json:"path"`    // the checkout; for a group the joint one under groups/
	Members []string `json:"members"` // the checkouts of a group, else none
	// Unread says which languages of the checkout the last run could not read, and what each needs. No answer covers
	// their files: every command that reads the graph repeats it.
	Unread []string `json:"unread,omitempty"`
}

// Repository is the store's name for the one repository of an index.
const Repository = "main"

// NewIndex is the index of the checkout at path. Its id is made of the path: two checkouts of one name have an index each.
func NewIndex(name, path string) Index {
	sum := sha256.Sum256([]byte(path))
	return Index{ID: Plain(name) + "-" + hex.EncodeToString(sum[:6]), Name: name, Path: path}
}

// Plain is name with only the characters every file system takes.
func Plain(name string) string {
	return strings.Map(func(r rune) rune {
		if r >= 'a' && r <= 'z' || r >= 'A' && r <= 'Z' || r >= '0' && r <= '9' || r == '-' || r == '_' {
			return r
		}
		return '_'
	}, name)
}

// Save writes the index's entry in one step.
func (h Home) Save(x Index) error {
	b, err := json.MarshalIndent(x, "", "  ")
	if err != nil {
		return fmt.Errorf("writing the entry of %s: %w", x.Name, err)
	}
	p := h.Dir("indexes", x.ID+".json")
	tmp := fmt.Sprintf("%s.%d.tmp", p, os.Getpid())
	if err := os.WriteFile(tmp, append(b, '\n'), 0o600); err != nil {
		return fmt.Errorf("writing the entry of %s: %w", x.Name, err)
	}
	if err := os.Rename(tmp, p); err != nil {
		return fmt.Errorf("writing the entry of %s: %w", x.Name, errors.Join(err, os.Remove(tmp)))
	}
	return nil
}

// Indexes are all entries, by name and then path.
func (h Home) Indexes() ([]Index, error) {
	files, err := filepath.Glob(h.Dir("indexes", "*.json"))
	if err != nil {
		return nil, fmt.Errorf("listing the indexes: %w", err)
	}
	var out []Index
	for _, f := range files {
		b, err := os.ReadFile(f)
		if err != nil {
			return nil, fmt.Errorf("listing the indexes: %w", err)
		}
		var x Index
		if err := json.Unmarshal(b, &x); err != nil {
			return nil, fmt.Errorf("reading %s: %w", f, err)
		}
		out = append(out, x)
	}
	slices.SortFunc(out, func(a, b Index) int {
		return strings.Compare(a.Name+"\x00"+a.Path, b.Name+"\x00"+b.Path)
	})
	return out, nil
}

// ByID is the index with this id.
func (h Home) ByID(id string) (Index, error) {
	all, err := h.Indexes()
	if err != nil {
		return Index{}, err
	}
	for _, x := range all {
		if x.ID == id {
			return x, nil
		}
	}
	return Index{}, refuse("the index was removed")
}

// Find is the index that named means: a name, or a path in an indexed checkout ("" is the current directory). The innermost checkout
// that holds the path is meant.
func (h Home) Find(named string) (Index, error) {
	all, err := h.Indexes()
	if err != nil {
		return Index{}, err
	}
	var byName []Index
	for _, x := range all {
		if named != "" && x.Name == named {
			byName = append(byName, x)
		}
	}
	if len(byName) == 1 {
		return byName[0], nil
	}
	path, err := RealPath(named)
	switch {
	case errors.Is(err, fs.ErrNotExist) && len(byName) == 0:
		return Index{}, refuse("nothing is indexed under the name or path %q (scrinia list shows what is)", named)
	case err != nil && !errors.Is(err, fs.ErrNotExist):
		return Index{}, err
	case err == nil:
		var best Index
		for _, x := range all {
			if len(x.Members) == 0 && Within(x.Path, path) && len(x.Path) > len(best.Path) {
				best = x
			}
		}
		if best.ID != "" {
			return best, nil
		}
	}
	if len(byName) > 1 {
		return Index{}, refuse("%d checkouts are called %q: give the path (scrinia list shows them)", len(byName), named)
	}
	return Index{}, refuse("%s is not indexed yet: run `scrinia index` there", path)
}

// RealPath is path absolute and with its links followed ("" is the current directory).
func RealPath(path string) (string, error) {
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

// Within reports whether path is dir or below it.
func Within(dir, path string) bool {
	rel, err := filepath.Rel(dir, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}
