package golang

import (
	"errors"
	"go/ast"
	"go/parser"
	"go/scanner"
	"go/token"
	"slices"
	"strconv"
	"strings"
)

// Lazy imports of a held library's units: every body is stripped and only the declarations the
// repository's code needs are kept (library_needs.go), so an import of another held library package is loaded only
// when what remains of the importing file refers to it — the signatures, types, constants, variables and
// initialisers of its kept declarations. An import used only inside bodies or by declarations that are not kept, and
// a blank import (its package's initialisation is never imported), is never resolved and is removed from the file
// before the type check, so the package it names is never planned, parsed or checked. The rule is a condition on the
// remaining syntax, never a depth. Imports of the standard library and of packages that are not held are resolved as
// before.

// libDecl is one piece of a file's declarations as narrowing keeps or leaves it (declPieces), with what its syntax
// names: every identifier, and per identifier used as the X of a selector X.Sel the names selected. A library
// file's piece is read outside function bodies; a repository file is one piece, read whole.
type libDecl struct {
	names  []string // the package-level names it declares; none for a method
	recv   string   // a method's receiver type name
	alias  string   // the name a type alias stands for, when that is a plain (or instantiated) name
	idents map[string]bool
	quals  map[string]map[string]bool
}

// fileUses are a file's declaration pieces and the names its import specs give each import path.
type fileUses struct {
	decls []*libDecl
	named map[string][]string // import path → per import spec of it, its name: "_", ".", a name, or "" for none
}

// declPiece is one piece of a file's declarations narrowing keeps or drops whole: a function or method; a constant
// declaration (iota and the implicit repetition of an expression number its specs: one never stands without the
// others); each variable spec; each type spec.
type declPiece struct {
	decl  ast.Decl
	spec  ast.Spec // the spec of decl the piece is; nil: the whole declaration
	names []string
	recv  string
}

// declPieces are f's declaration pieces, in source order (imports are no piece).
func declPieces(f *ast.File) []declPiece {
	var out []declPiece
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			pc := declPiece{decl: d}
			if d.Recv != nil && len(d.Recv.List) > 0 {
				pc.recv = baseName(d.Recv.List[0].Type)
			} else {
				pc.names = []string{d.Name.Name}
			}
			out = append(out, pc)
		case *ast.GenDecl:
			if d.Tok == token.IMPORT {
				continue
			}
			whole := declPiece{decl: d}
			for _, s := range d.Specs {
				pc := declPiece{decl: d, spec: s}
				switch s := s.(type) {
				case *ast.TypeSpec:
					pc.names = []string{s.Name.Name}
				case *ast.ValueSpec:
					for _, n := range s.Names {
						pc.names = append(pc.names, n.Name)
					}
				}
				if d.Tok == token.CONST {
					whole.names = append(whole.names, pc.names...)
					continue
				}
				out = append(out, pc)
			}
			if d.Tok == token.CONST {
				out = append(out, whole)
			}
		}
	}
	return out
}

// kept reports whether the piece is kept under keep, the names of a unit's kept declarations: a method with its
// receiver's type, any other piece with a name it declares.
func (pc declPiece) kept(keep map[string]bool) bool {
	if pc.recv != "" {
		return keep[pc.recv]
	}
	for _, n := range pc.names {
		if keep[n] {
			return true
		}
	}
	return false
}

// baseName is the type name a receiver or alias target expression names: past parentheses, a pointer and type
// arguments; "" when it names none in its own package.
func baseName(e ast.Expr) string {
	for {
		switch x := e.(type) {
		case *ast.ParenExpr:
			e = x.X
		case *ast.StarExpr:
			e = x.X
		case *ast.IndexExpr:
			e = x.X
		case *ast.IndexListExpr:
			e = x.X
		case *ast.Ident:
			return x.Name
		default:
			return ""
		}
	}
}

// usesOf reads file fi's syntax (cached): a library file's declaration pieces outside its bodies, a repository
// file as one piece.
func (p *plan) usesOf(fi int, library bool) (*fileUses, error) {
	if u, ok := p.libUses[fi]; ok {
		return u, nil
	}
	data, err := p.src.Read(p.files[fi].Path)
	if err != nil {
		return nil, err
	}
	u := &fileUses{named: map[string][]string{}}
	f, err := parser.ParseFile(token.NewFileSet(), p.files[fi].Path, data, parser.SkipObjectResolution)
	if list := (scanner.ErrorList{}); err != nil && !errors.As(err, &list) {
		return nil, err
	}
	p.libUses[fi] = u
	if f == nil { // syntax errors the parser did not recover from: the type check reads nothing of the file either
		return u, nil
	}
	for _, im := range f.Imports {
		if path, err := strconv.Unquote(im.Path.Value); err == nil {
			name := ""
			if im.Name != nil {
				name = im.Name.Name
			}
			u.named[path] = append(u.named[path], name)
		}
	}
	if !library {
		d := newLibDecl(nil, "")
		d.read(f)
		u.decls = []*libDecl{d}
		return u, nil
	}
	for _, pc := range declPieces(f) {
		d := newLibDecl(pc.names, pc.recv)
		switch {
		case pc.spec != nil:
			d.read(pc.spec)
			if ts, ok := pc.spec.(*ast.TypeSpec); ok && ts.Assign.IsValid() {
				d.alias = baseName(ts.Type)
			}
		default:
			if fd, ok := pc.decl.(*ast.FuncDecl); ok {
				if fd.Recv != nil {
					d.read(fd.Recv)
				}
				d.read(fd.Type) // every body is stripped (stripBodies): what only a body names is never needed
			} else {
				d.read(pc.decl)
			}
		}
		u.decls = append(u.decls, d)
	}
	return u, nil
}

