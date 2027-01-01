package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// member is a named member of a value as an access names it: on a value of an established type the member of
// the declaring type (Typed, Open: the type is unchecked) with its declared type, an accessor's read or write
// running its getter or setter (Overloadable); on a value of no established type the member by name only (no
// declaring type).
type member struct {
	sym      model.SymIx
	prov     model.Provenance
	decl     int // the member's declaration in the file (-1: none)
	accessor bool
	method   bool // a method of the declaring type: read as a value, the method unbound (FuncRefUnbound)
	typ      model.TypeIx
}

// memberOf names member name of value base.
func (f *fn) memberOf(base model.ValIx, name string) member {
	r := f.lookup(f.vt[base], name)
	f.g.st.member(r.ok)
	if !r.ok {
		return f.untypedMember(name)
	}
	kind := model.SymField
	if r.method {
		kind = model.SymMethod
	}
	return member{sym: f.tb.Sym(f.symOf(r, kind, name)), prov: typedOpen, decl: r.decl, accessor: r.accessor, method: r.method, typ: r.typ}
}

// memberAt names member name of value base at access n: a #private name is the member of the innermost class
// around n that declares it (privateLookup), whatever base's type; any other name is memberOf's.
func (f *fn) memberAt(n nid, base model.ValIx, name string) member {
	if r, ok := f.privateLookup(n, name); ok {
		kind := model.SymField
		if r.method {
			kind = model.SymMethod
		}
		// Typed, Open as any member of a class: the value may be no instance of the class (the access throws)
		return member{sym: f.tb.Sym(f.symOf(r, kind, name)), prov: typedOpen, decl: r.decl, accessor: r.accessor, method: r.method, typ: r.typ}
	}
	return f.memberOf(base, name)
}

// privateLookup is the member a #private name at node n names (ECMA-262 PrivateIdentifier: resolved in the private
// environment of the class bodies around n, innermost first, never on the value): the member of that name the
// innermost class around n declaring one declares, static or not. ok is false for any other name, and for a
// private name no class of the module around n declares (a syntax error the parser recovered from).
func (f *fn) privateLookup(n nid, name string) (mlook, bool) {
	if !strings.HasPrefix(name, "#") {
		return mlook{}, false
	}
	s := f.s
	for p := s.parent[n]; p != noNode; p = s.parent[p] {
		switch s.k(p) {
		case "class_declaration", "abstract_class_declaration", "class":
		default:
			continue
		}
		c := f.m.declAt(p)
		if c < 0 {
			continue
		}
		recv := joinRecv(f.m.decls[c].recv, f.m.decls[c].name)
		for _, static := range []bool{false, true} {
			if f.memberDecl(recv, name, static) >= 0 {
				return f.ownLookup(recv, name, static, nil), true
			}
		}
	}
	return mlook{}, false
}

// untypedMember is member name of a value of no established type: the member by name only (no declaring type).
func (f *fn) untypedMember(name string) member {
	return member{sym: f.tb.Sym(translate.SymSpec{Kind: model.SymField, Name: name}), prov: syntaxExact, decl: -1, typ: f.unknown()}
}

// memberSym is the symbol of member name of a type: a member of a named type by its declaring type; a method of an
// anonymous object type (no declaring type) carries its match key, its name — structural typing matches members
// by name, and an object type has no private members, so none is sealed (model.Syms.Match, Seal).
func memberSym(kind model.SymKind, pkg, recv, name string) translate.SymSpec {
	s := translate.SymSpec{Kind: kind, Pkg: pkg, Recv: recv, Name: name}
	if kind == model.SymMethod && recv == "" {
		s.Match = name
	}
	return s
}

// propName is a member access's property name (a #private name as written).
func propName(s *syntax, n nid) string { return s.text(s.child(n, "property")) }

// fieldRead reads member m of base. A method (no accessor) read as a value is the method unbound: a FuncRef of form Unbound whose B is the object it is read from, which binds nothing — called
// later, the method runs with this undefined.
func (f *fn) fieldRead(n nid, base model.ValIx, m member) model.ValIx {
	h := f.headMarks(n, m.typ, m.prov, f.derefMark(base))
	if m.method && !m.accessor {
		return f.typed(f.b.Ops().FuncRef(h, model.FuncRefUnbound, m.sym, base), m.typ)
	}
	if m.accessor {
		h.Flags = model.OpOverloadable
	}
	return f.typed(f.b.Ops().FieldRead(h, base, m.sym), m.typ)
}

