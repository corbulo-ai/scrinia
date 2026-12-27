package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// legacyDecorate applies experimentalDecorators as tsc's __decorate does: each decorated member, the instance
// members first and then the static ones (each in source order), has its decorators and its parameters'
// evaluated in order, then applied last first — a member's with (target, key, descriptor), the target the
// prototype (the class for a static member), the descriptor chained through the results (r = d(…) || r;
// undefined for a field), a parameter's with (target, key, index); the descriptor a member ends with redefines
// the member (not modeled). Then the class's decorators and its constructor's parameters' are evaluated and
// applied last first to the class (a parameter's with (class, undefined, index)), each result replacing the
// class unless falsy; the value is the class the binding then holds.
func (f *fn) legacyDecorate(n nid, c int, class model.ValIx) model.ValIx {
	m := f.m
	var members, statics []*decorated
	cls := &decorated{target: c}
	for k, dc := range m.decor {
		if dc.target == c {
			cls.decors = append(cls.decors, k)
		}
	}
	for _, e := range f.elements(c, true) {
		d := &m.decls[e.target]
		switch {
		case d.kind == model.DeclCallable && d.sub == uint8(model.CallableConstructor):
			cls.decors = append(cls.decors, e.decors...)
		case d.flags&model.DeclStatic != 0:
			statics = append(statics, e)
		default:
			members = append(members, e)
		}
	}
	for _, e := range append(members, statics...) {
		f.evaluate(e)
		name, static := f.memberName(e.target)
		target := class
		if !static {
			target = f.fieldRead(n, class, member{sym: f.tb.Sym(translate.SymSpec{Kind: model.SymField, Name: "prototype"}),
				prov: syntaxExact, decl: -1, typ: f.unknown()})
		}
		key := f.strLit(n, name)
		r := f.descriptor(n, e.target)
		for i := len(e.decors) - 1; i >= 0; i-- {
			k := e.decors[i]
			if p := m.decor[k].target; m.decls[p].kind == model.DeclParam {
				f.applied(k, e.vals[i], f.applyCall(n, e.vals[i], target, key, f.numLit(n, float64(m.decls[p].order))))
				continue
			}
			res := f.applyCall(n, e.vals[i], target, key, r)
			f.applied(k, e.vals[i], res)
			r = f.keepUnless(n, res, r, true)
		}
		f.opaqueStmt(rDecorator, model.ReasonUnsupportedConstruct, n, target, key, r) // the member redefined by the descriptor
	}
	if len(cls.decors) == 0 {
		return class
	}
	f.evaluate(cls)
	r := class
	for i := len(cls.decors) - 1; i >= 0; i-- {
		k := cls.decors[i]
		if p := m.decor[k].target; m.decls[p].kind == model.DeclParam {
			f.applied(k, cls.vals[i], f.applyCall(n, cls.vals[i], r, f.undefined(n), f.numLit(n, float64(m.decls[p].order))))
			continue
		}
		res := f.applyCall(n, cls.vals[i], r)
		f.applied(k, cls.vals[i], res)
		r = f.keepUnless(n, res, r, true)
	}
	return r
}

// descriptor is the property descriptor experimentalDecorators pass a member's decorators: a method's value, an
// accessor's get and set (the other attributes are not modeled: Open); a field has none (undefined).
func (f *fn) descriptor(n nid, d int) model.ValIx {
	m := f.m
	dd := &m.decls[d]
	if dd.kind == model.DeclField && dd.sub != uint8(model.FieldAccessor) {
		return f.undefined(n)
	}
	t := f.unknown()
	o := f.typed(f.b.Ops().ConstructObject(f.head(n, t, syntaxOpen(model.ReasonUnsupportedConstruct)), model.ObjectPointer), t)
	for _, half := range f.halves(d) {
		key := "value"
		switch model.CallableKind(m.decls[half].sub) {
		case model.CallableGetter:
			key = "get"
		case model.CallableSetter:
			key = "set"
		case model.CallableInvalid, model.CallableFunction, model.CallableMethod, model.CallableInterfaceMethod,
			model.CallableClosure, model.CallableInitFunc, model.CallablePackageInit, model.CallableConstructor, model.CallableModifier, model.CallableImplicitGetter, model.CallableReceive, model.CallableFallback:
		}
		v := f.funcRef(f.memberSym(half), f.w.declType(half), syntaxExact, n)
		f.b.Ops().FieldWrite(f.stmtHead(n, syntaxExact), model.AssignReference, o, f.tb.Sym(translate.SymSpec{Kind: model.SymField, Name: key}), v)
	}
	return o
}

// halves are the callables a decorated element is: a method itself, an accessor's getter and setter (decorated
// through either, or an accessor field).
func (f *fn) halves(d int) []int {
	acc := d
	if a := f.accessorOf(d); a >= 0 {
		acc = a
	}
	if f.m.decls[acc].kind != model.DeclField {
		return []int{d}
	}
	var out []int
	for j := acc + 1; j < len(f.m.decls); j++ {
		if g := &f.m.decls[j]; g.parent == acc && g.kind == model.DeclCallable {
			out = append(out, j)
		}
	}
	return out
}

