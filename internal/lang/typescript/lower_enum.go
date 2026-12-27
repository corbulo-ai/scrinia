package typescript

import (
	"math"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Rows of enums and namespaces (stored in ConstructID: never renumber).
const (
	rEnumBody       uint16 = 60
	rEnumAssignment uint16 = 61
)

// enumDecl builds an enum's run-time object where the declaration stands, as tsc emits it ((function (E) {
// E[E["A"] = 0] = "A"; … })(E || (E = {}))): the object the binding holds, or a fresh one written to it (a merged
// declaration's second part extends the first's); each member written in order, its constant (an expression's
// value when it is not constant), and for a member whose value is no string the reverse mapping from the value
// to the name. A const or declare'd enum has no run-time object: its uses are its constants (enumAccess).
func (f *fn) enumDecl(n nid) {
	s := f.s
	d, ok := f.m.index().declAt[n]
	if !ok || f.m.decls[d].flags&model.DeclTypeOnly != 0 {
		return
	}
	b, ok := f.m.b.bindAt[s.child(n, "name")]
	if !ok {
		f.opaqueStmt(rEnumDeclaration, model.ReasonUnsupportedConstruct, n)
		return
	}
	obj := f.mergedObject(n, b)
	body := s.child(n, "body")
	f.row(rEnumBody)
	for _, m := range s.children(body) {
		vd, ok := f.m.index().declAt[m]
		if !ok {
			continue
		}
		val := f.m.decls[vd].value
		var v model.ValIx
		switch {
		case val != nil && val.str:
			v = f.strLit(m, val.text)
		case val != nil:
			v = f.numLit(m, val.num)
		case s.k(m) == "enum_assignment":
			v = f.expr(s.child(m, "value"))
		default:
			v = f.opaqueValue(rEnumDeclaration, model.ReasonTypeCheckError, m) // a member after a non-constant one needs an initialiser (TS1061)
		}
		if s.k(m) == "enum_assignment" {
			f.row(rEnumAssignment)
		}
		f.b.Ops().FieldWrite(f.stmtHead(m, syntaxExact), model.AssignReference, obj, f.tb.Sym(symOf(f.m.path, &f.m.decls[vd])), v)
		if val == nil || !val.str {
			f.b.Ops().ElemWrite(f.stmtHead(m, syntaxExact), model.StoreMember, obj, v, f.strLit(m, f.m.decls[vd].name))
		}
	}
}

// mergedObject is the object a namespace or enum declaration fills (B || (B = {})): the value binding b's name
// holds in its scope (the first declaration of the name: a merged function, class, enum or namespace), or, when
// that is undefined, a fresh object written to it.
func (f *fn) mergedObject(n nid, b int) model.ValIx {
	first := b
	if i, ok := f.m.b.in(f.m.b.binds[b].scope, f.m.b.binds[b].name, spValue); ok {
		first = i
	}
	return f.shortCircuit(n, "||", func() model.ValIx { return f.readBinding(first, n) }, func() model.ValIx {
		t := f.unknown()
		o := f.typed(f.b.Ops().ConstructObject(f.head(n, t, syntaxExact), model.ObjectPointer), t)
		f.writeBinding(first, o, n, true)
		return o
	})
}

// objectless reports binding b of a callable or block that names an enum with no run-time object: a const enum
// (its members are its constants, enumAccess; read as a value it is a type error, TS2475) or a declare'd one
// (which only a module or namespace may hold, TS1184). No variable holds it, so no closure receives it and a read
// of it is a type error's unknown value.
func (m *mod) objectless(b int) bool {
	d, ok := m.of[b]
	return ok && m.b.binds[b].kind == bEnum && !m.isGlobal(b) && m.decls[d].flags&model.DeclTypeOnly != 0
}

// enumMember reads enum member binding b inside its enum's initialisers: its constant (tsc inlines it), else the
// member of the enum's object (E.C).
func (f *fn) enumMember(n nid, b int) model.ValIx {
	m := f.m
	vd, ok := m.index().declAt[m.b.binds[b].node]
	if !ok {
		vd, ok = m.index().declAt[f.s.parent[m.b.binds[b].node]]
	}
	if !ok || m.decls[vd].kind != model.DeclVariant {
		return f.opaqueValue(rEnumDeclaration, model.ReasonUnsupportedConstruct, n)
	}
	if v, ok := f.constant(n, vd); ok {
		return v
	}
	e := m.decls[vd].parent
	eb, ok := m.b.bindAt[f.s.child(m.decls[e].node, "name")]
	if !ok {
		return f.opaqueValue(rEnumDeclaration, model.ReasonUnsupportedConstruct, n)
	}
	if i, ok := m.b.in(m.b.binds[eb].scope, m.b.binds[eb].name, spValue); ok {
		eb = i
	}
	obj := f.readBinding(eb, n)
	return f.typed(f.b.Ops().FieldRead(f.head(n, f.unknown(), syntaxExact), obj, f.tb.Sym(symOf(m.path, &m.decls[vd]))), f.unknown())
}

// constant is variant vd's constant value.
func (f *fn) constant(n nid, vd int) (model.ValIx, bool) {
	val := f.m.decls[vd].value
	switch {
	case val == nil:
		return model.NoOp, false
	case val.str:
		return f.strLit(n, val.text), true
	}
	t := f.number()
	return f.typed(f.b.Ops().Literal(f.head(n, t, syntaxExact), f.tb.Lit(model.LitFloat, math.Float64bits(val.num), ""), model.NoSym), t), true
}

// enumAccess translates E.X where E names an enum of the file: a const enum's member is its constant (no
// run-time object; a member with no constant is a type error, TS2474); any other enum's is the member of its
// object.
func (f *fn) enumAccess(obj nid, name string, n nid) (model.ValIx, bool) {
	s, m := f.s, f.m
	if s.k(obj) != "identifier" {
		return model.NoOp, false
	}
	rf, ok := f.refOf(obj)
	if !ok || rf.kind != refBinding || m.b.binds[rf.binding].kind != bEnum || rf.dynamic {
		return model.NoOp, false
	}
	bd := &m.b.binds[rf.binding]
	vd, constEnum := -1, false
	for i := range m.decls {
		e := &m.decls[i]
		if e.kind != model.DeclTypeDecl || e.sub != uint8(model.TypeDeclEnum) || e.name != bd.name {
			continue
		}
		if e.parent >= 0 && m.decls[e.parent].kind != model.DeclNamespace && m.decls[e.parent].kind != model.DeclCallable {
			continue // an enum is a member of a module, a namespace, or the callable whose body declares it
		}
		if b, ok := m.b.bindAt[s.child(e.node, "name")]; !ok || m.b.binds[b].scope != bd.scope {
			continue
		}
		constEnum = constEnum || s.token(e.node, "const")
		for j := i + 1; j < len(m.decls) && m.decls[j].parent == i; j++ {
			if m.decls[j].kind == model.DeclVariant && m.decls[j].name == name {
				vd = j
			}
		}
	}
	if vd < 0 {
		return model.NoOp, false
	}
	f.kindRow(obj)
	if constEnum {
		if v, ok := f.constant(n, vd); ok {
			return v, true
		}
		return f.opaqueValue(rEnumDeclaration, model.ReasonTypeCheckError, n), true
	}
	base := f.expr(obj)
	return f.typed(f.b.Ops().FieldRead(f.head(n, f.unknown(), syntaxExact), base, f.tb.Sym(symOf(m.path, &m.decls[vd]))), f.unknown()), true
}

// namespaceDecl builds a namespace's run-time object and runs its body where the declaration stands, as tsc emits
// it ((function (N) { … })(N || (N = {}))): the object the name holds (a merged function, class, enum or earlier
// namespace) or a fresh one; namespace A.B fills A's member B (A.B || (A.B = {})). Its statements run in order
// (a member that is not exported is a global of the unit); an exported variable is the object's member only (tsc
// emits N.x for it: namespaceOf), each other exported value declaration is written to the object as its member
// where it stands. A namespace that declares only types has no run-time object.
func (f *fn) namespaceDecl(n nid) {
	s := f.s
	name := s.child(n, "name")
	parts := []nid{name}
	if s.k(name) == "nested_identifier" {
		parts = (&binder{s: s}).nestedParts(name)
	}
	d, ok := f.m.index().declAt[parts[len(parts)-1]] // a namespace declaration's node is its name
	if !ok || f.m.decls[d].flags&model.DeclTypeOnly != 0 || !instantiated(s, n) {
		return
	}
	var obj model.ValIx
	for i, p := range parts {
		b, ok := f.m.b.bindAt[p]
		if !ok {
			f.opaqueStmt(rInternalModule, model.ReasonUnsupportedConstruct, n)
			return
		}
		if i == 0 {
			obj = f.mergedObject(n, b)
			continue
		}
		inner, ok := f.m.of[b]
		if !ok {
			f.opaqueStmt(rInternalModule, model.ReasonUnsupportedConstruct, n)
			return
		}
		outer, field := obj, f.tb.Sym(symOf(f.m.path, &f.m.decls[inner]))
		obj = f.shortCircuit(n, "||", func() model.ValIx {
			return f.typed(f.b.Ops().FieldRead(f.head(n, f.unknown(), syntaxExact), outer, field), f.unknown())
		}, func() model.ValIx {
			t := f.unknown()
			o := f.typed(f.b.Ops().ConstructObject(f.head(n, t, syntaxExact), model.ObjectPointer), t)
			f.b.Ops().FieldWrite(f.stmtHead(n, syntaxExact), model.AssignReference, outer, field, o)
			return o
		})
		f.writeBinding(b, obj, n, true)
	}
	body := s.child(n, "body")
	if sc, ok := f.m.b.scopeAt[n]; ok {
		f.hoist(sc, body)
	}
	for _, st := range s.children(body) {
		if f.overBudget(st) {
			return
		}
		f.stmt(st, "")
		f.ensure()
		f.exportToNamespace(st, obj)
	}
}

// exportToNamespace writes, after an export statement of a namespace body, each function, class, enum or namespace
// it declares to the namespace object as the member (N.g = g); an exported variable already is that member.
func (f *fn) exportToNamespace(st nid, obj model.ValIx) {
	s := f.s
	if s.k(st) != "export_statement" {
		return
	}
	decl := s.child(st, "declaration")
	if decl == noNode {
		return
	}
	var names []nid
	switch s.k(decl) {
	case "function_declaration", "generator_function_declaration", "class_declaration", "abstract_class_declaration", "enum_declaration":
		names = append(names, s.child(decl, "name"))
	case "internal_module":
		if nm := s.child(decl, "name"); s.k(nm) == "identifier" && instantiated(s, decl) {
			names = append(names, nm)
		}
	}
	for _, nm := range names {
		b, ok := f.m.b.bindAt[nm]
		if !ok {
			continue
		}
		dd, ok := f.m.of[b]
		if !ok || f.m.decls[dd].flags&model.DeclTypeOnly != 0 {
			continue
		}
		var v model.ValIx
		if c, ok := f.bindingCallee(nm, b); ok && f.m.b.binds[b].kind == bFunction {
			v = c.v // a function declaration nothing rewrites: its reference
		} else {
			v = f.readBinding(b, nm)
		}
		f.b.Ops().FieldWrite(f.stmtHead(nm, syntaxExact), model.AssignReference, obj, f.tb.Sym(symOf(f.m.path, &f.m.decls[dd])), v)
	}
}

// instantiated reports a namespace with run-time values (TypeScript's instantiated module): a statement that is
// no interface, type alias, declare'd declaration, const enum or namespace declaring only types.
func instantiated(s *syntax, n nid) bool {
	for _, st := range s.children(s.child(n, "body")) {
		if s.k(st) == "export_statement" {
			if d := s.child(st, "declaration"); d != noNode {
				st = d
			}
		}
		switch s.k(st) {
		case "interface_declaration", "type_alias_declaration", "ambient_declaration", "comment":
		case "enum_declaration":
			if !s.token(st, "const") {
				return true
			}
		case "internal_module", "module":
			if instantiated(s, st) {
				return true
			}
		case "expression_statement":
			if ch := s.children(st); len(ch) == 1 && s.k(ch[0]) == "internal_module" {
				if instantiated(s, ch[0]) {
					return true
				}
				continue
			}
			return true
		default:
			return true
		}
	}
	return false
}
