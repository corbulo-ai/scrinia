package discover

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// EntryKind is what a listed path is on disk.
type EntryKind uint8

// Entry kinds.
const (
	EntryInvalid EntryKind = iota // zero value
	EntryRegular                  // a regular file
	EntrySymlink                  // a symbolic link; never followed (its census row states where it leads)
	EntryOther                    // a device, socket or pipe
	EntryVCSDir                   // version-control metadata directory; not descended
	EntryMissing                  // listed but absent from the checkout
)

// Entry is one path a file source yields.
type Entry struct {
	Path string    // slash-separated, relative to the checkout
	Kind EntryKind // what it is
	Size int64     // bytes, for regular files
	// Target is a symbolic link's target as the link states it, slash-separated (relative to the link's directory, or
	// absolute); "" for every other kind.
	Target string
}

// FileSource yields the checkout's paths in sorted order (S1-8).
type FileSource interface {
	Entries(ctx context.Context) ([]Entry, error)
	Read(path string) ([]byte, error)
}

var vcsDirs = map[string]bool{".git": true, ".hg": true, ".svn": true}

// Walk is a FileSource over every file under Root.
type Walk struct {
	Root string // checkout directory
}

// Entries walks Root once, in sorted order, without following symbolic links.
func (w Walk) Entries(ctx context.Context) ([]Entry, error) {
	var out []Entry
	err := filepath.WalkDir(w.Root, func(p string, d fs.DirEntry, err error) error {
		if err != nil {
			return fmt.Errorf("walking %s: %w", p, err)
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		if p == w.Root {
			return nil
		}
		rel, err := filepath.Rel(w.Root, p)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		switch {
		case d.IsDir() && vcsDirs[d.Name()]:
			out = append(out, Entry{Path: rel, Kind: EntryVCSDir})
			return filepath.SkipDir
		case d.IsDir():
			return nil
		case d.Type()&fs.ModeSymlink != 0:
			target, err := os.Readlink(p)
			if err != nil {
				return fmt.Errorf("reading the link %s: %w", p, err)
			}
			out = append(out, Entry{Path: rel, Kind: EntrySymlink, Target: filepath.ToSlash(target)})
		case !d.Type().IsRegular():
			out = append(out, Entry{Path: rel, Kind: EntryOther})
		default:
			info, err := d.Info()
			if err != nil {
				return fmt.Errorf("stat %s: %w", p, err)
			}
			out = append(out, Entry{Path: rel, Kind: EntryRegular, Size: info.Size()})
		}
		return nil
	})
	if err != nil {
		return nil, run.FromSource(run.SourceCheckout, err)
	}
	return out, nil
}

// Read reads one file of the checkout.
func (w Walk) Read(rel string) ([]byte, error) { return readUnder(w.Root, rel) }

// List is a FileSource over an explicit list of paths relative to Root (for example the tracked files of a
// repository), so a working copy with untracked files indexes the same files as a clean clone.
type List struct {
	Root  string   // checkout directory
	Paths []string // slash-separated relative paths
}

// Entries stats every listed path, in sorted order. A listed path that is absent is an EntryMissing entry.
func (l List) Entries(ctx context.Context) ([]Entry, error) {
	paths := append([]string(nil), l.Paths...)
	sort.Strings(paths)
	out := make([]Entry, 0, len(paths))
	for i, p := range paths {
		if i > 0 && paths[i-1] == p {
			continue
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if p == "" || path.IsAbs(p) || path.Clean(p) != p || strings.HasPrefix(p, "../") {
			return nil, fmt.Errorf("listed path %q is not a clean relative path", p)
		}
		info, err := os.Lstat(filepath.Join(l.Root, filepath.FromSlash(p)))
		switch {
		case errors.Is(err, fs.ErrNotExist):
			out = append(out, Entry{Path: p, Kind: EntryMissing})
		case err != nil:
			return nil, run.FromSource(run.SourceCheckout, fmt.Errorf("stat %s: %w", p, err))
		case info.Mode()&fs.ModeSymlink != 0:
			target, err := os.Readlink(filepath.Join(l.Root, filepath.FromSlash(p)))
			if err != nil {
				return nil, run.FromSource(run.SourceCheckout, fmt.Errorf("reading the link %s: %w", p, err))
			}
			out = append(out, Entry{Path: p, Kind: EntrySymlink, Target: filepath.ToSlash(target)})
		case !info.Mode().IsRegular():
			out = append(out, Entry{Path: p, Kind: EntryOther})
		default:
			out = append(out, Entry{Path: p, Kind: EntryRegular, Size: info.Size()})
		}
	}
	return out, nil
}

// Read reads one file of the checkout.
func (l List) Read(rel string) ([]byte, error) { return readUnder(l.Root, rel) }

// readUnder reads one file of the checkout under root. Its error is marked as the checkout's (run.SourceCheckout): the
// boundary where it arises states its source, so a unit failing on it is classified by that source.
func readUnder(root, rel string) ([]byte, error) {
	p := filepath.Join(root, filepath.FromSlash(rel))
	b, err := os.ReadFile(p)
	var pe *fs.PathError
	if err != nil {
		if st, serr := os.Stat(p); serr == nil && st.IsDir() {
			return nil, run.FromSource(run.SourceCheckout, fmt.Errorf("reading %s: %w", rel, lang.ErrDirectory))
		}
	}
	if errors.As(err, &pe) {
		// the census records this text: it names the checkout path, never the root the checkout lies under
		return nil, run.FromSource(run.SourceCheckout, fmt.Errorf("reading %s: %s: %w", rel, pe.Op, pe.Err))
	}
	if err != nil {
		return nil, run.FromSource(run.SourceCheckout, fmt.Errorf("reading %s: %w", rel, err))
	}
	return b, nil
}
