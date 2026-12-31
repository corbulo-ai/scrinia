package indexer

import (
	"fmt"
	"path"
	"path/filepath"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/discover"
)

// Source is the set of files of the checkout a run indexes: every file under it (WalkSource), or the files a list
// names (ListSource). Which files a repository tracks is the caller's to say (git runs in the caller, never in the
// index).
type Source struct {
	list      bool
	paths     []string
	checkouts []string // the root's directories that are checkouts of their own (Compose)
}

// WalkSource is every file under the checkout.
func WalkSource() Source { return Source{} }

// ListSource is the files paths names, each relative to the checkout (slash-separated, inside it); empty entries
// are skipped.
func ListSource(paths []string) (Source, error) {
	var out []string
	for _, p := range paths {
		if p == "" {
			continue
		}
		if filepath.IsAbs(p) || strings.HasPrefix(path.Clean(p), "../") || path.Clean(p) == ".." {
			return Source{}, fmt.Errorf("%q is not a path inside the checkout", p)
		}
		out = append(out, path.Clean(p))
	}
	return Source{list: true, paths: out}, nil
}

// Paths are the files a list source names (nil for a walk).
func (s Source) Paths() []string { return s.paths }

func (s Source) files(checkout string) discover.FileSource {
	if s.list {
		return discover.List{Root: checkout, Paths: s.paths, Checkouts: s.checkouts}
	}
	return discover.Walk{Root: checkout}
}
