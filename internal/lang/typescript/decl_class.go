package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// classWalk is one class body being declared.
type classWalk struct {
	idx       int    // the class declaration
	path      string // its key path (its members' owner)
	recv      string // its printed name (namespace-qualified)
	order     uint32 // next field position
	accessors map[string]int
	pending   []nid // decorators met before the next member
	c         ctx   // the class's own context
}

// class declares a class (a declaration, or a class expression named by its binding or export) with its type
// parameters, heritage, members and decorators. A class expression's parent is the callable that evaluates it.
func (w *declWalker) class(n nid, c ctx, name string, binding int, decorators []nid) {
	s := w.s
	if nm := s.child(n, "name"); nm != noNode {
		name = s.text(nm)
	}
	d := c.decl(model.DeclTypeDecl, uint8(model.TypeDeclClass), name, n)
	if s.k(n) == "class" && c.parent < 0 && s.k(s.parent[n]) != "export_statement" {
		d.parent = c.callable // a class expression is a value the callable evaluates
	}
	d.binding = binding
	d.flags = exportFlag(c) | w.typeOnly(c, false)
	d.vis = w.moduleVis(d.parent, c) // a class expression a callable evaluates has none
	if s.child(n, "type_parameters") != noNode {
		d.flags |= model.DeclGeneric
	}
	i := w.add(d)
	first := len(w.decor)
	for _, dc := range append(decorators, s.all(n, "decorator")...) {
		w.decor = append(w.decor, decorator{target: i, expr: lastChild(s, dc)})
	}
	cw := &classWalk{idx: i, path: w.decls[i].path(), recv: name, accessors: map[string]int{}, c: c}
	if c.recv != "" {
		cw.recv = c.recv + "." + name
	}
	w.typeParams(i, n)
	for _, h := range s.children(n) {
		if s.k(h) == "class_heritage" {
			w.heritage(cw, h)
		}
	}
	if body := s.child(n, "body"); body != noNode {
		for _, m := range s.children(body) {
			w.member(cw, m)
		}
		if s.dialect == DialectJavaScript {
			w.assignedFields(cw, body)
		}
	}
	w.classInit(cw, n)
	w.decoratorCode(cw, first)
}

// typeParams declares a generic declaration's type parameters.
func (w *declWalker) typeParams(i int, n nid) {
	s := w.s
	tp := s.child(n, "type_parameters")
	if tp == noNode {
		return
	}
	at := ctx{owner: w.decls[i].path(), parent: i}
	for k, p := range s.children(tp) {
		d := at.decl(model.DeclTypeParam, 0, s.text(s.child(p, "name")), p)
		d.order = uint32(k)
		if cn := s.child(p, "constraint"); cn != noNode {
			d.typ, d.typeNode = tyNode, lastChild(s, cn)
		}
		w.add(d)
	}
}

// heritage declares the class's bases: the extends clause's expression as its one BaseExtends row (members
// inherited and overridable; an expression other than a name is a base computed at run time), each implements
// entry as a BaseImplements row in order (a contract tsc checks; nothing inherited).
func (w *declWalker) heritage(cw *classWalk, h nid) {
	s := w.s
	extends := func(value nid, n nid) {
		w.base(cw.idx, model.BaseExtends, 0, tyHeritage, n)
		w.expr(value, ctx{owner: cw.c.owner, parent: cw.c.parent, callable: cw.c.callable}, "")
	}
	for _, ch := range s.children(h) {
		switch s.k(ch) {
		case "extends_clause":
			extends(s.child(ch, "value"), ch)
		case "implements_clause":
			for k, t := range s.children(ch) {
				w.base(cw.idx, model.BaseImplements, uint32(k), tyNode, t)
			}
		default: // the javascript grammar: the heritage is the expression itself
			extends(ch, h)
		}
	}
}

