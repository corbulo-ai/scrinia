package rust

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// expr translates an expression for its value (NoOp for one of type ()).
func (x *bx) expr(n treesitter.Node) model.ValIx { return x.exprWant(n, nil) }

// exprWant translates an expression whose type the context fixes (want: an annotation, a parameter, a field, the
// other operand), which a literal without a suffix takes.
func (x *bx) exprWant(n treesitter.Node, want *rt) model.ValIx {
	if x.diverged() {
		return model.NoOp // an earlier operand of the enclosing expression diverged: this one never runs
	}
	switch k := x.w.kind(n); k {
	case "parenthesized_expression":
		if c, ok := n.NamedChild(0); ok {
			return x.exprWant(c, want)
		}
		return model.NoOp
	case "integer_literal", "float_literal", "string_literal", "raw_string_literal", "char_literal", "boolean_literal":
		return x.literal(n, want)
	case "unit_expression":
		return model.NoOp
	case "identifier", "scoped_identifier", "self", "generic_function":
		return x.pathValue(n, want)
	case "tuple_expression":
		return x.tuple(n, want)
	case "array_expression":
		return x.array(n, want)
	case "struct_expression":
		return x.structLit(n)
	case "field_expression":
		return x.fieldRead(n)
	case "index_expression":
		return x.indexRead(n)
	case "unary_expression":
		return x.unary(n, want)
	case "reference_expression":
		return x.reference(n, want)
	case "binary_expression":
		return x.binary(n, want)
	case "assignment_expression":
		if _, ok := x.prefixInclusive(n); ok {
			return x.rangeExpr(n, want)
		}
		x.assign(n)
		return model.NoOp
	case "compound_assignment_expr":
		x.compound(n)
		return model.NoOp
	case "type_cast_expression":
		return x.cast(n)
	case "call_expression":
		return x.call(n, want)
	case "try_expression":
		return x.try(n)
	case "await_expression":
		c := x.nth(n, 0)
		v := x.expr(c)
		return x.b.Ops().Await(x.headP(n, nil, open(model.ReasonMissingType)), v)
	case "range_expression":
		return x.rangeExpr(n, want)
	case "closure_expression", "async_block":
		return x.closure(n, want)
	case "const_block":
		x.constant++
		defer func() { x.constant-- }()
		return x.blockValue(n, want)
	case "block", "unsafe_block":
		return x.blockValue(n, want)
	case "if_expression":
		return x.ifExpr(n, want)
	case "match_expression":
		return x.match(n, want)
	case "loop_expression", "while_expression", "for_expression":
		return x.loop(n, want)
	case "break_expression":
		x.breakExpr(n)
		return model.NoOp
	case "continue_expression":
		x.continueExpr(n)
		return model.NoOp
	case "return_expression":
		x.returnExpr(n)
		return model.NoOp
	case "macro_invocation":
		return x.macro(n, want)
	}
	return x.opaque(n, model.ReasonUnsupportedConstruct, x.rowOfNode(n))
}

// diverged reports that control does not reach here: an operand of the expression being translated returned,
// broke, continued or called a function that never returns (its type is !). The operands after it never run and
// the operation itself never happens, so neither is translated; the statement after it starts an unreachable
// block (ensure).
func (x *bx) diverged() bool { return !x.b.Live() }

// Rows the body walk names.
const (
	rMacroCall uint16 = 79
	rBlock     uint16 = 130
)

// rowOfNode is a node's kind row (the syntax gap row for a kind the table does not hold).
func (x *bx) rowOfNode(n treesitter.Node) uint16 {
	for _, r := range table {
		if r.kind == x.w.kind(n) && r.Name == r.kind {
			return r.No
		}
	}
	return rSyntaxGap
}

// opaque is a value this stage does not translate (a macro invocation: R10/R14), with its record.
func (x *bx) opaque(n treesitter.Node, r model.Reason, row uint16) model.ValIx {
	return x.opaqueOf(n, r, row, nil) // the value of what is not translated has no known type
}

// opaqueOf is an opaque value whose type the construct fixes (t; nil when unknown).
func (x *bx) opaqueOf(n treesitter.Node, r model.Reason, row uint16, t *rt) model.ValIx {
	return x.opaqueAt(x.site(n), r, row, t)
}

// opaqueAt is opaqueOf at a site that is no node's (a name inside a string literal).
func (x *bx) opaqueAt(site model.Site, r model.Reason, row uint16, t *rt) model.ValIx {
	rw, ok := rowByNo(row)
	if !ok {
		x.fail("opaque value at %d: no row %d", site.Start, row)
	}
	x.provs[model.ValIx(x.b.NumOps())] = open(r)
	v := x.b.OpaqueValue(translate.OpaqueSpec{Row: rw.Row, Kind: model.OpaqueValue, Reason: r,
		Open: model.LayerControl | model.LayerValue | model.LayerCall, Site: site, Sym: model.NoSym,
		Type: x.tyOf(t)}, open(r))
	return x.typedV(v, t)
}

