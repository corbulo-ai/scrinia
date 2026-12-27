package golang

import (
	"go/ast"
	"go/types"
)

// syntaxType is the package-qualified named type the syntax gives expression x when the checker has none (its
// package is missing): x is a variable, parameter or field declared with type pkg.T or *pkg.T, or a composite
// literal of pkg.T (or its address). ok is false when the syntax does not name one.
func (f *fn) syntaxType(x ast.Expr) (pkg, typ string, ok bool) {
	switch e := unparen(x).(type) {
	case *ast.Ident:
		if obj := f.t.info.Uses[e]; obj != nil {
			return f.qualifiedType(f.t.declType(obj))
		}
	case *ast.SelectorExpr:
		if sel, found := f.t.info.Selections[e]; found {
			return f.qualifiedType(f.t.declType(sel.Obj()))
		}
	case *ast.CompositeLit:
		return f.qualifiedType(e.Type)
	case *ast.UnaryExpr:
		if cl, isLit := unparen(e.X).(*ast.CompositeLit); isLit {
			return f.qualifiedType(cl.Type)
		}
	}
	return "", "", false
}

// qualifiedType reads pkg.T, *pkg.T or pkg.T[...] where pkg is an imported package name.
func (f *fn) qualifiedType(t ast.Expr) (pkg, typ string, ok bool) {
	for t != nil {
		switch e := t.(type) {
		case *ast.StarExpr:
			t = e.X
			continue
		case *ast.ParenExpr:
			t = e.X
			continue
		case *ast.IndexExpr:
			t = e.X
			continue
		case *ast.IndexListExpr:
			t = e.X
			continue
		case *ast.SelectorExpr:
			if path, isPkg := f.pkgOf(e.X); isPkg {
				return path, e.Sel.Name, true
			}
		}
		return "", "", false
	}
	return "", "", false
}

// declType is the type expression an object was declared with (a parameter, result, field or var declaration), or
// nil. The map is built on first use from every file of the unit.
func (t *unitTrans) declType(obj types.Object) ast.Expr {
	if t.declTypes == nil {
		t.declTypes = map[types.Object]ast.Expr{}
		for _, file := range t.syntax {
			ast.Inspect(file, func(n ast.Node) bool {
				switch d := n.(type) {
				case *ast.Field:
					for _, name := range d.Names {
						if o := t.info.Defs[name]; o != nil {
							t.declTypes[o] = d.Type
						}
					}
				case *ast.ValueSpec:
					if d.Type != nil {
						for _, name := range d.Names {
							if o := t.info.Defs[name]; o != nil {
								t.declTypes[o] = d.Type
							}
						}
					}
				}
				return true
			})
		}
	}
	return t.declTypes[obj]
}