// base declares one base of type declaration i: of kind k at position order, its type built as how from n.
func (w *declWalker) base(i int, k model.BaseKind, order uint32, how typeHow, n nid) {
	d := ctx{owner: w.decls[i].path(), parent: i}.decl(model.DeclBase, uint8(k), "", n)
	d.typ, d.typeNode, d.order = how, n, order
	w.add(d)
}

// memberCtx is the context of a class's members.
func (w *declWalker) memberCtx(cw *classWalk) ctx {
	return ctx{owner: cw.path, recv: cw.recv, parent: cw.idx, callable: cw.c.callable, ambient: cw.c.ambient}
}

// private reports a member not visible outside its class: private, protected or a #name.
func (w *declWalker) private(m nid) bool {
	s := w.s
	if am := s.firstOfKind(m, "accessibility_modifier"); am != noNode && s.text(am) != "public" {
		return true
	}
	return strings.HasPrefix(s.text(memberName(s, m)), "#")
}

// memberName is a class member's name node (the javascript grammar names a field's "property").
func memberName(s *syntax, m nid) nid {
	if n := s.child(m, "name"); n != noNode {
		return n
	}
	return s.child(m, "property")
}

// member declares one class body member.
func (w *declWalker) member(cw *classWalk, m nid) {
	s := w.s
	at := w.memberCtx(cw)
	vis := model.DeclExported
	if w.private(m) {
		vis = 0
	}
	static := s.tokenBefore(m, "static", "name")
	switch s.k(m) {
	case "decorator":
		cw.pending = append(cw.pending, m)
		return
	case "method_definition", "method_signature", "abstract_method_signature":
		w.method(cw, m, at, vis, static)
	case "public_field_definition", "field_definition":
		w.field(cw, m, at, vis, static)
	case "class_static_block":
		in := ctx{owner: cw.c.owner, parent: cw.c.parent, callable: cw.c.callable}
		if b := s.child(m, "body"); b != noNode {
			for _, st := range s.children(b) {
				w.expr(st, in, "")
			}
		}
	}
	cw.pending = nil
}

// method declares a method, constructor, getter or setter (an overload signature or abstract method has no
// body: TypeOnly).
func (w *declWalker) method(cw *classWalk, m nid, at ctx, vis model.DeclFlags, static bool) {
	s := w.s
	name := propertyName(s, s.child(m, "name"))
	sub := model.CallableMethod
	switch {
	case s.tokenBefore(m, "get", "name"):
		sub = model.CallableGetter
	case s.tokenBefore(m, "set", "name"):
		sub = model.CallableSetter
	case name == "constructor" && !static:
		sub = model.CallableConstructor
	}
	d := at.decl(model.DeclCallable, uint8(sub), name, m)
	d.flags, d.vis = vis|w.callFlags(m), w.memberVisibility(m)
	d.typ, d.typeNode = tyFunc, m
	switch sub {
	case model.CallableConstructor:
		d.typ = tyCtor
	case model.CallableSetter:
		d.typ = tySetter
	case model.CallableInvalid, model.CallableFunction, model.CallableMethod, model.CallableInterfaceMethod,
		model.CallableClosure, model.CallableInitFunc, model.CallablePackageInit, model.CallableGetter, model.CallableModifier, model.CallableImplicitGetter, model.CallableReceive, model.CallableFallback:
	}
	if static {
		d.flags |= model.DeclStatic
	} else if sub != model.CallableConstructor && !strings.HasPrefix(name, "#") {
		// every instance member but a #name one a subclass may replace: a call of it dispatches (SurfaceClass)
		d.flags |= model.DeclVirtual
	}
	if s.child(m, "body") != noNode {
		d.flags |= model.DeclHasBody
		d.body = m
	} else if !w.typeOnlyAbove(cw.idx) {
		d.flags |= model.DeclTypeOnly
	}
	if sub == model.CallableGetter || sub == model.CallableSetter {
		d.parent = w.accessor(cw, at, name, static, m, vis)
	}
	i := w.add(d)
	for _, dc := range append(cw.pending, s.all(m, "decorator")...) { // a field's (and the javascript grammar's method's) are its children
		w.decor = append(w.decor, decorator{target: i, expr: lastChild(s, dc)})
	}
	w.signature(i, m, cw.idx, static)
	if sub == model.CallableConstructor {
		w.parameterProperties(cw, m, at)
	}
	w.body(i, m, at)
}

