package golang

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"go/types"
	"go/version"
	"strings"
	"unicode"

	"golang.org/x/tools/go/gcexportdata"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// resolveLimits are the limits a resolve unit reads: its own (the build-constraint search fuse) and, as the unit
// translates its package and packs its parts, translate's.
var resolveLimits = append([]capacity.LimitID{capacity.ConstraintWork}, translateLimits...)

// translateLimits are the limits translation reads: the op budget of a body and the part bound.
var translateLimits = []capacity.LimitID{capacity.MaxOpsPerCallable, capacity.PartBytes}

// key is the input key of resolve unit i: every input that can change its output.
func (p *plan) key(i int, deps []run.Result) (run.Key, error) {
	u := p.units[i]
	v := p.lang.Version()
	cv := capacity.KeyOf(resolveLimits...)
	// The output is a store blob read by its layout's names whatever layout wrote it (store.UseNames): no stored
	// version is part of the key, so a model or store change alone re-runs nothing.
	parts := [][]byte{v[:], cv, []byte(p.lang.std.Header.Digest),
		[]byte(u.config.String()), []byte(variantNames[u.variant]),
		[]byte(u.pkgID), []byte(fmt.Sprint(u.context))}
	// the identity of every shared package the unit's code can name: a unit is redone when a package it names
	// starts or stops being declared by a second directory
	for _, path := range sortedPaths(u.pkgIDs) {
		parts = append(parts, []byte("package "+u.pkgIDs[path]))
	}
	if m := u.module; m != nil {
		parts = append(parts, []byte(m.Path), []byte(m.GoVersion), []byte(fmt.Sprint(m.Vendor)), []byte(m.Err))
		if m.Workspace != nil && m.Workspace.Err != "" {
			parts = append(parts, []byte("go.work error "+m.Workspace.Err))
		}
	}
	for _, f := range u.files {
		parts = append(parts, []byte(p.files[f].Path), p.files[f].Content[:])
	}
	for _, f := range u.owned {
		parts = append(parts, []byte("owned "+p.files[f].Path))
	}
	for _, ip := range sortedPaths(u.pruned) {
		parts = append(parts, []byte("pruned "+ip))
	}
	if u.keep != nil {
		parts = append(parts, []byte("keeps "+strings.Join(sortedPaths(u.keep), " ")))
	}
	if m := u.module; m != nil && m.Library != nil {
		l := m.Library
		parts = append(parts, []byte("library "+l.Ecosystem+" "+l.Module+" "+l.Version+" "+l.Hash))
	}
	for _, f := range u.owned { // a generated file's input: its path, and whether it is in the checkout
		if g := p.generatedFrom(f); g.ok {
			parts = append(parts, []byte(fmt.Sprintf("generated %s from %s %d %v", p.files[f].Path, g.path, g.basis, g.present)))
		}
	}
	for _, f := range p.foreignFiles(u) { // the assembly files scanned for the symbols they define
		parts = append(parts, []byte("foreign "+p.files[f].Path), p.files[f].Content[:])
	}
	for _, o := range u.facts {
		id := p.units[o].identity()
		parts = append(parts, []byte("facts "+strings.Join(id[:], "\x00")))
	}
	pos := depPositions(u)
	for _, r := range u.imports {
		parts = append(parts, []byte(fmt.Sprintf("%s %d %d %d %d %s", r.Path, r.Kind, r.Basis, r.Compl, r.Reason, r.Detail)))
		if x, ok := p.external(u, r); ok {
			parts = append(parts, []byte(fmt.Sprintf("external %+v", x)))
		}
		if r.Kind == importUnit {
			d := deps[pos[r.Unit]]
			if d.State == run.StateFailed {
				parts = append(parts, []byte("failed "+d.Err.Class.String()+" "+d.Err.Reason.String()))
				continue
			}
			rec, err := decodeRecord(d.Output)
			if err != nil {
				return run.Key{}, err
			}
			parts = append(parts, []byte(rec.ExportHash))
		}
	}
	return run.KeyOf(parts...), nil
}

