package golang

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"

	"go/ast"
	"go/token"
	"go/types"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// unitTrans is what translating one resolve unit's owned files needs: the type-checked package and its syntax.
type unitTrans struct {
	p           *plan
	ru          run.Unit // the resolve unit translating (sub-units, limit events)
	u           *unit
	fset        *token.FileSet
	info        *types.Info
	pkg         *types.Package
	syntax      map[string]*ast.File     // by path
	content     map[string][]byte        // file bytes by path
	broken      map[string][]int         // the offsets of the syntax errors by path, in order
	foreign     map[string]string        // per symbol an assembly file of the package defines (·name(SB)), that file's path
	twins       map[*types.TypeName]bool // the struct types whose fields an importer writes by a conversion (findTwins)
	asmNames    map[string]bool          // the names of the package its assembly files use (asmName): a variable among them is written unseen
	generates   bool                     // a file of the package has a generate directive: a name that does not resolve may be code a generator would produce
	localOwner  map[*types.TypeName]string
	library     *lang.Library                       // the unit's library origin; nil for the repository's code
	stripped    map[*ast.FuncDecl]bool              // a library unit's functions, whose bodies are never imported (stripBodies)
	inits       bool                                // the unit's initialisation is translated (never a library unit's)
	typeOrd     map[types.Object]uint32             // the ordinal of a repeated type name or a local constant's (findLocalTypes); 0 otherwise
	names       map[*ast.FuncDecl]string            // each function's callable name, unique in the unit
	ords        map[*ast.FuncDecl]uint32            // its StableKey ordinal (init functions, redeclared names)
	prefix      [][]byte                            // key inputs every fragment of the unit shares
	bodyPrefix  [][]byte                            // key inputs every body shares: prefix without the package's declarations and dependencies' exports (bodyView holds what a body reads of them)
	objDecls    map[types.Object]unitDecl           // the unit's declarations by object (declsByObject; built on first use)
	deeps       *deepState                          // the deep digests of the objects bodies reach (deep; built on first use)
	declResults func() map[token.Pos]spelledType    // resultTypes, built on first use
	declTypes   func() map[types.Object]spelledType // declared type expressions by object (syntaxType; built on first use)
	methods     methodSets                          // what the types bodies name hold of methods (noMethods)
	modules     func(importPath string) string
	bound       map[*ast.File]map[string]string // per file, the unresolved imports' package names: name → import path (bindUnresolvedImports)
	assumed     map[*ast.File]map[string]bool   // per file, the import paths bound by their conventional name, not by elimination (bindUnresolvedImports)
	// repoPkgs are the import paths of the repository's packages among the units the type check loads (repoPackages;
	// built on first use, once: bodies translate concurrently)
	repoPkgsOnce sync.Once
	repoPkgs     map[string]bool
}

// declHash hashes every package-level declaration of the unit, exported or not, with constant values, method sets
// and struct tags: what a function body's translation can depend on in its own package (beside its own source).
// A body edit cannot change it; a changed signature, field, constant value or method anywhere in the package does.
func declHash(pkg *types.Package) string {
	h := sha256.New()
	scope := pkg.Scope()
	for _, name := range scope.Names() {
		h.Write([]byte(objectLine(scope.Lookup(name)) + "\n"))
	}
	return hex.EncodeToString(h.Sum(nil))
}

// fileWork is one owned file of a unit as translate settled it: its ordinal, the rows of its callables (names and
// lines), and the settled sub-units whose sections the unit's parts hold.
type fileWork struct {
	ord     uint32
	path    string
	content []byte
	names   map[uint32]string // callable row → name
	lines   map[uint32]uint32 // callable row → line
	subs    []run.Result      // settled sub-units: the file's declarations first, then its functions
	failed  []run.Result      // sub-units that failed alone (lang.UnitFile.Failed)
}

