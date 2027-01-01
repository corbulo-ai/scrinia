package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// variables declares a module or namespace variable statement: one variable per bound name (const is
// read-only). A module-level require the header made an import also declares its variables, as tsc does for a
// JavaScript file: the import records the dependency and what the binding names, the variable is the binding's
// storage, which the module init writes with the require's value and every read reads (declWalker.add makes it the
// binding's declaration). Initialisers are walked for callables, named by an identifier binding.
func (w *declWalker) variables(n nid, c ctx) {
	s := w.s
	readOnly := s.k(n) == "lexical_declaration" && s.text(s.child(n, "kind")) == "const"
	for _, d := range s.children(n) {
		if s.k(d) != "variable_declarator" {
			continue
		}
		value := s.child(d, "value")
		for _, id := range (&binder{s: s}).patternNames(s.child(d, "name")) {
			v := c.decl(model.DeclVariable, uint8(model.VariableGlobal), s.text(id), id)
			v.binding = w.bindingOf(id)
			v.flags, v.vis = exportFlag(c)|w.typeOnly(c, false), w.moduleVis(v.parent, c)
			if readOnly {
				v.flags |= model.DeclReadOnly
			}
			if s.child(d, "name") == id {
				if v.typ, v.typeNode = annotated(s, d); v.typ == tyNone && readOnly {
					v.typ, v.typeNode = w.madeType(value, 0)
				}
				v.value = initialValue(s, value)
			}
			w.add(v)
		}
		if value == noNode {
			continue
		}
		name := ""
		if nm := s.child(d, "name"); s.k(nm) == "identifier" {
			name = s.text(nm)
		}
		w.expr(value, ctx{owner: c.owner, recv: c.recv, parent: c.parent, callable: c.callable, exported: c.exported}, name)
	}
}

// initialValue is the literal value a variable's initialiser n gives it (model.DeclaredValuesStated): a boolean or
// null literal, or a number or string constant expression as an enum member's value is folded (literals, unary and
// binary operators on them, parentheses; a name is no constant here); nil for none or any other initialiser.
func initialValue(s *syntax, n nid) *constant {
	for n != noNode && s.k(n) == "parenthesized_expression" && len(s.children(n)) == 1 {
		n = s.children(n)[0]
	}
	if n == noNode {
		return nil
	}
	switch s.k(n) {
	case "true":
		return &constant{lit: model.LitBool, bits: 1}
	case "false":
		return &constant{lit: model.LitBool}
	case "null":
		return &constant{lit: model.LitNil}
	}
	if c, ok := (&enumEval{s: s, values: map[string]constant{}}).eval(n); ok && (c.isNum || c.str) {
		return &c
	}
	return nil
}

// object declares the callables of an object literal named name: members are owned by it (nested literals extend
// the owner); a getter or setter member is an accessor field of the owner with its callable.
func (w *declWalker) object(n nid, c ctx, name string) {
	s := w.s
	owner, recv := c.owner, c.recv
	if name != "" {
		if owner != "" {
			owner += "."
		}
		owner += name
		if recv != "" {
			recv += "."
		}
		recv += name
	} else if c.callable >= 0 {
		owner, recv = w.decls[c.callable].path(), ""
	}
	in := ctx{owner: owner, recv: recv, parent: -1, callable: c.callable}
	accessors := map[string]int{}
	order := uint32(0)
	for _, p := range s.children(n) {
		switch s.k(p) {
		case "pair":
			w.expr(s.child(p, "value"), in, propertyName(s, s.child(p, "key")))
		case "method_definition":
			key := propertyName(s, s.child(p, "name"))
			sub := model.CallableClosure
			switch {
			case s.tokenBefore(p, "get", "name"):
				sub = model.CallableGetter
			case s.tokenBefore(p, "set", "name"):
				sub = model.CallableSetter
			}
			if sub == model.CallableClosure {
				w.closure(p, in, key)
				continue
			}
			acc, ok := accessors[key]
			if !ok {
				f := in.decl(model.DeclField, uint8(model.FieldAccessor), key, p)
				f.order, f.typ, f.typeNode = order, tyAccessor, p
				order++
				acc = w.add(f)
				accessors[key] = acc
			}
			g := in.decl(model.DeclCallable, uint8(sub), key, p)
			g.parent, g.typ, g.typeNode, g.body = acc, tyFunc, p, p
			if sub == model.CallableSetter {
				g.typ = tySetter
			}
			g.flags = model.DeclHasBody | w.callFlags(p)
			gi := w.add(g)
			w.body(gi, p, in)
		default:
			w.expr(p, in, "")
		}
	}
}