// member translates o.p: a namespace's or a module namespace's member is its declaration; any other member is
// read from the object's value (a method read is its function, unbound).
func (f *fn) member(n nid) model.ValIx {
	s := f.s
	if f.chained(n) {
		return f.optionalMember(n)
	}
	f.kindRow(n)
	obj := s.child(n, "object")
	name := propName(s, n)
	f.kindRow(s.child(n, "property"))
	if s.k(obj) == "super" {
		f.row(rSuper)
		this := f.this(obj)
		return f.superRef(n, name, this)
	}
	if v, ok := f.enumAccess(obj, name, n); ok {
		return v
	}
	if pl, ok := f.nsMemberOf(obj, name); ok {
		f.kindRow(obj)
		t, _ := f.staticValue(pl.sym, pl.prov)
		base := f.expr(obj)
		return f.typed(f.b.Ops().FieldRead(f.head(n, t, pl.prov), base, f.tb.Sym(pl.sym)), t)
	}
	if v, ok := f.staticMember(obj, name, n); ok {
		return v
	}
	base := f.expr(obj)
	return f.fieldRead(n, base, f.memberAt(n, base, name))
}

// staticMember resolves N.x where N names a module namespace (import * as N) or a namespace of the file: the
// member's declaring identity read as a value (a function as its reference).
func (f *fn) staticMember(obj nid, name string, n nid) (model.ValIx, bool) {
	sym, p, ok := f.staticName(obj, name)
	if ok {
		f.kindRow(obj)
	} else if pl, k, req := f.requirePlace(obj); req && f.g.sc.factModule(f.m, k) == processModuleID {
		if sym, p, ok = f.requireMember(pl, k, name); ok {
			f.expr(obj) // require('process').env: the call is made
		}
	}
	if !ok {
		if sym, p, ok = f.loadedMember(obj, name); ok {
			f.expr(obj) // the module is loaded
		}
	}
	if !ok {
		return model.NoOp, false
	}
	t, _ := f.staticValue(sym, p)
	if sym.Kind == model.SymFunction {
		return f.funcRef(sym, t, p, n), true
	}
	return f.typed(f.b.Ops().GlobalRead(f.head(n, t, p), f.tb.Sym(sym)), t), true
}

// staticName is the declaring identity of member name of the namespace obj names, when obj is an identifier bound
// to a module namespace import or to a namespace of the file.
func (f *fn) staticName(obj nid, name string) (translate.SymSpec, model.Provenance, bool) {
	s := f.s
	if f.m.exportsObject(obj) {
		// exports.name in the module's own code: the export of that name, when the module states it once (a
		// function another of its functions calls through the exports object)
		if t, ok := f.g.sc.resolve(f.m.path, name, map[resolveKey]bool{}); ok && t.outcome == exExact {
			return t.sym, resolvedExact, true
		}
		return translate.SymSpec{}, syntaxExact, false
	}
	if s.k(obj) == "member_expression" && s.k(s.child(obj, "object")) == "identifier" && s.child(obj, "optional_chain") == noNode {
		// a module that is an export of another: fs.promises.readFile
		if sym, p, ok := f.staticName(s.child(obj, "object"), propName(s, obj)); ok && sym.Kind == model.SymPackage {
			sym, p = f.moduleMember(sym.Pkg, name, p)
			return sym, p, true
		}
		return translate.SymSpec{}, syntaxExact, false
	}
	if s.k(obj) != "identifier" {
		return translate.SymSpec{}, syntaxExact, false
	}
	rf, ok := f.refOf(obj)
	if ok && rf.kind != refBinding && name == nodeProcess && (s.text(obj) == "globalThis" || s.text(obj) == "global") {
		return f.globalValue(name), f.globalProv(name), true // the global object's process is the global
	}
	if !ok || rf.kind != refBinding {
		return translate.SymSpec{}, syntaxExact, false
	}
	return f.staticNameOf(rf.binding, name)
}

