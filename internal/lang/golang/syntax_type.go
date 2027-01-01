package golang

import (
	"go/ast"
	"go/token"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// syntaxType is the package-qualified named type the syntax gives expression x when the checker has none (its
// package is missing): x is a variable, parameter or field declared with type pkg.T or *pkg.T, or a composite
// literal of pkg.T (or its address). ok is false when the syntax does not name one.
func (f *fn) syntaxType(x ast.Expr) (pkg, typ string, ok bool) {
	switch e := unparen(x).(type) {
	case *ast.Ident:
		if obj := f.t.info.Uses[e]; obj != nil {
			return f.t.qualifiedType(f.t.declTypes()[obj])
		}
	case *ast.SelectorExpr:
		if sel, found := f.t.info.Selections[e]; found {
			return f.t.qualifiedType(f.t.declTypes()[sel.Obj()])
		}
	case *ast.CompositeLit:
		return f.t.qualifiedType(spelledType{e.Type, f.file})
	case *ast.UnaryExpr:
		if cl, isLit := unparen(e.X).(*ast.CompositeLit); isLit {
			return f.t.qualifiedType(spelledType{cl.Type, f.file})
		}
	}
	return "", "", false
}

// spelledType is a type expression and the file it stands in, whose imports its names are of.
type spelledType struct {
	expr ast.Expr
	file *ast.File
}

// qualifiedType reads pkg.T, *pkg.T or pkg.T[...] where pkg is an imported package name.
func (u *unitTrans) qualifiedType(of spelledType) (pkg, typ string, ok bool) {
	for t := of.expr; t != nil; {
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
			if path, isPkg := u.pkgIn(of.file, e.X); isPkg {
				return path, e.Sel.Name, true
			}
		}
		return "", "", false
	}
	return "", "", false
}

// declaredTypes are the type expressions of the declarations of every file of the unit (a parameter, result, field or var
// declaration), by object (declTypes).
func (t *unitTrans) declaredTypes() map[types.Object]spelledType {
	out := map[types.Object]spelledType{}
	for _, file := range t.syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			switch d := n.(type) {
			case *ast.Field:
				for _, name := range d.Names {
					if o := t.info.Defs[name]; o != nil {
						out[o] = spelledType{d.Type, file}
					}
				}
			case *ast.ValueSpec:
				if d.Type != nil {
					for _, name := range d.Names {
						if o := t.info.Defs[name]; o != nil {
							out[o] = spelledType{d.Type, file}
						}
					}
				}
			}
			return true
		})
	}
	return out
}

// resultTypes are the type expressions of the results that the functions and interface methods of the unit declare, by the place of the
// result's variable: its name, or where it has none its type.
func (t *unitTrans) resultTypes() map[token.Pos]spelledType {
	out := map[token.Pos]spelledType{}
	for _, file := range t.syntax {
		ast.Inspect(file, func(n ast.Node) bool {
			f, ok := n.(*ast.FuncType)
			if !ok || f.Results == nil {
				return true
			}
			for _, r := range f.Results.List {
				if len(r.Names) == 0 {
					out[r.Type.Pos()] = spelledType{r.Type, file}
				}
				for _, name := range r.Names {
					out[name.Pos()] = spelledType{r.Type, file}
				}
			}
			return true
		})
	}
	return out
}

// callType is the type of a call of a function with signature sig: what the checker says, and for a result whose type it does not know, since its
// package is missing, the name that the declaration spells (pgx.Rows). false where the checker knows all, or the declaration is not of this unit.
func (f *fn) callType(sig *types.Signature) (model.TypeIx, bool) {
	if sig == nil {
		return model.NoType, false
	}
	results, spelled := sig.Results(), false
	members := make([]model.MemberSpec, results.Len())
	for i := range members {
		v := results.At(i)
		members[i] = model.MemberSpec{Kind: model.MemberSlot, Name: model.NoStr, Type: f.typ(v.Type()), Tag: model.NoStr}
		if v.Name() != "" {
			members[i].Name = f.b.String(v.Name())
		}
		if !unknown(v.Type()) {
			continue
		}
		if pkg, name, ok := f.t.qualifiedType(f.t.declResults()[v.Pos()]); ok {
			members[i].Type, spelled = unresolvedType(f.b, f.t.u.packageID(pkg), name), true
		}
	}
	switch {
	case !spelled:
		return model.NoType, false
	case len(members) == 1:
		return members[0].Type, true
	}
	return f.b.Type(model.TypeSpec{Kind: model.TypeTuple, Members: members, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1}), true
}