// depHashes lists the export hashes of the unit's resolved dependencies: every translated fragment's key holds
// them (a dependency's changed declarations change what this unit's code means).
func depHashes(u *unit, deps []run.Result) (string, error) {
	var b strings.Builder
	pos := depPositions(u)
	for _, r := range u.imports {
		if r.Kind != importUnit {
			continue
		}
		d := deps[pos[r.Unit]]
		if d.State == run.StateFailed {
			b.WriteString(r.Path + " failed\n")
			continue
		}
		rec, err := decodeRecord(d.Output)
		if err != nil {
			return "", err
		}
		b.WriteString(r.Path + "@" + rec.ExportHash + "\n")
	}
	return b.String(), nil
}

func depPositions(u *unit) map[int]int {
	pos := make(map[int]int, len(u.deps))
	for j, d := range u.deps {
		pos[d] = j
	}
	return pos
}

// noDirectiveVersion is the language version of a module whose go.mod has no go directive (the go
// command's own default for such a module).
const noDirectiveVersion = "go1.16"

// goVersion is the language version a unit is checked at: its module's go directive (go1.16 when the go.mod has
// none), capped at the toolchain.
func (p *plan) goVersion(u *unit) string {
	tool := p.lang.env().goVersion
	switch {
	case u.module == nil:
		return tool
	case u.module.GoVersion == "":
		return noDirectiveVersion
	case version.Compare(u.module.GoVersion, tool) > 0:
		return tool
	}
	return u.module.GoVersion
}