// literal is a literal constant: its suffix's type, else the type the context fixes when it is of the literal's
// class (an integer literal takes an integer or float type, a float literal a float type), else none (inference
// from later use is not done: R16).
func (x *bx) literal(n treesitter.Node, want *rt) model.ValIx {
	text := x.w.text(n)
	var t *rt
	switch x.w.kind(n) {
	case "integer_literal":
		t = suffixType(text)
		if t == nil && want != nil && want.kind == model.TypeBasic && (want.basic == model.BasicInt || want.basic == model.BasicUint || want.basic == model.BasicFloat) {
			t = want
		}
	case "float_literal":
		t = suffixType(text)
		if t == nil && want.isBasic(model.BasicFloat) {
			t = want
		}
	case "boolean_literal":
		t = basicT(model.BasicBool, 0)
	case "char_literal":
		t = basicT(model.BasicUint, 32)
		if strings.HasPrefix(text, "b") {
			t = basicT(model.BasicUint, 8) // a byte literal is a u8
		}
	default:
		if !strings.HasPrefix(text, "b") {
			t = ptrT(basicT(model.BasicString, 0)) // a byte string: &[u8; N], its type not stated here
		}
	}
	lv, err := literalValue(x.w.kind(n), text)
	if err != nil {
		x.fail("%v", err)
	}
	return x.typedV(x.b.Ops().Literal(x.head(n, t), x.b.Lit(lv.kind, lv.bits, lv.text), model.NoSym), t)
}

// valuePath resolves a value path: a local first (one name), then the crate, a workspace crate or std.
func (x *bx) valuePath(n treesitter.Node) (resolved, bool) {
	segs, ok := x.valueSegments(n)
	if !ok {
		return resolved{reason: model.ReasonUnsupportedConstruct}, false
	}
	r := x.resolvePath(x.tc, x.selfPath(segs), nsValue|nsType)
	if len(r.assoc) == 0 {
		// the path's last name is the value: a module or type of the same name is another item (sqlx's root holds
		// the module query, the macro query! and the function query)
		var vals []entry
		for _, e := range r.entries {
			if e.ns&nsValue != 0 {
				vals = append(vals, e)
			}
		}
		if len(vals) > 0 {
			r.entries = vals
		}
	}
	return r, true
}

// genericSelf is the type before the last name of `T::<A>::name` (Reference, "Paths in expressions": a segment's
// generic arguments follow `::`).
func (x *bx) genericSelf(n treesitter.Node) (treesitter.Node, bool) {
	if x.w.kind(n) != "scoped_identifier" {
		return treesitter.Node{}, false
	}
	p, ok := x.child(n, "path")
	return p, ok && x.w.kind(p) == "generic_type"
}

// valueSegments are the names of a value path, its generic arguments left out (genericSelf).
func (x *bx) valueSegments(n treesitter.Node) ([]string, bool) {
	p, ok := x.genericSelf(n)
	if !ok {
		return x.typeSegments(n)
	}
	segs, ok := x.typeSegments(x.must(p, "type"))
	if !ok {
		return nil, false
	}
	return append(segs, x.w.text(x.must(n, "name"))), true
}

// selfPath replaces a leading Self by the path of the impl's self type when it is a type of the crate.
func (x *bx) selfPath(segs []string) []string {
	if len(segs) < 2 || segs[0] != "Self" || x.tc.self == nil {
		return segs
	}
	s := x.tc.self.symOfT()
	if s == nil || s.Pkg != x.unitID {
		return segs
	}
	return append(append([]string{"crate"}, strings.Split(s.Name, "::")...), segs[1:]...)
}

// pathValue is the value a path names: a local's (Use), a const's or static's (GlobalRead), a function's
// (FuncRef), a unit struct's or unit variant's (a fresh object), or an associated function of a type.
func (x *bx) pathValue(n treesitter.Node, want *rt) model.ValIx {
	if x.w.kind(n) == "generic_function" {
		f := x.must(n, "function")
		return x.pathValue(f, want)
	}
	if x.w.kind(n) == "identifier" || x.w.kind(n) == "self" {
		if l, ok := x.lookupLocal(x.hyg(x.w.text(n), n)); ok {
			x.moveOut(l) // a local's value used whole moves it (a droppable one is then not dropped)
			x.used(l, n, want)
			return x.typedV(x.b.Ops().Use(x.headP(n, l.t, syn), l.ix), l.t)
		}
	}
	if self, tr, name, ok := x.qualifiedPath(n); ok {
		return x.qualifiedRef(n, self, tr, name)
	}
	if self, name, ok := x.paramPath(n); ok {
		return x.paramRef(n, self, name)
	}
	if prim, name, ok := x.primitivePath(n); ok {
		return x.primitiveRef(n, prim, name)
	}
	r, ok := x.valuePath(n)
	e, picked := pick(r.entries)
	if !ok || !picked {
		return x.unresolvedValue(n, r.reason)
	}
	if len(r.assoc) > 0 {
		return x.assocRef(n, e, r.assoc)
	}
	switch e.kind {
	case eConst, eStatic:
		return x.globalRead(x.site(n), e)
	case eFn:
		return x.funcRef(n, e)
	case eStruct, eVariant:
		return x.construct(n, e, nil, want)
	}
	if e.external {
		return x.funcRef(n, e)
	}
	return x.unresolvedValue(n, model.ReasonTypeCheckError)
}

