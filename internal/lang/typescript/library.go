package typescript

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/lang/prismaschema"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Library code. A package specifier nothing in the repository's own source provides resolves into
// library source: a package of a node_modules tree of the checkout, a file of a tree the run's scope names
// third-party, or the held source of the version the importer's lockfile installs (lang.HeldDir, fetched and
// verified by libfetch). A library file a resolution reaches becomes a unit of the run carrying the library origin,
// declared only as far as the repository's code needs it (library_needs.go), with no body: every callable, variable
// and field of a package that holds run-time source is DeclBodyNotImported; a package of declarations only (a types
// package whose run-time package is not held) declares callables without body. Nothing starts from library code:
// its units have no entry role and no initialisation. A package the stub artifact serves keeps its stub: the
// catalogue's rules name the stub's published identities.

const (
	// checkoutEcosystem is the ecosystem of third-party code of the checkout that states no package and version of
	// its own (a vendored script): its module is its directory, its version the digest of the directory's files.
	checkoutEcosystem = "checkout"
	// checkoutHash starts the hash of a library read from the checkout: no lock hash verifies it.
	checkoutHash = "checkout:"
)

// osvEcosystem is the ecosystem name OSV gives npm packages.
const osvEcosystem = "npm"

// WithLibraries returns the language declaring the held dependencies of libs (lang.LibraryAware).
func (l *Language) WithLibraries(libs *lang.Libraries) lang.Language {
	c := *l
	c.libs = libs
	return &c
}

// WithCheckoutLibraries returns the language reading the third-party files of the checkout as library code
// (lang.CheckoutLibraries).
func (l *Language) WithCheckoutLibraries(files []lang.File) lang.Language {
	c := *l
	c.checkout = files
	return &c
}

// ToolVendored reports a file of a node_modules tree (lang.ToolVendored): the tools resolve into it and never
// compile it as the project's code, so it is library code read where the repository's code uses it.
func (*Language) ToolVendored(p string) bool { return inNodeModules(p) }

// AdvisoryLibrary is the library a package an OSV report locks is in the language's units (lang.LibraryAware): an
// npm package at its locked version. OSV names no standard library for the ecosystem.
func (*Language) AdvisoryLibrary(eco, name, version string) (lang.Library, bool, bool) {
	if eco != osvEcosystem || name == "" || version == "" {
		return lang.Library{}, false, false
	}
	return lang.Library{Ecosystem: npm.Ecosystem, Module: name, Version: version}, false, true
}

// libPackage is one library package of a run: a held package version, a package of a node_modules tree of the
// checkout, or a directory of third-party files that states no package.
type libPackage struct {
	root    string // run path of its directory
	lib     lang.Library
	at      npm.Pin // a held package: where the lockfile installs it (its own dependencies are pinned from there)
	held    bool    // read from the held directory
	runtime bool    // it holds run-time source (a source file that is no declaration file)
}

// libFile is one library source file: where its bytes are.
type libFile struct {
	disk string    // a held file's absolute path; "" for a file of the checkout
	made []byte    // what a tool writes there as the program is built (generated_client.go); nil for every other file
	row  lang.File // a checkout file's census row
}

// libraries are the library packages and files a run's resolutions may land on.
type libraries struct {
	src      lang.Source
	held     string                 // the held directory; "" when the run has none
	files    map[string]*libFile    // library source files by run path
	pkgs     map[string]*pkgJSON    // library manifests read, by run path
	unread   map[string]bool        // manifests of the checkout's library packages not read yet
	roots    map[string]*libPackage // library packages by root; a checkout package is identified on first use (nil until then)
	dirs     map[string]*libPackage // the directories of third-party files under no package, each a package of its own
	heldAt   map[string]*libPackage // "name@version" → the held package (nil: not held)
	planned  lang.LibraryPlan       // every version looked for in the held directory, held or not
	checkout []lang.File            // the checkout's library files, in path order
	schemas  []*prismaschema.Schema // those that the clients of databases are written from
	client   string                 // the file of the first client's declarations
	err      error                  // the first failure reading a library (the plan fails with it)
}

// newLibraries registers the checkout's library files: every source file may be landed on, every
// node_modules/<name> directory with a manifest is a package (linked for the directory holding the node_modules).
func newLibraries(m *manifests, src lang.Source, libs *lang.Libraries, checkout []lang.File) *libraries {
	x := &libraries{src: src, files: map[string]*libFile{}, pkgs: map[string]*pkgJSON{}, unread: map[string]bool{},
		roots: map[string]*libPackage{}, dirs: map[string]*libPackage{}, heldAt: map[string]*libPackage{}, checkout: checkout}
	if libs != nil {
		x.held = libs.Held
	}
	for _, f := range checkout {
		switch {
		case f.Role == lang.RoleSource:
			if _, _, ok := dialectOf(f.Path); ok {
				x.files[f.Path] = &libFile{row: f}
				m.sources[f.Path] = true
			}
		case path.Base(f.Path) == "package.json":
			x.unread[f.Path] = true
			if dir, name, ok := installedPackage(dirOf(f.Path)); ok {
				x.roots[dirOf(f.Path)] = nil
				m.link(dir, name, dirOf(f.Path))
			}
		}
	}
	x.writeClients(m)
	return x
}