// check type-checks resolve unit i from the checkout's source, importing its dependencies from their export data
// and the standard library from the embedded artifact. Errors are recorded, never fatal; nothing else is held.
func (p *plan) check(ctx context.Context, ru run.Unit, i int, src lang.Source, deps []run.Result) ([]byte, error) {
	u := p.units[i]
	if u.module != nil && u.module.Err != "" {
		return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "go.mod of %s does not parse: %s", u.module.Dir, u.module.Err)
	}
	if u.module != nil && u.module.Workspace != nil && u.module.Workspace.Err != "" {
		w := u.module.Workspace
		return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "go.work %s does not parse: %s", w.File, w.Err)
	}
	rec := &resolveRecord{ImportPath: u.importPath, Dir: u.dir, Variant: variantNames[u.variant],
		Config: u.config.String(), Context: u.context, GoVersion: p.goVersion(u)}
	phase := ru.Profile().Phase // its phases
	end := phase("parse")
	fset := token.NewFileSet()
	var syntax []*ast.File
	for _, f := range u.files {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		path := p.files[f].Path
		rec.Files = append(rec.Files, path)
		b, err := src.Read(path)
		if err != nil {
			return nil, run.Fail(run.ClassTransient, model.ReasonInternalFailure, "%v", err)
		}
		file, err := parser.ParseFile(fset, path, b, parser.SkipObjectResolution|parser.ParseComments)
		var list scanner.ErrorList
		if errors.As(err, &list) {
			for _, e := range list {
				rec.Errors = append(rec.Errors, typeError{File: path, Offset: e.Pos.Offset, Syntax: true, Message: e.Msg})
			}
		} else if err != nil {
			return nil, fmt.Errorf("parsing %s: %w", path, err)
		}
		if file != nil {
			syntax = append(syntax, file)
		}
	}
	for _, f := range u.owned {
		rec.Owned = append(rec.Owned, p.files[f].Path)
	}
	for _, path := range u.pkgClash {
		rec.Errors = append(rec.Errors, typeError{Message: fmt.Sprintf(
			"package %s is loaded from two directories by the unit's imports: its declarations are named as those of %s",
			path, strings.TrimPrefix(u.packageID(path), path+"\x00"))})
	}
	end()
	end = phase("type check")
	narrowDecls(u, syntax)
	stripped := p.stripBodies(u, syntax)
	expected := 0 // the type errors a library unit's stripped bodies and dropped declarations explain (strippedError)
	pruneImports(u, syntax)
	imp := p.importer(u, rec, deps, fset)
	conf := types.Config{GoVersion: rec.GoVersion, Importer: imp, FakeImportC: u.cgo,
		Sizes: types.SizesFor("gc", u.config.GOARCH),
		Error: func(err error) {
			var te types.Error
			if errors.As(err, &te) {
				if strippedError(te, stripped, u.keep != nil) {
					expected++
					return // the slice explains it: the import's uses, or the body, are not imported
				}
				rec.Errors = append(rec.Errors, typeError{File: te.Fset.Position(te.Pos).Filename,
					Offset: te.Fset.Position(te.Pos).Offset, Soft: te.Soft, Message: te.Msg})
				return
			}
			rec.Errors = append(rec.Errors, typeError{Message: err.Error()})
		}}
	info := &types.Info{Types: map[ast.Expr]types.TypeAndValue{}, Defs: map[*ast.Ident]types.Object{},
		Uses: map[*ast.Ident]types.Object{}, Implicits: map[ast.Node]types.Object{}, Selections: map[*ast.SelectorExpr]*types.Selection{},
		Instances: map[*ast.Ident]types.Instance{}, FileVersions: map[*ast.File]string{}}
	pkg, checkErr := conf.Check(u.importPath, fset, syntax, info)
	if checkErr != nil && len(rec.Errors) == 0 && expected == 0 {
		rec.Errors = append(rec.Errors, typeError{Message: checkErr.Error()})
	}
	end()
	end = phase("export data")
	if pkg != nil && (u.module == nil || u.module.Library == nil) {
		rec.Library = p.libraryDemand(u, info)
	}
	if pkg != nil {
		rec.Package = pkg.Name()
		var buf bytes.Buffer
		if err := gcexportdata.Write(&buf, token.NewFileSet(), pkg); err != nil {
			return nil, fmt.Errorf("writing export data of %s: %w", u.importPath, err)
		}
		rec.ExportData = buf.Bytes()
	}
	sum := sha256.Sum256(rec.ExportData)
	rec.ExportHash = hex.EncodeToString(sum[:])
	end()
	end = phase("translate")
	var pub *store.UnitRecord
	if pkg != nil {
		depText, err := depHashes(u, deps)
		if err != nil {
			return nil, err
		}
		st, r, err := p.translateUnit(ctx, ru, i, src, depText, fset, syntax, info, pkg, rec, stripped)
		if err != nil {
			return nil, err
		}
		rec.Translate, pub = st, r
	}
	end()
	defer phase("store")()
	return p.typesBlob(rec, pub)
}

// typesBlob is a resolve unit's output: its record, its translation counters and its publication record.
func (p *plan) typesBlob(rec *resolveRecord, pub *store.UnitRecord) ([]byte, error) {
	t, err := encodeTypes(rec)
	if err != nil {
		return nil, err
	}
	b := store.NewBuilder(store.KindTypes, p.lang.stamps())
	if err := b.Add(secTypes, 0, 0, t); err != nil {
		return nil, fmt.Errorf("encoding resolve record: %w", err)
	}
	if rec.Translate != nil {
		if err := b.Add(secStats, 0, 0, encodeStats(rec.Translate)); err != nil {
			return nil, err
		}
	}
	if pub != nil {
		if err := b.Add(store.SecPublish, 0, 0, pub); err != nil {
			return nil, err
		}
	}
	if rec.Surface != nil {
		if err := b.Add(store.SecLink, 0, 0, rec.Surface); err != nil {
			return nil, err
		}
	}
	return b.Bytes()
}

type importerFunc func(path string) (*types.Package, error)

