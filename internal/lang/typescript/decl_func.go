package typescript

import "github.com/corbulo-ai/scrinia/internal/model"

// typeOnlyAbove reports a declaration whose parent chain already has no run-time value.
func (w *declWalker) typeOnlyAbove(parent int) bool {
	for p := parent; p >= 0; p = w.decls[p].parent {
		if w.decls[p].flags&model.DeclTypeOnly != 0 {
			return true
		}
	}
	return false
}

// typeOnly is the TypeOnly flag of a declaration under c that has no run-time value here.
func (w *declWalker) typeOnly(c ctx, noValue bool) model.DeclFlags {
	if (noValue || c.ambient) && !w.typeOnlyAbove(c.parent) {
		return model.DeclTypeOnly
	}
	return 0
}

// exportFlag is the Exported flag under c: an export modifier, or membership of an ambient namespace or module.
func exportFlag(c ctx) model.DeclFlags {
	if c.exported || (c.member && c.ambient) {
		return model.DeclExported
	}
	return 0
}

// function declares a function declaration or signature (a module or namespace member) with its type
// parameters, receiver, parameters and result, then the callables of its body.
func (w *declWalker) function(n nid, c ctx, name string) {
	s := w.s
	nameNode := s.child(n, "name")
	if nameNode != noNode {
		name = s.text(nameNode)
	}
	d := c.decl(model.DeclCallable, uint8(model.CallableFunction), name, n)
	d.typ, d.typeNode, d.binding = tyFunc, n, w.bindingOf(nameNode)
	d.flags = exportFlag(c) | w.typeOnly(c, s.k(n) == "function_signature") | w.callFlags(n)
	d.vis = w.moduleVis(d.parent, c)
	if body := s.child(n, "body"); body != noNode {
		d.flags |= model.DeclHasBody
		d.body = n
	}
	i := w.add(d)
	w.signature(i, n, -1, false)
	w.body(i, n, c)
}

// callFlags are a function-like node's Generic, Async and Generator flags.
func (w *declWalker) callFlags(n nid) model.DeclFlags {
	s := w.s
	var f model.DeclFlags
	if s.child(n, "type_parameters") != noNode {
		f |= model.DeclGeneric
	}
	if s.tokenBefore(n, "async", "name") || (s.child(n, "name") == noNode && s.tokenBefore(n, "async", "parameters")) {
		f |= model.DeclAsync
	}
	if k := s.k(n); k == "generator_function_declaration" || k == "generator_function" || s.tokenBefore(n, "*", "name") {
		f |= model.DeclGenerator
	}
	return f
}

// signature declares callable i's type parameters, receiver (class: the class declaration, static or not; else a
// declared this parameter), parameters and (unless a constructor or setter) its result.
func (w *declWalker) signature(i int, n nid, class int, static bool) {
	s := w.s
	at := ctx{owner: w.decls[i].path(), parent: i}
	if tp := s.child(n, "type_parameters"); tp != noNode {
		for k, p := range s.children(tp) {
			d := at.decl(model.DeclTypeParam, 0, s.text(s.child(p, "name")), p)
			d.order = uint32(k)
			if cn := s.child(p, "constraint"); cn != noNode {
				d.typ, d.typeNode = tyNode, lastChild(s, cn)
			}
			w.add(d)
		}
	}
	sub := model.CallableKind(w.decls[i].sub)
	if class >= 0 {
		d := at.decl(model.DeclParam, uint8(model.ParamReceiver), "this", n)
		d.typ, d.owner2 = tyReceiver, class
		if static {
			d.typ = tyStatic
		}
		w.add(d)
	}
	order := uint32(0)
	if ps := s.child(n, "parameters"); ps != noNode {
		for _, p := range s.children(ps) {
			if pat := s.child(p, "pattern"); pat != noNode && s.k(pat) == "this" {
				if class < 0 {
					d := at.decl(model.DeclParam, uint8(model.ParamReceiver), "this", p)
					d.typ, d.typeNode = annotated(s, p)
					w.add(d)
				}
				continue
			}
			w.param(at, p, order)
			order++
		}
	} else if p := s.child(n, "parameter"); p != noNode {
		w.param(at, p, order)
	}
	if sub == model.CallableSetter || (sub == model.CallableConstructor && !ctorReturnsObject(s, n)) {
		return
	}
	d := at.decl(model.DeclResult, uint8(model.ResultUnnamed), "", n)
	if rt := s.child(n, "return_type"); rt != noNode {
		switch s.k(rt) {
		case "type_predicate_annotation", "asserts_annotation":
			guardResult(s, rt, &d)
			w.add(d)
			return
		default:
			d.typ, d.typeNode = tyNode, lastChild(s, rt)
		}
	}
	w.add(d)
}

