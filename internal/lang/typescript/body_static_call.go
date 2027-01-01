package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// staticCall is a call's type: its callee's result (callResult's rules) for the arguments' static types; a
// callback argument is typed in the context of the parameter it is passed to, so its result can instantiate a type
// parameter.
func (f *fn) staticCall(n nid, c *sctx) model.TypeIx {
	s := f.s
	if s.optionalLink(n) {
		return f.unknown()
	}
	fnNode, argsNode := s.child(n, "function"), s.child(n, "arguments")
	if s.k(argsNode) != "arguments" {
		return f.unknown()
	}
	cs, ok := f.staticCalleeSig(fnNode, c)
	switch {
	case !ok:
		return f.unknown()
	case cs.decl >= 0:
		return f.resultOf(cs.decl)
	}
	args := s.children(argsNode)
	sig, params, bounds := f.pickSignature(cs, len(args), func(i int) model.TypeIx {
		if k := s.k(args[i]); k == "arrow_function" || k == "function_expression" || k == "spread_element" {
			return model.NoType // a callback is typed in the context the selected signature gives
		}
		return f.staticType(args[i], c)
	}, f.explicitTypeArgs(n))
	if sig == model.NoType {
		return f.unknown()
	}
	if params == nil {
		params = f.typeParamsIn(sig)
	}
	if len(params) == 0 && len(f.typeParamsIn(sig)) == 0 {
		// the signature mentions no type parameter: its result is the declared one whatever the arguments are,
		// so they are not typed (a callback argument reading the binding the call initialises is no cycle)
		return f.resultType(sig)
	}
	sub := tsubst{}
	pts := paramTypes(f, sig)
	for pass := 0; pass < 2; pass++ { // first the plain arguments, then the callbacks in the context they give
		for i, a := range args {
			if i >= len(pts) || s.k(a) == "spread_element" {
				continue
			}
			isFn := s.k(a) == "arrow_function" || s.k(a) == "function_expression"
			if isFn != (pass == 1) {
				continue
			}
			at := model.TypeIx(0)
			if isFn {
				ctx := f.subst(f.functionTerm(pts[i]), sub)
				at = f.staticFunc(a, paramTypes(f, f.callSignature(ctx, len(f.s.children(f.s.child(a, "parameters"))))), c)
			} else {
				at = f.staticType(a, c)
			}
			f.unify(pts[i], at, sub)
		}
	}
	fixUninferred(params, sub, bounds)
	return f.subst(f.resultType(sig), sub)
}

// staticCalleeSig is what callee expression fnNode states (false: a member of super or of an optional chain).
func (f *fn) staticCalleeSig(fnNode nid, c *sctx) (callSig, bool) {
	s := f.s
	cs := callSig{calleeT: model.NoType, decl: -1}
	switch e := s.unwrapParens(fnNode); s.k(e) {
	case "member_expression":
		if s.optionalLink(e) || s.k(s.child(e, "object")) == "super" {
			return cs, false
		}
		if sym, p, ok := f.staticName(s.child(e, "object"), propName(s, e)); ok {
			cs.calleeT, cs.fds = f.staticValue(sym, p)
			break
		}
		r := f.lookup(f.staticType(s.child(e, "object"), c), propName(s, e))
		cs.decl, cs.calleeT, cs.fds, cs.sigs = r.decl, r.typ, r.fds, r.sigs
	case "identifier":
		rf, ok := f.refOf(e)
		if ok && rf.kind == refBinding {
			pl := f.readPlace(rf.binding)
			if pl.kind == plGlobal && pl.decl >= 0 && f.m.decls[pl.decl].kind == model.DeclCallable {
				cs.decl = pl.decl
				return cs, true
			}
			if pl.kind == plImport {
				cs.calleeT, cs.fds = f.importValue(pl)
				return cs, true
			}
		}
		if ok && rf.kind == refGlobal {
			cs.calleeT, cs.fds = f.valueOf(f.globalValue(rf.name))
			return cs, true
		}
		cs.calleeT = f.staticType(e, c)
	default:
		cs.calleeT = f.staticType(fnNode, c)
	}
	return cs, true
}

// callSig is what a call's callee states: its declaration in the module (-1: none), its value's type, and its
// declarations outside the module with their types as the callee is read (overloads in order).
type callSig struct {
	decl    int
	calleeT model.TypeIx
	fds     []tloc
	sigs    []model.TypeIx
}

// pickSignature is signature for a static callee of nargs arguments of types argType(i) (NoType: not read).
func (f *fn) pickSignature(cs callSig, nargs int, argType func(int) model.TypeIx, typeArgs []model.TypeIx) (sig model.TypeIx,
	params []string, bounds tsubst) {
	for i, l := range cs.fds {
		if l.kind() != model.DeclCallable {
			continue
		}
		t := f.ftype(l.fr, l.typ(), nil)
		if i < len(cs.sigs) {
			t = cs.sigs[i]
		}
		if admits(f, t, nargs) {
			return f.subst(t, l.bind(typeArgs)), l.typeParams(), f.bounds(l)
		}
	}
	// the callee value's type: its one call signature the arguments select (selectOverload); where several remain,
	// none
	if left := f.selectOverload(f.callOverloads(cs.calleeT), nargs, argType); len(left) == 1 {
		return left[0].t, nil, nil
	}
	return model.NoType, nil, nil
}

