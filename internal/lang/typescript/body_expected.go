package typescript

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// The type the code around an expression expects of it (TypeScript's contextual type, checker getContextualType): what
// types the parameters of a function written there without annotations, and what an object literal written there is an
// implementation of. It is read from the syntax around the expression and the signatures in reach, never from a
// callable's body: a function of the module's own code (export const signIn = endpoint("/sign-in", async (ctx) => …)) is a
// group of its own, whose key holds just that (contextView).

// expected is the type the code around expression n expects of it (not established when it states none).
func (f *fn) expected(n nid) model.TypeIx {
	if t, ok := f.expects[n]; ok {
		return t
	}
	if f.expects == nil {
		f.expects = map[nid]model.TypeIx{}
	}
	f.expects[n] = f.unknown() // asked for again while it is being read: the expression's type decides itself
	t := f.expectedIn(n, f.s.parent[n])
	f.expects[n] = t
	return t
}

// expectedIn is expected for expression n of parent p.
func (f *fn) expectedIn(n, p nid) model.TypeIx {
	s := f.s
	if p == noNode {
		return f.unknown()
	}
	declared := func() model.TypeIx {
		if how, tn := annotated(s, p); how == tyNode && s.child(p, "value") == n {
			return f.w.typ(tn)
		}
		return f.unknown()
	}
	switch s.k(p) {
	case "parenthesized_expression":
		return f.expected(p)
	case "as_expression", "satisfies_expression":
		if ch := s.children(p); len(ch) > 1 && ch[0] == n && s.text(ch[len(ch)-1]) != "const" {
			return f.w.typ(ch[len(ch)-1])
		}
		return f.expected(p)
	case "variable_declarator":
		if how, _ := annotated(s, p); how != tyNode && s.child(p, "value") == n {
			return f.expectedOfBinding(p)
		}
		return declared()
	case "public_field_definition", "required_parameter", "optional_parameter":
		return declared()
	case "assignment_expression":
		if l := s.unwrap(s.child(p, "left")); s.child(p, "right") == n && !isPattern(s, l) {
			return f.staticType(l, &sctx{})
		}
	case "pair":
		if s.child(p, "value") == n {
			return f.expectedMember(s.parent[p], s.child(p, "key"))
		}
	case "object":
		switch s.k(n) {
		case "method_definition":
			return f.expectedMember(p, s.child(n, "name"))
		case "shorthand_property_identifier":
			return f.expectedMember(p, n)
		}
	case "array":
		if sp := f.tb.specs[f.functionTerm(f.expected(p))]; sp.Kind == model.TypeSlice && s.k(n) != "spread_element" {
			return sp.Elem
		}
	case "ternary_expression":
		if s.child(p, "condition") != n {
			return f.expected(p)
		}
	case "binary_expression":
		if op := f.opText(p); op == "||" || op == "??" || op == "&&" && s.child(p, "right") == n {
			return f.expected(p)
		}
	case "return_statement":
		if fnNode := s.functionOf(p); fnNode != noNode {
			return f.expectedResult(fnNode)
		}
	case "arrow_function":
		if s.child(p, "body") == n {
			return f.expectedResult(p)
		}
	case "arguments":
		return f.expectedArgument(s.parent[p], p, n)
	}
	return f.unknown()
}

// expectedOfBinding is the one type the code expects of the value of an unannotated const that declarator p declares, where
// the callable declaring it hands it on (const store = { take() {…} }; return store;): not established when it is handed
// on nowhere, or where types differ.
func (f *fn) expectedOfBinding(p nid) model.TypeIx {
	s := f.s
	b, ok := f.m.b.bindAt[s.child(p, "name")]
	if !ok || f.m.b.binds[b].kind != bConst || f.m.b.binds[b].written {
		return f.unknown()
	}
	if v := s.unwrap(s.child(p, "value")); s.k(v) != "object" {
		return f.unknown() // a function's or a call's value has a type of its own
	}
	out, home := model.NoType, s.functionOf(p)
	for _, i := range f.m.refsOf(b) {
		at := f.m.b.refs[i].node
		if s.functionOf(at) != home {
			continue // in another callable, whose body is not read here
		}
		t := f.expected(at)
		if !f.established(t) || t == out {
			continue
		}
		if out != model.NoType {
			return f.unknown()
		}
		out = t
	}
	if out == model.NoType {
		return f.unknown()
	}
	return out
}

// functionOf is the innermost function node around n (noNode at the module's level).
func (s *syntax) functionOf(n nid) nid {
	for p := s.parent[n]; p != noNode; p = s.parent[p] {
		if _, ok := functionLike[s.k(p)]; ok {
			return p
		}
	}
	return noNode
}

// refsOf are the references of binding b, in source order.
func (m *mod) refsOf(b int) []int {
	x := m.index()
	if x.refsOf == nil {
		x.refsOf = map[int][]int{}
		for i := range m.b.refs {
			if rf := &m.b.refs[i]; rf.kind == refBinding && !rf.typ && !rf.write {
				x.refsOf[rf.binding] = append(x.refsOf[rf.binding], i)
			}
		}
	}
	return x.refsOf[b]
}

