package libfetch

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"math"
	"os"
	"path"
	"path/filepath"
	"strings"

	"golang.org/x/mod/module"
	modzip "golang.org/x/mod/zip"
)

// unpack writes the archive's files into dir (which must not exist) as data: a Go module zip through the go
// command's own checks (golang.org/x/mod/zip: every name valid and under module@version/); an npm tarball, a .crate
// and a pypi sdist with their one top directory stripped; a wheel as it is. Only regular files and directories are
// written (a file stated twice holds its later entry, as npm unpacks it: write); a link, a device or a path leaving
// the root is an error, and nothing is executed or made executable. It
// returns the bytes written, and refuses (ErrOverBound) the archive whose files pass what sp leaves: a Go module
// zip by the sizes its directory states, before anything is written (the go command's unzip checks them against the
// content); the others at the byte that passes it.
func unpack(it item, archive, dir string, sp space) (int64, error) {
	switch {
	case it.eco == ecoGo:
		n, err := zipBytes(archive)
		if err != nil {
			return 0, err
		}
		if sp.bounded && n > sp.left {
			return 0, ErrOverBound
		}
		return n, modzip.Unzip(dir, module.Version{Path: it.module, Version: it.version}, archive)
	case it.eco == ecoPyPI && strings.HasSuffix(it.url, ".whl"):
		return unzip(archive, dir, sp)
	case it.eco == ecoPyPI && !strings.HasSuffix(it.url, ".tar.gz"):
		return 0, fmt.Errorf("pypi archive %s is neither a wheel nor a .tar.gz sdist", it.url)
	}
	return untar(archive, dir, sp)
}

// zipBytes is the uncompressed size of a zip's files, as its directory states them.
func zipBytes(archive string) (int64, error) {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return 0, err
	}
	var n uint64
	for _, e := range z.File {
		n += e.UncompressedSize64
	}
	if err := z.Close(); err != nil {
		return 0, err
	}
	if n > math.MaxInt64 {
		return 0, fmt.Errorf("zip %s states %d bytes of files", archive, n)
	}
	return int64(n), nil
}

// inside is the cleaned relative path of an archive entry name after stripping strip leading components; an entry
// that leaves the root (absolute, "..") is an error; ok is false for the stripped root itself.
func inside(name string, strip int) (rel string, ok bool, err error) {
	n := strings.TrimPrefix(path.Clean("/"+strings.ReplaceAll(name, "\\", "/")), "/")
	if strings.HasPrefix(name, "/") || strings.Contains("/"+strings.ReplaceAll(name, "\\", "/")+"/", "/../") {
		return "", false, fmt.Errorf("archive entry %q leaves the archive's root", name)
	}
	parts := strings.Split(n, "/")
	if len(parts) <= strip || n == "" {
		return "", false, nil
	}
	return strings.Join(parts[strip:], "/"), true, nil
}

func untar(archive, dir string, sp space) (n int64, err error) {
	f, err := os.Open(archive)
	if err != nil {
		return 0, err
	}
	defer func() { err = errors.Join(err, f.Close()) }()
	gz, err := gzip.NewReader(f)
	if err != nil {
		return n, err
	}
	tr := tar.NewReader(gz)
	t := newTree(dir, sp)
	for {
		h, err := tr.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return t.n, err
		}
		rel, ok, err := inside(h.Name, 1)
		if err != nil {
			return t.n, err
		}
		switch h.Typeflag {
		case tar.TypeDir:
			if ok {
				if err := t.directory(rel, h.Name); err != nil {
					return t.n, err
				}
			}
		case tar.TypeReg:
			if !ok {
				return t.n, fmt.Errorf("archive entry %q is a file at the archive's top", h.Name)
			}
			if err := t.file(rel, h.Name, tr); err != nil {
				return t.n, err
			}
		case tar.TypeXGlobalHeader:
		default:
			return t.n, fmt.Errorf("archive entry %q is a %q entry: only files and directories are unpacked", h.Name, string(h.Typeflag))
		}
	}
	if err := gz.Close(); err != nil {
		return t.n, err
	}
	return t.n, os.MkdirAll(dir, 0o755) // an archive of no files is an empty source
}

