package golang

import (
	"fmt"
	"go/ast"
	"go/token"
	"go/types"
	"path"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// nameCallables names every function of the unit uniquely: "f", "T.M"; an init function by its file and its
// place there ("p.go.init#2"); a name the package declares again (a type error) by its occurrence ("f#2").
func (t *unitTrans) nameCallables() {
	t.names, t.ords = map[*ast.FuncDecl]string{}, map[*ast.FuncDecl]uint32{}
	seen := map[string]uint32{}
	for _, fi := range t.u.files {
		syn := t.syntax[t.p.files[fi].Path]
		if syn == nil {
			continue
		}
		inits := uint32(0)
		for _, d := range syn.Decls {
			fd, ok := d.(*ast.FuncDecl)
			if !ok {
				continue
			}
			name := callableName(fd)
			if fd.Recv == nil && name == "init" {
				inits++
				t.names[fd], t.ords[fd] = fmt.Sprintf("%s.init#%d", t.fileBase(syn), inits), inits
				continue
			}
			seen[name]++
			if n := seen[name]; n > 1 {
				t.names[fd], t.ords[fd] = fmt.Sprintf("%s#%d", name, n), n
				continue
			}
			t.names[fd] = name
		}
	}
}

// callableName is a function's name in fixtures and unit names: "f", or "T.M" for a method.
func callableName(fd *ast.FuncDecl) string {
	if fd.Recv == nil || len(fd.Recv.List) == 0 {
		return fd.Name.Name
	}
	return recvTypeName(fd.Recv.List[0].Type) + "." + fd.Name.Name
}

func recvTypeName(e ast.Expr) string {
	switch x := e.(type) {
	case *ast.StarExpr:
		return recvTypeName(x.X)
	case *ast.IndexExpr:
		return recvTypeName(x.X)
	case *ast.IndexListExpr:
		return recvTypeName(x.X)
	case *ast.ParenExpr:
		return recvTypeName(x.X)
	case *ast.Ident:
		return x.Name
	}
	return "?"
}

// importText is the import block of a file as resolved names and paths: a body's key input (a renamed import
// changes what its selectors mean).
func (t *unitTrans) importText(f *ast.File) string {
	var parts []string
	for _, im := range f.Imports {
		name := ""
		if im.Name != nil {
			name = im.Name.Name
		}
		parts = append(parts, name+" "+im.Path.Value)
	}
	sort.Strings(parts)
	return strings.Join(parts, "\n")
}

// fileVersion is the Go version a file is checked at (a //go:build go1.N line can lower it).
func (t *unitTrans) fileVersion(f *ast.File) string {
	if v, ok := t.info.FileVersions[f]; ok {
		return v
	}
	return ""
}

// findLocalTypes records the callable each type declared inside a function belongs to, and numbers the type names
// a unit declares more than once without a type error: a blank package-level type name, and a name declared again
// in another block of one function (a local constant's name shares a function's numbering: both are keyed by the
// function, localConsts). The closures of a file's package-level variable initialisers belong to the file's init
// scope ("init:<file>", the callable bodyDecls records them under), numbered together. Their stable keys and their
// members' keys take that ordinal (typeOrd), so two such types are two declarations, never one key.
func (t *unitTrans) findLocalTypes() {
	t.typeOrd = map[types.Object]uint32{}
	blank := uint32(0)
	number := func(owner string, seen map[string]uint32, n ast.Node) {
		ast.Inspect(n, func(n ast.Node) bool {
			switch s := n.(type) {
			case *ast.TypeSpec:
				if tn, ok := t.info.Defs[s.Name].(*types.TypeName); ok {
					t.localOwner[tn] = owner
					t.typeOrd[tn] = seen[s.Name.Name]
					seen[s.Name.Name]++
				}
			case *ast.ValueSpec:
				for _, id := range s.Names {
					if c, ok := t.info.Defs[id].(*types.Const); ok && id.Name != "_" {
						t.typeOrd[c] = seen[id.Name]
						seen[id.Name]++
					}
				}
			}
			return true
		})
	}
	for _, fi := range t.u.files {
		f := t.syntax[t.p.files[fi].Path]
		if f == nil {
			continue
		}
		initSeen := map[string]uint32{}
		for _, d := range f.Decls {
			switch x := d.(type) {
			case *ast.GenDecl:
				for _, sp := range x.Specs {
					if ts, ok := sp.(*ast.TypeSpec); ok && ts.Name.Name == "_" {
						if tn, ok := t.info.Defs[ts.Name].(*types.TypeName); ok {
							t.typeOrd[tn] = blank
							blank++
						}
					}
					if vs, ok := sp.(*ast.ValueSpec); ok && x.Tok == token.VAR {
						for _, v := range vs.Values {
							number("init:"+t.fileBase(f), initSeen, v)
						}
					}
				}
			case *ast.FuncDecl:
				if x.Body == nil {
					continue
				}
				number(t.names[x], map[string]uint32{}, x.Body)
			}
		}
	}
}

// memberOwner is the key text of a type as the owner of its members (fields, interface methods): its name,
// qualified by the function declaring it ("f.pair") and by its ordinal when typeOrd numbers it ("_#1").
func (t *unitTrans) memberOwner(tn *types.TypeName) string {
	s := tn.Name()
	if o := t.localOwner[tn]; o != "" {
		s = o + "." + s
	}
	if n := t.typeOrd[tn]; n > 0 {
		s += "#" + strconv.Itoa(int(n))
	}
	return s
}

func (t *unitTrans) offset(p token.Pos) int { return t.fset.Position(p).Offset }

// end is where n ends: n.End(), or the end of its file where the syntax tree does not say (the closing brace of a body, or
// the value of a declaration, is missing in a file that does not parse).
func (t *unitTrans) end(n ast.Node) token.Pos {
	f, end := t.fset.File(n.Pos()), n.End()
	if f != nil && (end < n.Pos() || t.fset.File(end) != f) {
		return f.Pos(f.Size())
	}
	return end
}

func (t *unitTrans) fileBase(f *ast.File) string { return path.Base(t.fset.Position(f.Pos()).Filename) }

// moduleOf maps an unresolved import path to its module: the longest required module path that prefixes it,
// else the import path itself (the report's unresolved-module table).
func (p *plan) moduleOf(m *module) func(string) string {
	var requires []string
	if m != nil {
		for _, e := range m.External {
			if rest, ok := strings.CutPrefix(e, "require "); ok {
				requires = append(requires, strings.Fields(rest)[0])
			}
		}
	}
	return func(ip string) string {
		best := ""
		for _, r := range requires {
			if (ip == r || strings.HasPrefix(ip, r+"/")) && len(r) > len(best) {
				best = r
			}
		}
		if best == "" {
			return ip
		}
		return best
	}
}

// owns reports whether the unit owns the explained file.
func (t *unitTrans) owns(e *explainTarget) bool {
	if e == nil {
		return false
	}
	for _, fi := range t.u.owned {
		if t.p.files[fi].Path == e.file {
			return true
		}
	}
	return false
}

// unresolvedImport finds the import of file an undeclared name binds (bindUnresolvedImports).
func (t *unitTrans) unresolvedImport(file *ast.File, name string) (string, bool) {
	p, ok := t.bound[file][name]
	return p, ok
}

// assumedProv is the provenance of an opaque fact naming unresolved import imp: Open, resting on the naming
// convention when the file binds imp by its conventional name (bindUnresolvedImports), else on the syntax.
func (f *fn) assumedProv(imp string) model.Provenance {
	if f.t.assumed[f.file][imp] {
		return model.Prov(model.BasisConvention, model.CompletenessOpen)
	}
	return syntaxOpen
}

// boundName is the name file's code binds the unresolved import of path p by, if bindUnresolvedImports found one.
func (t *unitTrans) boundName(file *ast.File, p string) (string, bool) {
	for n, bp := range t.bound[file] {
		if bp == p {
			return n, true
		}
	}
	return "", false
}

// bindUnresolvedImports finds, per file, the package name of each import nothing provides and that names no package
// itself (no explicit name). Its source is absent, so its package clause is unknown; the type checker declares it
// by the import path's last element ("v4" for "github.com/labstack/echo-jwt/v4"), which the code never spells, and
// every use of the real name is an undeclared name to it. Each such import binds:
//   - the undeclared name its assumed package name is (assumedName: chi for "github.com/go-chi/chi/v5"), when the
//     file qualifies a selector with it and no other import of the file has that assumed name (two that share it
//     bind neither: which one the name is is not stated). The package clause is not read, so what such a binding
//     gives rests on the convention (BasisConvention, assumedProv); a held dependency is resolved by the checker
//     and never bound here;
//   - else, by elimination, the one undeclared qualifier of the file no import's assumed name accounts for, when it
//     is the only import left without one (echojwt for echo-jwt/v4): Go rejects an unused import and an undeclared
//     name, so the code that compiles uses that import under that name and nothing else declares it.
//
// Two or more imports left over, or an import nothing provides that dots its names into the file, bind nothing by
// elimination: which name is which import is unknown, and a selector of an unknown name stays a member of an
// unknown value (no callee key).
func (t *unitTrans) bindUnresolvedImports() {
	unresolved := map[string]bool{}
	for _, r := range t.u.imports {
		if r.Kind == importUnresolved {
			unresolved[r.Path] = true
		}
	}
	t.bound = map[*ast.File]map[string]string{}
	t.assumed = map[*ast.File]map[string]bool{}
	if len(unresolved) == 0 {
		return
	}
	for _, file := range t.syntax {
		var open []string // the unresolved imports without an explicit name, in file order
		dotted := false
		for _, im := range file.Imports {
			p, err := strconv.Unquote(im.Path.Value)
			if err != nil || !unresolved[p] {
				continue
			}
			switch {
			case im.Name == nil:
				open = append(open, p)
			case im.Name.Name == ".":
				dotted = true
			}
		}
		if len(open) == 0 {
			continue
		}
		undeclared := map[string]bool{}
		used := map[string]bool{} // imports the checker's own name for them reaches
		ast.Inspect(file, func(n ast.Node) bool {
			se, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if id, ok := se.X.(*ast.Ident); ok {
				switch o := t.info.Uses[id].(type) {
				case *types.PkgName:
					used[o.Imported().Path()] = true
				case nil:
					if t.info.Defs[id] == nil {
						undeclared[id.Name] = true
					}
				}
			}
			return true
		})
		sharing := map[string]int{} // assumed name → the open imports having it
		for _, p := range open {
			sharing[assumedName(p)]++
		}
		names := map[string]string{}
		assumed := map[string]bool{}
		var left []string
		for _, p := range open {
			if a := assumedName(p); undeclared[a] && sharing[a] == 1 {
				names[a], assumed[p] = p, true
				continue
			}
			if !used[p] {
				left = append(left, p)
			}
		}
		var unknown []string
		for n := range undeclared {
			if _, ok := names[n]; !ok {
				unknown = append(unknown, n)
			}
		}
		if len(left) == 1 && len(unknown) == 1 && !dotted {
			names[unknown[0]] = left[0]
		}
		if len(names) > 0 {
			t.bound[file] = names
		}
		if len(assumed) > 0 {
			t.assumed[file] = assumed
		}
	}
}
