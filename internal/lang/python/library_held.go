package python

import (
	"fmt"
	"os"
	"path"
	"path/filepath"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Library source. A module that is none of the repository's is looked for in the run's libraries:
// a third-party file of the checkout (a distribution installed in a committed site-packages directory, a vendored
// tree the scope names), or the held source of the one version the lockfiles select of a distribution
// (lang.HeldDir, fetched and verified by libfetch). No dependency code runs: a library is files read where they lie.
//
// A held directory is one of two forms, decided by what it holds. A wheel is unpacked as it is: its import packages
// at the directory's root beside a <name>-<version>.dist-info directory. An sdist is the project's tree: its
// packages at its root, or under src/ when src/ is no package (the src layout). A top-level import name is a
// library's when exactly one file or directory of exactly one library is that module; two candidates, or two
// libraries providing one name, are never a pick: the name is no library's (Configuration).

const (
	// checkoutEcosystem is the ecosystem of third-party code of the checkout under no distribution: its module is
	// its directory, its version the digest of the directory's library files.
	checkoutEcosystem = "checkout"
	// checkoutHash starts the hash of a library read from the checkout: no lock hash verifies it.
	checkoutHash = "checkout:"
	// sitePackages is the directory Python's installers install distributions into.
	sitePackages = "site-packages"
	// osvEcosystem is the ecosystem name OSV gives PyPI packages.
	osvEcosystem = "PyPI"
)

// AdvisoryLibrary is the library a package an OSV report locks is in the language's units (front.Libraries): a
// PyPI distribution at its locked version, under its PEP 503 name (OSV writes a name as its project does). OSV
// names no standard library for the ecosystem.
func (*Language) AdvisoryLibrary(eco, name, version string) (lang.Library, bool, bool) {
	if eco != osvEcosystem || name == "" || version == "" {
		return lang.Library{}, false, false
	}
	return lang.Library{Ecosystem: ecosystem, Module: NormalizedName(name), Version: version}, false, true
}

// library is one library of a run.
type library struct {
	lib  lang.Library
	root string // the run path of its directory: its files' run paths are below it
	// a held library: its directory on the machine, its module roots (paths below the directory, "" the directory
	// itself, in the order they are searched), whether it is a wheel's tree, and its lock entry
	disk  string
	roots []string
	wheel bool
	dep   locked
}

// modKind is what a library module is on disk.
type modKind uint8

const (
	modSource    modKind = iota // a .py file
	modStub                     // a .pyi file with no .py beside it: declarations only
	modForeign                  // an extension module, or its C, Cython or Rust source: no Python source
	modNamespace                // a directory without __init__: a namespace package, binding only its submodules
)

func (k modKind) String() string {
	switch k {
	case modSource:
		return "source"
	case modStub:
		return "stub"
	case modForeign:
		return "foreign"
	case modNamespace:
		return "namespace"
	}
	return "invalid"
}

// libModule is one module of a library.
type libModule struct {
	lib  *library // nil for a namespace package of the checkout (a directory: no library's file)
	name string   // its dotted name
	kind modKind
	path string // its file's run path ("" for a foreign module or a namespace package)
	rel  string // a held module's file below its library's directory
	pkg  bool   // a package's __init__
	// where its submodules are: a held module's directory below its library's directory; a checkout module's
	// checkout directory
	dir  string
	held bool
}

// registry are the libraries a run's unit may read, and the modules located in them.
type registry struct {
	run      *front.LibraryRun
	m        *manifests
	checkout map[string]lang.File       // the checkout's library files by path
	dirs     map[string]map[string]bool // the names in each checkout directory holding library files
	croots   []string                   // the checkout's module roots: each site-packages directory, and the checkout's root
	fileLib  map[string]*library        // each checkout library source file's library
	heldTops map[string][]*library      // the held libraries providing each top-level import name
	held     []*library                 // the held libraries read: one version locked, its fetch finished
	twice    map[string]bool            // top-level names of a distribution locked at several versions
	mods     map[string]*libModule      // located modules by name (nil: located as none)
	why      map[string]model.Reason
	listed   map[string][]os.DirEntry // held directories read
	err      error                    // the first failure reading a held directory
}

// newRegistry registers the libraries of run r for the project of manifests m (nil: no project).
func newRegistry(r *front.LibraryRun, m *manifests) (*registry, error) {
	x := &registry{run: r, m: m, checkout: map[string]lang.File{}, dirs: map[string]map[string]bool{}, fileLib: map[string]*library{},
		heldTops: map[string][]*library{}, twice: map[string]bool{}, mods: map[string]*libModule{}, why: map[string]model.Reason{},
		listed: map[string][]os.DirEntry{}}
	for _, f := range r.Checkout {
		x.checkout[f.Path] = f
		for p := f.Path; p != ""; p = dirOf(p) {
			d := dirOf(p)
			if x.dirs[d] == nil {
				x.dirs[d] = map[string]bool{}
			}
			x.dirs[d][path.Base(p)] = true
		}
	}
	if err := x.checkoutLibraries(); err != nil {
		return nil, err
	}
	if err := x.heldLibraries(); err != nil {
		return nil, err
	}
	return x, nil
}

// dirOf is the directory of slash path p, "" for a path of one name.
func dirOf(p string) string {
	if i := strings.LastIndex(p, "/"); i >= 0 {
		return p[:i]
	}
	return ""
}

// below is p's path below directory d ("" the root).
func below(p, d string) string {
	if d == "" {
		return p
	}
	return strings.TrimPrefix(p, d+"/")
}

// moduleStem is the module a file name names: x.py and x.pyi are x; "" for any other file.
func moduleStem(base string) string {
	switch strings.ToLower(path.Ext(base)) {
	case ".py", ".pyi":
		return strings.TrimSuffix(base, path.Ext(base))
	}
	return ""
}

// heldLibraries registers the held source of each distribution the lockfiles select one version of: a held
// directory with a finished fetch (lang.HeldHash). A distribution locked at several versions is read at none.
func (x *registry) heldLibraries() error {
	if x.run.Libs == nil || x.run.Libs.Held == "" || x.m == nil || !x.m.readable {
		return nil
	}
	for _, n := range sortedKeys(x.m.byName) {
		versions := x.m.byName[n]
		for _, v := range versions {
			lb, err := x.hold(v)
			if err != nil {
				return err
			}
			if lb == nil {
				continue
			}
			tops, err := x.tops(lb)
			if err != nil {
				return err
			}
			if len(versions) == 1 {
				x.held = append(x.held, lb)
			}
			for _, top := range tops {
				if len(versions) > 1 {
					x.twice[top] = true // which version is installed is the environment's: none is read
					continue
				}
				x.heldTops[top] = append(x.heldTops[top], lb)
			}
		}
	}
	return nil
}

// heldPath is the held directory of lock entry v under held, as libfetch names it (lang.HeldDir: by the PEP 503
// name, whatever the lock's spelling); ok false when the name or version names no directory: it is held nowhere.
func heldPath(held string, v locked) (dir string, ok bool) {
	dir, err := lang.HeldDir(held, ecosystem, v.name, v.version)
	return dir, err == nil
}

// hold is the held library of lock entry v; nil when the run holds no finished fetch of it.
func (x *registry) hold(v locked) (*library, error) {
	disk, named := heldPath(x.run.Libs.Held, v)
	if !named {
		return nil, nil
	}
	hash, ok, err := lang.HeldHash(disk)
	if err != nil {
		return nil, fmt.Errorf("library %s %s: %w", v.name, v.version, err)
	}
	if !ok {
		return nil, nil
	}
	name := NormalizedName(v.name)
	lb := &library{lib: lang.Library{Ecosystem: ecosystem, Module: name, Version: v.version, Hash: hash},
		root: lang.LibraryRunRoot(ecosystem, name, v.version), disk: disk, roots: []string{""}, dep: v}
	es, err := x.list(lb, "")
	if err != nil {
		return nil, err
	}
	src := false
	for _, e := range es {
		switch {
		case e.IsDir() && strings.HasSuffix(e.Name(), ".dist-info"):
			lb.wheel = true
		case e.IsDir() && e.Name() == "src":
			src = true
		}
	}
	if !lb.wheel && src {
		inner, err := x.list(lb, "src")
		if err != nil {
			return nil, err
		}
		pkg := false
		for _, e := range inner {
			pkg = pkg || !e.IsDir() && moduleStem(e.Name()) == "__init__"
		}
		if !pkg {
			lb.roots = append(lb.roots, "src") // the src layout: src/ is no package, the packages are below it
		}
	}
	return lb, nil
}

// list are the entries of directory rel of held library lb (none when it is no directory), read once.
func (x *registry) list(lb *library, rel string) ([]os.DirEntry, error) {
	p := filepath.Join(lb.disk, filepath.FromSlash(rel))
	if es, ok := x.listed[p]; ok {
		return es, nil
	}
	es, err := os.ReadDir(p)
	if err != nil {
		if fi, serr := os.Stat(p); serr == nil && fi.IsDir() {
			return nil, fmt.Errorf("library %s %s: %w", lb.lib.Module, lb.lib.Version, err)
		}
		es = nil // no such directory (or a file of the name)
	}
	x.listed[p] = es
	return es, nil
}

// tops are the top-level import names of held library lb: over its roots, each module file, package directory,
// extension module and (a wheel's) namespace directory.
func (x *registry) tops(lb *library) ([]string, error) {
	seen := map[string]bool{}
	for _, root := range lb.roots {
		es, err := x.list(lb, root)
		if err != nil {
			return nil, err
		}
		for _, e := range es {
			name := e.Name()
			switch {
			case !e.IsDir():
				if stem := moduleStem(name); stem != "" {
					seen[stem] = true
				} else if stem, ok := foreignStem(name, !lb.wheel); ok {
					seen[stem] = true
				}
			case strings.HasSuffix(name, ".dist-info") || strings.HasSuffix(name, ".data") || strings.HasSuffix(name, ".egg-info"):
			case root == "" && name == "src" && len(lb.roots) > 1:
			default:
				inner, err := x.list(lb, path.Join(root, name))
				if err != nil {
					return nil, err
				}
				pkg, some := false, false
				for _, ie := range inner {
					pkg = pkg || !ie.IsDir() && moduleStem(ie.Name()) == "__init__"
					some = some || ie.IsDir() || moduleStem(ie.Name()) != ""
				}
				if pkg || lb.wheel && some {
					seen[name] = true
				}
			}
		}
	}
	return sortedKeys(seen), nil
}

// foreignStem is the module an extension module's file names (m.so, m.cpython-312-x86_64-linux-gnu.so, m.pyd) or,
// in a project's tree (source), the C, C++, Cython or Rust file an extension module is built from.
func foreignStem(base string, source bool) (string, bool) {
	stem, rest, ok := strings.Cut(base, ".")
	if !ok || stem == "" {
		return "", false
	}
	ext := rest[strings.LastIndex(rest, ".")+1:]
	switch ext {
	case "so", "pyd":
		return stem, true
	case "c", "cc", "cpp", "pyx", "rs":
		return stem, source && rest == ext
	}
	return "", false
}

// file is where library module m's file is, for the emitter.
func (m *libModule) file() front.LibraryFile {
	if m.held {
		return front.LibraryFile{Dir: m.lib.disk, Path: m.rel}
	}
	return front.LibraryFile{Path: m.path}
}

// read is the content of library module m's file.
func (x *registry) read(m *libModule) ([]byte, error) {
	if m.held {
		return os.ReadFile(filepath.Join(m.lib.disk, filepath.FromSlash(m.rel)))
	}
	return x.run.Source.Read(m.path)
}

// dependency is the dependency library package pkg ("py:<module>") belongs to (front.Dependency): what the
// manifests state of its top-level name (manifests.dependency), else the held distribution whose files provide it
// (the import-name table: import yaml is PyYAML's).
func (x *registry) dependency(pkg string) (front.Dependency, bool) {
	mod, ok := strings.CutPrefix(pkg, "py:")
	if !ok || x.m == nil || !x.m.readable {
		return front.Dependency{}, false
	}
	top, _, _ := strings.Cut(mod, ".")
	if d, ok := x.m.dependency(top); ok {
		return d, true
	}
	if held := x.heldTops[top]; len(held) == 1 && !x.twice[top] {
		return front.Dependency{Ecosystem: ecosystem, Name: held[0].dep.name, Version: held[0].dep.version}, true
	}
	return front.Dependency{}, false
}

// libraryKey is what a unit's key holds of the run's libraries: whether they are declared whole, every locked
// version's held hash (or that it is not held), and every library file of the checkout with its content.
func libraryKey(r *front.LibraryRun, m *manifests) ([][]byte, error) {
	whole := r.Libs != nil && r.Libs.Whole
	parts := [][]byte{[]byte(fmt.Sprintf("whole %t", whole))}
	if r.Libs != nil && r.Libs.Held != "" && m != nil && m.readable {
		for _, n := range sortedKeys(m.byName) {
			for _, v := range m.byName[n] {
				state := "not held"
				if disk, named := heldPath(r.Libs.Held, v); named {
					h, ok, err := lang.HeldHash(disk)
					if err != nil {
						return nil, fmt.Errorf("library %s %s: %w", v.name, v.version, err)
					}
					if ok {
						state = "held " + h
					}
				}
				parts = append(parts, []byte("library "+v.name+" "+v.version+" "+state))
			}
		}
	}
	for _, f := range r.Checkout {
		parts = append(parts, []byte("checkout "+f.Path), f.Content[:])
	}
	return parts, nil
}
