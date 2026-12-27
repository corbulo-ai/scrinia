package golang

import (
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
)

// heldTree is where a library module version's source is held: its directory in the held directory (a fetched
// dependency), or its directory in a module's vendor tree in the checkout (third-party code the run's scope withholds
// from the repository's source). Everything that reads library source — its declarations, the names its files use,
// its summaries — reads through it, so both are one library path.
type heldTree interface {
	// goFiles are the names of the regular non-test Go files directly in directory rel ("" is the root), sorted; nil
	// when the tree has no such directory.
	goFiles(rel string) ([]string, error)
	// read is the content of file rel; an absent file wraps fs.ErrNotExist.
	read(rel string) ([]byte, error)
	// name identifies the tree in a cache key.
	name() string
	// goVersion is the language version the module's packages are checked at, as the tree states it ("go1.21"): its
	// go.mod's go directive at run path root, or the vendor list's annotation; "" when it states none.
	goVersion(root string) (string, error)
}

// diskTree is a module version's directory in the held directory.
type diskTree string

func (t diskTree) goFiles(rel string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(string(t), filepath.FromSlash(rel)))
	switch {
	case os.IsNotExist(err):
		return nil, nil
	case err != nil:
		return nil, err
	}
	var names []string
	for _, e := range entries {
		if e.Type().IsRegular() && strings.HasSuffix(e.Name(), ".go") && !isTestFile(e.Name()) {
			names = append(names, e.Name())
		}
	}
	sort.Strings(names)
	return names, nil
}

func (t diskTree) read(rel string) ([]byte, error) {
	return os.ReadFile(filepath.Join(string(t), filepath.FromSlash(rel)))
}

func (t diskTree) name() string { return string(t) }

func (t diskTree) goVersion(root string) (string, error) {
	data, err := t.read("go.mod")
	switch {
	case absent(err):
		return "", nil
	case err != nil:
		return "", err
	}
	return parseModule(path.Join(root, "go.mod"), data).GoVersion, nil
}

// checkoutTree is a module's directory in a vendor tree of the checkout: the files below dir the run's scope
// withheld, read through the run's source.
type checkoutTree struct {
	src   lang.Source
	lang  string              // the language version modules.txt states for the module; "" when none
	dir   string              // checkout path of the module's directory under vendor/
	files map[string][]string // checkout directory → the names of its withheld Go files, sorted
}

func (t checkoutTree) goFiles(rel string) ([]string, error) {
	return t.files[path.Join(t.dir, rel)], nil
}

func (t checkoutTree) read(rel string) ([]byte, error) {
	p := path.Join(t.dir, rel)
	for _, n := range t.files[path.Dir(p)] {
		if n == path.Base(p) {
			return t.src.Read(p)
		}
	}
	return nil, &fs.PathError{Op: "read", Path: p, Err: fs.ErrNotExist}
}

func (t checkoutTree) name() string { return "checkout:" + t.dir }

// goVersion is the vendor list's: the go command copies no go.mod of a vendored module into the tree.
func (t checkoutTree) goVersion(string) (string, error) { return t.lang, nil }

// absent reports a file the tree does not hold.
func absent(err error) bool { return errors.Is(err, fs.ErrNotExist) }

// checkoutLibraries are the files the run's scope names third-party and withholds from the repository's source, as
// the plan reads them: by directory, with each one's content digest.
type checkoutLibraries struct {
	byDir  map[string][]string // directory → names of its non-test Go files, sorted
	digest map[string][32]byte // file path → content digest
	lists  []string            // the vendor/modules.txt files among them
}

func newCheckoutLibraries(files []lang.File) *checkoutLibraries {
	c := &checkoutLibraries{byDir: map[string][]string{}, digest: map[string][32]byte{}}
	for _, f := range files {
		base := path.Base(f.Path)
		switch {
		case strings.HasSuffix(f.Path, "vendor/modules.txt"):
			c.lists = append(c.lists, f.Path)
		case strings.HasSuffix(base, ".go") && !isTestFile(base):
			c.byDir[path.Dir(f.Path)] = append(c.byDir[path.Dir(f.Path)], base)
			c.digest[f.Path] = f.Content
		}
	}
	for _, names := range c.byDir {
		sort.Strings(names)
	}
	sort.Strings(c.lists)
	return c
}

// vendored is module mod at ver as importer's vendor tree holds it: the tree and its identity. A module vendored
// from the checkout has no lock hash to be verified against; its hash is the digest of the files read — each one's
// path below the module and content digest — marked as the checkout's.
func (c *checkoutLibraries) vendored(src lang.Source, importer *module, mod, ver string) (heldTree, string, bool) {
	if c == nil || importer == nil || !importer.Vendor || importer.VendorMods[mod].Version != ver {
		return nil, "", false
	}
	dir := path.Join(importer.Dir, "vendor", mod)
	var paths []string
	for d, names := range c.byDir {
		if d == dir || strings.HasPrefix(d, dir+"/") {
			for _, n := range names {
				paths = append(paths, d+"/"+n)
			}
		}
	}
	if len(paths) == 0 {
		return nil, "", false
	}
	sort.Strings(paths)
	h := sha256.New()
	for _, p := range paths {
		d := c.digest[p]
		h.Write([]byte(strings.TrimPrefix(p, dir+"/") + "\x00"))
		h.Write(d[:])
	}
	return checkoutTree{src: src, lang: importer.VendorMods[mod].GoVersion, dir: dir, files: c.byDir}, "checkout:" + hex.EncodeToString(h.Sum(nil)), true
}

// vendoredAnywhere is the code of selection sel as some module of the checkout vendors it (a summary follows a call
// into a package the plan's declarations never named): the first module, in directory order, whose vendor tree holds
// sel.Path at sel.Required and whose replace directives select the same code for it.
func (p *plan) vendoredAnywhere(sel selection) (heldTree, string, bool) {
	if lm := p.libMods[sel.Src+"@"+sel.SrcVersion]; lm != nil {
		return lm.held, lm.Library.Hash, true
	}
	for _, dir := range p.mods.dirs {
		m := p.mods.byDir[dir]
		if s := m.selects(sel.Path, sel.Required); s.Src != sel.Src || s.SrcVersion != sel.SrcVersion {
			continue
		}
		if held, hash, ok := p.checkout.vendored(p.src, m, sel.Path, sel.Required); ok {
			return held, hash, true
		}
	}
	return nil, "", false
}