// translateUnit translates the unit's owned files as sub-units of ru, packs their sections into parts (sub-units
// of the Publish step) and returns the unit's counters and its publication record.
func (p *plan) translateUnit(ctx context.Context, ru run.Unit, i int, src lang.Source, depText string, fset *token.FileSet, syntax []*ast.File,
	info *types.Info, pkg *types.Package, rec *resolveRecord, stripped map[*ast.FuncDecl]bool) (*stats, *store.UnitRecord, error) {
	u := p.units[i]
	t := &unitTrans{p: p, u: u, ru: ru, fset: fset, info: info, pkg: pkg, syntax: map[string]*ast.File{},
		content: map[string][]byte{}, broken: map[string][]int{}, localOwner: map[*types.TypeName]string{}, modules: p.moduleOf(u.module)}
	for _, f := range syntax {
		t.syntax[fset.Position(f.Pos()).Filename] = f
	}
	for _, fi := range u.files {
		b, err := src.Read(p.files[fi].Path)
		if err != nil {
			return nil, nil, &run.ToolError{Err: err}
		}
		t.content[p.files[fi].Path] = b
	}
	for _, e := range rec.Errors {
		if e.Syntax {
			t.broken[e.File] = append(t.broken[e.File], e.Offset)
		}
	}
	symbols, named, err := p.foreignSymbols(u, src)
	if err != nil {
		return nil, nil, err
	}
	t.foreign, t.asmNames = symbols, named
	t.declTypes = sync.OnceValue(t.declaredTypes)
	t.declResults = sync.OnceValue(t.resultTypes)
	for _, f := range syntax {
		for _, g := range f.Comments {
			for _, c := range g.List {
				t.generates = t.generates || strings.HasPrefix(c.Text, "//go:generate ")
			}
		}
	}
	t.stripped, t.inits = stripped, true
	if m := u.module; m != nil && m.Library != nil {
		t.library, t.inits = m.Library, false // a held library's initialisation is never translated
	}
	t.nameCallables()
	t.findLocalTypes()
	t.findTwins()
	t.bindUnresolvedImports()
	// A key is the language's version with a digest of the inputs; the fragments store the inputs' digest alone
	// (model.Callables.CacheKey), so a fragment holds no code version and a change of this package's code that
	// translates to the same facts stores the same bytes.
	v := p.lang.Version()
	common := [][]byte{capacity.KeyOf(translateLimits...), []byte(p.lang.std.Header.Digest),
		[]byte(u.config.String()), []byte(variantNames[u.variant]), []byte(u.pkgID)}
	common = append(common, []byte(fmt.Sprintf("generates %v", t.generates)), []byte(fmt.Sprintf("application %v", t.p.apps[u.module])))
	for _, name := range sortedPaths(symbols) {
		common = append(common, []byte("foreign "+name+" "+symbols[name]))
	}
	for _, name := range slices.Sorted(maps.Keys(named)) {
		common = append(common, []byte("foreign name "+name))
	}
	if l := t.library; l != nil {
		common = append(common, []byte("library "+l.Ecosystem+" "+l.Module+" "+l.Version+" "+l.Hash))
	}
	for _, im := range rec.Imports {
		// Detail names a stub import's module version and blob hash: its declarations shape the bodies.
		common = append(common, []byte(im.Path+" "+im.Kind+" "+im.Unit+" "+im.Detail))
	}
	for _, r := range u.imports {
		if r.Kind == importUnit && len(p.units[r.Unit].files) > 0 {
			// a callee's origin reads its unit's class (vendored or the repository's)
			common = append(common, []byte(fmt.Sprintf("origin %s %v", r.Path, p.files[p.units[r.Unit].files[0]].Class)))
		}
	}
	for _, path := range sortedPaths(u.pkgIDs) {
		common = append(common, []byte("package "+u.pkgIDs[path]))
	}
	t.bodyPrefix = append(append([][]byte(nil), common...), []byte("body view"))
	t.prefix = append(append(common, []byte(declHash(pkg))), []byte(depText))
	total := newStats()
	var declKeys [][]byte
	var files []*fileWork
	var subs []subWork
	for _, fi := range u.owned {
		f := p.files[fi]
		syn := t.syntax[f.Path]
		if syn == nil {
			continue
		}
		ord, err := lang.Offset32(len(files))
		if err != nil {
			return nil, nil, err
		}
		fw := &fileWork{ord: ord, path: f.Path, content: t.content[f.Path], names: map[uint32]string{}, lines: map[uint32]uint32{}}
		files = append(files, fw)
		fileIn := run.KeyOf(append(append([][]byte(nil), t.prefix...), []byte("decl"), []byte(f.Path), f.Content[:], []byte(f.Class.String()))...)
		fileKey := run.KeyOf(v[:], fileIn[:])
		declKeys = append(declKeys, fileKey[:])
		bodyInputs := map[string][32]byte{"init:" + t.fileBase(syn): fileIn}
		bodies := t.fileCallables(syn, fw)
		shapes := make(map[*ast.FuncDecl]*bodyShape, len(bodies))
		imports, version := []byte(t.importText(syn)), []byte(t.fileVersion(syn))
		for _, bu := range bodies {
			src := t.content[f.Path][t.offset(bu.fd.Pos()):t.offset(t.end(bu.fd))]
			parts := append(append([][]byte(nil), t.bodyPrefix...), []byte("body"), src, imports, version, []byte(fmt.Sprintf("row %d", bu.row)))
			in := run.KeyOf(append(parts, bu.view...)...)
			bu.key, bodyInputs[bu.name] = run.KeyOf(v[:], in[:]), in
			bu.view = nil // the key holds it: the whole unit's work is listed before it runs
			shapes[bu.fd] = bu.shape
		}
		subs = append(subs, subWork{fw: fw, key: fileKey,
			id:   run.UnitID{Step: model.StageTranslate, Kind: run.UnitFile, Name: f.Path + " [" + u.config.String() + "]"},
			work: func() ([]byte, error) { return t.translateFile(fi, syn, bodyInputs, shapes) }})
		for _, bu := range bodies {
			subs = append(subs, subWork{fw: fw, body: bu, key: bu.key,
				id:   run.UnitID{Step: model.StageTranslate, Kind: run.UnitFunction, Name: u.label() + "." + bu.name + " [" + u.config.String() + "]"},
				work: func() ([]byte, error) { return t.translateFunc(bu.fd, bu.shape, syn, bu.name, bu.row) }})
		}
	}
	if err := t.settleAll(ctx, subs, total); err != nil {
		return nil, nil, err
	}
	if err := t.checkKeys(files); err != nil {
		return nil, nil, err
	}
	key := run.KeyOf(append(append(append([][]byte{v[:]}, t.prefix...), []byte("unit")), declKeys...)...)
	id := run.UnitID{Step: model.StageTranslate, Kind: run.UnitBuildUnit, Name: u.label() + " [" + u.config.String() + "]"}
	unitRes, err := ru.Sub(id, key, func() ([]byte, error) { return t.translateUnitFragment() })
	if err != nil {
		return nil, nil, err
	}
	if unitRes.State == run.StateFailed {
		total.Calls[lang.TranslateFailures]++
	} else if t.owns(p.explain) {
		if err := p.explain.captureUnit(unitRes.Output); err != nil {
			return nil, nil, err
		}
	}
	record, err := t.publishRecord(files, unitRes, total, rec.ExportData)
	if err != nil {
		return nil, nil, err
	}
	if rec.Surface, err = t.surface(); err != nil {
		return nil, nil, err
	}
	return total, record, nil
}

