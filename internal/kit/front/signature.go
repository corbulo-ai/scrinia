package front

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/kit/lower"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// param writes parameter p of callable d at position order (its key under id), with its kind, whether it has a
// default and the default's literal (model.DeclaredSignaturesStated), and the extra flags.
func (dw *declWriter) param(p *ctree.Param, d model.DeclIx, key, id string, order uint32, flags model.DeclFlags) error {
	kind := p.Kind
	if kind == model.ParamInvalid {
		kind = model.ParamPositional
	}
	ps, err := dw.spec(model.DeclParam, uint8(kind), p.Name, key+"(", d, p.Site)
	if err != nil {
		return err
	}
	ps.Key = model.StableKey{Package: dw.pkg, Name: p.Name, Receiver: id + "(", Ordinal: order}.Hash()
	ps.Order, ps.Flags = order, flags
	if p.Type != nil && p.Type.Kind != ctree.TypeUnknown {
		ps.Type = lower.TypeOf(dw.fb, dw.pkg, p.Type) // a parameter whose type the source does not state has none
	}
	if p.Default {
		ps.Flags |= model.DeclDefault
	}
	if v := p.DefaultValue; v != nil {
		if v.Kind != ctree.ExprLit || !p.Default {
			return fmt.Errorf("%s: parameter %s: default value is a %v of a parameter with default %v, not a literal default", dw.file.Path, p.Name, v.Kind, p.Default)
		}
		ps.Value = dw.fb.Lit(v.Lit, v.Bits, v.Text)
	}
	dw.fb.AddDecl(ps)
	return nil
}

// funcType is a callable's function type: its parameters, then its result.
func (dw *declWriter) funcType(f *ctree.Func) model.TypeIx {
	sp := model.TypeSpec{Kind: model.TypeFunc, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1, Lit: model.NoLit}
	for _, p := range f.Params {
		sp.Members = append(sp.Members, model.MemberSpec{Kind: model.MemberParam, Name: model.NoStr, Type: lower.TypeOf(dw.fb, dw.pkg, p.Type), Tag: model.NoStr})
	}
	if f.Result != nil && !f.Result.IsVoid() {
		sp.Members = append(sp.Members, model.MemberSpec{Kind: model.MemberResult, Name: model.NoStr, Type: lower.TypeOf(dw.fb, dw.pkg, f.Result), Tag: model.NoStr})
	}
	return dw.fb.Type(sp)
}