// installedPackage splits a package directory of a node_modules tree into the directory holding the tree and the
// package's name: "a/node_modules/@s/x" is package @s/x installed for a.
func installedPackage(dir string) (holder, name string, ok bool) {
	i := strings.LastIndex("/"+dir, "/node_modules/")
	if i < 0 {
		return "", "", false
	}
	holder, name = ".", dir[i+len("node_modules/"):]
	if i > 0 {
		holder = dir[:i-1]
	}
	parts := strings.Split(name, "/")
	if len(parts) == 1 && name != "" || len(parts) == 2 && strings.HasPrefix(name, "@") {
		return holder, name, true
	}
	return "", "", false
}

// fail records the first failure reading a library.
func (x *libraries) fail(err error) {
	if x.err == nil {
		x.err = err
	}
}

// pkg is the library manifest at path p (nil when no library has one there); a checkout library's manifest is read
// on first use.
func (x *libraries) pkg(p string) *pkgJSON {
	if pk, ok := x.pkgs[p]; ok {
		return pk
	}
	if !x.unread[p] {
		return nil
	}
	delete(x.unread, p)
	b, err := x.src.Read(p)
	if err != nil {
		x.fail(fmt.Errorf("reading %s: %w", p, err))
		return nil
	}
	pk := readPackageJSON(p, b)
	x.pkgs[p] = pk
	return pk
}

// isRoot reports whether dir is a library package's directory.
func (x *libraries) isRoot(dir string) bool {
	_, ok := x.roots[dir]
	return ok
}

// packageOf is the library package of file p: the package whose directory is nearest above it, else — a third-party
// file of the checkout under no package — its directory as a package of its own. nil when p is no library file.
func (x *libraries) packageOf(p string) *libPackage {
	if x.files[p] == nil {
		return nil
	}
	for d := dirOf(p); ; d = dirOf(d) {
		if lp, ok := x.roots[d]; ok {
			if lp == nil {
				lp = x.checkoutPackage(d)
			}
			return lp
		}
		if d == "." {
			break
		}
	}
	d := dirOf(p)
	if lp, ok := x.dirs[d]; ok {
		return lp
	}
	digest := x.digest(d)
	lp := &libPackage{root: d, lib: lang.Library{Ecosystem: checkoutEcosystem, Module: d, Version: digest, Hash: checkoutHash + digest}, runtime: true}
	x.dirs[d] = lp
	return lp
}

// checkoutPackage identifies the package of the checkout in directory d: its manifest's name and version, its hash
// the digest of its files; a manifest stating neither makes it a package of the checkout ecosystem named by d.
func (x *libraries) checkoutPackage(d string) *libPackage {
	digest := x.digest(d)
	lp := &libPackage{root: d, lib: lang.Library{Ecosystem: checkoutEcosystem, Module: d, Version: digest, Hash: checkoutHash + digest}}
	if pk := x.pkg(join(d, "package.json")); pk != nil && pk.err == "" && pk.name != "" && pk.version != "" {
		lp.lib = lang.Library{Ecosystem: npm.Ecosystem, Module: pk.name, Version: pk.version, Hash: checkoutHash + digest}
	}
	for _, f := range x.under(d) {
		if dl, _, ok := dialectOf(f.Path); ok && f.Role == lang.RoleSource && dl != DialectDeclaration {
			lp.runtime = true
			break
		}
	}
	x.roots[d] = lp
	return lp
}

// under are the checkout's library files in directory d or below it.
func (x *libraries) under(d string) []lang.File {
	if d == "." {
		return x.checkout
	}
	lo := sort.Search(len(x.checkout), func(i int) bool { return x.checkout[i].Path >= d+"/" })
	hi := lo
	for hi < len(x.checkout) && strings.HasPrefix(x.checkout[hi].Path, d+"/") {
		hi++
	}
	return x.checkout[lo:hi]
}

// digest identifies the checkout's library files under directory d: each one's path below d and content digest.
func (x *libraries) digest(d string) string {
	h := sha256.New()
	for _, f := range x.under(d) {
		h.Write([]byte(strings.TrimPrefix(f.Path, d+"/") + "\x00"))
		h.Write(f.Content[:])
	}
	return hex.EncodeToString(h.Sum(nil))
}

