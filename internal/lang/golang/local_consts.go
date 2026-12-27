package golang

import (
	"go/ast"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// localConsts records the constants of a named type a value spec in a body declares, under their enclosing callable
// (keyed by top and their ordinal among the function's local type and constant names, findLocalTypes): such a
// constant is a member of its type's constant set wherever it is declared (link's constant postings). Any other
// local constant is only its value; a var spec declares no constant.
func (d *declTrans) localConsts(s *ast.ValueSpec, parent model.DeclIx, top string) {
	for _, n := range s.Names {
		c, ok := d.t.info.Defs[n].(*types.Const)
		if !ok || n.Name == "_" {
			continue
		}
		if _, named := types.Unalias(c.Type()).(*types.Named); !named {
			continue
		}
		ds := spec(model.DeclVariable, uint8(model.VariableConstant))
		ds.Parent, ds.Site, ds.Type, ds.Value = parent, d.site(n), d.t.typeOf(d.fb, c.Type()), constLit(d.fb, c.Val(), c.Type())
		d.st.Rows[rD08]++
		d.declKeyed(ds, n.Name, "", top, d.t.typeOrd[c])
	}
}

// varValue is the value package variable s.Names[i] is initialised with when its initialiser is a constant
// expression (model.DeclaredValuesStated), as the type checker folds it in the variable's type t; NoLit otherwise.
func (d *declTrans) varValue(s *ast.ValueSpec, i int, t types.Type) model.LitIx {
	if len(s.Values) != len(s.Names) {
		return model.NoLit // no initialiser, or one call giving every name its value
	}
	if tv, ok := d.t.info.Types[s.Values[i]]; ok && tv.Value != nil {
		return constLit(d.fb, tv.Value, t)
	}
	return model.NoLit
}
