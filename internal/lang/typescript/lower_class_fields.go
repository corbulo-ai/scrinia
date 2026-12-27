package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// ctorPrelude starts a constructor: a base class's constructor initialises its
// instance fields at entry; a derived class's does when its super() returns (afterSuper); a synthesised
// constructor of a derived class first passes its arguments to the base constructor (super(...args)).
func (f *fn) ctorPrelude() {
	c := f.m.decls[f.decl].parent
	if c < 0 || f.m.decls[c].kind != model.DeclTypeDecl {
		return
	}
	derived := f.classDerived(c)
	if f.m.decls[f.decl].synth && derived {
		f.synthSuper(c)
		return
	}
	if !derived {
		f.fieldInit(c)
	}
}

// afterSuper initialises the instance fields of a derived class's constructor when its super() returns (a super
// call inside a closure of the constructor initialises them there: not modeled).
func (f *fn) afterSuper() {
	if f.kind != model.CallableConstructor {
		return
	}
	if c := f.m.decls[f.decl].parent; c >= 0 && f.m.decls[c].kind == model.DeclTypeDecl {
		f.fieldInit(c)
	}
}

// synthSuper is a synthesised derived constructor's body: super(...args), then the fields.
func (f *fn) synthSuper(c int) {
	s := f.s
	at := s.child(f.node, "body")
	t := f.sliceOf(f.unknown())
	l := f.b.Local(nil, "args", t, model.LocalParam, f.site(f.node))
	f.ltype[l] = t
	args := f.typed(f.b.Ops().Param(f.head(f.node, t, syntaxExact), model.ParamRest, l, 0), t)
	this := f.use(f.node, f.locals[localKey{kind: keyThis, id: f.scope}], 0, syntaxExact)
	sup := f.superRef(at, "constructor", this)
	h := f.head(f.node, f.none(), f.superProv(at))
	h.Flags = model.OpSpread
	f.typed(f.b.Ops().Call(h, model.CallPlain, sup, this, args), f.none())
	f.fieldInit(c)
}

// fieldInit initialises the instance fields of class c on this, as tsc emits them: with define semantics
// (useDefineForClassFields) the parameter properties are defined (undefined), then every field in order (its
// initialiser, or undefined), then the parameter properties are assigned their parameters (to the own data
// property just defined: no setter runs); with assign semantics an accessor field's storage and a private field
// are defined first, then the parameter properties and the fields with initialisers are assigned in order (an
// assignment may run a setter: Overloadable). Initialisers run with this the instance.
func (f *fn) fieldInit(c int) {
	s, m := f.s, f.m
	l, ok := f.locals[localKey{kind: keyThis, id: f.scope}]
	if !ok {
		return
	}
	cls := &m.decls[c]
	f.locals[localKey{kind: keyThis, id: m.b.scopeAt[cls.node]}] = l // this of the field initialisers
	this := func(at nid) model.ValIx { return f.use(at, l, 0, syntaxExact) }
	define, derived := f.defineFields(), f.classDerived(c)
	recv := joinRecv(cls.recv, cls.name)
	props, fields := f.instanceFields(c)
	private := func(d int) bool { return strings.HasPrefix(m.decls[d].name, "#") }
	if define {
		for _, p := range props {
			f.fieldWrite(m.decls[p].node, p, this(m.decls[p].node), f.undefined(m.decls[p].node), false)
		}
		for _, d := range fields {
			at := m.decls[d].node
			f.row(rFieldInstance(s, at))
			obj := this(at)
			v := f.fieldValue(at)
			f.fieldWrite(at, d, obj, v, false)
		}
		for _, p := range props {
			at := m.decls[p].node
			f.fieldWrite(at, p, this(at), f.paramValue(at), false)
		}
		return
	}
	for _, d := range fields {
		at := m.decls[d].node
		switch {
		case f.isStorage(d):
			f.row(rFieldInstance(s, at))
			obj := this(at)
			v := f.fieldValue(at)
			f.fieldWrite(at, d, obj, v, false)
		case private(d):
			f.fieldWrite(at, d, this(at), f.undefined(at), false)
		}
	}
	for _, p := range props {
		at := m.decls[p].node
		obj := this(at)
		f.fieldWrite(at, p, obj, f.paramValue(at), f.mayRunSetter(recv, m.decls[p].name, derived, false))
	}
	for _, d := range fields {
		at := m.decls[d].node
		if f.isStorage(d) || s.child(at, "value") == noNode {
			continue
		}
		f.row(rFieldInstance(s, at))
		obj := this(at)
		v := f.fieldValue(at)
		f.fieldWrite(at, d, obj, v, !private(d) && f.mayRunSetter(recv, m.decls[d].name, derived, false))
	}
}

// instanceFields are class c's parameter properties (of this constructor) and its instance fields that run code,
// each in declaration order.
func (f *fn) instanceFields(c int) (props, fields []int) {
	s, m := f.s, f.m
	ps := s.child(f.node, "parameters")
	for j := c + 1; j < len(m.decls); j++ {
		d := &m.decls[j]
		if d.parent != c || d.kind != model.DeclField || d.flags&model.DeclStatic != 0 {
			continue
		}
		switch {
		case ps != noNode && s.parent[d.node] == ps:
			props = append(props, j)
		case runsCode(s, d):
			fields = append(fields, j)
		}
	}
	return props, fields
}

// paramValue is the value of the parameter a parameter property names.
func (f *fn) paramValue(p nid) model.ValIx {
	pat := f.s.child(p, "pattern")
	if b, ok := f.m.b.bindAt[pat]; ok {
		if l, ok := f.locals[localKey{kind: keyBinding, id: b}]; ok {
			return f.use(p, l, 0, syntaxExact)
		}
	}
	return f.opaqueValue(rRequiredParameter, model.ReasonUnsupportedConstruct, p)
}

// rFieldInstance is the row of an instance field of either grammar.
func rFieldInstance(s *syntax, m nid) uint16 {
	if s.k(m) == "field_definition" {
		return rFieldDefinitionJS
	}
	return rPublicFieldDefinition
}

// rFieldStatic is the row of a static field of either grammar.
func rFieldStatic(s *syntax, m nid) uint16 {
	if s.k(m) == "field_definition" {
		return rFieldStaticJS
	}
	return rFieldStaticTS
}

// memberField is the field naming a class field's name ("name" in the typescript grammar, "property" in the
// javascript one).
func memberField(s *syntax, m nid) string {
	if s.child(m, "name") != noNode {
		return "name"
	}
	return "property"
}