// subWork is one sub-unit of the unit to settle: a file's declarations (body nil) or one of its functions.
type subWork struct {
	fw   *fileWork
	body *bodyWork
	id   run.UnitID
	key  run.Key
	work func() ([]byte, error)
}

// settleAll runs the unit's sub-units side by side and settles them in the order of subs: each file's declarations,
// then its functions. A sub-unit reads the checked package and what the unit found of it before any ran, and writes
// its own output alone, so the unit is the same at every width. They run at the run's width, since a package may be
// all that is left to do, and hold no memory of the step's budget beside the unit's: it was admitted with the syntax
// they read, and what a function takes is small beside it.
func (t *unitTrans) settleAll(ctx context.Context, subs []subWork, total *stats) error {
	units := make([]capacity.Unit, len(subs))
	for i, sw := range subs {
		units[i] = capacity.Unit{Name: sw.id.Name}
	}
	return capacity.Ordered(ctx, t.p.lim, capacity.ResolveMemory, "functions of "+t.u.label(), units, nil,
		func(ctx context.Context, i int) (run.Result, error) {
			if err := ctx.Err(); err != nil {
				return run.Result{}, err
			}
			return t.ru.Sub(subs[i].id, subs[i].key, subs[i].work)
		},
		func(i int, res run.Result) error {
			sw := subs[i]
			bu := sw.body
			if bu == nil {
				return t.settle(sw.fw, res, total, nil)
			}
			// The MaxOpsPerCallable fuse: the sub-unit failed alone and the fragment holds Absent bodies.
			res, err := total.SettleFused(res, func() ([]byte, error) { return t.absentFunc(bu.fd, bu.shape, bu.name, bu.row) })
			if err != nil {
				return err
			}
			header := fmt.Sprintf("callable %s.%s  [%s]  file %s:%d  body key %s…  (%s)", t.u.label(), bu.name,
				t.u.config.String(), sw.fw.path, sw.fw.lines[bu.row], res.Key.String()[:12], strings.ToLower(res.State.String()))
			return t.settle(sw.fw, res, total, map[uint32]string{bu.row: header})
		})
}

