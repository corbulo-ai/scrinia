package main

import (
	"errors"
	"fmt"
	"go/ast"
	"go/constant"
	"go/token"
	"go/types"
	"path/filepath"
	"sort"
	"strings"

	"golang.org/x/tools/go/packages"
)

// Generated Go files. The loader blanks both, so the hand-written files must compile without them.
const (
	generatedEnums = "zz_enums.go"
	generatedOps   = "zz_ops.go"
)

func isGenerated(name string) bool { return name == generatedEnums || name == generatedOps }

// modelInfo is what the generator knows about the model package.
type modelInfo struct {
	pkg   *types.Package
	decls []declInfo // exported type declarations in source order
	enums map[string]*enumInfo
}

// declInfo is one exported type declaration.
type declInfo struct {
	name   string
	doc    string
	typ    *types.TypeName
	fields []fieldInfo // for struct types
}

type fieldInfo struct {
	name, typ, doc string
}

// enumInfo is an enum (zero value named …Invalid, values 0..n-1) or a bitset (single-bit values).
type enumInfo struct {
	name   string
	bitset bool
	prefix string
	values []valueInfo
}

type valueInfo struct {
	name  string
	value uint64
	doc   string
}

// load type-checks the hand-written model files. The generated file is replaced by an empty one, so the hand
// written code must compile without it and a stale generated file never blocks regeneration.
func load(dir string, extra map[string][]byte) (*modelInfo, error) {
	abs, err := filepath.Abs(dir)
	if err != nil {
		return nil, fmt.Errorf("resolving %s: %w", dir, err)
	}
	cfg := &packages.Config{
		Mode: packages.NeedName | packages.NeedFiles | packages.NeedSyntax | packages.NeedTypes | packages.NeedTypesInfo,
		Dir:  abs,
		Overlay: map[string][]byte{
			filepath.Join(abs, generatedEnums): []byte("package model\n"),
			filepath.Join(abs, generatedOps):   []byte("package model\n"),
		},
	}
	for name, src := range extra {
		cfg.Overlay[filepath.Join(abs, name)] = src
	}
	pkgs, err := packages.Load(cfg, ".")
	if err != nil {
		return nil, fmt.Errorf("loading model: %w", err)
	}
	if len(pkgs) != 1 {
		return nil, fmt.Errorf("loading model: %d packages, want 1", len(pkgs))
	}
	p := pkgs[0]
	if len(p.Errors) > 0 {
		var errs []error
		for _, e := range p.Errors {
			errs = append(errs, e)
		}
		return nil, fmt.Errorf("model does not compile without its generated files: %w", errors.Join(errs...))
	}
	m := &modelInfo{pkg: p.Types, enums: map[string]*enumInfo{}}
	docs := map[string]string{}
	var missing []string
	files := append([]*ast.File(nil), p.Syntax...)
	sort.Slice(files, func(i, j int) bool {
		return p.Fset.Position(files[i].Pos()).Filename < p.Fset.Position(files[j].Pos()).Filename
	})
	for _, f := range files {
		if isGenerated(filepath.Base(p.Fset.Position(f.Pos()).Filename)) {
			continue
		}
		missing = append(missing, collect(m, f, docs)...)
	}
	if len(missing) > 0 {
		return nil, fmt.Errorf("exported identifiers without a doc comment: %s", strings.Join(missing, ", "))
	}
	if err := collectEnums(m, docs); err != nil {
		return nil, err
	}
	return m, nil
}

func text(groups ...*ast.CommentGroup) string {
	for _, g := range groups {
		if g != nil {
			if t := strings.TrimSpace(g.Text()); t != "" {
				return strings.Join(strings.Fields(t), " ")
			}
		}
	}
	return ""
}

// collect records docs of every exported declaration in f and returns the names that have none.
func collect(m *modelInfo, f *ast.File, docs map[string]string) []string {
	var missing []string
	need := func(name, doc string) {
		own := name[strings.LastIndex(name, ".")+1:]
		if !ast.IsExported(own) {
			return
		}
		if doc == "" {
			missing = append(missing, name)
		}
		docs[name] = doc
	}
	for _, d := range f.Decls {
		switch d := d.(type) {
		case *ast.FuncDecl:
			name := d.Name.Name
			if d.Recv != nil {
				name = recvName(d) + "." + name
				if !ast.IsExported(recvName(d)) {
					continue
				}
			}
			need(name, text(d.Doc))
		case *ast.GenDecl:
			for _, s := range d.Specs {
				switch s := s.(type) {
				case *ast.TypeSpec:
					doc := text(s.Doc)
					if doc == "" && len(d.Specs) == 1 {
						doc = text(d.Doc)
					}
					need(s.Name.Name, doc)
					if ast.IsExported(s.Name.Name) {
						di := declInfo{name: s.Name.Name, doc: doc, typ: m.pkg.Scope().Lookup(s.Name.Name).(*types.TypeName)}
						if st, ok := s.Type.(*ast.StructType); ok {
							for _, fl := range st.Fields.List {
								fd := text(fl.Doc, fl.Comment)
								for _, n := range fl.Names {
									need(s.Name.Name+"."+n.Name, fd)
									if n.IsExported() {
										di.fields = append(di.fields, fieldInfo{name: n.Name, typ: types.ExprString(fl.Type), doc: fd})
									}
								}
							}
						}
						m.decls = append(m.decls, di)
					}
				case *ast.ValueSpec:
					doc := text(s.Doc, s.Comment)
					if doc == "" && len(d.Specs) == 1 {
						doc = text(d.Doc)
					}
					for _, n := range s.Names {
						need(n.Name, doc)
					}
				}
			}
		}
	}
	return missing
}

