package golang

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	"go/ast"
	"go/types"
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Held dependencies: an import no checkout directory provides, of a module the importing module
// requires, whose required version is held (lang.HeldDir, fetched and verified by libfetch), resolves to that
// version's own source. Its packages become units of the run under a reserved path (libraryRoot), typed from the
// source and translated as declarations only, and only the declarations the repository's code needs
// (library_needs.go): every other declaration, every body and the package's initialisation are removed before the
// type check (narrowDecls, stripBodies), so no library code enters the graph; every callable, variable and field is
// declared DeclBodyNotImported (its code and its accessors are in the dependency's source). Its units carry the library origin.
// A call into one is answered by its summary (summary*.go). Library code is read, never built or run: no cgo, no go
// command, no toolchain.

// libraryEcosystem is the ecosystem name of a Go module version, as the held directory and the demand list name it.
const libraryEcosystem = "go"

// libraryPrefix starts the path of every file of a held library: no checkout path starts with it (discover never
// lists a name beginning with '@' at the root for Go: a census path colliding with one is refused at load).
var libraryPrefix = lang.LibraryRunPrefix(libraryEcosystem)

// libraryRoot is the directory of module mod at version ver in the run's paths.
func libraryRoot(mod, ver string) string { return lang.LibraryRunRoot(libraryEcosystem, mod, ver) }

// isLibraryPath reports whether a run path is a held library's.
func isLibraryPath(p string) bool { return strings.HasPrefix(p, libraryPrefix) }

// osvEcosystem is the ecosystem name OSV gives Go modules, and osvStdlib the name it gives Go's standard library.
const (
	osvEcosystem = "Go"
	osvStdlib    = "stdlib"
)

// AdvisoryLibrary is the library a package an OSV report locks is in Go's units (lang.LibraryAware): a module at
// its version as go.mod spells it — osv-scanner writes a Go module version without its "v" ("1.5.1" for v1.5.1,
// measured on its 2.6.0 release's reports) — and the standard library ("stdlib") as module std at the toolchain's
// release ("go1.22.5" for 1.22.5). The hash is not the report's to give.
func (l *Language) AdvisoryLibrary(eco, name, version string) (lang.Library, bool, bool) {
	if eco != osvEcosystem || name == "" || version == "" {
		return lang.Library{}, false, false
	}
	if name == osvStdlib {
		return lang.Library{Ecosystem: libraryEcosystem, Module: stdModule, Version: "go" + strings.TrimPrefix(version, "v")}, true, true
	}
	if !strings.HasPrefix(version, "v") {
		version = "v" + version
	}
	return lang.Library{Ecosystem: libraryEcosystem, Module: name, Version: version}, false, true
}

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

// errTwoPaths is a module version a build uses for two module paths (two replace directives name it): the go command
// refuses the build ("used for two different module paths").
var errTwoPaths = errors.New("one module version replaces two module paths")