func newLibDecl(names []string, recv string) *libDecl {
	return &libDecl{names: names, recv: recv, idents: map[string]bool{}, quals: map[string]map[string]bool{}}
}

// read adds the identifiers and qualified names of n.
func (d *libDecl) read(n ast.Node) {
	ast.Inspect(n, func(n ast.Node) bool {
		switch x := n.(type) {
		case *ast.Ident:
			d.idents[x.Name] = true
		case *ast.SelectorExpr:
			if q, ok := x.X.(*ast.Ident); ok {
				if d.quals[q.Name] == nil {
					d.quals[q.Name] = map[string]bool{}
				}
				d.quals[q.Name][x.Sel.Name] = true
			}
		}
		return true
	})
}

// importNeeds are the names of the package of import path ip that pieces decls of a file with uses need: what they
// select from each name the file imports it under (its explicit name, else any of names, the package names the
// package's files declare); every identifier they hold for a dot import; none for a blank import. used reports
// whether they refer to the package at all.
func importNeeds(uses *fileUses, decls []*libDecl, ip string, names map[string]bool) (needs map[string]bool, used bool) {
	needs = map[string]bool{}
	for _, x := range uses.named[ip] {
		local := map[string]bool{x: true}
		switch x {
		case "_":
			continue
		case ".":
			for _, d := range decls {
				for id := range d.idents {
					needs[id] = true
				}
			}
			used = used || len(decls) > 0
			continue
		case "":
			local = names
		}
		for _, d := range decls {
			for n := range local {
				if sels, ok := d.quals[n]; ok {
					used = true
					for s := range sels {
						needs[s] = true
					}
				}
			}
		}
	}
	return needs, used
}

// packageNames are the package clause names of the non-test Go files of directory dir (one, but for a directory
// whose files disagree).
func (p *plan) packageNames(dir string) map[string]bool {
	names := map[string]bool{}
	for _, f := range p.byDir[dir] {
		if n := p.headers[f].Package; n != "" && !isTestFile(p.files[f].Path) {
			names[n] = true
		}
	}
	return names
}

// imports reports whether file fi imports ip.
func (p *plan) imports(fi int, ip string) bool {
	for _, im := range p.headers[fi].Imports {
		if im == ip {
			return true
		}
	}
	return false
}

// libraryImportUnused reports whether library unit un's import ip is not used by its kept declarations nd: ip
// resolves to a held library package no kept declaration of a file of un importing it refers to. An import of a
// package that is not held, and of a package whose name is not known, is kept; so are, for a unit declared whole,
// a blank and a dot import.
func (p *plan) libraryImportUnused(un *unit, nd *unitNeeds, ip string) bool {
	lm, dir, ok := p.libraryDirOf(un, ip)
	if !ok {
		return false
	}
	if err := p.loadLibraryDir(lm, dir); err != nil {
		p.fail(err)
		return false
	}
	names := p.packageNames(dir)
	delete(names, "main")
	if len(names) == 0 {
		return false
	}
	for _, fi := range un.files {
		if !p.imports(fi, ip) {
			continue
		}
		uses, err := p.usesOf(fi, true)
		if err != nil {
			p.fail(err)
			return false
		}
		if nd.whole && (slices.Contains(uses.named[ip], "_") || slices.Contains(uses.named[ip], ".")) {
			return false
		}
		if _, used := importNeeds(uses, nd.kept[fi], ip, names); used {
			return false
		}
	}
	return true
}

// libraryDirOf is the held library module and run directory of import ip of library unit un; false when ip is a
// standard-library package (its declarations are the artifact's, never pruned) or no held module provides it.
func (p *plan) libraryDirOf(un *unit, ip string) (*module, string, bool) {
	if p.lang.std.IsStd(ip) {
		return nil, "", false
	}
	importer, mod, ver := p.providing(un, ip)
	if mod == "" {
		return nil, "", false
	}
	sel := importer.selects(mod, ver)
	if sel.Dir != "" || len(sel.Conflict) > 0 {
		return nil, "", false
	}
	lm, err := p.libModule(importer, sel)
	if err != nil || lm == nil {
		return nil, "", false
	}
	return lm, lm.Dir + strings.TrimPrefix(ip, mod), true
}

// pruneImports removes from a library unit's files, before its type check, the import specs the plan left unresolved
// as unused (unit.pruned), and an import declaration that held no other: their package is never loaded.
func pruneImports(u *unit, files []*ast.File) {
	if len(u.pruned) == 0 {
		return
	}
	for _, f := range files {
		var kept []*ast.ImportSpec
		for _, im := range f.Imports {
			if path, err := strconv.Unquote(im.Path.Value); err == nil && u.pruned[path] {
				continue
			}
			kept = append(kept, im)
		}
		f.Imports = kept
		decls := f.Decls[:0]
		for _, d := range f.Decls {
			g, ok := d.(*ast.GenDecl)
			if !ok || g.Tok != token.IMPORT {
				decls = append(decls, d)
				continue
			}
			specs := g.Specs[:0]
			for _, s := range g.Specs {
				if path, err := strconv.Unquote(s.(*ast.ImportSpec).Path.Value); err == nil && u.pruned[path] {
					continue
				}
				specs = append(specs, s)
			}
			// an import declaration left with no spec is removed: one without parentheses has no end to ask for
			if g.Specs = specs; len(specs) > 0 {
				decls = append(decls, d)
			}
		}
		f.Decls = decls
	}
}
