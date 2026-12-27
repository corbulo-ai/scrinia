package typescript

import "github.com/corbulo-ai/scrinia/internal/model"

// classInit places a class's field initialisers with the callables that run them: an
// instance field is initialised by the constructor, so a class with instance fields and no constructor gets a
// synthesised one (ECMA-262 ClassDefinitionEvaluation: constructor() {} or, derived, constructor(...args) {
// super(...args); }), and the closures and class expressions of instance initialisers are the constructor's;
// those of static initialisers run where the class is defined (D6), so they are the evaluating callable's.
func (w *declWalker) classInit(cw *classWalk, n nid) {
	s := w.s
	if w.decls[cw.idx].flags&model.DeclTypeOnly != 0 {
		return
	}
	ctor := -1
	instance, static := map[int]bool{}, map[int]bool{}
	for j := cw.idx + 1; j < len(w.decls); j++ {
		d := &w.decls[j]
		if d.parent != cw.idx {
			continue
		}
		switch {
		case d.kind == model.DeclCallable && d.sub == uint8(model.CallableConstructor) && d.body != noNode:
			ctor = j
		case d.kind == model.DeclField && runsCode(s, d):
			if d.flags&model.DeclStatic != 0 {
				static[j] = true
			} else {
				instance[j] = true
			}
		}
	}
	if ctor < 0 && len(instance) > 0 {
		ctor = w.synthCtor(cw, n)
	}
	for j := cw.idx + 1; j < len(w.decls); j++ {
		d := &w.decls[j]
		if d.kind != model.DeclTypeDecl && (d.kind != model.DeclCallable || d.sub != uint8(model.CallableClosure)) {
			continue
		}
		switch {
		case instance[d.parent]:
			d.parent = ctor
		case static[d.parent]:
			d.parent = cw.c.callable
		}
	}
}

// decoratorCode declares the closures and class expressions of the decorators of class cw and its members
// (w.decor from first on, those of nested classes aside): a decorator is evaluated where the class is defined
// (lower_decorator.go), so they are the evaluating callable's.
func (w *declWalker) decoratorCode(cw *classWalk, first int) {
	in := ctx{owner: cw.c.owner, recv: cw.c.recv, parent: cw.c.parent, callable: cw.c.callable}
	for _, dc := range w.decor[first:] {
		if w.classOf(dc.target) == cw.idx {
			w.expr(dc.expr, in, "")
		}
	}
}

// classOf is the class declaration nearest above declaration d (itself when it is one; -1: none).
func (w *declWalker) classOf(d int) int {
	for ; d >= 0; d = w.decls[d].parent {
		if w.decls[d].kind == model.DeclTypeDecl {
			return d
		}
	}
	return -1
}

// runsCode reports a class field that is defined at run time: a field declaration that is not declare'd or
// abstract (a parameter property is the constructor's own code).
func runsCode(s *syntax, d *declIR) bool {
	k := s.k(d.node)
	if k != "public_field_definition" && k != "field_definition" {
		return false
	}
	return d.flags&model.DeclTypeOnly == 0 && !s.tokenBefore(d.node, "abstract", memberField(s, d.node))
}

// synthCtor declares the constructor of a class that writes none: its site and source are the class, its receiver
// the instance; a derived class's takes any arguments (...args) and passes them to the base constructor.
func (w *declWalker) synthCtor(cw *classWalk, n nid) int {
	s := w.s
	at := w.memberCtx(cw)
	d := at.decl(model.DeclCallable, uint8(model.CallableConstructor), "constructor", n)
	d.flags, d.typ, d.synth, d.vis = model.DeclExported|model.DeclHasBody, tySynthCtor, true, model.VisibilityPublic
	d.body = s.child(n, "body")
	for _, h := range s.children(n) {
		if s.k(h) == "class_heritage" && (s.k(s.children(h)[0]) != "implements_clause") {
			d.typeNode = h // derived: (...args)
		}
	}
	i := w.add(d)
	in := ctx{owner: w.decls[i].path(), parent: i}
	r := in.decl(model.DeclParam, uint8(model.ParamReceiver), "this", n)
	r.typ, r.owner2 = tyReceiver, cw.idx
	w.add(r)
	if d.typeNode != noNode {
		a := in.decl(model.DeclParam, uint8(model.ParamRest), "args", n)
		w.add(a)
	}
	return i
}