// ErrNotATree is wrapped by the refusal of an archive whose entries are not the files and directories of one tree:
// a path that one entry makes a file and another a directory. Such an archive cannot be unpacked as data.
var ErrNotATree = errors.New("the archive's entries are not one tree of files and directories")

// tree is an archive being unpacked into dir: what each path written so far is. An archive may name a file twice
// (the later entry is the file, as tar and zip readers take it); it may not name one path as a file and as a
// directory.
type tree struct {
	dir   string
	sp    space
	n     int64            // bytes of the files held so far
	files map[string]int64 // a file's path (slash-separated, below dir) → its bytes
	dirs  map[string]bool  // every directory made, by an entry or as a file's parent
}

func newTree(dir string, sp space) *tree {
	return &tree{dir: dir, sp: sp, files: map[string]int64{}, dirs: map[string]bool{}}
}

// oneName is the refusal of an entry whose path is another entry's on this disk though the archive tells them apart: the
// disk ignores case (macOS's does by default), so one of the two would take the other's place unsaid.
func oneName(name string) error {
	return fmt.Errorf("archive entry %q: an earlier entry has the same name but for upper and lower case, and this disk holds only one of them", name)
}

// directory makes the directory rel (of entry name) and its parents.
func (t *tree) directory(rel, name string) error {
	if rel == "." || t.dirs[rel] {
		return os.MkdirAll(t.dir, 0o755)
	}
	if _, isFile := t.files[rel]; isFile {
		return fmt.Errorf("archive entry %q: %s is a file of an earlier entry and a directory of this one: %w", name, rel, ErrNotATree)
	}
	if err := t.directory(path.Dir(rel), name); err != nil {
		return err
	}
	if err := os.Mkdir(filepath.Join(t.dir, filepath.FromSlash(rel)), 0o755); errors.Is(err, fs.ErrExist) {
		return oneName(name)
	} else if err != nil {
		return err
	}
	t.dirs[rel] = true
	return nil
}

// file writes r as the file rel (of entry name), never executable: a file an earlier entry wrote there is replaced,
// its bytes given back. The byte that passes what the space leaves is refused (ErrOverBound).
func (t *tree) file(rel, name string, r io.Reader) error {
	if t.dirs[rel] {
		return fmt.Errorf("archive entry %q: %s is a directory of an earlier entry and a file of this one: %w", name, rel, ErrNotATree)
	}
	if err := t.directory(path.Dir(rel), name); err != nil {
		return err
	}
	how := os.O_WRONLY | os.O_CREATE | os.O_EXCL
	if old, again := t.files[rel]; again {
		t.n, t.sp.left = t.n-old, t.sp.left+old
		how = os.O_WRONLY | os.O_TRUNC
	}
	f, err := os.OpenFile(filepath.Join(t.dir, filepath.FromSlash(rel)), how, 0o644)
	if errors.Is(err, fs.ErrExist) {
		return oneName(name)
	}
	if err != nil {
		return err
	}
	w, err := t.sp.copy(f, r)
	if cerr := f.Close(); err == nil {
		err = cerr
	}
	t.files[rel] = w
	t.n, t.sp.left = t.n+w, t.sp.left-w
	return err
}

func unzip(archive, dir string, sp space) (n int64, err error) {
	z, err := zip.OpenReader(archive)
	if err != nil {
		return n, err
	}
	defer func() { err = errors.Join(err, z.Close()) }()
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return n, err
	}
	t := newTree(dir, sp)
	for _, e := range z.File {
		rel, ok, err := inside(e.Name, 0)
		if err != nil {
			return t.n, err
		}
		mode := e.Mode()
		switch {
		case mode.IsDir():
			if ok {
				if err := t.directory(rel, e.Name); err != nil {
					return t.n, err
				}
			}
		case mode.IsRegular() && ok:
			r, err := e.Open()
			if err != nil {
				return t.n, err
			}
			if err := errors.Join(t.file(rel, e.Name, r), r.Close()); err != nil {
				return t.n, err
			}
		default:
			return t.n, fmt.Errorf("archive entry %q (%v): only files and directories are unpacked", e.Name, mode)
		}
	}
	return t.n, nil
}
