package golang

import (
	"bytes"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"go/version"
	"strings"
	"sync"
	"sync/atomic"

	"golang.org/x/tools/go/gcexportdata"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The summary pass's packages ("parse + type-check of its package only; no link, no graph"). A package of
// a held library version under one configuration is loaded twice at most per run: declarations only (every body
// stripped, the imports only bodies use left out), to type the packages importing it; and with its bodies, when a
// summary reads one of its callables. The standard library is the artifact's export data, never its source. Each
// load happens once per run (loadOnce) and is shared by every summary: a package's types are one set of objects.

// heldModule is one held library module version as the summary pass reads it: module path (its packages' import
// paths' prefix) built from the code of module version src@version (path's own, or the one a replace directive
// names), and the requirements its imports resolve against with the repository module whose replace directives apply
// to them (the go command builds a dependency against the main module's selected versions).
type heldModule struct {
	path, src, version, hash string
	held                     heldTree          // where its source is held
	requires                 map[string]string // module path → version
	repo                     *module           // the repository module whose build it is part of
	goVersion                string            // the language version its packages are checked at
}

// pkgKey is one package of a held module version under one configuration.
type pkgKey struct {
	module, version, path, config string
}

// loadError is one syntax or type error of a loaded package: its file and byte offset (-1: no position).
type loadError struct {
	file   string
	offset int
	msg    string
	syntax bool
}

// loadedPkg is one loaded package; absent says why it could not be (the reason and what it is about); errs are its
// syntax and type errors (a summary reading a body that holds one is open there).
type loadedPkg struct {
	errs   []loadError
	once   sync.Once
	key    pkgKey
	mod    *heldModule
	cfg    Config
	pkg    *types.Package
	fset   *token.FileSet
	info   *types.Info              // with bodies only
	funcs  map[string]*ast.FuncDecl // with bodies only: by "F" or "T.M"
	absent model.Reason
	about  string
}

// stdWorld is the standard library's export data of one platform, shared by every check of the run (one set of
// types, so a library's io.Reader is the one its importers name).
type stdWorld struct {
	mu      sync.Mutex
	fset    *token.FileSet
	imports map[string]*types.Package
}

// summarizer is a run's summary pass state: its plan (read only), the catalogue the line stops at, the loaded
// packages and the summaries computed without recursion into a caller (clean: one value whoever asks).
type summarizer struct {
	p     *plan
	rules lang.LibraryRules
	mu    sync.Mutex
	decl  map[pkgKey]*loadedPkg
	full  map[pkgKey]*loadedPkg
	mods  map[string]*heldModule // by path@version
	std   map[string]*stdWorld   // by platform
	names map[string]string      // a held package directory's package name
	sums  map[sumKey]*lang.LibrarySummary
	// locks are the held packages' summary locks (pkgLock), by package
	locks map[pkgKey]*sync.Mutex
	// bytes are the demanded packages' held source bytes (rootBytes), by package
	bytes map[pkgKey]int64
	// notHeld are the call sites whose callee is in a library not held, by that library (summary_notheld.go)
	notHeld map[string]map[string]bool
	// walked counts the bodies the summaries walked (walkOne)
	walked atomic.Int64
}

func newSummarizer(p *plan, rules lang.LibraryRules) *summarizer {
	return &summarizer{p: p, rules: rules, decl: map[pkgKey]*loadedPkg{}, full: map[pkgKey]*loadedPkg{}, mods: map[string]*heldModule{},
		std: map[string]*stdWorld{}, names: map[string]string{}, sums: map[sumKey]*lang.LibrarySummary{}, locks: map[pkgKey]*sync.Mutex{}, bytes: map[pkgKey]int64{}, notHeld: map[string]map[string]bool{}}
}

// module is the held code of selection sel (the requirements given are the ones its imports resolve against, repo the
// repository module whose replace directives apply to them); nil when the version is not held.
func (sm *summarizer) module(sel selection, requires map[string]string, repo *module) (*heldModule, error) {
	mod, ver := sel.Src, sel.SrcVersion
	id := mod + "@" + ver
	sm.mu.Lock()
	m, ok := sm.mods[id]
	sm.mu.Unlock()
	if ok {
		return m, nil
	}
	held, hash, isHeld := sm.p.vendoredAnywhere(sel)
	if !isHeld && sm.p.lang.libs != nil && sm.p.lang.libs.Held != "" {
		disk, err := lang.HeldDir(sm.p.lang.libs.Held, libraryEcosystem, mod, ver)
		if err != nil {
			return nil, err
		}
		if hash, isHeld, err = lang.HeldHash(disk); err != nil {
			return nil, err
		}
		held = diskTree(disk)
	}
	if isHeld {
		m = &heldModule{path: sel.Path, src: mod, version: ver, hash: hash, held: held, requires: requires, repo: repo, goVersion: noDirectiveVersion}
		gv, err := held.goVersion(libraryRoot(mod, ver))
		if err != nil {
			return nil, err
		}
		if gv != "" {
			m.goVersion = gv
		}
		if tool := sm.p.lang.env().goVersion; version.Compare(m.goVersion, tool) > 0 {
			m.goVersion = tool
		}
	}
	sm.mu.Lock()
	defer sm.mu.Unlock()
	if prev, ok := sm.mods[id]; ok {
		return prev, nil
	}
	sm.mods[id] = m
	return m, nil
}

// rootModule is the held module of a demanded callable: the plan's library module (its requirements the importing
// repository module's).
func (sm *summarizer) rootModule(c lang.LibraryCallable) (*heldModule, Config, error) {
	for _, u := range sm.p.units {
		if u.module == nil || u.module.Library == nil || u.importPath != c.Pkg || u.config.String() != c.Config || u.variant != variantProd {
			continue
		}
		if l := u.module.Library; l.Module != c.Library.Module || l.Version != c.Library.Version {
			continue
		}
		sel := selection{Path: u.module.Path, Required: u.module.Requires[u.module.Path], Src: c.Library.Module, SrcVersion: c.Library.Version}
		m, err := sm.module(sel, u.module.Requires, u.module.repository())
		if err != nil {
			return nil, Config{}, err
		}
		if m == nil {
			return nil, Config{}, fmt.Errorf("library summary of %s.%s: %s@%s is planned but not held", c.Pkg, c.Name, c.Library.Module, c.Library.Version)
		}
		return m, u.config, nil
	}
	return nil, Config{}, fmt.Errorf("library summary of %s %s.%s: no held unit of the package under %s", c.Library.Module, c.Pkg, c.Name, c.Config)
}

// rootBytes is the held source bytes of demanded callable c's package: the files its configuration selects
// (sources), counted once per package.
func (sm *summarizer) rootBytes(c lang.LibraryCallable) (int64, error) {
	m, cfg, err := sm.rootModule(c)
	if err != nil {
		return 0, err
	}
	k := pkgKey{module: m.src, version: m.version, path: c.Pkg, config: cfg.String()}
	sm.mu.Lock()
	n, ok := sm.bytes[k]
	sm.mu.Unlock()
	if ok {
		return n, nil
	}
	rel := strings.TrimPrefix(strings.TrimPrefix(c.Pkg, m.path), "/")
	runDir := libraryRoot(m.src, m.version)
	if rel != "" {
		runDir += "/" + rel
	}
	files, err := sm.sources(m.held, rel, runDir, cfg)
	if err != nil {
		return 0, fmt.Errorf("the held source of %s: %w", c.Pkg, err)
	}
	for _, f := range files {
		n += int64(len(f.data))
	}
	sm.mu.Lock()
	sm.bytes[k] = n
	sm.mu.Unlock()
	return n, nil
}

// resolveHeld is the held module providing import path ip for code of module from (its requirements' longest prefix
// at its required version; from itself first); nil with the reason when nothing held provides it.
func (sm *summarizer) resolveHeld(from *heldModule, ip string) (*heldModule, model.Reason, string, error) {
	sel, ok := providerOf(from, ip)
	switch {
	case !ok:
		return nil, model.ReasonMissingDependency, ip + ": no module the repository requires provides it", nil
	case len(sel.Conflict) > 0:
		return nil, model.ReasonConfiguration, sel.Path + " has conflicting replacements: " + strings.Join(sel.Conflict, "; "), nil
	case sel.Dir != "":
		return nil, model.ReasonMissingDependency, sel.Path + " is replaced by directory " + sel.Dir + ", whose code is not held", nil
	}
	m, err := sm.module(sel, from.requires, from.repo)
	if err != nil || m == nil {
		return nil, model.ReasonMissingDependency, sel.Src + "@" + sel.SrcVersion + " is not held", err
	}
	return m, model.ReasonInvalid, "", nil
}

// stdOf is the standard library's shared export data of platform.
func (sm *summarizer) stdOf(platform string) *stdWorld {
	sm.mu.Lock()
	defer sm.mu.Unlock()
	w, ok := sm.std[platform]
	if !ok {
		w = &stdWorld{fset: token.NewFileSet(), imports: map[string]*types.Package{}}
		sm.std[platform] = w
	}
	return w
}

// importStd reads standard-library package ip of platform.
func (sm *summarizer) importStd(platform, ip string) (*types.Package, error) {
	data, ok := sm.p.lang.std.Lookup(platform, ip)
	if !ok {
		return nil, fmt.Errorf("the standard-library artifact holds no %s for %s", ip, platform)
	}
	w := sm.stdOf(platform)
	w.mu.Lock()
	defer w.mu.Unlock()
	if pkg, ok := w.imports[ip]; ok && pkg.Complete() {
		return pkg, nil
	}
	return gcexportdata.Read(bytes.NewReader(data), w.fset, w.imports, ip)
}

// importer serves the imports of a package of module m under configuration cfg: unsafe, the standard library's
// export data, and held packages' declarations; anything else is an error the type checker records.
func (sm *summarizer) importer(m *heldModule, cfg Config) types.Importer {
	return importerFunc(func(ip string) (*types.Package, error) {
		switch {
		case ip == "unsafe":
			return types.Unsafe, nil
		case sm.p.lang.std.IsStd(ip):
			return sm.importStd(cfg.Platform(), ip)
		}
		hm, why, about, err := sm.resolveHeld(m, ip)
		if err != nil {
			return nil, err
		}
		if hm == nil {
			return nil, fmt.Errorf("%s: %s", why, about)
		}
		lp := sm.load(pkgKey{module: hm.src, version: hm.version, path: ip, config: cfg.String()}, hm, cfg, false)
		if lp.pkg == nil {
			return nil, fmt.Errorf("%s: %s", lp.absent, lp.about)
		}
		return lp.pkg, nil
	})
}

// load loads package k of module m (declarations only, or with its bodies), once per run.
func (sm *summarizer) load(k pkgKey, m *heldModule, cfg Config, bodies bool) *loadedPkg {
	sm.mu.Lock()
	tab := sm.decl
	if bodies {
		tab = sm.full
	}
	lp, ok := tab[k]
	if !ok {
		lp = &loadedPkg{key: k, mod: m, cfg: cfg}
		tab[k] = lp
	}
	sm.mu.Unlock()
	lp.once.Do(func() { sm.check(lp, bodies) })
	return lp
}

// check parses and type-checks lp's package from the held directory under its configuration: the non-test Go files
// whose build constraints the configuration satisfies, of the package name most of them declare. Without bodies every
// function body is stripped and an import of a held package the remaining syntax does not name is left out (its
// package is never loaded). Type errors are not fatal: what they leave untyped is open where a summary meets it.
func (sm *summarizer) check(lp *loadedPkg, bodies bool) {
	m := lp.mod
	rel := strings.TrimPrefix(strings.TrimPrefix(lp.key.path, m.path), "/")
	runDir := libraryRoot(m.src, m.version)
	if rel != "" {
		runDir += "/" + rel
	}
	files, err := sm.sources(m.held, rel, runDir, lp.cfg)
	if err != nil {
		lp.absent, lp.about = model.ReasonInternalFailure, err.Error()
		return
	}
	if len(files) == 0 {
		lp.absent, lp.about = model.ReasonMissingDependency, lp.key.path+": no Go files of the package under "+lp.cfg.String()
		return
	}
	lp.fset = token.NewFileSet()
	var syntax []*ast.File
	cgo := false
	for _, f := range files {
		af, err := parser.ParseFile(lp.fset, f.run, f.data, parser.SkipObjectResolution)
		var list scanner.ErrorList
		switch {
		case errors.As(err, &list):
			for _, e := range list { // the parser recovered: a body holding one is open where a summary reads it
				lp.errs = append(lp.errs, loadError{file: e.Pos.Filename, offset: e.Pos.Offset, msg: e.Msg, syntax: true})
			}
		case err != nil:
			lp.absent, lp.about = model.ReasonParseRecovery, f.run+": "+err.Error()
			return
		}
		if af == nil {
			continue
		}
		for _, im := range af.Imports {
			cgo = cgo || im.Path.Value == `"C"`
		}
		syntax = append(syntax, af)
	}
	if !bodies {
		for _, f := range syntax {
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok {
					fd.Body = nil
				}
			}
		}
		sm.pruneBodyImports(m, syntax)
	}
	conf := types.Config{GoVersion: m.goVersion, Importer: sm.importer(m, lp.cfg), FakeImportC: cgo,
		Sizes: types.SizesFor("gc", lp.cfg.GOARCH), IgnoreFuncBodies: !bodies, Error: func(err error) {
			var te types.Error
			if errors.As(err, &te) {
				p := te.Fset.Position(te.Pos)
				lp.errs = append(lp.errs, loadError{file: p.Filename, offset: p.Offset, msg: te.Msg})
				return
			}
			lp.errs = append(lp.errs, loadError{offset: -1, msg: err.Error()})
		}}
	var info *types.Info
	if bodies {
		info = &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{}, Uses: map[*ast.Ident]types.Object{},
			Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{}, Instances: map[*ast.Ident]types.Instance{}}
	}
	pkg, err := conf.Check(lp.key.path, lp.fset, syntax, info) // every error was recorded by Error: never fatal
	if pkg == nil {
		lp.absent, lp.about = model.ReasonTypeCheckError, lp.key.path+": the package does not type-check"
		if err != nil {
			lp.about += ": " + err.Error()
		}
		return
	}
	lp.pkg, lp.info = pkg, info
	if bodies {
		lp.funcs = map[string]*ast.FuncDecl{}
		for _, f := range syntax {
			for _, d := range f.Decls {
				if fd, ok := d.(*ast.FuncDecl); ok {
					lp.funcs[callableName(fd)] = fd
				}
			}
		}
	}
}