// libModule is the code of selection sel (module sel.Path built from module version sel.Src@sel.SrcVersion) as a
// module of the run: its directory the library root of the version, its import paths sel.Path's, its requirements
// the importing repository module's (the go command builds a dependency's packages against the main module's
// selected versions), its Go version its own go.mod's. Its source is the importer's vendor tree when the run's scope
// withheld it there at that version (the vendor tree holds the replacement's code at sel.Path), else the held
// directory of sel.Src@sel.SrcVersion. nil when the version is in neither.
func (p *plan) libModule(importer *module, sel selection) (*module, error) {
	mod, ver := sel.Src, sel.SrcVersion
	id := mod + "@" + ver // two modules of a checkout may require two versions: each is its own library module
	if m, ok := p.libMods[id]; ok {
		if m != nil && m.Path != sel.Path {
			return nil, fmt.Errorf("%w: %s for %s and %s", errTwoPaths, id, m.Path, sel.Path)
		}
		// another module of the checkout requires the same version: its go.sum may state the hash the first one's
		// did not
		p.planned.FillHash(libraryEcosystem, mod, ver, sumHash(importer, mod, ver))
		return m, nil
	}
	held, hash, ok := p.checkout.vendored(p.src, importer, sel.Path, sel.Required)
	if !ok {
		// The version is looked for in the held directory: it is one of the plan's planned libraries, with the
		// hash the importer's go.sum states for its code (lang.LibraryPlanner).
		planned := lang.PlannedLibrary{Library: lang.Library{Ecosystem: libraryEcosystem, Module: mod, Version: ver, Hash: sumHash(importer, mod, ver)}}
		if p.lang.libs == nil || p.lang.libs.Held == "" {
			p.planned.Record(planned)
			p.libMods[id] = nil
			return nil, nil
		}
		disk, err := lang.HeldDir(p.lang.libs.Held, libraryEcosystem, mod, ver)
		if err != nil { // it names no directory, so it is held nowhere: planned all the same, and the fetch list says why it is not fetched
			p.planned.Record(planned)
			p.libMods[id] = nil
			return nil, nil
		}
		if hash, ok, err = lang.HeldHash(disk); err != nil {
			return nil, err
		}
		planned.Held = ok
		p.planned.Record(planned)
		if !ok {
			p.libMods[id] = nil
			return nil, nil
		}
		held = diskTree(disk)
	}
	m := &module{Dir: libraryRoot(mod, ver), Path: sel.Path, Requires: selected(importer), Replaces: map[string]string{},
		Library: &lang.Library{Ecosystem: libraryEcosystem, Module: mod, Version: ver, Hash: hash}, held: held, importer: importer}
	var err error
	if m.GoVersion, err = held.goVersion(m.Dir); err != nil {
		return nil, err
	}
	p.libMods[id] = m
	return m, nil
}

// sumHash is the hash importer's go.sum states for the code of mod at ver ("h1:…"); "" when it has no go.sum or the
// go.sum states none (a line for the module file alone).
func sumHash(importer *module, mod, ver string) string {
	if importer == nil || importer.Sum == nil {
		return ""
	}
	if e, ok := importer.Sum.Lines[[2]string{mod, ver}]; ok && e.CodeLine > 0 {
		return e.Hash
	}
	return ""
}

// LibraryEcosystems is go: every version the plan names is a module of it (lang.LibraryPlanner).
func (s *steps) LibraryEcosystems() []string { return []string{libraryEcosystem} }

// PlannedLibraries are the dependency versions the resolve plan looked for in the held directory for an import of a
// repository unit (lang.LibraryPlanner).
func (s *steps) PlannedLibraries(context.Context) ([]lang.PlannedLibrary, error) {
	if s.plan == nil {
		return nil, nil
	}
	return s.plan.planned.Sorted(), nil
}

// library resolves import ip of un to a held dependency's source: the module required by un's module that is the
// longest prefix of ip, built from the code its go.mod and go.work select for it (selects: the required version, or
// the module version a replace directive names). false when no required module covers ip or that version is not
// held (the import then resolves as before: a sibling repository, or unresolved). A replace naming a directory
// outside the checkout, or replace lines that conflict, leave the import unresolved: the code that builds is not in
// the run, and no held version is it.
func (p *plan) library(un *unit, ip string) (importRes, bool) {
	if un.module == nil {
		return importRes{}, false
	}
	importer, mod, ver := p.providing(un, ip)
	if mod == "" {
		return importRes{}, false
	}
	sel := importer.selects(mod, ver)
	if sel.InCheckout {
		return importRes{}, false // a directory of the checkout: its resolution is the checkout's (locate)
	}
	switch {
	case len(sel.Conflict) > 0:
		return importRes{Path: ip, Kind: importUnresolved, Unit: -1, Reason: model.ReasonConfiguration,
			Detail: "module " + mod + " has conflicting replacements and go.work chooses none: " + strings.Join(sel.Conflict, "; ")}, true
	case sel.Dir != "":
		return importRes{Path: ip, Kind: importUnresolved, Unit: -1, Reason: model.ReasonMissingDependency,
			Detail: "module " + mod + " is replaced by directory " + sel.Dir + ", which the checkout does not provide"}, true
	}
	if un.module.Library == nil {
		// a repository unit imports it: the version is one of the run's planned libraries when the plan looks it up
		// in the held directory (a vendored one is never recorded)
		p.planned.Direct(libraryEcosystem, sel.Src, sel.SrcVersion)
	}
	lm, err := p.libModule(importer, sel)
	if errors.Is(err, errTwoPaths) {
		return importRes{Path: ip, Kind: importUnresolved, Unit: -1, Reason: model.ReasonConfiguration, Detail: err.Error()}, true
	}
	if err != nil {
		p.fail(fmt.Errorf("library %s: %w", ip, err))
		return importRes{}, false
	}
	if lm == nil {
		return importRes{}, false
	}
	dir := lm.Dir
	if rel := strings.TrimPrefix(strings.TrimPrefix(ip, mod), "/"); rel != "" {
		dir += "/" + rel
	}
	if err := p.loadLibraryDir(lm, dir); err != nil {
		p.fail(fmt.Errorf("library %s: %w", ip, err))
		return importRes{}, false
	}
	detail := "library " + lm.Library.Module + "@" + lm.Library.Version + " " + lm.Library.Hash
	target := p.unitFor(dir, variantProd, un.config, nil, true)
	if target < 0 {
		return importRes{Path: ip, Kind: importUnresolved, Unit: -1, Reason: model.ReasonMissingDependency,
			Detail: detail + ": no Go files of " + ip + " under configuration " + un.config.String()}, true
	}
	return importRes{Path: ip, Kind: importUnit, Unit: target, Basis: model.BasisResolved, Compl: model.CompletenessExact, Detail: detail}, true
}