// staticNameOf is staticName of the namespace binding b names.
func (f *fn) staticNameOf(b int, name string) (translate.SymSpec, model.Provenance, bool) {
	_, held := f.m.loadedBinding(b)
	if !f.m.isGlobal(b) && !held {
		return translate.SymSpec{}, syntaxExact, false
	}
	pl := f.readPlace(b)
	module, ns := pl.sym.Pkg, pl.kind == plImport && pl.sym.Kind == model.SymPackage
	if pl.kind == plImport && !ns {
		module, ns = f.exportEqualsModule(b, pl.sym)
	}
	switch {
	case ns:
		sym, p := f.moduleMember(module, name, pl.prov)
		return sym, p, true
	case pl.kind == plGlobal && f.m.b.binds[b].kind == bNamespace:
		if d := f.w.memberDecl(joinRecv(pl.sym.Recv, pl.sym.Name), name); d >= 0 {
			return symOf(f.m.path, &f.m.decls[d]), syntaxExact, true
		}
	}
	return translate.SymSpec{}, syntaxExact, false
}

// moduleMember is the declaring identity of export name of module, as a member of its namespace object, which is
// established as of is.
func (f *fn) moduleMember(module, name string, of model.Provenance) (translate.SymSpec, model.Provenance) {
	t, ok := f.g.sc.resolve(module, name, map[resolveKey]bool{})
	if !ok {
		return unknownMember(module, name), resolvedOpen(model.ReasonTypeCheckError) // the module does not export it
	}
	if c, ok := t.held[""]; ok {
		if f.heldBy == nil {
			f.heldBy = map[translate.SymSpec]translate.SymSpec{}
		}
		f.heldBy[t.sym] = c
	}
	if p := t.prov(); p.Compl != model.CompletenessExact || of.Compl == model.CompletenessExact {
		return t.sym, p
	}
	return t.sym, of
}

// requireMember is the declaring identity of member name of the module value a require call in place gives
// (requirePlace pl, header fact k): the module's export of that name, as staticNameOf reads a binding holding it — a
// namespace module, or an export = function module whose members are its exports (exportEqualsModule).
func (f *fn) requireMember(pl place, k int, name string) (translate.SymSpec, model.Provenance, bool) {
	module, ns := pl.sym.Pkg, pl.sym.Kind == model.SymPackage
	if !ns {
		module = f.g.sc.factModule(f.m, k)
		t, ok := f.g.sc.resolve(module, "export=", map[resolveKey]bool{})
		ns = ok && t.outcome == exExact && t.sym == pl.sym
	}
	if !ns {
		return translate.SymSpec{}, model.Provenance{}, false
	}
	sym, p := f.moduleMember(module, name, pl.prov)
	return sym, p, true
}

// requireStatic is the declaring identity of member name of what obj gives, where obj is a require call in place, or an
// export of the module it loads that is itself a module (require('fs').promises); call is the require call.
func (f *fn) requireStatic(obj nid, name string) (sym translate.SymSpec, p model.Provenance, call nid, ok bool) {
	s := f.s
	if pl, k, req := f.requirePlace(obj); req {
		sym, p, ok = f.requireMember(pl, k, name)
		return sym, p, obj, ok
	}
	if s.k(obj) != "member_expression" || s.child(obj, "optional_chain") != noNode {
		return translate.SymSpec{}, model.Provenance{}, noNode, false
	}
	call = s.child(obj, "object")
	pl, k, req := f.requirePlace(call)
	if !req {
		return translate.SymSpec{}, model.Provenance{}, noNode, false
	}
	if sym, p, ok = f.requireMember(pl, k, propName(s, obj)); !ok || sym.Kind != model.SymPackage {
		return translate.SymSpec{}, model.Provenance{}, noNode, false
	}
	sym, p = f.moduleMember(sym.Pkg, name, p)
	return sym, p, call, true
}

// unresolvedDefaultMember is the member name of the default export obj names, when obj is an identifier bound by a
// default import of a module nothing provides (import passport from 'passport', no source or declaration of it):
// (module, "default", name), Open MissingDependency. Which declaration the export is, and whether its members are
// the module's exports (a CommonJS module.exports) or another object's (an ECMAScript default export), is not
// established; the member's identity as the code spells it is.
func (f *fn) unresolvedDefaultMember(obj nid, name string) (translate.SymSpec, model.Provenance, bool) {
	if f.s.k(obj) != "identifier" {
		return translate.SymSpec{}, model.Provenance{}, false
	}
	rf, ok := f.refOf(obj)
	if !ok || rf.kind != refBinding || !f.m.isGlobal(rf.binding) {
		return translate.SymSpec{}, model.Provenance{}, false
	}
	pl := f.globalPlace(rf.binding)
	if pl.kind != plImport || pl.sym.Kind != model.SymUnknown || pl.sym.Recv != "" || pl.sym.Name != "default" ||
		pl.prov.Why != model.ReasonMissingDependency {
		return translate.SymSpec{}, model.Provenance{}, false
	}
	return memberSym(model.SymMethod, pl.sym.Pkg, "default", name), resolvedOpen(model.ReasonMissingDependency), true
}