// exportStatement declares an export statement's declaration (export default of an anonymous function or class
// names it default), the binding a default or export = expression makes, and export as namespace.
func (w *declWalker) exportStatement(n nid, c ctx) {
	s := w.s
	ex := c
	ex.exported = true
	dflt := s.token(n, "default")
	decorators := s.all(n, "decorator")
	if d := s.child(n, "declaration"); d != noNode {
		switch s.k(d) {
		case "class_declaration", "abstract_class_declaration":
			name := s.child(d, "name")
			w.class(d, ex, "default", w.bindingOf(name), decorators)
		default:
			w.statement(d, ex)
		}
		return
	}
	if v := s.child(n, "value"); v != noNode && dflt {
		w.valueDecl(n, v, "default", ex, decorators)
		return
	}
	for _, ch := range s.children(n) {
		switch {
		case s.k(ch) == "export_clause" && c.parent >= 0 && w.decls[c.parent].kind == model.DeclNamespace && s.child(n, "source") == noNode:
			w.m.namespaceExport(c.recv, ch)
			return
		case s.token(n, "=") && s.k(ch) != "export_clause" && w.ambientModuleBody(c) && isEntityName(s, ch):
			// export = x in a declare module "m" body (@types/node's path, assert, events, stream, module): the
			// module's value is the declaration the name x states there, as a re-export of it under export=, so the
			// module's members are that namespace's (valueExport)
			d := c.decl(model.DeclImport, uint8(model.ImportReExport), "export=", n)
			d.flags = model.DeclExported
			d.target = importTarget{fact: -1, binding: -1, alias: ch}
			d.prov = model.Prov(model.BasisResolved, model.CompletenessExact)
			w.add(d)
			return
		case s.token(n, "=") && s.k(ch) != "export_clause":
			w.valueDecl(n, ch, "export=", ex, nil)
			return
		case s.token(n, "namespace") && s.k(ch) == "identifier":
			d := c.decl(model.DeclImport, uint8(model.ImportPlain), s.text(ch), n)
			d.recv, d.flags = "global", model.DeclTypeOnly
			d.target = importTarget{fact: -1, binding: -1, alias: noNode, module: true}
			w.add(d)
			return
		}
	}
}

// ambientModuleBody reports a context directly in the body of a declare module "m" (a namespace declaration whose
// name is a quoted module name).
func (w *declWalker) ambientModuleBody(c ctx) bool {
	if !c.ambient || c.parent < 0 || c.parent >= len(w.decls) {
		return false
	}
	p := &w.decls[c.parent]
	return p.kind == model.DeclNamespace && strings.HasPrefix(p.name, `"`)
}

// isEntityName reports an identifier or a dotted name of identifiers (A.B.C).
func isEntityName(s *syntax, n nid) bool {
	switch s.k(n) {
	case "identifier":
		return true
	case "member_expression", "nested_identifier":
		for _, c := range s.children(n) {
			if !isEntityName(s, c) && s.k(c) != "property_identifier" {
				return false
			}
		}
		return true
	}
	return false
}

// valueDecl declares what export default <expression> (or export = <expression>) defines: a function or class
// expression is a declaration named by the export, an identifier export declares nothing, any other value is a
// read-only binding named by the export (its callables named the same).
func (w *declWalker) valueDecl(st, v nid, name string, c ctx, decorators []nid) {
	s := w.s
	u := s.unwrap(v)
	for _, e := range w.m.es {
		if e.name == name && e.local >= 0 {
			return
		}
	}
	switch s.k(u) {
	case "function_expression", "generator_function":
		if u == v {
			w.function(u, c, name)
			return
		}
	case "class":
		if u == v {
			w.class(u, ctx{owner: c.owner, recv: c.recv, parent: -1, callable: c.callable, exported: true}, name, -1, decorators)
			return
		}
	}
	d := c.decl(model.DeclVariable, uint8(model.VariableGlobal), name, st)
	d.flags, d.vis = model.DeclExported|model.DeclReadOnly, model.VisibilityPublic
	w.add(d)
	w.expr(v, c, name)
}

