package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// unread is the value of n, which holds a syntax error.
func (f *fn) unread(n nid) model.ValIx {
	return f.typed(f.b.OpaqueValue(f.opaque(rSyntaxGap, model.OpaqueSyntaxGap, model.ReasonParseRecovery, n), syntaxOpen(model.ReasonParseRecovery)), f.unknown())
}

// expr evaluates expression n and returns its value (every expression kind of Table 1 has a case here or in a
// lowering of lower_*.go).
func (f *fn) expr(n nid) model.ValIx {
	s := f.s
	if n == noNode {
		f.fail("expression expected")
		return f.undefined(noNode)
	}
	if s.flags[n]&(nError|nMissing) != 0 {
		return f.unread(n)
	}
	switch k := s.k(n); k {
	case "identifier", "shorthand_property_identifier":
		return f.ident(n)
	case "undefined":
		f.row(rUndefined)
		if rf, ok := f.refOf(n); ok && rf.kind == refBinding {
			return f.ident(n)
		}
		return f.undefined(n)
	case "this":
		return f.this(n)
	case "number", "string", "template_string", "regex", "true", "false", "null":
		return f.literal(n)
	case "parenthesized_expression":
		f.kindRow(n)
		return f.expr(lastChild(s, n))
	case "sequence_expression":
		f.kindRow(n)
		var v model.ValIx
		for _, c := range s.children(n) {
			v = f.expr(c)
		}
		return v
	case "assignment_expression":
		return f.assign(n)
	case "augmented_assignment_expression":
		return f.augmented(n)
	case "binary_expression":
		return f.binary(n)
	case "unary_expression":
		return f.unary(n)
	case "update_expression":
		return f.update(n)
	case "ternary_expression":
		return f.ternary(n)
	case "member_expression":
		return f.member(n)
	case "subscript_expression":
		return f.subscript(n)
	case "call_expression":
		return f.call(n)
	case "new_expression":
		return f.newExpr(n)
	case "arrow_function", "function_expression", "generator_function":
		return f.closureExpr(n)
	case "class":
		return f.classValue(n)
	case "object":
		return f.object(n)
	case "array":
		return f.array(n)
	case "as_expression", "satisfies_expression", "non_null_expression", "type_assertion", "instantiation_expression":
		return f.typeOnly(n)
	case "await_expression":
		return f.await(n)
	case "yield_expression":
		return f.yield(n)
	case "meta_property":
		return f.metaProperty(n)
	case "jsx_element", "jsx_self_closing_element":
		return f.jsx(n)
	case "import":
		f.kindRow(n)
		return f.funcRef(dynamicImport, f.unknown(), resolvedExact, n)
	case "super":
		f.kindRow(n)
		return f.this(n)
	}
	f.fail("%s: expression %s has no row", s.at(n), s.k(n))
	return f.undefined(n)
}

// closureExpr is the value of a function expression or arrow: its closure (a function value the module never
// declared, inside a construct stage 2 does not walk, is not modeled).
func (f *fn) closureExpr(n nid) model.ValIx {
	f.kindRow(n)
	if d, ok := f.m.index().declAt[n]; ok {
		return f.closure(d)
	}
	return f.opaqueValue(f.rowOf(n), model.ReasonUnsupportedConstruct, n)
}

// rowOf is the row of node n's kind.
func (f *fn) rowOf(n nid) uint16 { return kindRows[f.s.k(n)] }

// typeOnly is an expression whose wrapper only claims a type (x as T, x satisfies T, x!, <T>x, f<T>): the value
// unchanged, converted to the claimed type the language does not check (ConvertTypeOnly; the claim is Open,
// resting on an unchecked type).
func (f *fn) typeOnly(n nid) model.ValIx {
	s := f.s
	f.kindRow(n)
	ch := s.children(n)
	if len(ch) == 0 {
		f.fail("%s: %s without an operand", s.at(n), s.k(n))
		return f.undefined(n)
	}
	inner, tn := ch[0], noNode
	switch s.k(n) {
	case "type_assertion":
		inner, tn = ch[len(ch)-1], ch[0]
		if s.k(tn) == "type_arguments" {
			tn = lastChild(s, tn)
		}
	case "as_expression", "satisfies_expression":
		if len(ch) > 1 {
			tn = ch[len(ch)-1]
		}
	}
	v := f.expr(inner)
	t := f.vt[v]
	if tn != noNode && s.text(tn) != "const" {
		t = f.w.typ(tn)
	}
	return f.typed(f.b.Ops().Convert(f.head(n, t, typedOpen), model.ConvertTypeOnly, v), t)
}

// metaProperty is new.target (not modeled: which constructor a call runs as is not translated) or import.meta
// (lower_meta.go).
func (f *fn) metaProperty(n nid) model.ValIx {
	f.kindRow(n)
	if f.s.token(n, "target") {
		f.row(rNewTarget)
		return f.opaqueValue(rNewTarget, model.ReasonUnsupportedConstruct, n)
	}
	f.row(rImportMeta)
	return f.importMeta(n)
}