// accessor is the accessor field of a get/set pair (made at its first half).
func (w *declWalker) accessor(cw *classWalk, at ctx, name string, static bool, m nid, vis model.DeclFlags) int {
	key := name
	if static {
		key = "static " + name
	}
	if i, ok := cw.accessors[key]; ok {
		return i
	}
	d := at.decl(model.DeclField, uint8(model.FieldAccessor), name, m)
	d.order, d.flags, d.typ, d.typeNode, d.vis = cw.order, vis, tyAccessor, m, w.memberVisibility(m)
	if static {
		d.flags |= model.DeclStatic
	}
	cw.order++
	i := w.add(d)
	cw.accessors[key] = i
	return i
}

// parameterProperties declares the fields a constructor's modified parameters declare.
func (w *declWalker) parameterProperties(cw *classWalk, m nid, at ctx) {
	s := w.s
	ps := s.child(m, "parameters")
	if ps == noNode {
		return
	}
	for _, p := range s.children(ps) {
		am := s.firstOfKind(p, "accessibility_modifier")
		ro := s.token(p, "readonly")
		if am == noNode && !ro && !s.token(p, "override") {
			continue
		}
		pat := s.child(p, "pattern")
		if s.k(pat) != "identifier" {
			continue
		}
		d := at.decl(model.DeclField, uint8(model.FieldNamed), s.text(pat), p)
		d.order = cw.order
		cw.order++
		d.typ, d.typeNode = annotated(s, p)
		if am == noNode || s.text(am) == "public" {
			d.flags |= model.DeclExported
		}
		d.vis = accessibility(s, am)
		if ro {
			d.flags |= model.DeclReadOnly
		}
		w.add(d)
	}
}

// field declares a class field (an accessor field declares its getter and setter over hidden storage); its
// initialiser runs with the instance (static: the class) as this, and an arrow there is named by the field.
func (w *declWalker) field(cw *classWalk, m nid, at ctx, vis model.DeclFlags, static bool) {
	s := w.s
	name := propertyName(s, memberName(s, m))
	sub := model.FieldNamed
	if s.tokenBefore(m, "accessor", "name") {
		sub = model.FieldAccessor
	}
	d := at.decl(model.DeclField, uint8(sub), name, m)
	d.order, d.flags, d.vis = cw.order, vis, w.memberVisibility(m)
	cw.order++
	d.typ, d.typeNode = annotated(s, m)
	if static {
		d.flags |= model.DeclStatic
	}
	if s.tokenBefore(m, "readonly", "name") {
		d.flags |= model.DeclReadOnly
	}
	if s.tokenBefore(m, "declare", "name") && !w.typeOnlyAbove(cw.idx) {
		d.flags |= model.DeclTypeOnly
	}
	if strings.HasPrefix(name, "#") {
		// a #private field: only code inside the class body names it, by the class's private name (ECMA-262
		// PrivateIdentifier, privateLookup); no value of another shape, computed key or reflection reaches it
		d.flags |= model.DeclNominalMembers
	}
	i := w.add(d)
	for _, dc := range append(cw.pending, s.all(m, "decorator")...) { // a field's (and the javascript grammar's method's) are its children
		w.decor = append(w.decor, decorator{target: i, expr: lastChild(s, dc)})
	}
	if sub == model.FieldAccessor {
		for _, k := range []struct {
			sub model.CallableKind
			typ typeHow
		}{{model.CallableGetter, tyGetter}, {model.CallableSetter, tySynthSet}} {
			g := at.decl(model.DeclCallable, uint8(k.sub), name, m)
			g.parent, g.typ, g.body = i, k.typ, m
			g.flags, g.vis = vis|model.DeclHasBody, w.memberVisibility(m)
			if static {
				g.flags |= model.DeclStatic
			}
			w.add(g)
		}
	}
	if v := s.child(m, "value"); v != noNode {
		w.expr(v, ctx{owner: cw.path, recv: cw.recv, parent: i, callable: i}, name)
	}
}

