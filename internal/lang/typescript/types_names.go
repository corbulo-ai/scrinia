package typescript

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// globalSym is the symbol of an environment global: globalThis with the global as
// its member. refSym names one only when the Standard types in scope declare it (stdDeclares).
func globalSym(name string, space uint8) translate.SymSpec {
	k := model.SymType
	if space == spValue {
		k = model.SymGlobal
	}
	return translate.SymSpec{Kind: k, Pkg: "globalThis", Name: name}
}

// refSym resolves a name occurrence of the file (a type name, a heritage or decorator expression, a dotted
// name's first part) to the declaring identity: a declaration of the file, an import's target, an ambient
// declaration of the configuration or an environment global. ok is false for a type parameter (tp is its name).
func (w *fragWriter) refSym(n nid, space uint8) (sym translate.SymSpec, tp string, outcome exportOutcome) {
	m := w.m
	i, ok := m.b.refAt[n]
	if !ok {
		return globalSym(m.s.text(n), space), "", exExact
	}
	rf := m.b.refs[i]
	if rf.kind != refBinding {
		if g, ok := w.p.ambientGlobal(w.u.config, rf.name, space); ok {
			return g, "", exExact
		}
		if module, ok := w.p.std[w.u.config].umd[rf.name]; ok && space&spType != 0 {
			return translate.SymSpec{Kind: model.SymPackage, Pkg: module}, "", exNamespace // a UMD global's namespace
		}
		if !w.p.stdDeclares(w.u.config, rf.name, space) {
			// no lib, @types/node or ambient declaration in scope declares it (an injected global such as jest's)
			return translate.SymSpec{Kind: model.SymUnknown, Pkg: "globalThis", Name: rf.name}, "", exUnresolved
		}
		return globalSym(rf.name, space), "", exExact
	}
	b := &m.b.binds[rf.binding]
	switch b.kind {
	case bTypeParam:
		return translate.SymSpec{Kind: model.SymType, Pkg: m.path, Name: b.name}, b.name, exExact
	case bImport:
		if fb, ok := m.importFact(rf.binding); ok {
			t := w.importMember(fb[0], fb[1])
			return t.sym, "", t.outcome
		}
	}
	if d, ok := m.of[rf.binding]; ok {
		return symOf(m.path, &m.decls[d]), "", exExact
	}
	return translate.SymSpec{Kind: model.SymUnknown, Pkg: m.path, Name: b.name}, "", exUnresolved
}

// importMember resolves binding j of header fact k to its declaring identity (a whole-module binding to the
// module).
func (w *fragWriter) importMember(k, j int) exportTarget {
	return w.importNamed(k, w.m.h.Facts[k].Bindings[j].Imported)
}

// importNamed is what header fact k imports as imported: a member's name, "*" or "module" for the module's value.
func (w *fragWriter) importNamed(k int, imported string) exportTarget {
	return w.sc.through(w.m, k, w.importTarget(k, imported))
}

// importTarget is importNamed as the module the fact's type view reaches exports it.
func (w *fragWriter) importTarget(k int, imported string) exportTarget {
	module := w.sc.factModule(w.m, k)
	if imported == "module" {
		// require("m") is the module's value: for a module that is `export = f` (express), the function itself, so
		// that calling it calls f, as the default import of the same module does (exportEqualsModule)
		if t, ok := w.sc.resolve(module, "export=", map[resolveKey]bool{}); ok && t.outcome == exExact && t.sym.Kind == model.SymFunction {
			return t
		}
	}
	if imported == "*" || imported == "module" {
		return exportTarget{outcome: exNamespace, sym: translate.SymSpec{Kind: model.SymPackage, Pkg: module}}
	}
	name := imported
	if name == "..." {
		return exportTarget{outcome: exOpen, reason: model.ReasonDynamicCode, sym: unknownMember(module, name)}
	}
	t, ok := w.sc.resolve(module, name, map[resolveKey]bool{})
	if !ok {
		return exportTarget{outcome: exUnresolved, reason: model.ReasonTypeCheckError, sym: unknownMember(module, name)}
	}
	// A module outside the checkout is MissingDependency (surfaces.external); when the import itself did not
	// resolve, its name is unresolved for the import's own reason (Configuration, UnsupportedConstruct, …).
	if res := w.sc.p.res[w.sc.u.config][w.m.file]; k < len(res) && res[k].kind == outUnresolved &&
		t.outcome == exUnresolved && t.reason == model.ReasonMissingDependency {
		t.reason = res[k].reason
	}
	return t
}