// globalRead reads the const or static e at site: typed when the unit reads its crate's declarations, Open
// MissingDependency for one of a crate it does not read.
func (x *bx) globalRead(site model.Site, e entry) model.ValIx {
	var vs varSig
	ce := x.envOf(e.crate)
	if ce != nil {
		vs = ce.vars[e.path]
	}
	h := model.OpHead{Site: site, Prov: syn, Type: x.tyOf(vs.t)}
	switch {
	case e.external || ce == nil:
		h.Prov = open(model.ReasonMissingDependency)
	case vs.t != nil && vs.t.kind != model.TypeUnresolved:
		h.Prov = typed
	}
	return x.typedV(x.b.Ops().GlobalRead(h, x.b.Sym(translate.SymSpec{Kind: e.symKind(), Pkg: e.crate, Name: e.path})), vs.t)
}

// unresolvedValue is a path that names no value: an opaque value with an unresolved record.
func (x *bx) unresolvedValue(n treesitter.Node, r model.Reason) model.ValIx {
	if r == model.ReasonInvalid {
		r = model.ReasonTypeCheckError
	}
	v := x.opaque(n, r, x.rowOfNode(n))
	x.b.Unresolved(model.UnresolvedCallee, x.w.text(n), r, x.site(n), model.NoSym, v)
	return v
}

// funcRef is a function value: Exact for a function whose crate's signatures the unit reads (its own, std's, a
// stub's: its declared signature typed), Open MissingDependency for one of another crate.
func (x *bx) funcRef(n treesitter.Node, e entry) model.ValIx {
	sym := translate.SymSpec{Kind: model.SymFunction, Pkg: e.crate, Name: e.path}
	var t *rt
	p := typed
	ce := x.envOf(e.crate)
	switch {
	case e.external || ce == nil:
		sym.Kind, p = model.SymUnknown, open(model.ReasonMissingDependency)
		if !e.external {
			sym.Kind = model.SymFunction // a workspace crate's: link resolves it through its exports
			p = typed
		}
	default:
		if s, ok := ce.fns[fnKey(e.path)]; ok {
			t = sigType(s)
		}
	}
	if p.Compl == model.CompletenessExact {
		p = x.stubProv(e.crate, p)
	}
	v := x.typedV(x.b.Ops().FuncRef(x.headP(n, t, p), model.FuncRefFunction, x.b.Sym(sym), model.NoOp), t)
	x.provs[v] = p
	return v
}

// sigType is a signature's function type (parameters, then the result).
func sigType(s *fnSig) *rt {
	t := &rt{kind: model.TypeFunc}
	for _, p := range s.params {
		t.mems = append(t.mems, rmem{kind: model.MemberParam, t: p})
	}
	if s.result != nil {
		t.mems = append(t.mems, rmem{kind: model.MemberResult, t: s.result})
	}
	return t
}

// cast is v as T: a conversion to T; the operand keeps its own type.
func (x *bx) cast(n treesitter.Node) model.ValIx {
	val := x.must(n, "value")
	v := x.expr(val)
	if x.diverged() {
		return model.NoOp
	}
	if v == model.NoOp { // an operand that gives no value here, though the cast shows that it has one
		v = x.opaque(val, model.ReasonNotBuilt, x.rowOfNode(val))
	}
	x.explainNode(val, nil) // `x as T` does not constrain x's type
	t := x.fieldType(n, "type", x.tc)
	return x.typedV(x.b.Ops().Convert(x.head(n, t), model.ConvertValue, v), t)
}

// funcParts are a function type's parameters and result.
func funcParts(t *rt) (params []*rt, result *rt) {
	if t == nil || t.kind != model.TypeFunc {
		return nil, nil
	}
	for _, m := range t.mems {
		if m.kind == model.MemberParam {
			params = append(params, m.t)
		}
		if m.kind == model.MemberResult {
			result = m.t
		}
	}
	return params, result
}
