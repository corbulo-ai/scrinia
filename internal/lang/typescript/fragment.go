package typescript

import (
	"bytes"
	"crypto/sha256"
	"math"
	"unicode"

	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// fragWriter writes one file's declaration fragment from its module (phase D): every declaration with its declared
// type, import targets resolved to the declaring identity through the export surfaces,
// directives, syntax gaps, unresolved records, and the callables with their body keys and roles.
type fragWriter struct {
	docs bool // the fragment writes its callables' doc comments (plan.writesDocs)
	p    *plan
	u    *unit
	m    *mod
	sc   *surfaces
	fb   *translate.File // the fragment (nil when writing a type surface)
	t    tables          // the tables types and symbols go to
	// recorded are the type nodes whose unresolved record is written (a type mapped twice, as an interface's
	// member and as its field's declared type, is recorded once).
	recorded map[nid]bool
	// evaluates: types are written for a body's typing, which reads what a declaration only records as in need of evaluation
	evaluates bool
	roles     map[int]callableRole // the callables' roles (nil when writing a type surface)
	library   *libPackage          // the file's library package (nil for a file of the repository)
	env       *tenv                // the declarations in reach (nil: what a library calls is not stated)
}

// declFlags are declaration d's flags as stored. No body of a library file is imported: its declarations lose
// HasBody, and where the package holds run-time source every callable, variable and field is BodyNotImported (its
// code and its accessors are in the dependency's source); a package of declarations only declares them without body.
func (w *fragWriter) declFlags(d *declIR) model.DeclFlags {
	fl := d.flags
	if w.library == nil {
		return fl
	}
	fl &^= model.DeclHasBody
	if !w.library.runtime {
		return fl
	}
	switch d.kind {
	case model.DeclCallable, model.DeclVariable, model.DeclField:
		fl |= model.DeclBodyNotImported
	case model.DeclInvalid, model.DeclTypeDecl, model.DeclImport, model.DeclParam, model.DeclResult, model.DeclTypeParam, model.DeclBase,
		model.DeclNamespace, model.DeclVariant:
	}
	return fl
}

// tables are a fragment's or a type surface's type tables, with where unresolved records go.
type tables interface {
	translate.Tables
	OptString(s string) model.StrIx
	AddUnresolved(s model.UnresolvedSpec)
}

// moduleOf is the module identity a dependency's declarations name: the file reached (the type view's for a
// closed set), a Node built-in's node: identity, or for a dependency nothing provides, its npm: identity (a
// package) or the path it names (a relative specifier).
func moduleOf(file string, fc fact, o outcome) string {
	switch {
	case len(o.alts) > 0:
		return o.alts[0].path
	case o.kind == outStandard:
		return o.std
	case o.kind == outNone:
		return ""
	case o.spec != "" && isBare(o.spec):
		return "npm:" + o.spec
	case isBare(fc.Spec) && fc.Form != formReferencePath:
		return "npm:" + fc.Spec
	}
	if j := join(dirOf(file), fc.Spec); j != "" {
		return j
	}
	return fc.Spec
}

// fileFragment writes file f's fragment.
func (p *plan) fileFragment(u *unit, f int, m *mod, sc *surfaces, content []byte, keys map[int][32]byte, roles map[int]callableRole,
	calls []decorCall, env *tenv) ([]byte, error) {
	file, h := p.files[f], p.headers[f]
	size, err := lang.Offset32(len(content))
	if err != nil {
		return nil, err
	}
	sigs := model.DeclaredSignaturesStated
	if !p.writesDocs(f) {
		sigs = model.DeclaredSignaturesInvalid // its doc comments are not written (fragWriter.decl): not recorded
	}
	fb := translate.NewFile(model.FileHeader{Lang: ID, Dialect: h.Dialect, Semantics: model.UnitUndefined | model.UnitUntypedElems | model.UnitReferenceObjects | model.UnitNamedMembers | model.UnitArityCalls | model.UnitInheritedMembers | model.UnitImportsStated | model.UnitEventLoop, Access: model.DeclaredAccessStated, Values: model.DeclaredValuesStated, Signatures: sigs, Expansions: model.DeclaredExpansionsStated, Class: file.Class, Size: size,
		NonBlank: lang.NonBlankLines(content), Content: file.Content, Cond: model.NoCond}, lang.LineStarts(content))
	fb.SetPath(file.Path, file.Path)
	w := &fragWriter{p: p, u: u, m: m, sc: sc, fb: fb, t: fb, roles: roles, library: p.libPkg[f], docs: p.writesDocs(f), env: env}
	reported := map[int]bool{}
	for i := range m.decls {
		w.decl(i, reported)
	}
	w.decorators(calls)
	if w.library == nil {
		w.exportNames()
	}
	for _, dr := range h.Directives {
		fb.AddAttribute(model.NoDecl, model.AttributeDirective, fb.String(dr.Name), fb.OptString(dr.Value), model.Site{Start: dr.Start, End: dr.End})
	}
	for _, g := range h.Gaps {
		open := model.LayerControl | model.LayerValue | model.LayerCall
		if text := m.s.src[g.Start:g.End]; namesAny(text) || breaksOff(text) {
			// an ERROR node: text the parser skipped, where nothing declares (header_walk), may hold a class
			// declaration, so the file's declarations are not all known (link hiddenDecls); a missing token
			// skips no text, and text without a name declares nothing, unless it ends what is declared around it
			open |= model.LayerDecl
		}
		fb.AddOpaque(model.OpaqueSpec{Kind: model.OpaqueSyntaxGap, Reason: model.ReasonParseRecovery,
			Construct: model.ConstructID{Lang: ID, Row: rSyntaxGap}, Open: open,
			Site: model.Site{Start: g.Start, End: g.End}, Sym: model.NoSym})
	}
	for i := range m.decls {
		d := &m.decls[i]
		if d.body == noNode || w.library != nil {
			continue // no body of a library file is in the generation
		}
		src := m.s.src[m.s.start[d.body]:m.s.end[d.body]]
		fb.AddCallable(model.DeclIx(i), m.bodyOrigin(i), sha256.Sum256(src), keys[i], roleOf(roles, i), m.nesting(i))
	}
	frag, err := fb.Finish()
	if err != nil {
		return nil, err
	}
	b := store.NewBuilder(store.KindFragment, p.lang.stamps())
	if err := b.Add(store.SecFile, 0, 0, frag); err != nil {
		return nil, err
	}
	return b.Bytes()
}

// decl writes declaration i.
func (w *fragWriter) decl(i int, reported map[int]bool) {
	m := w.m
	d := &m.decls[i]
	parent := model.NoDecl
	if d.parent >= 0 {
		parent = model.DeclIx(d.parent)
	}
	site := model.Site{}
	if d.node != noNode {
		site = m.s.site(d.node)
	}
	ds := model.DeclSpec{Kind: d.kind, Sub: d.sub, Parent: parent, Name: w.fb.OptString(d.name), Recv: w.fb.OptString(d.recv),
		Ord: d.rowOrd(), Key: d.key(m.path),
		Type: w.declType(i), Order: d.order, Site: site, Cond: model.NoCond, Flags: w.declFlags(d), Value: model.NoLit,
		Target: model.NoSym, Prov: d.prov}
	if d.value != nil {
		switch {
		case d.value.lit != model.LitInvalid:
			ds.Value = w.fb.Lit(d.value.lit, d.value.bits, "")
		case d.value.str:
			ds.Value = w.fb.Lit(model.LitString, 0, d.value.text)
		default:
			ds.Value = w.fb.Lit(model.LitFloat, math.Float64bits(d.value.num), "")
		}
	}
	if d.kind == model.DeclImport {
		w.importDecl(d, &ds, reported)
	}
	if w.roles[i].outside {
		ds.Flags |= model.DeclOutside
	}
	ds.Flags |= w.calledUnseen(d)
	if w.roles[i].unimported && !w.roles[i].outside && d.kind == model.DeclCallable && d.body != noNode {
		ds.Flags |= model.DeclUnimportedExport
	}
	x := w.fb.AddDecl(ds)
	if d.vis != model.VisibilityInvalid {
		w.fb.AddVisibility(x, d.vis)
	}
	if d.kind == model.DeclCallable && d.node != noNode && !d.synth && w.docs {
		if c := m.s.docComment(d.node); c != noNode {
			if text := translate.DocText(m.s.text(c)); text != "" {
				w.fb.AddAttribute(x, model.AttributeDoc, model.NoStr, w.fb.String(text), m.s.site(c))
			}
		}
	}
}

// declType builds declaration i's type.
func (w *fragWriter) declType(i int) model.TypeIx {
	d := &w.m.decls[i]
	switch d.typ {
	case tyNode:
		if d.typeNode == noNode {
			return model.NoType
		}
		return w.typ(d.typeNode)
	case tyFunc:
		return w.funcType(d.typeNode, false)
	case tyCtor:
		return w.funcType(d.typeNode, !ctorReturnsObject(w.m.s, d.typeNode))
	case tySetter:
		return w.funcType(d.typeNode, true)
	case tyObject:
		return w.objectType(d.typeNode, d.extends)
	case tyReceiver:
		return w.receiver(d.owner2)
	case tyStatic:
		t := spec(model.TypeMeta)
		n := spec(model.TypeNamed)
		n.Sym = w.t.Sym(symOf(w.m.path, &w.m.decls[d.owner2]))
		t.Elem = w.t.Type(n)
		return w.t.Type(t)
	case tyGetter, tySynthSet:
		t := spec(model.TypeFunc)
		t.Members = []model.MemberSpec{w.member(model.MemberResult, "", w.undeclared(), 0)}
		if d.typ == tySynthSet {
			t.Members[0].Kind = model.MemberParam
		}
		return w.t.Type(t)
	case tyBool:
		return w.basic(model.BasicBool)
	case tyVoid:
		return w.basic(model.BasicVoid)
	case tyHeritage:
		return w.heritageType(d.typeNode)
	case tyAccessor:
		return w.accessorType(i)
	case tySynthCtor:
		t := spec(model.TypeFunc)
		if d.typeNode != noNode {
			t.Flags |= model.TypeVariadic
			t.Members = []model.MemberSpec{w.member(model.MemberParam, "", w.undeclared(), 0)}
		}
		return w.t.Type(t)
	case tyNew:
		return w.newType(d.typeNode)
	case tyNone:
	}
	return model.NoType
}

// newType is the class that new expression n makes an instance of, where its name is one (NoType: it is a value's).
func (w *fragWriter) newType(n nid) model.TypeIx {
	sym, _, out := w.refSym(w.m.s.unwrapParens(w.m.s.child(n, "constructor")), spValue)
	if out != exExact || sym.Kind != model.SymType {
		return model.NoType
	}
	t := spec(model.TypeNamed)
	t.Sym = w.t.Sym(sym)
	return w.t.Type(t)
}

// accessorType is an accessor field's declared type: its getter's result, else its setter's parameter.
func (w *fragWriter) accessorType(i int) model.TypeIx {
	s := w.m.s
	for j := i + 1; j < len(w.m.decls); j++ {
		g := &w.m.decls[j]
		if g.parent != i || g.kind != model.DeclCallable {
			continue
		}
		if g.sub == uint8(model.CallableGetter) && s.child(g.typeNode, "return_type") != noNode {
			return w.resultType(g.typeNode)
		}
		if g.sub == uint8(model.CallableSetter) {
			if ps := s.child(g.typeNode, "parameters"); ps != noNode {
				for _, p := range s.children(ps) {
					if how, tn := annotated(s, p); how == tyNode {
						return w.typ(tn)
					}
				}
			}
		}
	}
	return model.NoType
}

// heritageType is the base an extends clause names: a class declaration or global by name (with its type
// arguments); any other expression computes the base at run time (Open DynamicCode).
func (w *fragWriter) heritageType(clause nid) model.TypeIx {
	s := w.m.s
	value, args := s.child(clause, "value"), s.child(clause, "type_arguments")
	if s.k(clause) == "class_heritage" {
		value = lastChild(s, clause)
	}
	v := s.unwrap(value)
	var sym translate.SymSpec
	ok, named := false, false
	switch s.k(v) {
	case "identifier":
		if w.parameterBase(v) {
			// a class extending a parameter (a constructor passed in, typed by a type parameter or not): its base class
			// is whatever value the call passes, computed at run time
			return w.unresolvedType(value, model.ReasonDynamicCode, model.NoSym)
		}
		var out exportOutcome
		sym, _, out = w.refSym(v, spValue)
		ok, named = out == exExact, true
	case "member_expression":
		if parts, isName := dotted(s, v); isName {
			sym, ok = w.qualified(parts, spValue)
			named = true
		}
	}
	switch {
	case !ok && named && sym.Kind == model.SymUnknown && sym.Pkg == "globalThis":
		return w.unresolvedType(value, w.p.globalReason(w.u.config), w.t.Sym(sym)) // a global nothing in scope declares
	case !ok && named && sym.Kind == model.SymUnknown && sym.Pkg != w.m.path:
		u := spec(model.TypeUnresolved) // a base imported from a module nothing provides: the import records it
		u.Sym = w.t.Sym(sym)
		return w.t.Type(u)
	case !ok && named:
		return w.unresolvedType(value, model.ReasonTypeCheckError, w.t.Sym(sym))
	case !ok:
		return w.unresolvedType(value, model.ReasonDynamicCode, model.NoSym) // a base computed at run time
	}
	t := spec(model.TypeNamed)
	t.Sym = w.t.Sym(sym)
	if args != noNode {
		t.Kind = model.TypeInstance
		for _, a := range s.children(args) {
			t.Members = append(t.Members, w.member(model.MemberTypeArg, "", w.typ(a), 0))
		}
	}
	return w.t.Type(t)
}

// parameterBase reports whether identifier n names a parameter of an enclosing function.
func (w *fragWriter) parameterBase(n nid) bool {
	i, ok := w.m.b.refAt[n]
	if !ok {
		return false
	}
	rf := w.m.b.refs[i]
	return rf.kind == refBinding && w.m.b.binds[rf.binding].kind == bParam
}

// dotted returns the identifiers of a dotted name a.b.c; ok is false for any other expression.
func dotted(s *syntax, n nid) ([]nid, bool) {
	switch s.k(n) {
	case "identifier":
		return []nid{n}, true
	case "member_expression":
		parts, ok := dotted(s, s.child(n, "object"))
		p := s.child(n, "property")
		return append(parts, p), ok && s.k(p) == "property_identifier"
	}
	return nil, false
}

// breaksOff reports whether text the parser skipped opens or closes something: the members of a class behind it are then read as statements
// that follow the class. The braces of an escape in a template type (\u{…}) do not.
func breaksOff(text []byte) bool {
	return bytes.ContainsAny(text, "(){}") && !bytes.ContainsRune(text, '\\')
}

// namesAny reports whether text the parser skipped holds a letter, a digit, _ or $: text without one (a stray }, an
// escape in a template type) declares nothing.
func namesAny(text []byte) bool {
	return bytes.ContainsFunc(text, func(r rune) bool { return r == '_' || r == '$' || unicode.IsLetter(r) || unicode.IsDigit(r) })
}
