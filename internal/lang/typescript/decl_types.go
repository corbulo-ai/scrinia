package typescript

import (
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// iface declares an interface: its type (its structure: the extended interfaces embedded, then its own members),
// its type parameters, each extended interface as a BaseExtends row in order (the declared bases inheritance and
// dispatch read; the embedded members are the structure assignability reads), and its properties and methods as
// member declarations.
func (w *declWalker) iface(n nid, c ctx) {
	s := w.s
	name := s.text(s.child(n, "name"))
	d := c.decl(model.DeclTypeDecl, uint8(model.TypeDeclInterface), name, n)
	d.typ, d.typeNode, d.extends, d.binding = tyObject, s.child(n, "body"), s.firstOfKind(n, "extends_type_clause"), w.bindingOf(s.child(n, "name"))
	d.flags, d.vis = exportFlag(c)|w.typeOnly(c, true), w.moduleVis(d.parent, c)
	if s.child(n, "type_parameters") != noNode {
		d.flags |= model.DeclGeneric
	}
	i := w.add(d)
	w.typeParams(i, n)
	if d.extends != noNode {
		for k, t := range s.children(d.extends) {
			w.base(i, model.BaseExtends, uint32(k), tyNode, t)
		}
	}
	recv := name
	if c.recv != "" {
		recv = c.recv + "." + name
	}
	at := ctx{owner: w.decls[i].path(), recv: recv, parent: i, callable: c.callable}
	if body := s.child(n, "body"); body != noNode {
		w.typeMembers(at, body)
	}
}

// typeMembers declares the properties and methods of an interface's body or of the object types an alias names, in
// order, a name once.
func (w *declWalker) typeMembers(at ctx, bodies ...nid) {
	s := w.s
	order := uint32(0)
	in := map[string]int{} // a member's name → the body that declared it
	for b, body := range bodies {
		for _, m := range s.children(body) {
			name := propertyName(s, s.child(m, "name"))
			if first, ok := in[name]; ok && first != b {
				continue // a & { x } & { x: T }: one member, the first body's
			}
			switch s.k(m) {
			case "property_signature":
				in[name] = b
				f := at.decl(model.DeclField, uint8(model.FieldNamed), name, m)
				f.typ, f.typeNode = annotated(s, m)
				f.flags, f.order, f.vis = model.DeclExported, order, model.VisibilityPublic // an interface's members are public
				if s.token(m, "readonly") {
					f.flags |= model.DeclReadOnly
				}
				order++
				w.add(f)
			case "method_signature":
				in[name] = b
				f := at.decl(model.DeclCallable, uint8(model.CallableInterfaceMethod), name, m)
				f.typ, f.typeNode, f.flags, f.vis = tyFunc, m, model.DeclExported, model.VisibilityPublic
				w.add(f)
			}
		}
	}
}

// alias declares a type alias with its aliased type and type parameters, and the members of the object types it is written
// with (type Context = Base & { store: Store }) as an interface's: accesses name them on the alias (literalLookup).
func (w *declWalker) alias(n nid, c ctx) {
	s := w.s
	d := c.decl(model.DeclTypeDecl, uint8(model.TypeDeclAlias), s.text(s.child(n, "name")), n)
	d.typ, d.typeNode, d.binding = tyNode, s.child(n, "value"), w.bindingOf(s.child(n, "name"))
	d.flags, d.vis = exportFlag(c)|w.typeOnly(c, true), w.moduleVis(d.parent, c)
	if s.child(n, "type_parameters") != noNode {
		d.flags |= model.DeclGeneric
	}
	i := w.add(d)
	w.typeParams(i, n)
	if w.m.library {
		return // what a library's options and results mean is the catalogue's, by the names it gives them
	}
	recv := joinRecv(c.recv, w.decls[i].name)
	w.typeMembers(ctx{owner: w.decls[i].path(), recv: recv, parent: i, callable: c.callable}, w.objectTypes(s.child(n, "value"))...)
}

// objectTypes are the object types type node n is, or is an intersection of; none for a mapped type.
func (w *declWalker) objectTypes(n nid) []nid {
	s := w.s
	switch s.k(n) {
	case "parenthesized_type":
		return w.objectTypes(lastChild(s, n))
	case "intersection_type":
		var out []nid
		for _, c := range s.children(n) {
			out = append(out, w.objectTypes(c)...)
		}
		return out
	case "object_type":
		return []nid{n}
	}
	return nil
}

// enum declares an enum and its members as variants with their constant values (a const or declare'd enum has no
// run-time object).
func (w *declWalker) enum(n nid, c ctx) {
	s := w.s
	name := s.text(s.child(n, "name"))
	d := c.decl(model.DeclTypeDecl, uint8(model.TypeDeclEnum), name, n)
	d.binding = w.bindingOf(s.child(n, "name"))
	d.flags, d.vis = exportFlag(c)|w.typeOnly(c, s.token(n, "const")), w.moduleVis(d.parent, c)
	i := w.add(d)
	at := ctx{owner: w.decls[i].path(), recv: joinRecv(c.recv, name), parent: i, callable: c.callable} // a member's printed owner is its enum
	ev := &enumEval{s: s, enum: name, values: map[string]constant{}}
	body := s.child(n, "body")
	if body == noNode {
		return
	}
	for _, m := range s.children(body) {
		nameNode, value := m, noNode
		if s.k(m) == "enum_assignment" {
			nameNode, value = s.child(m, "name"), s.child(m, "value")
		}
		v := at.decl(model.DeclVariant, 0, propertyName(s, nameNode), m)
		v.flags = model.DeclExported
		v.value = ev.member(v.name, value)
		w.add(v)
		if value != noNode {
			w.expr(value, at, "")
		}
	}
}

// namespace declares a namespace (namespace A.B declares A, then B inside it, exported) or an ambient module
// ('x', its name quoted), then its body's declarations as its members.
func (w *declWalker) namespace(n nid, c ctx) {
	s := w.s
	name := s.child(n, "name")
	var parts []nid
	quoted := ""
	switch s.k(name) {
	case "string":
		v, _ := s.str(name)
		quoted = strconv.Quote(v)
		c.ambient = true
	case "nested_identifier":
		parts = (&binder{s: s}).nestedParts(name)
	default:
		parts = []nid{name}
	}
	in := c
	declare := func(label string, at nid, binding int, exported bool) {
		in.exported = exported
		d := in.decl(model.DeclNamespace, 0, label, at)
		d.binding = binding
		d.flags, d.vis = exportFlag(in)|w.typeOnly(in, false), w.moduleVis(d.parent, in)
		if at == n && quoted != "" {
			d.vis = model.VisibilityPublic // an ambient module: any module names it by its specifier
		}
		i := w.add(d)
		recv := label
		if in.recv != "" {
			recv = in.recv + "." + label
		}
		in = ctx{owner: w.decls[i].path(), recv: recv, parent: i, callable: c.callable, ambient: in.ambient, member: true}
	}
	if quoted != "" {
		declare(quoted, n, -1, false)
	}
	for k, p := range parts {
		declare(s.text(p), p, w.bindingOf(p), k > 0 || c.exported)
	}
	if body := s.child(n, "body"); body != noNode {
		for _, st := range s.children(body) {
			w.statement(st, in)
		}
	}
}

// global declares a declare global block: a namespace of global declarations.
func (w *declWalker) global(b nid, c ctx) {
	d := c.decl(model.DeclNamespace, 0, "global", b)
	d.flags = w.typeOnly(c, true)
	i := w.add(d)
	in := ctx{owner: w.decls[i].path(), recv: "global", parent: i, callable: c.callable, ambient: true, member: true}
	for _, st := range w.s.children(b) {
		w.statement(st, in)
	}
}

// merge flags DeclMerged on the parts of a declaration declared more than once in one scope: interfaces with
// interfaces, enums with enums, namespaces with namespaces and with a function, class or enum, classes with
// interfaces. A function's overloads are one part.
func (w *declWalker) merge() {
	type key struct {
		parent int
		name   string
	}
	groups := map[key][]int{}
	var keys []key
	for i, d := range w.decls {
		mergeable := d.kind == model.DeclNamespace || (d.kind == model.DeclTypeDecl && d.sub != uint8(model.TypeDeclAlias)) ||
			(d.kind == model.DeclCallable && d.sub == uint8(model.CallableFunction))
		if !mergeable || d.name == "" {
			continue
		}
		k := key{d.parent, d.name}
		if _, ok := groups[k]; !ok {
			keys = append(keys, k)
		}
		groups[k] = append(groups[k], i)
	}
	for _, k := range keys {
		parts, fn := 0, false
		for _, i := range groups[k] {
			if w.decls[i].kind == model.DeclCallable {
				if fn {
					continue
				}
				fn = true
			}
			parts++
		}
		if parts < 2 {
			continue
		}
		for _, i := range groups[k] {
			w.decls[i].flags |= model.DeclMerged
		}
	}
}