// codeKinds are the declarations whose code an import of a declaration file's name runs from the run-time module
// (importCode): a function, a variable, and a class — new K() constructs the run-time module's class, whose methods
// run (a declaration file's declare class has none).
var codeKinds = map[model.SymKind]bool{model.SymFunction: true, model.SymGlobal: true, model.SymType: true}

// importCode is what runs for binding j of header fact k when the declaration typing it is not the code that runs:
// the binding resolves (typed, importMember) to a function, variable or class of a declaration file, and the run-time
// view of the same import reaches a module of the repository (a package shipping index.js beside index.d.ts, imported
// as '../index.js' or required as './index') that exports the name as one (codeKinds). A call or read of the binding
// runs that function, reads that variable or constructs that class, as an import of the module without the
// declaration file does: the declaration types it. ok is false otherwise — a declaration-only import, a library's run-time file (its code is no body of
// the generation: the declaration, BodyNotImported, stays the callee), a name the run-time module does not export
// as a value.
func (w *fragWriter) importCode(k, j int, typed exportTarget) (exportTarget, bool) {
	bd := w.m.h.Facts[k].Bindings[j]
	if bd.TypeOnly {
		return exportTarget{}, false
	}
	return w.importCodeNamed(k, bd.Imported, typed)
}

// importCodeNamed is importCode of what header fact k imports as name.
func (w *fragWriter) importCodeNamed(k int, name string, typed exportTarget) (exportTarget, bool) {
	o := w.p.res[w.u.config][w.m.file][k]
	if typed.outcome != exExact || !codeKinds[typed.sym.Kind] ||
		!isDeclarationFile(typed.sym.Pkg) || o.kind != outClosed || len(o.alts) != 2 || o.alts[1].view != viewRuntime ||
		!isDeclarationFile(o.alts[0].path) {
		return exportTarget{}, false
	}
	rt := o.alts[1].path
	if isDeclarationFile(rt) || w.p.m.lib.files[rt] != nil || w.sc.of(rt) == nil {
		return exportTarget{}, false
	}
	if name == "*" || name == "module" || name == "..." {
		return exportTarget{}, false
	}
	t, ok := w.sc.resolve(rt, name, map[resolveKey]bool{})
	if !ok || t.outcome != exExact || t.typeOnly || isDeclarationFile(t.sym.Pkg) || !codeKinds[t.sym.Kind] {
		return exportTarget{}, false
	}
	return t, true
}

// runtimeExts are the run-time module extensions of a declaration file's extension (TypeScript's output mapping:
// x.d.ts declares x.js, x.d.mts x.mjs, x.d.cts x.cjs).
var runtimeExts = [][2]string{{".d.ts", ".js"}, {".d.mts", ".mjs"}, {".d.cts", ".cjs"}}

// runtimeClass is the class whose code runs for class sym of a declaration file: the class of its name the run-time
// module beside it (x.js for x.d.ts, a module of the repository, not a library's run-time file) exports — the
// declaration only types it, as importCode reads an import of it. ok is false for a declaration with no such
// module or class.
func (w *fragWriter) runtimeClass(sym translate.SymSpec) (translate.SymSpec, bool) {
	if sym.Kind != model.SymType || sym.Recv != "" {
		return translate.SymSpec{}, false
	}
	for _, e := range runtimeExts {
		stem, ok := strings.CutSuffix(sym.Pkg, e[0])
		if !ok {
			continue
		}
		rt := stem + e[1]
		if w.p.m.lib.files[rt] != nil || w.sc.of(rt) == nil {
			return translate.SymSpec{}, false
		}
		t, ok := w.sc.resolve(rt, sym.Name, map[resolveKey]bool{})
		if !ok || t.outcome != exExact || t.typeOnly || t.sym.Kind != model.SymType || isDeclarationFile(t.sym.Pkg) {
			return translate.SymSpec{}, false
		}
		return t.sym, true
	}
	return translate.SymSpec{}, false
}