// assignedFields declares the instance properties a JavaScript class creates by assignment, as tsc infers them for
// a JavaScript file: every `this.x = …` in the constructor or an instance method (at any depth of its body, through
// arrow functions, whose this is the method's; not inside a nested function, class or object method, whose this is
// another value) declares field x of the class, public, untyped, in source order after the declared members. A
// name the class already declares as an instance member (field, method, accessor or parameter property) declares
// nothing: the assignment writes that member.
func (w *declWalker) assignedFields(cw *classWalk, body nid) {
	s := w.s
	declared := map[string]bool{}
	for i := cw.idx + 1; i < len(w.decls); i++ {
		d := &w.decls[i]
		if d.parent == cw.idx && (d.kind == model.DeclField || d.kind == model.DeclCallable) && d.flags&model.DeclStatic == 0 {
			declared[d.name] = true
		}
	}
	at := w.memberCtx(cw)
	var walk func(x nid)
	walk = func(x nid) {
		for _, ch := range s.children(x) {
			switch s.k(ch) {
			case "function_declaration", "function_expression", "function", "generator_function",
				"generator_function_declaration", "class", "class_declaration", "method_definition":
				continue // its own this
			case "assignment_expression":
				left := s.unwrapParens(s.child(ch, "left"))
				if s.k(left) == "member_expression" && s.k(s.child(left, "object")) == "this" {
					if p := s.child(left, "property"); s.k(p) == "property_identifier" && !declared[s.text(p)] {
						name := s.text(p)
						declared[name] = true
						d := at.decl(model.DeclField, uint8(model.FieldNamed), name, left)
						d.order, d.flags, d.vis = cw.order, model.DeclExported, model.VisibilityPublic // a field this.x = … makes is public
						cw.order++
						w.add(d)
					}
				}
			}
			walk(ch)
		}
	}
	for _, m := range s.children(body) {
		if s.k(m) != "method_definition" || s.tokenBefore(m, "static", "name") {
			continue
		}
		if b := s.child(m, "body"); b != noNode {
			walk(b)
		}
	}
}

// ctorReturnsObject reports a constructor whose own body (not a nested function or class) has a return of a value
// that may be an object: new then yields that object instead of the fresh one (ECMA-262 [[Construct]]). A bare
// return, or one of a primitive literal, leaves the fresh object as the value. Such a constructor has a result.
func ctorReturnsObject(s *syntax, ctor nid) bool {
	body := s.child(ctor, "body")
	if body == noNode {
		return false
	}
	found := false
	var walk func(x nid)
	walk = func(x nid) {
		for _, ch := range s.children(x) {
			switch s.k(ch) {
			case "return_statement":
				if args := s.children(ch); len(args) > 0 && !primitiveLiteral(s, s.unwrapParens(args[0])) {
					found = true
				}
			case "function_declaration", "function_expression", "arrow_function", "class", "class_declaration",
				"method_definition", "generator_function", "generator_function_declaration":
				continue
			}
			walk(ch)
		}
	}
	walk(body)
	return found
}

// primitiveLiteral reports a literal of a primitive value (a regular expression literal is an object).
func primitiveLiteral(s *syntax, n nid) bool {
	switch s.k(n) {
	case "number", "string", "template_string", "true", "false", "null", "undefined":
		return true
	case "identifier":
		return s.text(n) == "undefined"
	}
	return false
}
