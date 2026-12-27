// Package repofile gives a test of the code index the repository files outside its own package directory that it
// reads at run time: a doc, another package's testdata.  Path opens
// every file it names, so Go's test cache keys the test's result on them (Go records each file a test opens and
// keys on its size and modification time).
package repofile

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"strings"
	"sync"
	"testing"
)

// done is the absolute paths this process has opened: Go's test cache
// records a file once however often a test opens it, so a path many tests of
// a package declare is opened once.
var done sync.Map // absolute path -> *openOnce

type openOnce struct {
	once sync.Once
	err  error
}

// Path returns the absolute path of rel, a file or directory relative to the
// repository root, after opening it (every regular file below it, for a
// directory).  A missing path fails the test.
func Path(t testing.TB, rel string) string {
	t.Helper()
	absolute, err := Resolve(rel)
	if err != nil {
		t.Fatalf("repofile.Path(%q): %v", rel, err)
	}
	return absolute
}

// Resolve is Path for a helper without a test: the absolute path of rel,
// opened.
func Resolve(rel string) (string, error) {
	if err := Valid(rel); err != nil {
		return "", err
	}
	root, err := Root()
	if err != nil {
		return "", err
	}
	absolute := filepath.Join(root, filepath.FromSlash(rel))
	entry, _ := done.LoadOrStore(absolute, &openOnce{})
	r := entry.(*openOnce)
	r.once.Do(func() { r.err = open(absolute) })
	if r.err != nil {
		return "", r.err
	}
	return absolute, nil
}

// Valid rejects a path that is not a clean path below the repository root.
func Valid(rel string) error {
	switch {
	case rel == "" || rel == ".":
		return errors.New("the path names a file or directory below the repository root, not the root itself")
	case path.IsAbs(rel) || strings.Contains(rel, `\`):
		return fmt.Errorf("path %q must be relative to the repository root, with / separators", rel)
	case path.Clean(rel) != rel || rel == ".." || strings.HasPrefix(rel, "../"):
		return fmt.Errorf("path %q must be clean and inside the repository (clean: %q)", rel, path.Clean(rel))
	}
	return nil
}

// Root is the repository root: the nearest directory at or above the working
// directory (a test's is its package's) that holds go.mod.
func Root() (string, error) {
	dir, err := os.Getwd()
	if err != nil {
		return "", fmt.Errorf("reading the working directory: %w", err)
	}
	for start := dir; ; {
		if _, err := os.Stat(filepath.Join(dir, "go.mod")); err == nil {
			return dir, nil
		} else if !errors.Is(err, fs.ErrNotExist) {
			return "", fmt.Errorf("looking for the repository root: %w", err)
		}
		parent := filepath.Dir(dir)
		if parent == dir {
			return "", fmt.Errorf("no directory at or above %s holds go.mod", start)
		}
		dir = parent
	}
}

// open opens what absolute names: a file, or a directory, every directory
// below it and every regular file below it. Go's test cache records each and
// keys on it.
func open(absolute string) error {
	info, err := os.Stat(absolute)
	if err != nil {
		return fmt.Errorf("declared path: %w", err)
	}
	if !info.IsDir() {
		return openFile(absolute)
	}
	err = filepath.WalkDir(absolute, func(file string, entry fs.DirEntry, err error) error {
		if err != nil || !entry.Type().IsRegular() {
			return err
		}
		return openFile(file)
	})
	if err != nil {
		return fmt.Errorf("opening declared directory %s: %w", absolute, err)
	}
	return nil
}

func openFile(name string) error {
	file, err := os.Open(name)
	if err != nil {
		return fmt.Errorf("opening declared file: %w", err)
	}
	if err := file.Close(); err != nil {
		return fmt.Errorf("closing declared file %s: %w", name, err)
	}
	return nil
}