// qualified resolves a dotted name A.B.C: the first part through refSym, each further part as a member of a
// namespace of the file or of an imported module's namespace.
func (w *fragWriter) qualified(parts []nid, space uint8) (translate.SymSpec, bool) {
	s := w.m.s
	sym, _, out := w.refSym(parts[0], space|spValue)
	if out != exExact && out != exNamespace {
		return sym, false
	}
	for _, p := range parts[1:] {
		name := s.text(p)
		switch {
		case sym.Kind == model.SymPackage:
			t, ok := w.sc.resolve(sym.Pkg, name, map[resolveKey]bool{})
			if !ok || (t.outcome != exExact && t.outcome != exNamespace) {
				return unknownMember(sym.Pkg, name), false
			}
			sym = t.sym
		case sym.Pkg == w.m.path:
			path := sym.Name
			if sym.Recv != "" {
				path = sym.Recv + "." + sym.Name
			}
			d := w.memberDecl(path, name)
			if d < 0 {
				return translate.SymSpec{Kind: model.SymType, Pkg: w.m.path, Name: name, Recv: path}, false
			}
			sym = symOf(w.m.path, &w.m.decls[d])
		default:
			return translate.SymSpec{Kind: model.SymUnknown, Pkg: sym.Pkg, Name: name, Recv: joinRecv(sym.Recv, sym.Name)}, true
		}
	}
	return sym, true
}

func joinRecv(recv, name string) string {
	if recv == "" {
		return name
	}
	return recv + "." + name
}

// memberDecl finds the declaration named name whose printed owner is recv (a namespace's or enum's member).
func (w *fragWriter) memberDecl(recv, name string) int {
	for i := range w.m.decls {
		d := &w.m.decls[i]
		if d.name == name && d.recv == recv && d.kind != model.DeclParam && d.kind != model.DeclResult && d.kind != model.DeclTypeParam {
			return i
		}
	}
	return -1
}

// typeName maps a type reference (with its type arguments) to a named type, an instance, a type parameter or a
// sequence (the global Array and ReadonlyArray).
func (w *fragWriter) typeName(n nid) model.TypeIx {
	s := w.m.s
	name, args := n, noNode
	if s.k(n) == "generic_type" {
		name, args = s.child(n, "name"), s.child(n, "type_arguments")
	}
	var sym translate.SymSpec
	var tp string
	var ok bool
	if s.k(name) == "nested_type_identifier" {
		var parts []nid
		if mod := s.child(name, "module"); mod != noNode {
			parts = (&binder{s: s}).nestedParts(mod)
		}
		parts = append(parts, s.child(name, "name"))
		sym, ok = w.qualified(parts, spType)
	} else {
		var out exportOutcome
		sym, tp, out = w.refSym(name, spType)
		ok = out == exExact || out == exNamespace
	}
	if !ok {
		reason := model.ReasonTypeCheckError
		if sym.Kind == model.SymUnknown && sym.Pkg == "globalThis" {
			return w.unresolvedType(name, w.p.globalReason(w.u.config), w.t.Sym(sym))
		}
		if sym.Kind == model.SymUnknown && sym.Pkg != w.m.path {
			return w.t.Type(model.TypeSpec{Kind: model.TypeUnresolved, Elem: model.NoType, Key: model.NoType, Sym: w.t.Sym(sym), Len: -1, Lit: model.NoLit})
		}
		return w.unresolvedType(name, reason, w.t.Sym(sym))
	}
	var targs []model.MemberSpec
	if args != noNode {
		for _, a := range s.children(args) {
			targs = append(targs, w.member(model.MemberTypeArg, "", w.typ(a), 0))
		}
	}
	if sym.Pkg == "globalThis" && (sym.Name == "Array" || sym.Name == "ReadonlyArray") && len(targs) == 1 {
		t := spec(model.TypeSlice)
		t.Elem = targs[0].Type
		if sym.Name == "ReadonlyArray" {
			t.Flags |= model.TypeReadOnly
		}
		return w.t.Type(t)
	}
	t := spec(model.TypeNamed)
	if tp != "" {
		t.Kind = model.TypeParam
	}
	t.Sym = w.t.Sym(sym)
	if len(targs) > 0 {
		t.Kind, t.Members = model.TypeInstance, targs
	}
	return w.t.Type(t)
}

