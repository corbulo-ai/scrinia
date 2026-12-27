package python

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// The signature facts of a def or lambda beyond its positional parameters (model.DeclaredSignaturesStated): which
// positional parameters have defaults and the literal each default is, the parameters no position binds (*args,
// keyword-only parameters, **kwargs), and the docstring.

// positionalDefaults are the defaults of def or lambda n's positional parameters, by parameter: Python aligns the
// defaults list with the last of the positional parameters (posonlyargs then args).
func positionalDefaults(n *Node) map[*Node]*Node {
	ps, ds := positional(n), n.Node("args").List("defaults")
	out := map[*Node]*Node{}
	for i, d := range ds {
		if k := len(ps) - len(ds) + i; k >= 0 && k < len(ps) {
			out[ps[k]] = d
		}
	}
	return out
}

// signatureParams are def or lambda n's parameters that no position binds, in the order its signature writes them:
// *args (ParamRest: a tuple of the surplus positional arguments, each of its annotation), the keyword-only
// parameters (ParamKeywordOnly, with a default when kw_defaults holds one for it) and **kwargs (ParamKeywordRest: a
// dict from the unmatched keywords to their values, each of its annotation).
func (x *fn) signatureParams(n *Node) []*ctree.Param {
	u, m, args := x.u, x.m, n.Node("args")
	var out []*ctree.Param
	// the declared type of *args and **kwargs is its elements' annotation, written on it; none written, none stated
	elems := func(p *Node, of func(*ctree.TypeRef) *ctree.TypeRef) *ctree.TypeRef {
		if p.Node("annotation") == nil {
			return nil
		}
		return of(u.annot(m, x.local, p.Node("annotation")))
	}
	if v := args.Node("vararg"); v != nil {
		out = append(out, &ctree.Param{Name: v.Str("arg"), Local: x.id(v.Str("arg")), Site: site(v), Kind: model.ParamRest,
			Type: elems(v, ctree.SliceOf)})
	}
	kd := args.List("kw_defaults")
	for i, p := range args.List("kwonlyargs") {
		cp := &ctree.Param{Name: p.Str("arg"), Local: x.id(p.Str("arg")), Site: site(p), Kind: model.ParamKeywordOnly,
			Type: u.annot(m, x.local, p.Node("annotation"))}
		if i < len(kd) && kd[i] != nil { // a keyword-only parameter without a default has a null in kw_defaults
			cp.Default, cp.DefaultValue = true, literalValue(kd[i])
		}
		out = append(out, cp)
	}
	if k := args.Node("kwarg"); k != nil {
		out = append(out, &ctree.Param{Name: k.Str("arg"), Local: x.id(k.Str("arg")), Site: site(k), Kind: model.ParamKeywordRest,
			Type: elems(k, func(t *ctree.TypeRef) *ctree.TypeRef { return ctree.MapOf(ctree.Basic(model.BasicString, 0), t) })})
	}
	return out
}

// docstring is the docstring of def n (its body's first statement, a string constant; a lambda has none), its lines
// trimmed (translate.DocText); "" for none.
func docstring(n *Node) string {
	if n.C == "Lambda" {
		return "" // its body is one expression
	}
	body := n.List("body")
	if len(body) == 0 || body[0].C != "Expr" {
		return ""
	}
	v := body[0].Node("value")
	if v == nil || v.C != "Constant" {
		return ""
	}
	e := literalOf(v)
	if e == nil || e.Lit != model.LitString {
		return ""
	}
	return translate.DocText(e.Text)
}
