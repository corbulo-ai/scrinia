package python

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// fstring is formatted string literal n (f"cat {path} on {host}"): the string its parts make, as a template literal
// of TypeScript is stored: its text parts and its interpolated values joined left to right by +, each value
// converted to a string first (a Convert of kind Coerce). A value flows to the result through its conversion and the
// +, and each text part is a string literal. A value's format spec ({x:>{width}}) is no text of the result: the
// values it interpolates are read after the value they format, and join the result too (they decide its digits).
// A value of a class of the repository is converted by its class's method (implied.go).
func (x *fn) fstring(n *Node) *ctree.Expr {
	str := ctree.Basic(model.BasicString, 0)
	var parts []*ctree.Expr
	var interpolated func(v *Node)
	interpolated = func(v *Node) {
		at := site(v)
		text := &ctree.Expr{Kind: ctree.ExprConvert, Site: at, Type: str, Convert: model.ConvertCoerce, X: x.expr(v.Node("value"))}
		if r := x.runs(v.Node("value"), textMethods...); r.name != "" && r.name != "__format__" {
			text = x.methodOf(r, text, text.X) // object.__format__ returns str(self)
		} else if r.name != "" {
			text = x.methodOf(r, text, text.X, &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: str, Lit: model.LitString})
		} else {
			text.Overloadable = r.open
		}
		parts = append(parts, text)
		if spec := v.Node("format_spec"); spec != nil {
			for _, s := range spec.List("values") {
				if s.C == "FormattedValue" {
					interpolated(s)
				}
			}
		}
	}
	for _, v := range n.List("values") {
		switch v.C {
		case "Constant":
			if lit := literalOf(v); lit != nil && lit.Lit == model.LitString {
				if lit.Text != "" {
					parts = append(parts, lit)
				}
				continue
			}
			v.fail("a part of a formatted string that is a constant of type %s", v.K)
		case "FormattedValue":
			interpolated(v)
		default:
			v.fail("a part of a formatted string that is a %s", v.C)
		}
	}
	if len(parts) == 0 {
		return &ctree.Expr{Kind: ctree.ExprLit, Site: site(n), Type: str, Lit: model.LitString}
	}
	acc := parts[0]
	for _, p := range parts[1:] {
		acc = &ctree.Expr{Kind: ctree.ExprOperator, Site: site(n), Type: str, Op: model.OperatorAdd, X: acc, Y: p}
	}
	return acc
}

// template is a template string, t"select {name}" (Python 3.14): an object that holds its texts and values apart (string.templatelib.Template),
// and no text that they are joined into. Who takes it decides what becomes of them, so it is kept as the collection of them.
func (x *fn) template(n *Node) *ctree.Expr {
	var parts []*ctree.Expr
	var add func(vs []*Node)
	add = func(vs []*Node) {
		for _, v := range vs {
			switch v.C {
			case "Constant":
				parts = append(parts, x.expr(v))
			case "Interpolation", "FormattedValue": // a format may hold values of its own, as a formatted string's
				parts = append(parts, x.expr(v.Node("value")))
				if spec := v.Node("format_spec"); spec != nil {
					add(spec.List("values"))
				}
			default:
				v.fail("a part of a template string that is a %s", v.C)
			}
		}
	}
	add(n.List("values"))
	return &ctree.Expr{Kind: ctree.ExprCollection, Site: site(n), Type: templateType(), Args: parts}
}

func templateType() *ctree.TypeRef {
	return ctree.PointerTo(ctree.LibraryNamed(pyPkg("string.templatelib"), "Template"))
}