// hold is the held package the lockfile pins at p, registered on first use: the files of its held directory become
// library files under its run root. nil when the run holds no such version.
func (x *libraries) hold(m *manifests, p npm.Pin) *libPackage {
	id := p.Name + "@" + p.Version
	if lp, ok := x.heldAt[id]; ok {
		return lp
	}
	x.heldAt[id] = nil
	// The version is looked for in the held directory: it is one of the plan's planned libraries
	// (lang.LibraryPlanner), with the integrity and the source its lock entry states.
	planned := p.Planned()
	if x.held == "" {
		x.planned.Record(planned)
		return nil
	}
	disk, err := lang.HeldDir(x.held, npm.Ecosystem, p.Name, p.Version)
	if err != nil {
		// a name or version that names no directory (a git source's "github:owner/repo#sha") is held nowhere: it is
		// planned all the same, with why it is not fetched, never left out
		x.planned.Record(planned)
		return nil
	}
	hash, ok, err := lang.HeldHash(disk)
	if err != nil {
		x.fail(fmt.Errorf("library %s: %w", id, err))
		return nil
	}
	planned.Held = ok
	x.planned.Record(planned)
	if !ok {
		return nil
	}
	lp := &libPackage{root: lang.LibraryRunRoot(npm.Ecosystem, p.Name, p.Version), at: p, held: true,
		lib: lang.Library{Ecosystem: npm.Ecosystem, Module: p.Name, Version: p.Version, Hash: hash}}
	err = filepath.WalkDir(disk, func(fp string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(disk, fp)
		if err != nil {
			return err
		}
		rel = filepath.ToSlash(rel)
		if d.IsDir() {
			if d.Name() == "node_modules" {
				return filepath.SkipDir // a bundled dependency is its own package, read where the lockfile pins it
			}
			return nil
		}
		if !d.Type().IsRegular() {
			return nil
		}
		rp := lp.root + "/" + rel
		if dl, _, ok := dialectOf(rel); ok {
			x.files[rp] = &libFile{disk: fp}
			m.sources[rp] = true
			lp.runtime = lp.runtime || dl != DialectDeclaration
			return nil
		}
		if d.Name() == "package.json" {
			b, err := os.ReadFile(fp)
			if err != nil {
				return err
			}
			x.pkgs[rp] = readPackageJSON(rp, b)
		}
		return nil
	})
	if err != nil {
		x.fail(fmt.Errorf("library %s: %w", id, err))
		return nil
	}
	x.heldAt[id], x.roots[lp.root] = lp, lp
	return lp
}

// read is the content of library file p.
func (x *libraries) read(p string) ([]byte, error) { return x.opener(p)() }

// opener is read of p for one that reads beside others: it looks nothing up when it is called.
func (x *libraries) opener(p string) func() ([]byte, error) {
	f := x.files[p]
	switch {
	case f == nil:
		return func() ([]byte, error) { return nil, fmt.Errorf("%s: no such library file in the run", p) }
	case f.made != nil:
		return func() ([]byte, error) { return f.made, nil }
	case f.disk != "":
		return func() ([]byte, error) { return os.ReadFile(f.disk) }
	}
	return func() ([]byte, error) { return x.src.Read(p) }
}

// size is how many bytes library file p holds (0: it is gone).
func (x *libraries) size(p string) int64 {
	f := x.files[p]
	if f == nil {
		return 0
	}
	if f.disk == "" {
		return f.row.Size
	}
	at, err := os.Stat(f.disk)
	if err != nil {
		return 0
	}
	return at.Size()
}

// file is library file p as a file of the run: classed vendored, its content digest its census row's or (a held
// file) that of data.
func (x *libraries) file(p string, data []byte) lang.File {
	if f := x.files[p]; f != nil && f.disk == "" {
		row := f.row
		row.Class = model.CodeClassVendored
		return row
	}
	return lang.File{Path: p, Size: int64(len(data)), Content: sha256.Sum256(data), Class: model.CodeClassVendored, Role: lang.RoleSource}
}

// librarySource reads library files from where they are held and every other path from the checkout.
type librarySource struct {
	lang.Source
	lib *libraries
}

func (s librarySource) Read(p string) ([]byte, error) {
	if s.lib.files[p] != nil {
		return s.lib.read(p)
	}
	return s.Source.Read(p)
}

// typedPackage is the package a types package declares: @types/name declares name, @types/scope__name declares
// @scope/name. "" for any other package.
func typedPackage(types string) string {
	name, ok := strings.CutPrefix(types, "@types/")
	if !ok {
		return ""
	}
	if scope, rest, found := strings.Cut(name, "__"); found {
		return "@" + scope + "/" + rest
	}
	return name
}

// settleRuntime marks the types packages whose declared package is a library of the run holding run-time source: a
// callable such a types package declares has its body there, not imported; one whose declared package is in no
// library of the run is declared without body.
func (x *libraries) settleRuntime() {
	typed := map[string]bool{}
	for _, lp := range x.roots {
		if lp != nil && !lp.runtime {
			typed[typedPackage(lp.lib.Module)] = true
		}
	}
	for _, d := range sortedKeys(x.roots) { // a checkout package only a run-time view reached is identified here
		if _, name, ok := installedPackage(d); ok && x.roots[d] == nil && typed[name] {
			x.checkoutPackage(d)
		}
	}
	runtime := map[string]bool{}
	for _, lp := range x.roots {
		if lp != nil && lp.runtime {
			runtime[lp.lib.Module] = true
		}
	}
	for _, lp := range x.roots {
		if lp != nil && !lp.runtime && runtime[typedPackage(lp.lib.Module)] {
			lp.runtime = true
		}
	}
}