// receiver is the instance type of class declaration c: the class applied to its own type parameters.
func (w *fragWriter) receiver(c int) model.TypeIx {
	d := &w.m.decls[c]
	t := spec(model.TypeNamed)
	t.Sym = w.t.Sym(symOf(w.m.path, d))
	for i := c + 1; i < len(w.m.decls) && w.m.decls[i].parent == c && w.m.decls[i].kind == model.DeclTypeParam; i++ {
		p := spec(model.TypeParam)
		p.Sym = w.t.Sym(translate.SymSpec{Kind: model.SymType, Pkg: w.m.path, Name: w.m.decls[i].name})
		t.Kind = model.TypeInstance
		t.Members = append(t.Members, w.member(model.MemberTypeArg, "", w.t.Type(p), 0))
	}
	return w.t.Type(t)
}

// enclosingClass is the class or interface declaration whose body holds n (-1 for none).
func (w *fragWriter) enclosingClass(n nid) int {
	s := w.m.s
	for p := s.parent[n]; p != noNode; p = s.parent[p] {
		switch s.k(p) {
		case "class_declaration", "abstract_class_declaration", "class", "interface_declaration":
			if d := w.m.declAt(p); d >= 0 {
				return d
			}
		}
	}
	return -1
}

// objectType is an interface body or object type literal: the extended interfaces embedded, then its members
// (properties, methods, call, construct and index signatures) with their optional and read-only marks. A mapped
// type needs evaluation: the whole type is unresolved.
func (w *fragWriter) objectType(body, extends nid) model.TypeIx {
	s := w.m.s
	t := spec(model.TypeInterface)
	if extends != noNode {
		for _, e := range s.children(extends) {
			t.Members = append(t.Members, w.member(model.MemberEmbedded, "", w.typ(e), 0))
		}
	}
	if body == noNode {
		return w.t.Type(t)
	}
	for _, m := range s.children(body) {
		var f model.MemberFlags
		if s.token(m, "?") {
			f |= model.MemberOptional
		}
		if s.token(m, "readonly") {
			f |= model.MemberReadonly
		}
		switch s.k(m) {
		case "property_signature":
			pt := w.undeclared()
			if how, tn := annotated(s, m); how == tyNode {
				pt = w.typ(tn)
			}
			t.Members = append(t.Members, w.member(model.MemberField, propertyName(s, s.child(m, "name")), pt, f))
		case "method_signature":
			t.Members = append(t.Members, w.member(model.MemberMethod, propertyName(s, s.child(m, "name")), w.funcType(m, false), f))
		case "call_signature":
			t.Members = append(t.Members, w.member(model.MemberCallSignature, "", w.funcType(m, false), 0))
		case "construct_signature":
			t.Members = append(t.Members, w.member(model.MemberConstructSignature, "", w.funcType(m, false), 0))
		case "index_signature":
			if mc := s.firstOfKind(m, "mapped_type_clause"); mc != noNode {
				if of := w.mappedOver(m, mc); of != noNode {
					return w.mappedType(body, of)
				}
				return w.unresolvedType(body, model.ReasonMissingType, model.NoSym)
			}
			mt := spec(model.TypeMap)
			mt.Key, mt.Elem = w.typ(s.child(m, "index_type")), w.typ(s.child(m, "type"))
			t.Members = append(t.Members, w.member(model.MemberIndexSignature, "", w.t.Type(mt), f&^model.MemberOptional))
		}
	}
	return w.t.Type(t)
}

