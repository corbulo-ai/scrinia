package discover

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"slices"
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
	// Checkouts are the directories of Root that are each a checkout of its own, or a link to one (a composed root's
	// repositories): what is inside one is told by it alone.
	Checkouts []string
}

// in is the checkout that holds the listed path p, and p in it.
func (l List) in(p string) (root, rel string) {
	if name, rest, ok := strings.Cut(p, "/"); ok && slices.Contains(l.Checkouts, name) {
		return filepath.Join(l.Root, name), rest
	}
	return l.Root, p
}

// linked reports whether a directory of rel, a path under root, is a link. known holds what was told before.
func linked(root, rel string, known map[string]bool) (bool, error) {
	d := path.Dir(rel)
	if d == "." {
		return false, nil
	}
	at := filepath.Join(root, filepath.FromSlash(d))
	if yes, ok := known[at]; ok {
		return yes, nil
	}
	yes, err := linked(root, d, known)
	if err != nil {
		return false, err
	}
	if !yes {
		st, err := os.Lstat(at)
		if err != nil && !errors.Is(err, fs.ErrNotExist) {
			return false, err
		}
		yes = err == nil && st.Mode()&fs.ModeSymlink != 0
	}
	known[at] = yes
	return yes, nil
}

// Entries stats every listed path, in sorted order. A listed path that is absent is an EntryMissing entry, and so is one
// behind a directory that is a link: the checkout has the link in its place, as git says of it too.
func (l List) Entries(ctx context.Context) ([]Entry, error) {
	paths := append([]string(nil), l.Paths...)
	sort.Strings(paths)
	out := make([]Entry, 0, len(paths))
	known := map[string]bool{}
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
		root, rel := l.in(p)
		behind, err := linked(root, rel, known)
		if err != nil {
			return nil, run.FromSource(run.SourceCheckout, fmt.Errorf("stat %s: %w", p, err))
		}
		if behind {
			out = append(out, Entry{Path: p, Kind: EntryMissing})
			continue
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
func (l List) Read(rel string) ([]byte, error) { return readUnder(l.in(rel)) }

// readUnder reads one file of the checkout under root, as ReadFile does. Its error is marked as the checkout's
// (run.SourceCheckout): the boundary where it arises states its source, so a unit failing on it is classified by that
// source.
func readUnder(root, rel string) ([]byte, error) {
	b, err := ReadFile(root, rel)
	if err != nil {
		return nil, run.FromSource(run.SourceCheckout, err)
	}
	return b, nil
}

// What a checkout does not hold is absent from it (fs.ErrNotExist), though its name is there: a link that leads out of
// it, and a device, a socket or a pipe, whose reading may never end. The census has a row for each.
var (
	// ErrOutside is a link that leads out of the checkout.
	ErrOutside    = fmt.Errorf("a link that leads out of the checkout: %w", fs.ErrNotExist)
	errNotRegular = fmt.Errorf("not a regular file: %w", fs.ErrNotExist)
)

// ReadFile reads the regular file rel of the checkout at root. A link is followed inside the checkout alone: one that
// leads out of it is not there, whichever part of the path it is. The census records the error's text: it names the
// checkout path, never the root the checkout lies under.
func ReadFile(root, rel string) (_ []byte, err error) {
	r, err := os.OpenRoot(root)
	if err != nil {
		return nil, fmt.Errorf("reading %s: %w", rel, bare(err))
	}
	defer func() { err = errors.Join(err, r.Close()) }()
	name := filepath.FromSlash(rel)
	st, err := r.Stat(name)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		// refused by r and not by the system: the name leads out of the checkout
		if _, serr := os.Stat(filepath.Join(root, name)); serr == nil || errors.Is(serr, fs.ErrNotExist) {
			err = ErrOutside
		}
	}
	switch {
	case err != nil:
		return nil, fmt.Errorf("reading %s: open: %w", rel, bare(err))
	case st.IsDir():
		return nil, fmt.Errorf("reading %s: %w", rel, lang.ErrDirectory)
	case !st.Mode().IsRegular():
		return nil, fmt.Errorf("reading %s: %w", rel, errNotRegular)
	}
	b, err := r.ReadFile(name)
	if err != nil {
		return nil, fmt.Errorf("reading %s: open: %w", rel, bare(err))
	}
	return b, nil
}

// bare is err without the path it names.
func bare(err error) error {
	var pe *fs.PathError
	if errors.As(err, &pe) {
		return pe.Err
	}
	return err
}