// staticFunc is a function expression's or arrow's type: its declared parameter types (else those its context
// gives, ctx) and its declared result, else (callable bodies readable) the type its body returns: an expression
// body's, or the return statements' when they agree (a body without a value returns void; an async one a promise
// of it).
func (f *fn) staticFunc(n nid, ctx []model.TypeIx, c *sctx) model.TypeIx {
	s := f.s
	t := f.w.funcType(n, false)
	sp := f.tb.specs[t]
	params := map[int]model.TypeIx{}
	for k, v := range c.params {
		params[k] = v
	}
	var list []nid
	if ps := s.child(n, "parameters"); ps != noNode {
		list = s.children(ps)
	} else if p := s.child(n, "parameter"); p != noNode {
		list = []nid{p}
	}
	out := sp
	out.Members = append([]model.MemberSpec(nil), sp.Members...)
	pi := 0
	for _, p := range list {
		pat := p
		if k := s.k(p); k == "required_parameter" || k == "optional_parameter" {
			pat = s.child(p, "pattern")
			if how, _ := annotated(s, p); how == tyNode {
				pi++
				continue
			}
		}
		if s.k(pat) == "this" {
			continue
		}
		if pi < len(ctx) && f.established(ctx[pi]) {
			if b, ok := f.m.b.bindAt[pat]; ok && s.k(pat) == "identifier" {
				params[b] = ctx[pi]
			}
			if pi < len(out.Members) && out.Members[pi].Kind == model.MemberParam {
				out.Members[pi].Type = ctx[pi]
			}
		}
		pi++
	}
	if !c.bodies {
		return f.tb.Type(out)
	}
	if s.child(n, "return_type") == noNode {
		r := f.bodyResult(n, &sctx{params: params, bodies: true})
		if d, ok := f.m.index().declAt[n]; ok && f.m.decls[d].flags&model.DeclAsync != 0 {
			r = f.promiseOf(r)
		}
		for i := range out.Members {
			if out.Members[i].Kind == model.MemberResult {
				out.Members[i].Type = r
			}
		}
	}
	return f.tb.Type(out)
}

// bodyResult is the type a function's body returns (not established when its returns disagree).
func (f *fn) bodyResult(n nid, c *sctx) model.TypeIx {
	s := f.s
	body := s.child(n, "body")
	if body == noNode {
		return f.unknown()
	}
	if s.k(body) != "statement_block" {
		return f.staticType(body, c)
	}
	var rets []nid
	var walk func(x nid)
	walk = func(x nid) {
		for _, ch := range s.children(x) {
			switch s.k(ch) {
			case "return_statement":
				rets = append(rets, ch)
			case "function_declaration", "function_expression", "arrow_function", "class", "class_declaration",
				"method_definition", "generator_function", "generator_function_declaration":
				continue
			}
			walk(ch)
		}
	}
	walk(body)
	if len(rets) == 0 {
		return f.basic(model.BasicVoid)
	}
	t := model.NoType
	for _, r := range rets {
		v := f.basic(model.BasicUndefined)
		if ch := s.children(r); len(ch) > 0 {
			v = f.staticType(ch[0], c)
		}
		if t != model.NoType && v != t {
			return f.unknown()
		}
		t = v
	}
	return t
}

// staticArray is an array literal's type: an array of its elements' type when they agree (a spread of an array
// contributes its element), else an array of a type not established.
func (f *fn) staticArray(n nid, c *sctx) model.TypeIx {
	s := f.s
	elem := model.NoType
	for _, e := range s.children(n) {
		t := f.staticType(e, c)
		if s.k(e) == "spread_element" {
			ch := s.children(e)
			if len(ch) == 0 {
				return f.sliceOf(f.unknown())
			}
			if sp := f.tb.specs[f.staticType(ch[0], c)]; sp.Kind == model.TypeSlice {
				t = sp.Elem
			} else {
				return f.sliceOf(f.unknown())
			}
		}
		t = f.widen(t)
		if elem != model.NoType && t != elem {
			return f.sliceOf(f.unknown())
		}
		elem = t
	}
	if elem == model.NoType {
		elem = f.unknown()
	}
	return f.sliceOf(elem)
}

// staticObject is an object literal's type: a type literal of its named members (a pair's value, a shorthand's
// binding, a method's signature); a computed key it cannot name leaves that member out. With spreads it is the
// intersection of what is written and what is spread, the last first, as a later member replaces an earlier one; a
// spread of no established type leaves its members out.
func (f *fn) staticObject(n nid, c *sctx) model.TypeIx {
	s := f.s
	t := spec(model.TypeInterface)
	var parts []model.TypeIx
	written := func() {
		if len(t.Members) > 0 {
			parts = append(parts, f.tb.Type(t))
			t = spec(model.TypeInterface)
		}
	}
	for _, m := range s.children(n) {
		switch s.k(m) {
		case "pair":
			name := propertyName(s, s.child(m, "key"))
			if name == "" || s.k(s.child(m, "key")) == "computed_property_name" {
				continue
			}
			t.Members = append(t.Members, f.w.member(model.MemberField, name, f.widen(f.staticType(s.child(m, "value"), c)), 0))
		case "shorthand_property_identifier":
			t.Members = append(t.Members, f.w.member(model.MemberField, s.text(m), f.staticIdent(m, c), 0))
		case "method_definition":
			name := propertyName(s, s.child(m, "name"))
			if name != "" && s.k(s.child(m, "name")) != "computed_property_name" {
				t.Members = append(t.Members, f.w.member(model.MemberMethod, name, f.w.funcType(m, false), 0))
			}
		case "spread_element":
			if st := f.staticType(lastChild(s, m), c); f.established(st) && f.tb.specs[st].Kind != model.TypeBasic {
				written()
				parts = append(parts, st)
			}
		}
	}
	if len(parts) == 0 {
		return f.tb.Type(t)
	}
	written()
	if len(parts) == 1 {
		return parts[0]
	}
	out := spec(model.TypeIntersection)
	for i := len(parts) - 1; i >= 0; i-- {
		out.Members = append(out.Members, f.w.member(model.MemberTerm, "", parts[i], 0))
	}
	return f.tb.Type(out)
}