// checkKeys refuses the unit when two of its declarations share a stable key (translate.CheckDeclKeys). A name the
// code declares twice (a type error) gets no second declaration from the type checker, and a function declared
// twice takes an ordinal (nameCallables), so a shared key is a defect of the key construction: an internal failure.
func (t *unitTrans) checkKeys(files []*fileWork) error {
	frags := make([]*model.FileFragment, 0, len(files))
	paths := make([]string, 0, len(files))
	for _, fw := range files {
		// The file's declarations are its first settled sub-unit, unless that one failed alone (then its bodies'
		// sub-units come first, and the file has no declarations to compare).
		if len(fw.subs) == 0 {
			continue
		}
		b, err := store.Parse(fw.subs[0].Output)
		if err != nil {
			return fmt.Errorf("%s: %w", fw.path, err)
		}
		i, ok := b.First(store.SecFile)
		if !ok {
			continue
		}
		var f model.FileFragment
		if err := b.View(i, store.SecFile, &f); err != nil {
			return fmt.Errorf("%s: %w", fw.path, err)
		}
		frags, paths = append(frags, &f), append(paths, fw.path)
	}
	if err := translate.CheckDeclKeys(frags, paths); err != nil {
		return run.Fail(run.ClassInternal, model.ReasonInternalFailure, "%s: %v", t.u.importPath, err)
	}
	return nil
}

// bodyWork is one function of a file to translate as a sub-unit.
type bodyWork struct {
	fd    *ast.FuncDecl
	name  string
	row   uint32     // its row of the file's Callables table; its closures follow
	view  [][]byte   // its body view (bodyView), part of its key
	shape *bodyShape // its closures' ordinals and nesting depths, found by the view's walk
	key   run.Key
}

// fileCallables numbers a file's callables as translateFile adds them to its Callables table: each function with
// a body, then its closures in source order; then the file init scope and its closures. Each function's view and
// shape come from one walk of it (bodyView), which also numbers its closures.
func (t *unitTrans) fileCallables(f *ast.File, fw *fileWork) []*bodyWork {
	var out []*bodyWork
	row := uint32(0)
	line := func(n ast.Node) uint32 { return uint32(t.fset.Position(n.Pos()).Line) }
	closures := func(top string, ords map[ast.Node]uint32) {
		for n, k := range ords {
			fw.names[row+k], fw.lines[row+k] = closureName(top, k), line(n)
		}
		row += uint32(len(ords)) + 1
	}
	var vars []ast.Node
	for _, d := range f.Decls {
		switch x := d.(type) {
		case *ast.FuncDecl:
			if x.Body == nil {
				continue
			}
			name := t.names[x]
			view, shape := t.bodyView(x)
			out = append(out, &bodyWork{fd: x, name: name, row: row, view: view, shape: shape})
			fw.names[row], fw.lines[row] = name, line(x)
			closures(name, shape.ords)
		case *ast.GenDecl:
			if x.Tok == token.VAR {
				for _, sp := range x.Specs {
					vars = append(vars, sp)
				}
			}
		}
	}
	if len(vars) > 0 && t.inits {
		base := t.fileBase(f)
		fw.names[row], fw.lines[row] = "init:"+base, line(vars[0])
		closures(base, t.closureOrdinals(vars...))
	}
	return out
}

// settle adds a settled sub-unit to its file's work: its counters to the unit's, its bodies to the explain target.
// A failed sub-unit counts as one failure and contributes no sections.
func (t *unitTrans) settle(fw *fileWork, res run.Result, total *stats, headers map[uint32]string) error {
	if res.State == run.StateFailed {
		total.Calls[lang.TranslateFailures]++
		fw.failed = append(fw.failed, res)
		return nil
	}
	st, err := fragmentStats(res.Output)
	if err != nil {
		return err
	}
	total.add(st)
	fw.subs = append(fw.subs, res)
	if t.p.explain == nil || t.p.explain.file != fw.path {
		return nil
	}
	return t.p.explain.capture(res.Output, fw.names, headers)
}

// translateUnitFragment records the unit's initialisation order: every package-level variable in the type
// checker's initialisation order, then the init functions file by file.
func (t *unitTrans) translateUnitFragment() ([]byte, error) {
	un := translate.NewUnit(ID, t.u.pkgID, t.pkg.Name())
	for _, in := range t.info.InitOrder {
		for _, v := range in.Lhs {
			if v.Name() != "_" {
				un.Step(model.InitVariable, t.objSym(v))
			}
		}
	}
	for _, fi := range t.u.files {
		syn := t.syntax[t.p.files[fi].Path]
		if syn == nil {
			continue
		}
		n := uint32(0)
		for _, d := range syn.Decls {
			if fd, ok := d.(*ast.FuncDecl); ok && fd.Recv == nil && fd.Name.Name == "init" && fd.Body != nil {
				n++
				un.Step(model.InitFunction, translate.SymSpec{Kind: model.SymFunction, Pkg: t.u.pkgID, Name: "init",
					Recv: t.fileBase(syn), Ord: n})
			}
		}
	}
	if err := t.layouts(un); err != nil {
		return nil, err
	}
	frag, err := un.Finish()
	if err != nil {
		return nil, err
	}
	return t.fragmentBlob(newStats(), func(b *store.Builder) error { return b.Add(store.SecUnit, 0, 0, frag) })
}