// param declares one formal parameter at position order: a destructured one is unnamed, a default or ? makes it
// optional, a rest parameter is variadic.
func (w *declWalker) param(at ctx, p nid, order uint32) {
	s := w.s
	sub := model.ParamPositional
	pat := s.child(p, "pattern")
	if pat == noNode {
		pat = p // the javascript grammar's plain parameter forms
	}
	def := s.child(p, "value") // the default (model.DeclDefault): its literal is the declaration's Value
	if s.k(p) == "optional_parameter" || def != noNode || s.k(pat) == "assignment_pattern" {
		sub = model.ParamOptional
		if s.k(pat) == "assignment_pattern" {
			def = s.child(pat, "right")
			pat = s.child(pat, "left")
		}
	}
	name := ""
	switch s.k(pat) {
	case "identifier":
		name = s.text(pat)
	case "rest_pattern":
		sub = model.ParamRest
		if ch := s.children(pat); len(ch) == 1 && s.k(ch[0]) == "identifier" {
			name = s.text(ch[0])
		}
	}
	d := at.decl(model.DeclParam, uint8(sub), name, p)
	d.order = order
	d.typ, d.typeNode = annotated(s, p)
	if def != noNode {
		d.flags |= model.DeclDefault
		d.value = initialValue(s, def)
	}
	i := w.add(d)
	for _, dc := range s.all(p, "decorator") {
		w.decor = append(w.decor, decorator{target: i, expr: lastChild(s, dc)})
	}
}

// guardResult makes a result the typed form of a type predicate (x is T: TypeGuard) or an assertion signature
// (asserts x is T, asserts x: Assertion): it names the guarded parameter (this for the receiver) and holds the
// proven type (none for an assertion of truthiness).
func guardResult(s *syntax, rt nid, d *declIR) {
	d.sub = uint8(model.ResultTypeGuard)
	pred := lastChild(s, rt)
	if s.k(rt) == "asserts_annotation" {
		d.sub = uint8(model.ResultAssertion)
		pred = lastChild(s, pred)
	}
	if s.k(pred) != "type_predicate" {
		d.name = s.text(pred) // asserts x
		return
	}
	d.name = s.text(s.child(pred, "name"))
	if t := s.child(pred, "type"); t != noNode {
		d.typ, d.typeNode = tyNode, t
	}
}

// annotated is the declared type of a node with a type annotation field.
func annotated(s *syntax, n nid) (typeHow, nid) {
	if t := s.child(n, "type"); t != noNode {
		if s.k(t) == "type_annotation" || s.k(t) == "opting_type_annotation" {
			return tyNode, lastChild(s, t)
		}
		return tyNode, t
	}
	return tyNone, noNode
}

// lastChild is a node's last named child (the type of an annotation, the type of a constraint).
func lastChild(s *syntax, n nid) nid {
	ch := s.children(n)
	if len(ch) == 0 {
		return noNode
	}
	return ch[len(ch)-1]
}

// body walks the parameters (their defaults and patterns run in the callable) and the body of callable i
// (declared under c) for the callables they hold.
func (w *declWalker) body(i int, n nid, c ctx) {
	s := w.s
	b := s.child(n, "body")
	if b == noNode {
		return
	}
	in := ctx{owner: w.decls[i].path(), parent: i, callable: i, ambient: c.ambient}
	w.expr(s.child(n, "parameters"), in, "")
	if s.k(b) != "statement_block" {
		w.expr(b, in, "")
		return
	}
	for _, st := range s.children(b) {
		w.expr(st, in, "")
	}
}

// closure declares a function value (an arrow, a function expression, a function declared in a callable) named
// by its binding, key or export, or anonymous: the evaluating callable is its parent.
func (w *declWalker) closure(n nid, c ctx, name string) {
	s := w.s
	if pm, ok := w.m.proto[n]; ok {
		// a function of a class stated without class syntax (exports_cjs_alias.go): declared as the export's
		// constructor function, or as the method of the name its prototype member has
		c, name = ctx{owner: pm.class, recv: pm.class, parent: -1, callable: c.callable, ambient: c.ambient, exported: true}, pm.name
	}
	d := c.decl(model.DeclCallable, uint8(model.CallableClosure), name, n)
	if name == "" && c.callable >= 0 {
		d.owner, d.recv = w.decls[c.callable].path(), ""
	}
	d.parent = c.callable
	d.typ, d.typeNode, d.body = tyFunc, n, n
	d.flags = model.DeclHasBody | exportFlag(ctx{exported: c.exported}) | w.callFlags(n)
	switch {
	case w.m.proto[n].class != "":
		d.vis = model.VisibilityPublic // a class's method stated without class syntax: public, as a class's are
	case name != "" && w.bindingLevel(c):
		// the value of a binding of the module or a namespace (const f = () => …): as visible as the binding; a
		// function value inside a function, a class or an object literal has none of its own
		d.vis = w.moduleVis(c.parent, ctx{exported: c.exported, member: c.member, ambient: c.ambient})
	}
	if s.k(n) == "arrow_function" && s.token(n, "async") {
		d.flags |= model.DeclAsync
	}
	w.body(w.add(d), n, c)
}