// elemAccess is how a computed key reads a value: an array's index, a string's character, or a member named by
// the run-time key.
type elemAccess uint8

const (
	elemMember elemAccess = iota
	elemIndex
	elemString
)

// elemOf is the access a computed key makes on base: an index of a value of array or tuple type, a character of a
// string, otherwise a dynamic member (a value not known to be an array; ECMA-262 property keys).
func (f *fn) elemOf(base model.ValIx) elemAccess {
	sp, ok := f.tb.specs[f.vt[base]]
	switch {
	case !ok:
	case sp.Kind == model.TypeSlice || sp.Kind == model.TypeTuple:
		return elemIndex
	case sp.Kind == model.TypeBasic && sp.Basic == model.BasicString:
		return elemString
	}
	return elemMember
}

// elemRead reads base[key]; an index out of range yields undefined (no failure).
func (f *fn) elemRead(n nid, base, key model.ValIx, a elemAccess) model.ValIx {
	sub, t := model.ElemMember, f.unknown()
	switch a {
	case elemIndex:
		sub = model.ElemIndex
		if sp := f.tb.specs[f.vt[base]]; sp.Kind == model.TypeSlice {
			t = sp.Elem
		}
	case elemString:
		sub, t = model.ElemStringIndex, f.str()
	case elemMember:
		if v, ok := f.recordValue(f.vt[base]); ok {
			t = v // a computed key reads the type's string index signature (Record<K, V>'s V)
		}
	}
	return f.typed(f.b.Ops().ElemRead(f.headMarks(n, t, f.elemProv(n, base, a), f.derefMark(base)), sub, base, key), t)
}

// elemProv is the provenance of the access elemOf chose on base, the object of subscript n. An index or a
// character rests on base's type, which the run time does not check (Typed, Open, UncheckedType: a Proxy or an
// array-like object may stand behind a declared array), unless the code builds the value: an array or a string
// literal here (as arrayPattern does), or a binding with no annotation that only its declaration writes, with such
// a literal. A dynamic member is what a computed key does on any value.
func (f *fn) elemProv(n nid, base model.ValIx, a elemAccess) model.Provenance {
	if a == elemMember || f.builtValue(base) {
		return syntaxExact
	}
	s := f.s
	i, ok := f.m.b.refAt[s.unwrapParens(s.child(n, "object"))]
	if !ok || f.m.b.refs[i].kind != refBinding {
		return typedOpen
	}
	bd := &f.m.b.binds[f.m.b.refs[i].binding]
	d := s.parent[bd.node]
	if bd.written || bd.dynamic || s.k(d) != "variable_declarator" || s.child(d, "name") != bd.node {
		return typedOpen
	}
	if how, _ := annotated(s, d); how == tyNode {
		return typedOpen
	}
	switch s.k(s.unwrapParens(s.child(d, "value"))) {
	case "array", "string", "template_string":
		return syntaxExact
	}
	return typedOpen
}

// builtValue reports a value the code constructs: an array literal or a literal constant.
func (f *fn) builtValue(v model.ValIx) bool {
	k, _ := f.b.Ops().KindOf(v)
	return k == model.OpConstructCollection || k == model.OpLiteral
}

// subscript translates o[k]: a string-literal key is the named member; any other key an element or a dynamic
// member.
func (f *fn) subscript(n nid) model.ValIx {
	s := f.s
	if f.chained(n) {
		return f.optionalMember(n)
	}
	f.kindRow(n)
	base := f.expr(s.child(n, "object"))
	idx := s.unwrapParens(s.child(n, "index"))
	if name, ok := s.str(idx); ok {
		f.kindRow(idx)
		return f.fieldRead(n, base, f.memberOf(base, name))
	}
	key := f.expr(idx)
	return f.elemRead(n, base, key, f.elemOf(base))
}
