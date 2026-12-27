package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// A value is typed by what constructed it. new F(…) where F is a function of the module makes an object whose
// members are F's prototype's: the functions the module assigns to F.prototype are declared as F's methods
// (prototypes, exports_cjs_alias.go classWrapper), so a member call on the object names F's method, as a call on a
// class's instance does. this inside such a function, and inside F itself, is an F. A local declared without a
// value and assigned once holds what that assignment gives it. Nothing here guesses: a local assigned twice, or
// one handed to other code before its members are used, has no type from its construction.

// prototypes reads the module-level statements F.prototype.m = function (…) { … } where F is a function declared
// at module level that nothing rewrites: the function is F's method m, and F is a class named F.
func (m *mod) prototypes() {
	s := m.s
	for _, st := range s.children(s.root()) {
		if s.k(st) != "expression_statement" {
			continue
		}
		a := s.children(st)
		if len(a) != 1 || s.k(a[0]) != "assignment_expression" || !s.token(a[0], "=") {
			continue
		}
		left, right := s.child(a[0], "left"), s.unwrap(s.child(a[0], "right"))
		if s.k(left) != "member_expression" || s.k(right) != "function_expression" || s.k(s.child(left, "property")) != "property_identifier" {
			continue
		}
		proto := s.child(left, "object")
		if s.k(proto) != "member_expression" || s.text(s.child(proto, "property")) != "prototype" {
			continue
		}
		i, ok := m.b.refAt[s.child(proto, "object")]
		if !ok || m.b.refs[i].kind != refBinding {
			continue
		}
		bd := &m.b.binds[m.b.refs[i].binding]
		fn := s.parent[bd.node]
		if bd.kind != bFunction || bd.written || s.k(fn) != "function_declaration" || s.parent[fn] != s.root() {
			continue
		}
		m.classFunction(fn, bd.name)
		m.proto[right] = protoMember{class: bd.name, name: s.text(s.child(left, "property"))}
	}
}

// classFunction records that function node fn is the constructor of the class named class (stated without class
// syntax).
func (m *mod) classFunction(fn nid, class string) {
	if m.proto == nil {
		m.proto, m.cjsClass, m.protoCtor = map[nid]protoMember{}, map[*cjsExport]nid{}, map[nid]string{}
	}
	m.protoCtor[fn] = class
}

// protoClass is the class a callable's node belongs to as a function of a class stated without class syntax: its
// constructor function or a function of its prototype ("" for any other callable).
func (m *mod) protoClass(n nid) string {
	if c, ok := m.protoCtor[n]; ok {
		return c
	}
	return m.proto[n].class
}

// classType is the type of the instances of the module's class named class.
func (f *fn) classType(class string) model.TypeIx {
	return f.named(translate.SymSpec{Kind: model.SymType, Pkg: f.m.path, Name: class})
}

// functionClass reads the constructor of a new expression that is a function of the module used as a class: an
// identifier bound to a function declaration nothing rewrites, whose body returns no object of its own (new then
// yields the fresh object). The type of what new makes.
func (f *fn) functionClass(ctor nid) (model.TypeIx, bool) {
	s := f.s
	ctor = s.unwrapParens(ctor)
	if s.k(ctor) != "identifier" {
		return model.NoType, false
	}
	rf, ok := f.refOf(ctor)
	if !ok || rf.kind != refBinding || rf.dynamic {
		return model.NoType, false
	}
	bd := &f.m.b.binds[rf.binding]
	fn := s.parent[bd.node]
	if bd.kind != bFunction || bd.written || s.k(fn) != "function_declaration" || ctorReturnsObject(s, fn) {
		return model.NoType, false
	}
	class, ok := f.m.protoCtor[fn]
	if !ok {
		return model.NoType, false // a function with no prototype function of the module: no member is declared
	}
	return f.classType(class), true
}

// constructedLocal is the type of local b from the one construction it holds: declared without a value and
// assigned once, by new of a class or of a function used as one. ok is false for any other binding.
func (f *fn) constructedLocal(b int, c *sctx) (model.TypeIx, bool) {
	s := f.s
	v, single := f.m.heldValue(b)
	if !single {
		return model.NoType, false
	}
	if d := s.parent[f.m.b.binds[b].node]; s.child(d, "value") != noNode {
		return model.NoType, false // declared with its value: the declaration's type (initType)
	}
	if s.k(s.unwrapParens(v)) != "new_expression" || !f.onlyMembers(b) {
		return model.NoType, false
	}
	t := f.staticType(v, c)
	return t, f.established(t)
}

// rebuiltLater reports a binding of a JavaScript file declared with new …(…) that is assigned again or handed to
// other code: JavaScript checks no assignment, so the binding is not known to hold an object of that class when a
// member of it is called. (TypeScript's checker holds every assignment to the declared type.)
func (f *fn) rebuiltLater(b int) bool {
	s := f.s
	bd := &f.m.b.binds[b]
	d := s.parent[bd.node]
	if s.dialect != DialectJavaScript || s.k(d) != "variable_declarator" || s.child(d, "name") != bd.node {
		return false
	}
	v := s.child(d, "value")
	if v == noNode || s.k(s.unwrapParens(v)) != "new_expression" {
		return false
	}
	nv := s.unwrapParens(v)
	if cl, ok := f.classTarget(s.child(nv, "constructor")); ok {
		if _, _, obj := f.functionNew(cl, nv); obj {
			return false // a function run by new returning an object: its value is that call's result, typed as a call's
		}
	}
	return bd.written || !f.onlyMembers(b)
}

// onlyMembers reports whether every use of binding b, besides the writes that give it its value, reads or calls a
// member of it: the object is handed to no other code, which could replace its members, and is stored nowhere.
func (f *fn) onlyMembers(b int) bool {
	s := f.s
	for i := range f.m.b.refs {
		rf := &f.m.b.refs[i]
		if rf.kind != refBinding || rf.binding != b || rf.write {
			continue
		}
		p := s.parent[rf.node]
		if s.k(p) != "member_expression" || s.child(p, "object") != rf.node {
			return false
		}
		if up := s.parent[p]; s.k(up) == "assignment_expression" && s.child(up, "left") == p {
			return false // a member of it is written: its members are no longer only its class's
		}
	}
	return true
}