// tc39Decorate applies TC39 decorators as tsc's __esDecorate does: the member decorators are evaluated in source
// order, then applied element by element — static methods and accessors, instance ones, static fields, instance
// fields — each decorator last first with (value, context): the method, getter or setter (a result that is not
// undefined replaces it: the redefinition is not modeled), {get, set} of an accessor field, undefined for a field
// (its result, an initialiser of the field's value, is not modeled). Then the class's decorators (evaluated
// before the class, pre) are applied last first, each result that is not undefined replacing the class; the
// value is the class the binding then holds. Every context of the class's decorators, its members' and its own,
// holds the class's one metadata object (tsc: const _metadata = Object.create(...), metadata: _metadata in each
// context), the value a member decorator shares with the class's.
func (f *fn) tc39Decorate(n nid, c int, class model.ValIx, pre []model.ValIx) model.ValIx {
	m := f.m
	els := f.elements(c, false)
	for _, e := range els {
		f.evaluate(e)
	}
	var meta model.ValIx
	if len(els) > 0 || len(pre) > 0 { // a class with no decorator has no metadata object (tsc emits none)
		mt := f.unknown()
		meta = f.typed(f.b.Ops().ConstructObject(f.head(n, mt, syntaxExact), model.ObjectPointer), mt)
	}
	for _, e := range f.elements(c, true) {
		for _, k := range e.decors {
			if m.decls[m.decor[k].target].kind == model.DeclParam {
				f.opaqueStmt(rDecorator, model.ReasonTypeCheckError, m.decor[k].expr) // a parameter decorator needs experimentalDecorators (TS1206)
			}
		}
	}
	for _, pass := range []struct{ static, field bool }{{true, false}, {false, false}, {true, true}, {false, true}} {
		for _, e := range els {
			name, static := f.memberName(e.target)
			d := &m.decls[e.target]
			field := d.kind == model.DeclField && d.sub != uint8(model.FieldAccessor)
			if static != pass.static || field != pass.field {
				continue
			}
			value := f.elementValue(n, e.target)
			for i := len(e.decors) - 1; i >= 0; i-- {
				ctx := f.decoratorContext(n, f.elementKind(e.target), name, static, meta)
				res := f.applyCall(n, e.vals[i], value, ctx)
				f.applied(e.decors[i], e.vals[i], res)
				if field {
					f.opaqueStmt(rDecorator, model.ReasonUnsupportedConstruct, n, res) // an initialiser of the field's value
					continue
				}
				value = f.keepUnless(n, res, value, false)
			}
			if !field {
				f.opaqueStmt(rDecorator, model.ReasonUnsupportedConstruct, n, class, value) // the element redefined by the result
			}
		}
	}
	var decors []int
	for k, dc := range m.decor {
		if dc.target == c {
			decors = append(decors, k)
		}
	}
	r := class
	for i := len(decors) - 1; i >= 0; i-- {
		ctx := f.decoratorContext(n, "class", m.decls[c].name, false, meta)
		res := f.applyCall(n, pre[i], r, ctx)
		f.applied(decors[i], pre[i], res)
		r = f.keepUnless(n, res, r, false)
	}
	return r
}

// elementValue is what a TC39 decorator of element d receives: the method, getter or setter, an accessor field's
// {get, set}, a field's undefined.
func (f *fn) elementValue(n nid, d int) model.ValIx {
	dd := &f.m.decls[d]
	switch {
	case dd.kind == model.DeclCallable:
		return f.funcRef(f.memberSym(d), f.w.declType(d), syntaxExact, n)
	case dd.sub == uint8(model.FieldAccessor):
		t := f.unknown()
		o := f.typed(f.b.Ops().ConstructObject(f.head(n, t, syntaxExact), model.ObjectPointer), t)
		for _, half := range f.halves(d) {
			key := "get"
			if f.m.decls[half].sub == uint8(model.CallableSetter) {
				key = "set"
			}
			v := f.funcRef(f.memberSym(half), f.w.declType(half), syntaxExact, n)
			f.b.Ops().FieldWrite(f.stmtHead(n, syntaxExact), model.AssignReference, o, f.tb.Sym(translate.SymSpec{Kind: model.SymField, Name: key}), v)
		}
		return o
	}
	return f.undefined(n)
}

// elementKind is a TC39 decorator context's kind of element d.
func (f *fn) elementKind(d int) string {
	dd := &f.m.decls[d]
	switch {
	case dd.kind == model.DeclField && dd.sub == uint8(model.FieldAccessor):
		return "accessor"
	case dd.kind == model.DeclField:
		return "field"
	case dd.sub == uint8(model.CallableGetter):
		return "getter"
	case dd.sub == uint8(model.CallableSetter):
		return "setter"
	}
	return "method"
}

// decoratorContext is a TC39 decorator's context object: its kind, name, static and private members, and the class's
// metadata object meta (access and addInitializer are not modeled: Open).
func (f *fn) decoratorContext(n nid, kind, name string, static bool, meta model.ValIx) model.ValIx {
	t := f.unknown()
	o := f.typed(f.b.Ops().ConstructObject(f.head(n, t, syntaxOpen(model.ReasonUnsupportedConstruct)), model.ObjectPointer), t)
	write := func(key string, v model.ValIx) {
		f.b.Ops().FieldWrite(f.stmtHead(n, syntaxExact), model.AssignReference, o, f.tb.Sym(translate.SymSpec{Kind: model.SymField, Name: key}), v)
	}
	write("kind", f.strLit(n, kind))
	write("name", f.strLit(n, name))
	if kind != "class" {
		write("static", f.boolLit(n, static))
		write("private", f.boolLit(n, strings.HasPrefix(name, "#")))
	}
	write("metadata", meta)
	return o
}
