package golang

import (
	"go/ast"
	"go/types"
)

// signatureOf is a declared function's signature. A function the type checker rejected (redeclared in its
// package) has no object, but its parameters and body are still checked: its signature is rebuilt from the
// parameter objects and the types of its parameter and result expressions.
func (t *unitTrans) signatureOf(fd *ast.FuncDecl) *types.Signature {
	if fn, ok := t.info.Defs[fd.Name].(*types.Func); ok {
		return fn.Signature()
	}
	vars := func(fl *ast.FieldList) ([]*types.Var, bool) {
		var out []*types.Var
		variadic := false
		if fl == nil {
			return nil, false
		}
		for _, f := range fl.List {
			te := f.Type
			if el, ok := te.(*ast.Ellipsis); ok {
				te, variadic = el.Elt, true
			}
			typ := t.info.TypeOf(te)
			if typ == nil {
				typ = types.Typ[types.Invalid]
			}
			if variadic {
				typ = types.NewSlice(typ)
			}
			if len(f.Names) == 0 {
				out = append(out, types.NewVar(f.Pos(), t.pkg, "", typ))
				continue
			}
			for _, n := range f.Names {
				if v, ok := t.info.Defs[n].(*types.Var); ok {
					out = append(out, v)
				} else {
					out = append(out, types.NewVar(n.Pos(), t.pkg, n.Name, typ))
				}
			}
		}
		return out, variadic
	}
	params, variadic := vars(fd.Type.Params)
	results, _ := vars(fd.Type.Results)
	var recv *types.Var
	if fd.Recv != nil {
		if rs, _ := vars(fd.Recv); len(rs) == 1 {
			recv = rs[0]
		}
	}
	return types.NewSignatureType(recv, nil, nil, types.NewTuple(params...), types.NewTuple(results...), variadic)
}