// importAlias declares import x = N.y: a member import of the namespace member it names.
func (w *declWalker) importAlias(n nid, c ctx) {
	s := w.s
	ch := s.children(n)
	if len(ch) != 2 {
		return
	}
	d := c.decl(model.DeclImport, uint8(model.ImportMember), s.text(ch[0]), n)
	d.binding = w.bindingOf(ch[0])
	d.flags = exportFlag(c)
	d.target = importTarget{fact: -1, binding: -1, alias: ch[1]}
	d.prov = model.Prov(model.BasisResolved, model.CompletenessExact)
	w.add(d)
}

// imports declares the header's import facts: one import per binding (a blank import when none), a re-export
// exported; the targets are resolved when the fragment is written.
func (w *declWalker) imports() {
	for k, fc := range w.m.h.Facts {
		if !w.m.isImportFact(k) {
			continue
		}
		c := ctx{parent: -1}
		if len(fc.Bindings) == 0 {
			d := c.decl(model.DeclImport, uint8(model.ImportBlank), "", noNode)
			d.target = importTarget{fact: k, binding: -1, alias: noNode}
			w.add(d)
			continue
		}
		for j, bd := range fc.Bindings {
			sub := model.ImportMember
			switch {
			case bd.Imported == "*" && bd.Local == "":
				sub = model.ImportReExportAll
			case bd.Imported == "*" || bd.Imported == "module":
				sub = model.ImportPlain
			case fc.Form == formExport || fc.Form == formExportType:
				sub = model.ImportReExport
			}
			d := c.decl(model.DeclImport, uint8(sub), bd.Local, noNode)
			d.target = importTarget{fact: k, binding: j, alias: noNode}
			if fc.Form != formExport && fc.Form != formExportType {
				if b, ok := w.m.b.moduleBinding(bd.Local, spValue|spType); ok {
					d.binding = b
				}
			}
			w.add(d)
		}
	}
}

// cjsDecl declares a CommonJS export at its first assignment: a callable or class value named by the export,
// storage for any other value; export= of an object literal declares itself and its members' values the same
// way. A value that is a binding declares nothing (the binding is exported). A value a UMD factory returns is
// declared where the factory states it (cjsExportValue from expr), the one declaration of its node.
func (w *declWalker) cjsDecl(assign nid, e *cjsExport, c ctx) {
	if !e.factory {
		w.cjsExportValue(e, c)
	}
	w.expr(w.s.child(assign, "left"), c, "")
}

// cjsExportValue declares a CommonJS export's value under c, the context evaluating it.
func (w *declWalker) cjsExportValue(e *cjsExport, c ctx) {
	s := w.s
	at := ctx{owner: c.owner, recv: c.recv, parent: -1, callable: c.callable, exported: true}
	if e.member {
		at.owner, at.recv = "export=", "export="
	}
	w.cjsValueDecl(e, at)
	if e.object {
		inner := ctx{owner: "export=", recv: "export=", parent: -1, callable: c.callable, exported: true}
		for _, p := range s.children(s.unwrap(e.value)) {
			var me *cjsExport
			switch s.k(p) {
			case "pair":
				me = w.m.cjsOut[propertyName(s, s.child(p, "key"))]
			case "method_definition":
				me = w.m.cjsOut[propertyName(s, s.child(p, "name"))]
			}
			if me == nil || me.value == noNode {
				w.expr(p, inner, "")
				continue
			}
			w.cjsValueDecl(me, inner)
		}
	}
}

// cjsValueDecl declares one export's value under c.
func (w *declWalker) cjsValueDecl(e *cjsExport, c ctx) {
	s := w.s
	v := s.unwrap(e.value)
	switch {
	case e.local >= 0, e.fact >= 0:
		return // the binding, or the other module's export, is what is exported: nothing is declared here
	case e.object:
		d := c.decl(model.DeclVariable, uint8(model.VariableGlobal), e.name, e.first)
		d.recv, d.owner = "", ""
		d.flags, d.vis = model.DeclExported, model.VisibilityPublic
		w.add(d)
		return
	}
	if _, class := w.m.cjsClass[e]; class {
		w.exprNode(e.value, c, "") // a class stated without class syntax: its constructor function is the export (closure)
		return
	}
	switch s.k(v) {
	case "arrow_function", "function_expression", "generator_function", "method_definition":
		w.closure(v, c, e.name)
	case "class":
		w.class(v, ctx{owner: c.owner, recv: c.recv, parent: -1, callable: c.callable, exported: true}, e.name, -1, nil)
	default:
		d := c.decl(model.DeclVariable, uint8(model.VariableGlobal), e.name, e.first)
		d.flags, d.vis = model.DeclExported, model.VisibilityPublic
		w.add(d)
		w.exprNode(e.value, c, "")
	}
}
