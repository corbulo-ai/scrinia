package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// placeKind is where a binding's value lives as seen from a callable body.
type placeKind uint8

const (
	plLocal   placeKind = iota + 1 // a slot of this callable
	plCapture                      // a slot of an enclosing callable this closure captures
	plGlobal                       // a module or namespace binding: a global of the unit (its declaration's symbol)
	plImport                       // an import binding: the declaring module's member, or a module namespace
	plClass                        // a class expression's own name inside its class: the class value
)

// place is a binding's place: its slot key (local, capture), its symbol (global, import, class) and how the
// symbol was established.
type place struct {
	kind placeKind
	key  localKey
	sym  translate.SymSpec
	prov model.Provenance
	decl int // the declaration of the binding's value (-1 for none)
	// held: an import of a const binding, the closures it and its object's members hold for good (exportTarget.held)
	held map[string]translate.SymSpec
	// typed: an import whose run-time code is another module's than its declaration's (fragWriter.importCode), the
	// declaration typing it; sym and held are then the run-time module's. Zero: sym types it.
	typed translate.SymSpec
	// member: an exported variable of a namespace, whose one cell is the member sym of the namespace object the
	// binding ns holds (tsc reads and writes N.x for it; it is no global of the unit)
	member bool
	ns     int
	// module: the value of a whole module a require gives (const x = require('m'), or the call in place), whose call
	// is a call of the module's default export when its declarations do not establish a function (importCallee)
	module bool
}

// typedBy reports whether sym, established as p, is a declaration that types what names it: exactly, or one of a
// source of the repository that is not known to be what runs (surfaces.through).
func typedBy(sym translate.SymSpec, p model.Provenance) bool {
	return p.Compl == model.CompletenessExact || p.Why == model.ReasonMissingDependency && sym.Kind != model.SymUnknown &&
		repositoryPkg(sym.Pkg) && !isDeclarationFile(sym.Pkg)
}

// unrun reports a sym that types what names it without being known to be what runs (surfaces.through).
func unrun(sym translate.SymSpec, p model.Provenance) bool {
	return p.Compl != model.CompletenessExact && typedBy(sym, p)
}

// ownerOf is the callable declaration whose scope a binding lives in (-1 for a class body or a type scope).
func (m *mod) ownerOf(b int) int {
	sc := m.b.functionContext(m.b.binds[b].scope)
	if i, ok := m.index().scopeOf[sc]; ok {
		return i
	}
	return -1
}

// isGlobal reports a binding of the module or a namespace (not of a block of the module init).
func (m *mod) isGlobal(b int) bool {
	sc := m.b.binds[b].scope
	k := m.b.scopes[sc].kind
	return k == scModule || k == scNamespace
}

// placeOf is where binding b lives from callable f.
func (f *fn) placeOf(b int) place {
	m := f.m
	bd := &m.b.binds[b]
	if m.isGlobal(b) {
		return f.globalPlace(b)
	}
	if m.b.scopes[bd.scope].kind == scClass && bd.kind == bClass {
		if d, ok := m.index().declAt[m.b.scopes[bd.scope].node]; ok {
			return place{kind: plClass, sym: symOf(m.path, &m.decls[d]), prov: syntaxExact, decl: d}
		}
	}
	key := localKey{kind: keyBinding, id: b}
	if m.ownerOf(b) == f.decl {
		return place{kind: plLocal, key: key, decl: -1}
	}
	return place{kind: plCapture, key: key, decl: -1}
}

// globalPlace is a module or namespace binding's place: an import's declaring identity (through the export
// surfaces), else the symbol of the declaration of its value, else a symbol the module's binding names.
func (f *fn) globalPlace(b int) place {
	m := f.m
	bd := &m.b.binds[b]
	d, hasDecl := m.of[b]
	if fb, ok := m.imports[bd.name]; ok && (bd.kind == bImport || !hasDecl || m.requireBinding(b, fb[0])) && m.b.scopes[bd.scope].kind == scModule {
		t := f.w.importMember(fb[0], fb[1])
		pl := place{kind: plImport, sym: t.sym, prov: t.prov(), decl: -1, held: t.held, module: m.h.Facts[fb[0]].Bindings[fb[1]].Imported == "module"}
		if c, ok := f.w.importCode(fb[0], fb[1], t); ok {
			pl.typed, pl.sym, pl.held = t.sym, c.sym, c.held
		}
		return pl
	}
	if hasDecl {
		pl := place{kind: plGlobal, sym: symOf(m.path, &m.decls[d]), prov: syntaxExact, decl: d}
		pl.ns, pl.member = m.namespaceOf(b)
		return pl
	}
	recv := ""
	if sc := m.b.scopes[bd.scope]; sc.kind == scNamespace {
		recv = sc.name
	}
	return place{kind: plGlobal, sym: translate.SymSpec{Kind: model.SymGlobal, Pkg: m.path, Name: bd.name, Recv: recv}, prov: syntaxExact, decl: -1}
}

