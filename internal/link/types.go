package link

import (
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// typeRelations writes the type relation rows of the unit's declarations: per embedded field of a
// struct and per embedded member of an interface one EdgeTEmbeds row (Aux: its position among the struct's fields,
// or among the interface's embedded members), and per declared base one EdgeTInherits (an extends base) or
// EdgeTImplements (a declared contract) row (Aux: its position among the type's bases of that kind). Src is the type's
// declaration, Dst the declaration the base's symbol resolves to — a repository, library or missing unit's — never
// a namesake found by name. A base whose type could not be established has one Open row: to the missing
// declaration its symbol names (as spelled: nothing establishes it), or, when it names none (a base computed at run time), to the opaque sink, with the
// reason its unresolved record states. An embedded basic type (Go's `struct{ int }`) names no declaration and has
// no row: it promotes no member.
func (l *linker) typeRelations(parts []*partView) {
	for pi, pv := range parts {
		files := make([]uint32, 0, len(pv.files))
		for fo := range pv.files {
			files = append(files, fo)
		}
		sort.Slice(files, func(i, j int) bool { return files[i] < files[j] })
		for _, fo := range files {
			l.part = uint32(pi)
			l.fileTypeRelations(pv.files[fo])
			l.nominalRelations(pv.files[fo])
			l.hiddenDecls(pv.files[fo])
		}
	}
}

func (l *linker) fileTypeRelations(fr *model.FileFragment) {
	d := &fr.Decls
	tab := fileTables(fr)
	typeDecl := func(x model.DeclIx) bool {
		return x != model.NoDecl && int(x) < len(d.Kind) && d.Kind[x] == model.DeclTypeDecl
	}
	for di, k := range d.Kind {
		switch {
		case k == model.DeclField && model.FieldKind(d.Sub[di]) == model.FieldEmbedded && typeDecl(d.Parent[di]):
			l.typeRelation(fr, tab, model.EdgeTEmbeds, model.BasisTyped, d.Key[d.Parent[di]], "", d.Type[di], d.Site[di], d.Order[di], d.Prov[di])
		case k == model.DeclBase && typeDecl(d.Parent[di]):
			kind := model.EdgeTInherits
			switch model.BaseKind(d.Sub[di]) {
			case model.BaseExtends, model.BasePrepends, model.BaseRequires: // a supertrait is the type graph's inheritance edge
			case model.BaseImplements:
				kind = model.EdgeTImplements
			case model.BaseInvalid, model.BaseDefines:
				continue
			}
			p := d.Parent[di]
			l.typeRelation(fr, tab, kind, model.BasisResolved, d.Key[p], joinOwner(tab.str(d.Recv[p]), tab.str(d.Name[p])), d.Type[di], d.Site[di], d.Order[di],
				d.Prov[di])
		case k == model.DeclTypeDecl && model.TypeDeclKind(d.Sub[di]) == model.TypeDeclInterface:
			t := d.Type[di]
			if t == model.NoType || int(t) >= len(fr.Types.Kind) || fr.Types.Kind[t] != model.TypeInterface {
				continue
			}
			bases := declaredBases(fr, model.DeclIx(di))
			sp := fr.Types.Members[t]
			n := uint32(0)
			for m := sp.Off; m < sp.Off+sp.N; m++ {
				if fr.TypeMembers.Kind[m] != model.MemberEmbedded || bases[baseSym(fr, fr.TypeMembers.Type[m])] {
					continue
				}
				l.typeRelation(fr, tab, model.EdgeTEmbeds, model.BasisTyped, d.Key[di], "", fr.TypeMembers.Type[m], d.Site[di], n, d.Prov[di])
				n++
			}
		}
	}
}

// typeRelation writes the rows of one relation of kind kind from the type declared under key src (named name, owner
// qualified: an extends base is recorded under it for super calls) to the type t names, on basis basis: an embedded
// type's is the type checker's, a declared base's the resolution of the name it spells. stated is the provenance the
// declaration (the base row, the embedded field) states: a row is never stronger than it (statedProv).
func (l *linker) typeRelation(fr *model.FileFragment, tab *tables, kind model.EdgeKind, basis model.Basis, src model.KeyHash, name string, t model.TypeIx,
	at model.Site, aux uint32, stated model.Provenance) {
	from := model.FullRef{Unit: 0, Key: src}
	ty := &fr.Types
	if t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer {
		t = ty.Elem[t] // an embedded *T names T
	}
	if t == model.NoType || int(t) >= len(ty.Kind) {
		if kind == model.EdgeTInherits {
			l.computedBase(from, src, name, aux, basis, model.ReasonMissingType) // a base whose type is not stated
		}
		return
	}
	switch ty.Kind[t] {
	case model.TypeNamed, model.TypeInstance:
		s := tab.sym(ty.Sym[t])
		dsts := l.lk.resolve(nil, s)
		if kind == model.EdgeTInherits && (len(dsts) == 0 || l.valueBase(dsts)) {
			// the base names a value (a variable holding a constructor, a parameter), or nothing link can resolve,
			// not a class: which class it holds is computed at run time
			l.computedBase(from, src, name, aux, basis, model.ReasonDynamicCode)
			return
		}
		for _, dst := range dsts {
			prov, reason := l.targetProv(dst)
			prov.Basis = basis
			prov, reason = statedProv(prov, reason, stated)
			l.add(edge{kind: kind, src: from, dst: l.ref(dst, 0), aux: aux, prov: prov, reason: reason})
			if kind == model.EdgeTInherits {
				r := hierRow{key: dst.key, kind: model.HierarchySub, sub: src}
				if stated.Compl == model.CompletenessOpen {
					r.reason = stated.Why // a subtype the language does not establish: a node over it is open
				}
				l.hier = append(l.hier, r)
				if aux == 0 {
					b := l.bases[name]
					b.targets = append(b.targets, dst)
					l.bases[name] = b
				}
			}
		}
	case model.TypeUnresolved:
		reason := unresolvedTypeReason(fr, ty.Sym[t], at)
		if kind == model.EdgeTInherits && aux == 0 {
			l.bases[name] = classBase{reason: reason}
		}
		if ty.Sym[t] == model.NoSym {
			if kind == model.EdgeTInherits {
				// a base computed at run time: the class may inherit from any class
				l.hier = append(l.hier, hierRow{kind: model.HierarchyComputed, sub: src})
			}
			l.add(edge{kind: kind, src: from, dst: model.FullRef{Unit: l.unitRow(unitID{kind: model.LinkUnitOpaque})}, aux: aux,
				prov: model.Prov(basis, model.CompletenessOpen), reason: reason})
			return
		}
		s := tab.sym(ty.Sym[t])
		dst := target{ext: unitID{path: s.pkg, kind: model.LinkUnitMissing}, key: externalKey(s.pkg, s.recv, s.name), recv: s.recv, name: s.name}
		l.add(edge{kind: kind, src: from, dst: l.ref(dst, 0), aux: aux, prov: model.Prov(basis, model.CompletenessOpen), reason: reason})
		if kind == model.EdgeTInherits {
			// a base that names nothing link holds: which class it is, and so which methods the class overrides,
			// is not known
			l.hier = append(l.hier, hierRow{kind: model.HierarchyComputed, sub: src})
		}
	case model.TypeParam, model.TypeIntersection, model.TypeLiteral, model.TypeMeta, model.TypeMemberType:
		if kind == model.EdgeTInherits {
			// a class extending a value of such a type (a type parameter's constructor, an intersection with a
			// constructor, a mixin's result): its base class is computed at run time
			l.computedBase(from, src, name, aux, basis, model.ReasonDynamicCode)
		}
		// otherwise no declaration: such a type promotes no declared member
	case model.TypeInvalid, model.TypeBasic, model.TypeSlice, model.TypeArray, model.TypeMap, model.TypeChan,
		model.TypeStruct, model.TypeInterface, model.TypeFunc, model.TypeTuple, model.TypeUnion, model.TypeVariant, model.TypePointer:
		// no declaration: a basic, literal or composite type promotes no declared member
	}
}

// statedProv is the provenance of a row to a resolved type whose resolution gives prov (and reason) and whose
// declaration states stated: the weaker basis of the two, and Open when either is (the resolution's reason first,
// else the declaration's). A base the language states as a guess is never stored Exact.
func statedProv(prov model.Provenance, reason model.Reason, stated model.Provenance) (model.Provenance, model.Reason) {
	if model.Weaker(stated, prov) {
		prov.Basis, prov.Weakest = stated.Basis, stated.Weakest
	}
	if stated.Compl == model.CompletenessOpen && prov.Compl != model.CompletenessOpen {
		prov.Compl, reason = model.CompletenessOpen, stated.Why
	}
	return prov, reason
}

// classBase is a class's extends base as link resolved it: its declarations (several under build conditions), or
// none with the reason (a base computed at run time, a name nothing declares).
type classBase struct {
	targets []target
	reason  model.Reason
}

// declaresMethodOf reports whether a method of the value or pointer method set spans of a surface type is one the
// unit declares (own).
func declaresMethodOf(st *tables, s *model.TypeSurface, value, pointer model.Span, own func(sym) (target, bool)) bool {
	for _, sp := range []model.Span{value, pointer} {
		for j := sp.Off; j < sp.Off+sp.N; j++ {
			d := st.sym(s.Methods.Decl[j])
			d.kind = model.SymMethod
			if _, ok := own(d); ok {
				return true
			}
		}
	}
	return false
}

// hierarchy writes, from the unit's own type surface, the rows a class's methods and the unit's contracts state: per class and per contract the language does not satisfy by method set, one completeness row —
// a class Open OutsideCode when code outside the repository can name it (it may be extended there), else closed; such
// an interface Open ByShape (any value of a conforming shape satisfies it) — and per method a class declares its own
// row and, when it replaces an inherited one (SurfaceMethods.Overrides), an EdgeTOverrides row to that method and
// the row ordered by it. A structural interface's completeness is the nodes step's (Implementers).
func (l *linker) hierarchy(u *store.Unit, parts []*partView) error {
	s, ok, err := u.Surface()
	if err != nil || !ok {
		return err
	}
	declFlags := map[model.KeyHash]model.DeclFlags{} // the unit's type declarations' flags, by key
	for _, pv := range parts {
		for _, f := range pv.files {
			for x, k := range f.Decls.Kind {
				if k == model.DeclTypeDecl {
					declFlags[f.Decls.Key[x]] |= f.Decls.Flags[x]
				}
			}
		}
	}
	st := surfaceTables(s)
	ex := &l.lk.r.Exports
	own := func(sy sym) (target, bool) {
		for _, t := range l.lk.resolve(nil, sy) {
			if t.repo && t.unit == l.self {
				return t, true
			}
		}
		return target{}, false
	}
	rows := l.nominalRows()
	n := &s.Named
	for r := range n.Sym {
		ts := st.sym(n.Sym[r])
		if !l.lk.declares(l.self, ts.pkg) || ts.name == "" {
			continue // a library type's rows are its own; an anonymous class is called through no symbol of its own
		}
		tflags, ok := declFlags[n.Key[r]]
		if !ok {
			// a type another unit of its package declares is listed when this unit declares a method of it (Go: a
			// method in a file only this build configuration builds): its type rows are the declaring unit's
			if declaresMethodOf(st, s, n.Value[r], n.Pointer[r], own) {
				continue
			}
			return fmt.Errorf("%w: %s: its surface lists type %s, which it does not declare", store.ErrCorrupt, u.Name, ts.name)
		}
		ty := typeDecl{key: n.Key[r], flags: tflags}
		f := n.Flags[r]
		class := f&model.SurfaceClass != 0
		// a nominal class (DeclNominal) has its hierarchy rows from its declarations (nominalRelations), and what its
		// members replace from the merged linearisation (nominalOverrides): its surface states neither
		nominal := tflags&model.DeclNominal != 0
		switch {
		case nominal:
			for _, i := range rows[ty.key] {
				l.hier[i].tkey = st.Key(n.Type[r])
			}
		case f&model.SurfaceInterface != 0 && f&model.SurfaceStructural == 0:
			l.hier = append(l.hier, hierRow{key: ty.key, kind: model.HierarchyContract, sub: ty.key, reason: model.ReasonByShape})
		case class && ty.flags&model.DeclOutside != 0 && f&model.SurfaceSealed == 0:
			l.hier = append(l.hier, hierRow{key: ty.key, kind: model.HierarchyContract, sub: ty.key, reason: model.ReasonOutsideCode,
				tkey: st.Key(n.Type[r])})
		case class:
			l.hier = append(l.hier, hierRow{key: ty.key, kind: model.HierarchyContract, sub: ty.key, tkey: st.Key(n.Type[r])})
		}
		if !class {
			continue
		}
		sp := n.Value[r]
		for j := sp.Off; j < sp.Off+sp.N; j++ {
			d := st.sym(s.Methods.Decl[j])
			if !l.lk.declares(l.self, d.pkg) {
				continue // inherited from a base of another unit: the base's method, whose own row its unit writes
			}
			d.kind = model.SymMethod // with its flags: one overload of a name is the declaration of its ordinal
			m, ok := own(d)
			if !ok {
				return fmt.Errorf("%w: %s: its surface lists method %s.%s, which it does not declare", store.ErrCorrupt, u.Name, d.recv, d.name)
			}
			if m.recv != joinOwner(ts.recv, ts.name) {
				continue // inherited from a base of the unit: that class's own row
			}
			if nominal {
				continue // its override rows are the merged linearisation's (ParamStep, nominalOverrides)
			}
			over := model.NoSym
			if j < uint32(len(s.Methods.Overrides)) {
				over = s.Methods.Overrides[j]
			}
			l.ownMember(st, m, ty.key, over)
		}
		// the accessors the class declares (its protocol rows naming one member): each its own row and,
		// when it replaces an inherited accessor of the same member and kind, the override rows
		p := &s.Protocols
		for k := range p.Type {
			if p.Type[k] != n.Sym[r] || p.Member[k] == model.NoSym {
				continue
			}
			d := st.sym(p.Method[k])
			if !l.lk.declares(l.self, d.pkg) {
				continue // inherited from a base of another unit
			}
			var m target
			found := false
			for _, t := range l.lk.resolve(nil, sym{kind: model.SymMethod, pkg: d.pkg, recv: d.recv, name: d.name, ord: d.ord}) {
				if t.repo && t.unit == l.self && ex.Ord[t.row] == d.ord { // a getter and a setter share a name
					m, found = t, true
					break
				}
			}
			if !found {
				return fmt.Errorf("%w: %s: its surface lists accessor %s.%s, which it does not declare", store.ErrCorrupt, u.Name, d.recv, d.name)
			}
			if m.recv != joinOwner(ts.recv, ts.name) {
				continue // inherited from a base of the unit: that class's own row
			}
			over := model.NoSym
			if k < len(p.Overrides) {
				over = p.Overrides[k]
			}
			hides := model.NoSym
			if k < len(p.Hides) {
				hides = p.Hides[k]
			}
			l.ownMember(st, m, ty.key, over)
			l.hidesMember(st, m, ty.key, hides)
		}
	}
	return nil
}

// hidesMember writes the hierarchy row of inherited accessor hidden (not NoSym), which accessor m of class owner
// hides without replacing it: a HierarchyOverride row ordered by the hidden accessor, flagged
// Hides, so a virtual node of it is Open (ReasonAccessorHalfHidden) when owner is in the node's class's subtree. No
// EdgeTOverrides row: m replaces nothing. A hidden accessor of a unit outside the generation has no virtual node here
// to read the row: none is written.
func (l *linker) hidesMember(st *tables, m target, owner model.KeyHash, hidden model.SymIx) {
	if hidden == model.NoSym {
		return
	}
	o := st.sym(hidden)
	o.kind = model.SymMethod
	for _, t := range l.lk.resolve(nil, o) {
		if t.repo && o.ord != 0 && l.lk.r.Exports.Ord[t.row] != o.ord {
			continue // a getter and a setter share a name: the ordinal tells them apart
		}
		l.hier = append(l.hier, hierRow{key: t.key, kind: model.HierarchyOverride, sub: m.key, owner: owner, hides: 1})
	}
}

// ownMember writes the hierarchy rows of member m (a method or an accessor) that class owner declares:
// its own row and, when it replaces inherited member over (not NoSym), an EdgeTOverrides row to that member and the
// row ordered by it.
func (l *linker) ownMember(st *tables, m target, owner model.KeyHash, over model.SymIx) {
	var noBody uint8
	if l.lk.r.Exports.Flags[m.row]&model.ExportNoBody != 0 {
		noBody = 1
	}
	l.hier = append(l.hier, hierRow{key: m.key, kind: model.HierarchyMethod, sub: m.key, owner: owner, noBody: noBody})
	l.overrides(st, m, owner, over, noBody)
}

// overrides writes the EdgeTOverrides row from member m of class owner to inherited member over (none for NoSym)
// and the HierarchyOverride row ordered by it that virtual nodes read (noBody: m has no body).
func (l *linker) overrides(st *tables, m target, owner model.KeyHash, over model.SymIx, noBody uint8) {
	if over == model.NoSym {
		return
	}
	o := st.sym(over)
	o.kind = model.SymMethod
	ts := l.lk.resolve(nil, o)
	if len(ts) == 0 && l.lk.repo[o.pkg] {
		// named on a base that may inherit it (a TypeScript class whose own reach ends at that base): the method the
		// base's chain holds, of a base of any depth; none, when the whole chain is read, replaces nothing
		var known bool
		if ts, known = l.memberChain(o.pkg, o.recv, o.name); len(ts) == 0 && known {
			return
		}
	}
	if len(ts) == 0 {
		miss := target{ext: unitID{path: o.pkg, kind: model.LinkUnitMissing}, key: externalKey(o.pkg, o.recv, o.name), recv: o.recv, name: o.name}
		l.add(edge{kind: model.EdgeTOverrides, src: model.FullRef{Unit: 0, Key: m.key}, dst: l.ref(miss, 0),
			prov: model.Prov(model.BasisResolved, model.CompletenessOpen), reason: model.ReasonMissingType})
		return
	}
	for _, t := range ts {
		if t.repo && o.ord != 0 && l.lk.r.Exports.Ord[t.row] != o.ord {
			continue // a getter and a setter share a name: the ordinal tells them apart
		}
		prov, reason := l.targetProv(t)
		if reason == model.ReasonDeclarationWithoutBody {
			prov, reason = exact, model.ReasonInvalid // an abstract method is replaced all the same
		}
		prov.Basis = model.BasisResolved
		l.add(edge{kind: model.EdgeTOverrides, src: model.FullRef{Unit: 0, Key: m.key}, dst: l.ref(t, 0), prov: prov, reason: reason})
		l.hier = append(l.hier, hierRow{key: t.key, kind: model.HierarchyOverride, sub: m.key, owner: owner, noBody: noBody})
	}
}

// typeDecl is a unit's type declaration as its surface states it: its key and flags.
type typeDecl struct {
	key   model.KeyHash
	flags model.DeclFlags
}

// joinOwner is a name qualified by its local owner ("f.T"), or the name.
func joinOwner(owner, name string) string {
	if owner == "" {
		return name
	}
	return owner + "." + name
}