// selected are the module versions importer builds with: its requirements, and for a module with a vendor tree the
// modules its modules.txt lists that its go.mod does not require (a go.mod before Go 1.17 names no indirect one).
func selected(importer *module) map[string]string {
	if !importer.Vendor {
		return importer.Requires
	}
	out := make(map[string]string, len(importer.Requires)+len(importer.VendorMods))
	for m, v := range importer.Requires {
		out[m] = v
	}
	for m, vm := range importer.VendorMods {
		if _, ok := out[m]; !ok && vm.Version != "" {
			out[m] = vm.Version
		}
	}
	return out
}

// providing is the module providing import ip to un and its version, with the repository module whose requirements
// select it: the longest required module that is a prefix of ip, or — for a module with a vendor tree, whose
// modules.txt lists every module it builds with — the longest listed one. mod is "" when none provides it.
func (p *plan) providing(un *unit, ip string) (importer *module, mod, ver string) {
	importer = un.module.repository()
	for m, v := range un.module.Requires {
		if (ip == m || strings.HasPrefix(ip, m+"/")) && len(m) > len(mod) {
			mod, ver = m, v
		}
	}
	if importer.Vendor {
		for m, vm := range importer.VendorMods {
			if (ip == m || strings.HasPrefix(ip, m+"/")) && len(m) > len(mod) && vm.Version != "" {
				mod, ver = m, vm.Version
			}
		}
	}
	return importer, mod, ver
}

// fail records the first planning failure (the plan fails with it).
func (p *plan) fail(err error) {
	if p.err == nil {
		p.err = err
	}
}

// loadLibraryDir adds the Go files of library directory dir (non-test, regular files) to the plan, each with its
// header: the files a unit of the directory selects from, as a vendored package's (code of another module, owned by
// the first unit selecting it).
func (p *plan) loadLibraryDir(lm *module, dir string) error {
	if p.libDirs[dir] {
		return nil
	}
	p.libDirs[dir] = true
	rel := strings.TrimPrefix(strings.TrimPrefix(dir, lm.Dir), "/")
	names, err := lm.held.goFiles(rel)
	if err != nil {
		return err
	}
	for _, n := range names {
		data, err := lm.held.read(path.Join(rel, n))
		if err != nil {
			return err
		}
		if int64(len(data)) > int64(^uint32(0)) {
			return fmt.Errorf("%s is larger than a file the index holds", n)
		}
		rp := dir + "/" + n
		p.libFiles[rp] = heldFile{tree: lm.held, rel: path.Join(rel, n)}
		p.files = append(p.files, lang.File{Path: rp, Size: int64(len(data)), Content: sha256.Sum256(data),
			Class: model.CodeClassVendored, Role: lang.RoleSource})
		p.headers = append(p.headers, readHeader(rp, data, p.lang.env()))
		p.byDir[dir] = append(p.byDir[dir], len(p.files)-1)
	}
	return nil
}