// expectedMember is the type the type expected of object literal o gives the member of key.
func (f *fn) expectedMember(o, key nid) model.TypeIx {
	if f.s.k(o) != "object" || f.s.k(key) == "computed_property_name" {
		return f.unknown()
	}
	return f.lookup(f.expected(o), propertyName(f.s, key)).typ
}

// expectedResult is the type function node fnNode has to return: its declared result, else the result of the function type
// expected of it; of an async function, what its promise is fulfilled with.
func (f *fn) expectedResult(fnNode nid) model.TypeIx {
	s := f.s
	k := s.k(fnNode)
	if k == "generator_function" || k == "generator_function_declaration" || s.token(fnNode, "*") {
		return f.unknown() // what it returns is the iteration's last value, which its declared type wraps
	}
	t := f.unknown()
	if rt := s.child(fnNode, "return_type"); rt != noNode {
		if s.k(rt) != "type_annotation" {
			return t
		}
		t = f.w.typ(rt)
	} else {
		t = f.resultType(f.expectedSignature(fnNode))
	}
	if d, ok := f.m.index().declAt[fnNode]; ok && f.m.decls[d].flags&model.DeclAsync != 0 {
		if a, ok := f.awaited(f.promiseTerm(t)); ok {
			return a
		}
		return f.unknown()
	}
	return t
}

// promiseTerm is the promise among the terms of t (Promise<T> | T, what a function that may be async returns), else t.
func (f *fn) promiseTerm(t model.TypeIx) model.TypeIx {
	sp, ok := f.tb.specs[t]
	if !ok || sp.Kind != model.TypeUnion {
		return t
	}
	for _, m := range sp.Members {
		if ms := f.tb.specs[m.Type]; ms.Kind == model.TypeInstance {
			if s := f.tb.syms[ms.Sym]; s.Pkg == "globalThis" && (s.Name == "Promise" || s.Name == "PromiseLike") {
				return m.Type
			}
		}
	}
	return t
}

// expectedSignature is the signature function node fnNode is typed in: the call signature of the type expected of it.
func (f *fn) expectedSignature(fnNode nid) model.TypeIx {
	n := 0
	if d, ok := f.m.index().declAt[fnNode]; ok {
		n = f.arity(d)
	}
	return f.callSignature(f.functionTerm(f.expected(fnNode)), n)
}

// context is the types the code around closure d gives its parameters: what the call passing it established when the
// group translated that call (contextualize), else those of the type expected of it.
func (f *fn) context(d int) ([]model.TypeIx, bool) {
	if ps, ok := f.g.ctx[d]; ok {
		out := make([]model.TypeIx, len(ps))
		for i, p := range ps {
			out[i] = f.imported(p)
		}
		return out, true
	}
	n := f.m.decls[d].node
	if !isFunction(f.s, n) && f.s.k(n) != "method_definition" {
		return nil, false
	}
	sig := f.expectedSignature(n)
	if sig == model.NoType {
		return nil, false
	}
	return paramTypes(f, sig), true
}

// expectedArgument is the type call (or new expression) n, of arguments list, expects of its argument arg: its
// parameter's type in the signature the other arguments select, its type parameters instantiated by them. Where they
// leave several signatures, the type those agree on (meet).
func (f *fn) expectedArgument(n, list, arg nid) model.TypeIx {
	s := f.s
	args, at := s.children(list), -1
	for i, a := range args {
		if s.k(a) == "spread_element" {
			return f.unknown() // the positions after it are not known, and a function that takes one is rarely typed by it
		}
		if a == arg {
			at = i
		}
	}
	if at < 0 {
		return f.unknown()
	}
	var cands []overloadSig
	switch s.k(n) {
	case "call_expression":
		cs, ok := f.staticCalleeSig(s.child(n, "function"), &sctx{})
		if !ok {
			return f.unknown()
		}
		if cs.decl >= 0 {
			cands = []overloadSig{{t: f.w.declType(cs.decl)}}
		} else if cands = f.declOverloads(cs.fds, cs.sigs); len(cands) == 0 {
			cands = f.callOverloads(cs.calleeT)
		}
	case "new_expression":
		c, ok := f.classTarget(s.child(n, "constructor"))
		if !ok {
			return f.unknown()
		}
		if c.sym.Pkg == f.m.path {
			cands = []overloadSig{{t: c.ctorType}}
		} else if r := f.lookup(f.named(c.sym), "constructor"); r.ok {
			cands = f.declOverloads(r.fds, r.sigs)
		}
	}
	types := make([]model.TypeIx, len(args))
	for i, a := range args {
		types[i] = model.NoType
		if i != at && !isFunction(s, a) {
			types[i] = f.staticType(a, &sctx{})
		}
	}
	left := f.selectOverload(cands, len(args), func(i int) model.TypeIx { return types[i] })
	typeArgs := f.explicitTypeArgs(n)
	out := model.NoType
	for _, o := range left {
		sig := o.sig(f, typeArgs)
		ps := paramTypes(f, sig)
		sub := tsubst{}
		for i, p := range ps {
			if i < len(types) && types[i] != model.NoType {
				f.unify(p, types[i], sub)
			}
		}
		fixUninferred(o.typeParams(f, sig), sub, o.bounds(f))
		t := f.unknown()
		switch last := len(ps) - 1; {
		case f.tb.specs[sig].Flags&model.TypeVariadic != 0 && at >= last && last >= 0:
			if sp := f.tb.specs[ps[last]]; sp.Kind == model.TypeSlice {
				t = f.subst(sp.Elem, sub)
			}
		case at <= last:
			t = f.subst(ps[at], sub)
		}
		if out == model.NoType {
			out = t
		} else {
			out = f.meetCallback(out, t)
		}
	}
	if out == model.NoType {
		return f.unknown()
	}
	return out
}