func recvName(d *ast.FuncDecl) string {
	t := d.Recv.List[0].Type
	if s, ok := t.(*ast.StarExpr); ok {
		t = s.X
	}
	if id, ok := t.(*ast.Ident); ok {
		return id.Name
	}
	return ""
}

// collectEnums finds every named type of the package that has constants and classifies it.
func collectEnums(m *modelInfo, docs map[string]string) error {
	scope := m.pkg.Scope()
	byType := map[string][]valueInfo{}
	for _, name := range scope.Names() {
		c, ok := scope.Lookup(name).(*types.Const)
		if !ok || isSentinel(name) {
			continue
		}
		named, ok := c.Type().(*types.Named)
		if !ok || named.Obj().Pkg() != m.pkg {
			continue
		}
		v, ok := constant.Uint64Val(c.Val())
		if !ok {
			return fmt.Errorf("constant %s: value is not an unsigned integer", name)
		}
		tn := named.Obj().Name()
		byType[tn] = append(byType[tn], valueInfo{name: name, value: v, doc: docs[name]})
	}
	for tn, vals := range byType {
		sort.Slice(vals, func(i, j int) bool { return vals[i].value < vals[j].value })
		e := &enumInfo{name: tn, values: vals}
		switch {
		case vals[0].value == 0 && strings.HasSuffix(vals[0].name, "Invalid"):
			for i, v := range vals {
				if v.value != uint64(i) {
					return fmt.Errorf("enum %s: values are not contiguous at %s", tn, v.name)
				}
			}
			e.prefix = strings.TrimSuffix(vals[0].name, "Invalid")
		case allSingleBits(vals):
			e.bitset = true
			e.prefix = commonPrefix(vals)
		default:
			return fmt.Errorf("type %s: constants are neither an enum (Invalid = 0, contiguous) nor single bits", tn)
		}
		m.enums[tn] = e
	}
	return nil
}

// isSentinel reports whether a constant is a "none" sentinel (NoOp, NoBlock…), which is not an enum value.
func isSentinel(name string) bool {
	return len(name) > 2 && strings.HasPrefix(name, "No") && name[2] >= 'A' && name[2] <= 'Z'
}

func allSingleBits(vals []valueInfo) bool {
	seen := uint64(0)
	for _, v := range vals {
		if v.value == 0 || v.value&(v.value-1) != 0 || seen&v.value != 0 {
			return false
		}
		seen |= v.value
	}
	return true
}

// commonPrefix returns the longest common prefix of the names that ends before an upper-case letter.
func commonPrefix(vals []valueInfo) string {
	p := vals[0].name
	for _, v := range vals[1:] {
		for !strings.HasPrefix(v.name, p) {
			p = p[:len(p)-1]
		}
	}
	for p != "" {
		ok := true
		for _, v := range vals {
			if len(v.name) <= len(p) || !token.IsExported(v.name[len(p):]) {
				ok = false
			}
		}
		if ok {
			return p
		}
		p = p[:len(p)-1]
	}
	return ""
}

// display returns a value's name without its enum prefix.
// display is v's name without the enum's prefix, when the prefix ends at a word boundary of the name (NodeCalled of
// prefix NodeCall keeps its name).
func (e *enumInfo) display(v valueInfo) string {
	if rest, ok := strings.CutPrefix(v.name, e.prefix); ok && rest != "" && rest[0] >= 'A' && rest[0] <= 'Z' {
		return rest
	}
	return v.name
}

// names returns the display name of value v of an enum, or the names of the bits of v of a bit set joined by
// ", "; "" for an empty bit set. It does not use the generated String methods, so the generator never depends on
// its own output.
func (e *enumInfo) names(v uint64) string {
	if !e.bitset {
		for _, x := range e.values {
			if x.value == v {
				return e.display(x)
			}
		}
		return fmt.Sprintf("%s(%d)", e.name, v)
	}
	var parts []string
	for _, x := range e.values {
		if v&x.value != 0 {
			parts = append(parts, e.display(x))
		}
	}
	return strings.Join(parts, ", ")
}