// heldFile is one library file of the run: the tree holding it and its path there.
type heldFile struct {
	tree heldTree
	rel  string
}

// moduleAt is the module of directory dir: a library slice's module for a library path, else the checkout's.
func (p *plan) moduleAt(dir string) *module {
	if isLibraryPath(dir) {
		for _, m := range p.libMods {
			if m != nil && (dir == m.Dir || strings.HasPrefix(dir, m.Dir+"/")) {
				return m
			}
		}
		return nil
	}
	return p.mods.moduleOf(dir)
}

// librarySource reads a library slice's files from where they are held and every other path from the checkout.
type librarySource struct {
	lang.Source
	files map[string]heldFile // run path → the held file
}

func (s librarySource) Read(p string) ([]byte, error) {
	if isLibraryPath(p) {
		f, ok := s.files[p]
		if !ok {
			return nil, fmt.Errorf("%s: no such library file in the run", p)
		}
		return f.tree.read(f.rel)
	}
	return s.Source.Read(p)
}

// resolveInLibrary resolves import ip of a library unit: a module the repository replaces by a checkout directory
// resolves there (as the repository's own imports of it do); any other module the repository requires, to its held
// source; else nothing. A library never resolves into the checkout by convention.
func (p *plan) resolveInLibrary(un *unit, ip string) importRes {
	repo := un.module.importer
	if _, ok := longestPrefix(repo.Replaces, ip); ok {
		dir, basis, compl, found, _ := p.locate(repo, ip)
		if found {
			if target := p.unitFor(dir, variantProd, un.config, nil, true); target >= 0 {
				return importRes{Path: ip, Kind: importUnit, Unit: target, Basis: basis, Compl: compl}
			}
		}
	}
	if r, ok := p.library(un, ip); ok {
		return r
	}
	return importRes{Path: ip, Kind: importUnresolved, Unit: -1, Reason: model.ReasonMissingDependency,
		Detail: "library " + un.module.Library.Module + "@" + un.module.Library.Version + ": " + ip + " is neither held nor in the standard library"}
}

// stripBodies removes, before a library unit is type-checked, the body of every function of the unit (its function
// literals and init functions go with it): no library body is type-checked or translated, and the types and constants
// declared inside one never exist. The functions stripped are returned; none for the repository's units.
func (p *plan) stripBodies(u *unit, files []*ast.File) map[*ast.FuncDecl]bool {
	if u.module == nil || u.module.Library == nil {
		return nil
	}
	out := map[*ast.FuncDecl]bool{}
	for _, f := range files {
		for _, d := range f.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Body != nil {
				fd.Body, out[fd] = nil, true
			}
		}
	}
	return out
}

// strippedError reports whether a type error of a library unit is one its stripped bodies or the declarations it
// does not keep (narrowed) explain, not an error of the package: an import only they used ("imported and not used",
// "imported as <name> and not used": a standard-library import, which no lazy-import rule prunes), or a declaration
// the type checker requires a body of (a generic function's, an init function's) whose body was stripped.
func strippedError(te types.Error, stripped map[*ast.FuncDecl]bool, narrowed bool) bool {
	if len(stripped) == 0 && !narrowed {
		return false
	}
	if strings.HasPrefix(te.Msg, "\"") && strings.HasSuffix(te.Msg, " and not used") && strings.Contains(te.Msg, " imported") {
		return true
	}
	for fd := range stripped {
		if fd.Pos() <= te.Pos && te.Pos < fd.End() {
			return true
		}
	}
	return false
}

// bodyFlags are a function declaration's body flags: HasBody when its body is translated, BodyNotImported for a
// library function whose body stripBodies removed (its code is in the dependency's source, never in the graph).
func bodyFlags(fd *ast.FuncDecl, imported bool) model.DeclFlags {
	switch {
	case !imported:
		return model.DeclBodyNotImported
	case fd.Body != nil:
		return model.DeclHasBody
	}
	return 0
}

// partial reports whether the unit is a held library's: none of its code is translated, so the readers and writers
// of its variables and fields are not in the generation (DeclBodyNotImported).
func (t *unitTrans) partial() bool { return t.library != nil }