func (f importerFunc) Import(path string) (*types.Package, error) { return f(path) }

// importer serves a unit's imports: the standard library for its platform, each dependency's export data, and an
// error (recorded once by the type checker) for anything unresolved.
func (p *plan) importer(u *unit, rec *resolveRecord, deps []run.Result, fset *token.FileSet) types.Importer {
	byPath := map[string]importRes{}
	pos := depPositions(u)
	platform := u.config.Platform()
	rec.CgoStd = u.config.Cgo
	rec.NoStd = !p.lang.std.Has(platform)
	for _, r := range u.imports {
		byPath[r.Path] = r
		ir := importRecord{Path: r.Path, Kind: importKindNames[r.Kind], Detail: r.Detail}
		if r.Basis != model.BasisInvalid {
			ir.Basis, ir.Compl = r.Basis.String(), r.Compl.String()
		}
		if r.Kind == importUnresolved || r.Kind == importCgo || r.Reason.Valid() {
			ir.Reason = r.Reason.String()
		}
		if r.Kind == importUnit {
			ir.Unit = unitName(p.units[r.Unit])
		}
		rec.Imports = append(rec.Imports, ir)
	}
	imports := map[string]*types.Package{}
	read := func(path string, data []byte) (*types.Package, error) { return readExport(fset, imports, path, data) }
	return importerFunc(func(path string) (*types.Package, error) {
		if path == "unsafe" {
			return types.Unsafe, nil
		}
		r, ok := byPath[path]
		if !ok {
			return nil, fmt.Errorf("import %q is not among the unit's resolved imports", path)
		}
		switch r.Kind {
		case importStd:
			data, ok := p.lang.std.Lookup(platform, path)
			if !ok {
				return nil, fmt.Errorf("the standard-library artifact holds no %s for %s", path, platform)
			}
			return read(path, data)
		case importUnit:
			d := deps[pos[r.Unit]]
			if d.State == run.StateFailed {
				return nil, fmt.Errorf("dependency %s failed: %s", unitName(p.units[r.Unit]), d.Err.Message)
			}
			dr, err := decodeRecord(d.Output)
			if err != nil {
				return nil, err
			}
			if len(dr.ExportData) == 0 {
				return nil, fmt.Errorf("dependency %s has no export data", dr.ImportPath)
			}
			return read(path, dr.ExportData)
		case importStub:
			return read(path, r.Stub)
		case importCgo, importUnsafe, importUnresolved:
		}
		return nil, fmt.Errorf("%s: %s", r.Reason, r.Detail)
	})
}

// readExport reads one package's export data into imports (shared by every import of one check), unless a complete
// package is already there.
func readExport(fset *token.FileSet, imports map[string]*types.Package, path string, data []byte) (*types.Package, error) {
	if pkg, ok := imports[path]; ok && pkg.Complete() {
		return pkg, nil
	}
	return gcexportdata.Read(bytes.NewReader(data), fset, imports, path)
}

// assumedName is the package name an import path conventionally has when nothing provides its source: the last
// element, past a /vN major-version suffix, without a go- prefix, up to the first character that cannot be in an
// identifier (the convention goimports applies). The type checker names a package it cannot import by its last
// element only, so `chi.F` of "github.com/go-chi/chi/v5" is an undeclared name to it; translation resolves such a
// name to the import it conventionally binds.
func assumedName(path string) string {
	parts := strings.Split(path, "/")
	base := parts[len(parts)-1]
	if len(parts) > 1 && len(base) > 1 && base[0] == 'v' && strings.Trim(base[1:], "0123456789") == "" {
		base = parts[len(parts)-2]
	}
	base = strings.TrimPrefix(base, "go-")
	if i := strings.IndexFunc(base, func(r rune) bool { return r != '_' && !unicode.IsLetter(r) && !unicode.IsDigit(r) }); i >= 0 {
		base = base[:i]
	}
	return base
}