// requireBinding reports whether module binding b is a binding of require fact k that names what the module exports
// for good: the fact is an import of the file (a module-level `const x = require('m')` or its destructured form,
// importBindings) and nothing writes the binding after its declaration. A read of it is then a read of the
// module's member (or of the module), as an import binding's is; a binding written again holds whatever was stored.
func (m *mod) requireBinding(b, k int) bool {
	fc := m.h.Facts[k]
	return fc.Form == formRequire && m.require[fc.Start] && !m.b.binds[b].written
}

// namespaceOf is the binding of the namespace whose object holds binding b as its member — the first binding of the
// namespace's name in its scope, which a merged declaration's parts all fill (mergedObject) — when b is an exported
// variable of a namespace with code: tsc emits it as the object's member only (N.x), never as a variable.
func (m *mod) namespaceOf(b int) (int, bool) {
	bd := &m.b.binds[b]
	sc := m.b.scopes[bd.scope]
	d, ok := m.of[b]
	if sc.kind != scNamespace || !ok || m.decls[d].kind != model.DeclVariable ||
		m.decls[d].flags&(model.DeclExported|model.DeclTypeOnly) != model.DeclExported {
		return 0, false
	}
	s := m.s
	name := sc.node
	if s.k(name) != "identifier" {
		name = s.child(sc.node, "name")
	}
	if s.k(name) == "nested_identifier" {
		parts := (&binder{s: s}).nestedParts(name)
		name = parts[len(parts)-1]
	}
	nb, ok := m.b.bindAt[name]
	if !ok || m.b.binds[nb].kind != bNamespace {
		return 0, false
	}
	if i, ok := m.b.in(m.b.binds[nb].scope, m.b.binds[nb].name, spValue); ok {
		nb = i
	}
	return nb, true
}

// nsMemberRead reads namespace member place pl (an exported variable of a namespace) at n: the member of the
// namespace object.
func (f *fn) nsMemberRead(n nid, pl place, t model.TypeIx) model.ValIx {
	obj := f.readBinding(pl.ns, n)
	return f.typed(f.b.Ops().FieldRead(f.head(n, t, pl.prov), obj, f.tb.Sym(pl.sym)), t)
}

// nsMemberWrite writes v to namespace member place pl at n.
func (f *fn) nsMemberWrite(n nid, pl place, v model.ValIx) {
	obj := f.readBinding(pl.ns, n)
	f.b.Ops().FieldWrite(f.stmtHead(n, pl.prov), model.AssignReference, obj, f.tb.Sym(pl.sym), v)
}

// nsMemberOf is the namespace member place of N.name when obj is an identifier bound to a namespace of the file
// and name its exported variable (N.a read or written outside the namespace is the same member as inside).
func (f *fn) nsMemberOf(obj nid, name string) (place, bool) {
	s := f.s
	if s.k(obj) != "identifier" {
		return place{}, false
	}
	rf, ok := f.refOf(obj)
	if !ok || rf.kind != refBinding || f.m.b.binds[rf.binding].kind != bNamespace || !f.m.isGlobal(rf.binding) {
		return place{}, false
	}
	pl := f.globalPlace(rf.binding)
	if pl.kind != plGlobal {
		return place{}, false
	}
	d := f.w.memberDecl(joinRecv(pl.sym.Recv, pl.sym.Name), name)
	if d < 0 || f.m.decls[d].binding < 0 {
		return place{}, false
	}
	mp := f.globalPlace(f.m.decls[d].binding)
	if !mp.member {
		return place{}, false
	}
	return mp, true
}

// heldRanges are the source ranges whose names callable i holds from the callables around it: for a class's
// constructor the initialisers of the class's instance fields, which run in it (fieldInit), then its own node's
// (a synthesised constructor has no source of its own). own is the index of its own range (-1: none).
func (m *mod) heldRanges(i int) (ranges [][2]uint32, own int) {
	s, d := m.s, &m.decls[i]
	if d.kind == model.DeclCallable && d.sub == uint8(model.CallableConstructor) && d.parent >= 0 {
		for j := d.parent + 1; j < len(m.decls); j++ {
			fd := &m.decls[j]
			if fd.parent != d.parent || fd.kind != model.DeclField || fd.flags&model.DeclStatic != 0 || !runsCode(s, fd) {
				continue
			}
			if v := s.child(fd.node, "value"); v != noNode {
				ranges = append(ranges, [2]uint32{s.start[v], s.end[v]})
			}
		}
	}
	if d.synth {
		return ranges, -1
	}
	return append(ranges, [2]uint32{s.start[d.node], s.end[d.node]}), len(ranges)
}