// mappedType is mapped type n whose members are those of type node of, member by member: in a body, that type. In a declaration
// it needs evaluation (TypeUnresolved MissingType with its record), and holds the type it is mapped over (Elem), so a reader
// that evaluates it (body typing) reads that.
func (w *fragWriter) mappedType(n, of nid) model.TypeIx {
	if w.evaluates {
		return w.typ(of)
	}
	w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
	t := spec(model.TypeUnresolved)
	t.Elem = w.typ(of)
	return w.t.Type(t)
}

// mappedOver is T of the mapped type { [K in keyof T]: T[K] } of index signature m and clause mc (with readonly, or -?:
// each member T has, of its type): its members are T's own. noNode for any other mapped type, and for one that makes the
// members optional (+?, ?), whose types differ from T's.
func (w *fragWriter) mappedOver(m, mc nid) nid {
	s := w.m.s
	key := s.child(mc, "name")
	over := s.child(mc, "type")
	value := s.child(m, "type")
	if key == noNode || s.k(over) != "index_type_query" || value == noNode || s.child(mc, "alias") != noNode {
		return noNode
	}
	of, how := lastChild(s, over), s.k(value)
	for how == "type_annotation" || how == "omitting_type_annotation" || how == "adding_type_annotation" || how == "opting_type_annotation" {
		if how == "adding_type_annotation" || how == "opting_type_annotation" {
			return noNode
		}
		value = lastChild(s, value)
		how = s.k(value)
	}
	at := s.children(value)
	if how != "lookup_type" || len(at) != 2 || s.text(at[0]) != s.text(of) || s.text(at[1]) != s.text(key) {
		return noNode
	}
	return of
}

// importType is import('m').T in a type position: T of the module the dynamic import's fact resolved.
func (w *fragWriter) importType(n nid) model.TypeIx {
	s := w.m.s
	call, prop := s.child(n, "object"), s.child(n, "property")
	if s.k(call) != "call_expression" || s.k(s.child(call, "function")) != "import" {
		return w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
	}
	for k, fc := range w.m.h.Facts {
		if fc.Start != s.start[call] || fc.Form != formDynamicImport {
			continue
		}
		module := w.sc.factModule(w.m, k)
		t, ok := w.sc.resolve(module, s.text(prop), map[resolveKey]bool{})
		switch {
		case ok && t.outcome == exExact:
			nt := spec(model.TypeNamed)
			nt.Sym = w.t.Sym(t.sym)
			return w.t.Type(nt)
		case ok && t.reason == model.ReasonMissingDependency:
			return w.unresolvedType(n, model.ReasonMissingDependency, w.t.Sym(t.sym))
		}
		return w.unresolvedType(n, model.ReasonTypeCheckError, w.t.Sym(unknownMember(module, s.text(prop))))
	}
	return w.unresolvedType(n, model.ReasonMissingType, model.NoSym)
}

// typeSym is the declaration a type reference names (a name, a dotted name or a generic's name); ok is false for
// any other type or a name that does not resolve.
func (w *fragWriter) typeSym(n nid) (translate.SymSpec, bool) {
	s := w.m.s
	if s.k(n) == "generic_type" {
		n = s.child(n, "name")
	}
	switch s.k(n) {
	case "type_identifier":
		sym, tp, out := w.refSym(n, spType)
		return sym, tp == "" && out == exExact
	case "nested_type_identifier":
		var parts []nid
		if mod := s.child(n, "module"); mod != noNode {
			parts = (&binder{s: s}).nestedParts(mod)
		}
		return w.qualified(append(parts, s.child(n, "name")), spType)
	}
	return translate.SymSpec{}, false
}
