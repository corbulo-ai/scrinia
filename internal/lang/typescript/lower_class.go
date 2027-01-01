package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// classStatics runs a class's definition-time code where the class is defined (ECMA-262 ClassDefinitionEvaluation,
// D6, ordered as tsc 5.9 emits it): under TC39 decorators the member decorators are evaluated in document order
// and applied, then the class decorators (pre, evaluated before the class), whose result replaces the class, then
// the static fields and blocks run in order; under experimentalDecorators the static elements run first, then the
// member decorators and the class and constructor parameter decorators (lower_decorator.go). The value is the
// class as its binding holds it afterwards.
func (f *fn) classStatics(n nid, c int, class model.ValIx, pre []model.ValIx) model.ValIx {
	if f.legacyDecorators() {
		f.staticElements(n, c, class)
		return f.legacyDecorate(n, c, class)
	}
	v := f.tc39Decorate(n, c, class, pre)
	f.staticElements(n, c, class)
	return v
}

// staticElements runs the class's static fields and static blocks in order, with this the class (a static
// block's statements inline: its bindings are this callable's, staticBlockOwners).
func (f *fn) staticElements(n nid, c int, class model.ValIx) {
	s := f.s
	var this model.LocalIx
	made := false
	thisOf := func() model.LocalIx {
		if !made {
			made = true
			t := f.vt[class]
			this = f.b.Local(nil, "this", t, model.LocalVar, f.site(n))
			f.ltype[this] = t
			f.b.Ops().Define(f.stmtHead(n, syntaxExact), model.AssignReference, this, class)
			f.locals[localKey{kind: keyThis, id: f.m.b.scopeAt[n]}] = this
		}
		return this
	}
	define, derived := f.defineFields(), f.classDerived(c)
	recv := joinRecv(f.m.decls[c].recv, f.m.decls[c].name)
	for _, m := range s.children(s.child(n, "body")) {
		switch s.k(m) {
		case "class_static_block":
			f.row(rClassStaticBlock)
			l := thisOf()
			sc := f.m.b.scopeAt[m]
			f.locals[localKey{kind: keyThis, id: sc}] = l
			body := s.child(m, "body")
			f.hoist(sc, body)
			f.stmts(s.statements(body))
			f.ensure()
		case "public_field_definition", "field_definition":
			d, ok := f.m.index().declAt[m]
			if !ok || f.m.decls[d].flags&model.DeclStatic == 0 || !runsCode(s, &f.m.decls[d]) {
				continue
			}
			f.row(rFieldStatic(s, m))
			l := thisOf()
			if s.child(m, "value") == noNode && !define && !f.isStorage(d) {
				continue
			}
			obj := f.use(m, l, 0, syntaxExact)
			v := f.fieldValue(m)
			f.fieldWrite(m, d, obj, v, !define && !f.isStorage(d) && f.mayRunSetter(recv, f.m.decls[d].name, derived, true))
		}
	}
}

// fieldValue evaluates a field's initialiser (undefined without one).
func (f *fn) fieldValue(m nid) model.ValIx {
	if v := f.s.child(m, "value"); v != noNode {
		return f.expr(v)
	}
	return f.undefined(m)
}

// fieldWrite defines or assigns field d of obj (assign: the assignment may run a setter the object inherits or
// its class declares, Overloadable). A private name never runs a setter; an accessor field writes its storage.
func (f *fn) fieldWrite(at nid, d int, obj, v model.ValIx, assign bool) {
	h := f.stmtHead(at, syntaxExact)
	if assign {
		h.Flags = model.OpOverloadable
	}
	f.b.Ops().FieldWrite(h, model.AssignReference, obj, f.tb.Sym(f.fieldSym(d)), v)
}

// fieldSym is the member a field declaration's initialisation writes: the field (an accessor field's hidden
// storage, named as tsc's emit names it, #name_accessor_storage).
func (f *fn) fieldSym(d int) translate.SymSpec {
	dd := &f.m.decls[d]
	name := dd.name
	if f.isStorage(d) {
		name = accessorStorage(name)
	}
	return translate.SymSpec{Kind: model.SymField, Pkg: f.m.path, Recv: dd.recv, Name: name}
}

// accessorStorage is the private member an accessor field's getter and setter use.
func accessorStorage(name string) string { return "#" + name + "_accessor_storage" }

// isStorage reports an accessor field (accessor x = v): its value lives in private storage.
func (f *fn) isStorage(d int) bool {
	return f.m.decls[d].kind == model.DeclField && f.m.decls[d].sub == uint8(model.FieldAccessor)
}

// mayRunSetter reports an assignment to member name of an object of class recv that may run a setter: the class
// declares an accessor of that name, or it extends a base (whose accessors the object inherits); a private name
// never does.
func (f *fn) mayRunSetter(recv, name string, derived, static bool) bool {
	if strings.HasPrefix(name, "#") {
		return false
	}
	if derived {
		return true
	}
	d := f.memberDecl(recv, name, static)
	return d >= 0 && f.m.decls[d].kind == model.DeclField && f.m.decls[d].sub == uint8(model.FieldAccessor)
}

// classDerived reports a class with an extends clause.
func (f *fn) classDerived(c int) bool {
	for j := c + 1; j < len(f.m.decls); j++ {
		if d := &f.m.decls[j]; d.parent == c && d.kind == model.DeclBase && d.sub == uint8(model.BaseExtends) {
			return true
		}
	}
	return false
}

// defineFields reports class fields with define semantics (TypeScript 5.9 useDefineForClassFields: the option,
// else a target of ES2022 or later, the target defaulting from module: node16/node18 ES2022, node20 ES2023,
// nodenext ESNext, any other ES5). JavaScript runs its fields natively (define), as does code no tsconfig covers
// (not compiled by tsc).
func (f *fn) defineFields() bool {
	c := f.g.p.configs[f.g.u.config]
	if f.m.h.Dialect == DialectJavaScript || c.synthetic {
		return true
	}
	if o, ok := c.opts["usedefineforclassfields"]; ok && o.v.Kind == npm.KindBool {
		return o.v.Bool
	}
	target := c.str("target")
	if target == "" {
		switch c.str("module") {
		case "node16", "node18":
			target = "es2022"
		case "node20":
			target = "es2023"
		case "nodenext":
			target = "esnext"
		}
	}
	if target == "esnext" {
		return true
	}
	return len(target) == 6 && target[:2] == "es" && target[2:] >= "2022"
}

// legacyDecorators reports TypeScript's experimental decorators (experimentalDecorators), else TC39 decorators.
func (f *fn) legacyDecorators() bool {
	return f.g.p.configs[f.g.u.config].flag("experimentaldecorators", false)
}

// staticBlockOwners makes each class static block's scope run by the callable evaluating its class (D6: the
// block runs inline there), so its bindings are that callable's locals.
func (m *mod) staticBlockOwners(x *bodyIndex) {
	for sc := range m.b.scopes {
		if m.b.scopes[sc].kind != scFunction || m.s.k(m.b.scopes[sc].node) != "class_static_block" {
			continue
		}
		for p := m.b.scopes[sc].parent; p >= 0; p = m.b.scopes[p].parent {
			if d, ok := x.scopeOf[p]; ok {
				x.scopeOf[sc] = d
				break
			}
		}
	}
}