// captures are the slots callable i captures, in order of first use: every binding of an enclosing callable it (or
// a closure nested in it) uses, and the this and arguments of an enclosing function it reads through arrows. A
// field initialiser's this is its constructor's own receiver (fieldInit).
func (m *mod) captures(i int) []localKey {
	x := m.index()
	if cs, ok := x.caps[i]; ok {
		return cs
	}
	s := m.s
	ranges, own := m.heldRanges(i)
	inside := func(n nid) bool {
		for _, r := range ranges {
			if s.start[n] >= r[0] && s.start[n] < r[1] {
				return true
			}
		}
		return false
	}
	seen := map[localKey]bool{}
	var out []localKey
	add := func(k localKey) {
		if !seen[k] {
			seen[k] = true
			out = append(out, k)
		}
	}
	for ri, r := range ranges {
		for _, rf := range m.b.refsIn(s, r[0], r[1]) {
			switch rf.kind {
			case refBinding:
				if rf.typ || m.isGlobal(rf.binding) {
					continue
				}
				bd := &m.b.binds[rf.binding]
				if m.b.scopes[bd.scope].kind == scClass && bd.kind == bClass {
					continue
				}
				if o := m.ownerOf(rf.binding); o < 0 || o == i || inside(m.decls[o].node) {
					continue
				}
				if m.objectless(rf.binding) {
					continue
				}
				add(localKey{kind: keyBinding, id: rf.binding})
			case refThis, refArguments:
				sc := m.b.scopes[rf.scope]
				if ri != own || sc.kind == scModule || sc.kind == scNamespace || inside(sc.node) {
					continue
				}
				k := keyThis
				if rf.kind == refArguments {
					k = keyArguments
				}
				add(localKey{kind: k, id: rf.scope})
			case refGlobal:
			}
		}
	}
	x.caps[i] = out
	return out
}

// usesOwn reports whether callable f (or an arrow nested in it) reads its own this or arguments (kind refThis or
// refArguments provided by its own scope).
func (f *fn) usesOwn(kind refKind) bool {
	s := f.s
	for _, rf := range f.m.b.refsIn(s, s.start[f.node], s.end[f.node]) {
		if rf.kind == kind && rf.scope == f.scope {
			return true
		}
	}
	return false
}

// slot returns the slot of key, declaring it on first use (a per-iteration copy replaces a for binding while the
// loop body runs).
func (f *fn) slot(k localKey, n nid) model.LocalIx {
	if k.kind == keyBinding {
		if l, ok := f.over[k.id]; ok {
			return l
		}
	}
	if l, ok := f.locals[k]; ok {
		return l
	}
	name, typ, role := f.slotSpec(k)
	return f.newSlot(k, name, typ, role, n)
}

// newSlot declares a slot.
func (f *fn) newSlot(k localKey, name string, typ model.TypeIx, role model.LocalRole, n nid) model.LocalIx {
	l := f.b.Local(nil, name, typ, role, f.site(n))
	f.locals[k] = l
	f.ltype[l] = typ
	return l
}

// slotSpec is the name, declared type and role of a slot of this callable.
func (f *fn) slotSpec(k localKey) (string, model.TypeIx, model.LocalRole) {
	switch k.kind {
	case keyThis:
		return "this", f.unknown(), model.LocalReceiver
	case keyArguments:
		return "arguments", f.unknown(), model.LocalVar
	case keyBinding, keyCopy:
	}
	b := &f.m.b.binds[k.id]
	return b.name, f.bindingType(k.id), model.LocalVar
}

// capturedFrom marks the parent's slot of a capture key as captured (and written when the closure writes it).
func (f *fn) capturedFrom(l model.LocalIx, written bool) {
	flags := model.LocalCaptured
	if written {
		flags |= model.LocalCapturedWritten
	}
	f.b.Mark(l, flags)
}

// writes reports whether callable i (or a closure in it) writes binding b.
func (m *mod) writes(i, b int) bool {
	ranges, _ := m.heldRanges(i)
	for _, r := range ranges {
		for _, rf := range m.b.refsIn(m.s, r[0], r[1]) {
			if rf.kind == refBinding && rf.binding == b && rf.write {
				return true
			}
		}
	}
	return false
}