// meetCallback is what two overloads agree on that they expect of an argument: meet, or, where both expect a function, a function of
// the parameters they agree on, position by position (sharedContext, of a function written there).
func (f *fn) meetCallback(a, b model.TypeIx) model.TypeIx {
	if out := f.meet(a, b); f.established(out) {
		return out
	}
	sa, sb := f.callSignature(f.functionTerm(a), -1), f.callSignature(f.functionTerm(b), -1)
	if sa == model.NoType || sb == model.NoType {
		return f.unknown()
	}
	sp, other := f.tb.specs[sa], paramTypes(f, sb)
	sp.Members = slices.Clone(sp.Members)
	at := 0
	for i, m := range sp.Members {
		switch {
		case m.Kind == model.MemberResult:
			sp.Members[i].Type = f.meet(m.Type, f.resultType(sb))
			continue
		case m.Kind != model.MemberParam:
			continue
		case at < len(other):
			sp.Members[i].Type = f.meet(m.Type, other[at])
		default:
			sp.Members[i].Type = f.unknown()
		}
		at++
	}
	return f.tb.Type(sp)
}

// isFunction reports a function expression or an arrow, parenthesised or not.
func isFunction(s *syntax, n nid) bool {
	k := s.k(s.unwrapParens(n))
	return k == "arrow_function" || k == "function_expression" || k == "generator_function"
}

// expectedMemberSym is the member key of the type expected of object literal o, when a declaration of the repository
// states it: a value written for key there is a value of that member. A library's type is no such declaration: what
// its options mean is the catalogue's.
func (f *fn) expectedMemberSym(o nid, key string) (translate.SymSpec, bool) {
	r := f.lookup(f.expected(o), key)
	if !r.ok || r.accessor || !repositoryPkg(r.pkg) || f.g.p.libraryModule(r.pkg) || r.decl < 0 && len(r.fds) == 0 && !f.established(r.typ) {
		return translate.SymSpec{}, false
	}
	kind := model.SymField
	if r.method {
		kind = model.SymMethod
	}
	return f.symOf(r, kind, key), true
}

// contextView is what the types expected of closure d of the module's own code rest on outside its source: the code
// around it as far as expected reads it, and what each name used there resolves to. A closure of a callable has none of
// its own: its group's source holds it.
func (m *mod) contextView(d int, w *fragWriter) (text []byte, names map[string]bool) {
	s := m.s
	names = map[string]bool{}
	see := func(n nid) {
		if n == noNode {
			return
		}
		text = append(append(text, s.signatureText(n, noNode)...), 0)
		for _, rf := range m.b.refsIn(s, s.start[n], s.end[n]) {
			switch rf.kind {
			case refBinding:
				names[m.bindingLine(rf.binding, w)] = true
			case refGlobal:
				names[w.globalLine(rf.name, rf.typ)] = true
			case refThis, refArguments:
			}
		}
	}
	n := m.decls[d].node
	if !isFunction(s, n) && s.k(n) != "method_definition" {
		return nil, names
	}
	for p := s.parent[n]; p != noNode; n, p = p, s.parent[p] {
		text = append(append(text, s.k(p)...), 0)
		switch s.k(p) {
		case "parenthesized_expression", "object", "ternary_expression", "binary_expression":
		case "arrow_function":
			see(s.child(p, "return_type"))
		case "array":
		case "pair":
			see(s.child(p, "key"))
		case "arguments":
			call := s.parent[p]
			see(s.child(call, "function"))
			see(s.child(call, "constructor"))
			see(s.child(call, "type_arguments"))
			for i, a := range s.children(p) {
				if a == n {
					text = append(text, byte(i))
				} else {
					see(a)
				}
			}
			p = call
		case "as_expression", "satisfies_expression":
			see(lastChild(s, p))
		case "variable_declarator", "public_field_definition", "required_parameter", "optional_parameter":
			see(s.child(p, "type"))
			return text, names
		case "assignment_expression":
			see(s.child(p, "left"))
			return text, names
		default:
			return text, names
		}
	}
	return text, names
}
