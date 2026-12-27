package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/build"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

// errNoFiles is a directory with no Go file built for linux/amd64 that declares a function or a type.
var errNoFiles = errors.New("no Go files for linux/amd64")

// declared is a function, method or interface method as the source declares it.
type declared struct {
	ft       *ast.FuncType
	method   bool
	recvType ast.Expr // the receiver's declared type for a method, nil for a function
	pkg      *pkgSource
	file     *fileInfo     // the file the declaration is in: its imports resolve the type expressions
	fn       *ast.FuncDecl // the declaration with its body; nil for an interface method
}

// fileInfo is what one parsed file says about the names its type expressions use.
type fileInfo struct {
	imports []importSpec
}

// importSpec is one import of a file: the path and the name it was given ("" when none).
type importSpec struct{ name, path string }

// funcDecl is a function or method declaration with its file.
type funcDecl struct {
	d    *ast.FuncDecl
	file *fileInfo
}

// typeDecl is a type declaration with its file.
type typeDecl struct {
	expr    ast.Expr
	file    *fileInfo
	generic bool
}

// varDecl is a package-level variable: its declared type, or the value that gives it one.
type varDecl struct {
	typ, value ast.Expr
	file       *fileInfo
}

// pkgSource is the parsed non-test files of one package directory, built for linux/amd64.
type pkgSource struct {
	path, name string
	src        *sources
	funcs      map[string]funcDecl // "recv.name"; recv without star and type arguments
	types      map[string]typeDecl // type name to its declaration
	vars       map[string]varDecl  // package-level variable name to its declaration
	reach      map[string]bool     // the unexported type names reachable from outside the package; built on first use
}

// sources resolves package import paths to parsed source under one module directory, and, when the standard
// library's source root is given (-std), a module's standard-library imports under that root; never anywhere else.
type sources struct {
	root, module string
	std          string            // GOROOT/src for a module's standard-library imports; "" reads none
	deps         []string          // module cache roots for citations of the library's dependencies (-deps)
	requires     map[string]string // the library go.mod's required modules and versions, read on first use
	fset         *token.FileSet
	cache        map[string]*pkgSource
	errs         map[string]error
}

func newSources(root, module, std string) *sources {
	return &sources{root: root, module: module, std: std, fset: token.NewFileSet(), cache: map[string]*pkgSource{}, errs: map[string]error{}}
}

// inModule reports whether pkg is a package path of the module (any path for the standard library).
func (s *sources) inModule(pkg string) bool {
	return s.module == "std" || pkg == s.module || strings.HasPrefix(pkg, s.module+"/")
}

// readable reports whether pkg's source can be read: a package of the module, or a standard-library package (no dot
// in its first path element) when the standard library's source root is given.
func (s *sources) readable(pkg string) bool {
	first, _, _ := strings.Cut(pkg, "/")
	return s.inModule(pkg) || s.std != "" && !strings.Contains(first, ".")
}

// dir maps a package path to its directory under the source root (a module's standard-library import: under -std).
func (s *sources) dir(pkg string) (string, error) {
	if !s.inModule(pkg) {
		if s.readable(pkg) {
			return filepath.Join(s.std, filepath.FromSlash(pkg)), nil
		}
		return "", fmt.Errorf("package %s is not in module %s", pkg, s.module)
	}
	if pkg == s.module && s.module != "std" {
		return s.root, nil
	}
	return filepath.Join(s.root, filepath.FromSlash(strings.TrimPrefix(pkg, s.module+"/"))), nil
}

func (s *sources) pkg(path string) (*pkgSource, error) {
	if p, ok := s.cache[path]; ok {
		return p, s.errs[path]
	}
	p, err := s.load(path)
	s.cache[path], s.errs[path] = p, err
	return p, err
}

func (s *sources) load(path string) (*pkgSource, error) {
	dir, err := s.dir(path)
	if err != nil {
		return nil, err
	}
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil, fmt.Errorf("package %s: %w", path, err)
	}
	ctx := build.Default
	ctx.GOOS, ctx.GOARCH = "linux", "amd64"
	p := &pkgSource{path: path, src: s, funcs: map[string]funcDecl{}, types: map[string]typeDecl{}, vars: map[string]varDecl{}}
	for _, e := range entries {
		name := e.Name()
		if e.IsDir() || !strings.HasSuffix(name, ".go") || strings.HasSuffix(name, "_test.go") {
			continue
		}
		ok, err := ctx.MatchFile(dir, name)
		if err != nil {
			return nil, fmt.Errorf("package %s: %s: %w", path, name, err)
		}
		if !ok {
			continue
		}
		f, err := parser.ParseFile(s.fset, filepath.Join(dir, name), nil, parser.SkipObjectResolution|parser.ParseComments)
		if err != nil {
			return nil, fmt.Errorf("package %s: %w", path, err)
		}
		if err := p.add(f); err != nil {
			return nil, fmt.Errorf("package %s: %s: %w", path, name, err)
		}
	}
	if len(p.funcs) == 0 && len(p.types) == 0 {
		return nil, fmt.Errorf("package %s: %w in %s", path, errNoFiles, dir)
	}
	return p, nil
}

