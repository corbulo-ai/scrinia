package cfamily

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// signature gives callable f declaration d's parameters as its signature declares them (model.DeclaredSignaturesStated):
// each with its declared type, a default argument making it Optional (with the default's value when it is a
// literal), C's ... as an unnamed variadic parameter no position binds, and the doc comment clang attaches.
func (c *Ctx) signature(f *ctree.Func, d *Decl) {
	for _, p := range d.Params {
		cp := &ctree.Param{Name: p.Name, Local: ctree.LocalID(p.Local), Type: c.declared(p.T, d.Invalid || p.Invalid),
			Site: ctree.Site{Start: p.S, End: p.E}}
		if p.HasDefault {
			cp.Kind, cp.Default = model.ParamOptional, true
			if v := c.Expr(p.Default); p.Default != nil && v != nil && v.Kind == ctree.ExprLit {
				cp.DefaultValue = v
			}
		}
		f.Params = append(f.Params, cp)
	}
	if d.Variadic { // C's ...: the surplus arguments, which va_arg reads; no position binds it, no name names it
		f.SignatureParams = append(f.SignatureParams, &ctree.Param{Kind: model.ParamVariadic, Site: ctree.Site{Start: d.E, End: d.E}})
	}
	f.Doc = translate.DocText(d.Doc)
}