func (p *pkgSource) add(f *ast.File) error {
	p.name = f.Name.Name
	fi := &fileInfo{}
	for _, im := range f.Imports {
		path, err := strconv.Unquote(im.Path.Value)
		if err != nil {
			return fmt.Errorf("import %s: %w", im.Path.Value, err)
		}
		spec := importSpec{path: path}
		if im.Name != nil {
			spec.name = im.Name.Name
		}
		fi.imports = append(fi.imports, spec)
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			recv := ""
			if d.Recv != nil && len(d.Recv.List) == 1 {
				recv = typeName(d.Recv.List[0].Type)
			}
			p.funcs[recv+"."+d.Name.Name] = funcDecl{d, fi}
		case *ast.GenDecl:
			for _, sp := range d.Specs {
				switch sp := sp.(type) {
				case *ast.TypeSpec:
					p.types[sp.Name.Name] = typeDecl{expr: sp.Type, file: fi, generic: sp.TypeParams != nil}
				case *ast.ValueSpec:
					for i, n := range sp.Names {
						v := varDecl{typ: sp.Type, file: fi}
						if i < len(sp.Values) {
							v.value = sp.Values[i]
						}
						p.vars[n.Name] = v
					}
				}
			}
		}
	}
	return nil
}

// typeName is the declared name of a receiver or embedded type expression, without star and type arguments.
func typeName(e ast.Expr) string {
	switch e := e.(type) {
	case *ast.StarExpr:
		return typeName(e.X)
	case *ast.ParenExpr:
		return typeName(e.X)
	case *ast.IndexExpr:
		return typeName(e.X)
	case *ast.IndexListExpr:
		return typeName(e.X)
	case *ast.Ident:
		return e.Name
	}
	return ""
}

// find returns the declaration of recv.name: a function (recv ""), a method of T or *T, or a method of an
// interface type T (its own or an embedded interface's).
func (p *pkgSource) find(recv, name string) (*declared, bool) {
	if d, ok := p.funcs[recv+"."+name]; ok {
		if recv == "" {
			return &declared{ft: d.d.Type, pkg: p, file: d.file, fn: d.d}, true
		}
		return &declared{ft: d.d.Type, method: true, recvType: d.d.Recv.List[0].Type, pkg: p, file: d.file, fn: d.d}, true
	}
	if recv == "" {
		return nil, false
	}
	td, ok := p.types[recv]
	if !ok {
		return nil, false
	}
	if ft, file, known := interfaceMethod(tref{p, td.file, td.expr}, name, map[string]bool{}); known && ft != nil {
		return &declared{ft: ft, method: true, recvType: ast.NewIdent(recv), pkg: p, file: file}, true
	}
	return nil, false
}

// fieldTypes flattens a parameter or result list to one type expression per slot.
func fieldTypes(l *ast.FieldList) []ast.Expr {
	var out []ast.Expr
	if l == nil {
		return out
	}
	for _, f := range l.List {
		n := max(len(f.Names), 1)
		for range n {
			out = append(out, f.Type)
		}
	}
	return out
}

func (d *declared) params() []ast.Expr  { return fieldTypes(d.ft.Params) }
func (d *declared) results() []ast.Expr { return fieldTypes(d.ft.Results) }

func (d *declared) variadic() bool {
	ps := d.params()
	if len(ps) == 0 {
		return false
	}
	_, ok := ps[len(ps)-1].(*ast.Ellipsis)
	return ok
}

// reachable reports whether the package's type name can be named or held from outside the package: an exported
// type, or an unexported one reached through an exported variable, an exported function's or a reachable type's
// exported method's results, a reachable struct's exported or embedded field, or a reachable type's definition,
// followed until nothing new is reached. A parameter reaches nothing: a caller outside cannot make a value to pass.
func (p *pkgSource) reachable(name string) bool {
	if ast.IsExported(name) {
		return true
	}
	if p.reach == nil {
		p.reach = p.reachSet()
	}
	return p.reach[name]
}

func (p *pkgSource) reachSet() map[string]bool {
	reached := map[string]bool{}
	var work []string
	// mark adds every type name of this package an expression mentions.
	mark := func(e ast.Expr) {
		if e == nil {
			return
		}
		ast.Inspect(e, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.SelectorExpr:
				return false // a type of another package
			case *ast.Ident:
				if _, ok := p.types[n.Name]; ok && !reached[n.Name] {
					reached[n.Name] = true
					work = append(work, n.Name)
				}
			}
			return true
		})
	}
	results := func(ft *ast.FuncType) {
		for _, t := range fieldTypes(ft.Results) {
			mark(t)
		}
	}
	for name, v := range p.vars {
		if !ast.IsExported(name) {
			continue
		}
		if v.typ != nil {
			mark(v.typ)
		} else if v.value != nil {
			mark(valueType(v.value))
		}
	}
	for key, f := range p.funcs {
		recv, name, _ := strings.Cut(key, ".")
		if recv == "" && ast.IsExported(name) {
			results(f.d.Type)
		}
	}
	for name := range p.types {
		if ast.IsExported(name) && !reached[name] {
			reached[name] = true
			work = append(work, name)
		}
	}
	for len(work) > 0 {
		t := work[len(work)-1]
		work = work[:len(work)-1]
		if st, ok := p.types[t].expr.(*ast.StructType); ok {
			for _, f := range st.Fields.List {
				if len(f.Names) == 0 {
					mark(f.Type)
					continue
				}
				for _, n := range f.Names {
					if ast.IsExported(n.Name) {
						mark(f.Type)
					}
				}
			}
		} else {
			mark(p.types[t].expr)
		}
		for key, f := range p.funcs {
			recv, name, _ := strings.Cut(key, ".")
			if recv == t && ast.IsExported(name) {
				results(f.d.Type)
			}
		}
	}
	return reached
}

// valueType is the type a variable's initial value states by itself: a composite literal's type, or the pointed-to
// literal's; nil for anything else (a call's result is not followed).
func valueType(e ast.Expr) ast.Expr {
	switch e := e.(type) {
	case *ast.CompositeLit:
		return e.Type
	case *ast.UnaryExpr:
		if e.Op == token.AND {
			return valueType(e.X)
		}
	case *ast.ParenExpr:
		return valueType(e.X)
	}
	return nil
}
