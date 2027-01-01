package link

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Nominal dispatch (model.DeclNominal): a type whose subtypes are the types that declare it as a base, and whose
// members a subtype replaces by declaration. Its subtypes are not in any one unit's type surface (a surface lists a
// type's own method set: Solidity's contracts, Python's classes), so a call's candidates are found from declarations,
// generation-wide, by the node's range unit (nominalNode): per instance of a type in the
// receiver class's subtree, the member its linearisation (C3 over its declared bases) gives for the target's slot,
// and per implementation of the target's owner, the implementation's member of the target's name or the owner's own.

// nominalNode is what a nominal node's request names: its mode (the request kind), the receiver's class and the
// member the call names.
type nominalNode struct {
	mode          model.NodeRequestKind
	class, target model.KeyHash
}

// nominalNodeKey is the key of the node of mode for class's member target.
func nominalNodeKey(mode model.NodeRequestKind, class, target model.KeyHash) model.KeyHash {
	return digest([]byte("nominal node"), []byte{byte(mode)}, class[:], target[:])
}

// memberMatch is the key a member of a nominal type is found by in any type's slots: its name and its parameter
// types with data locations left out (an override may move a parameter from calldata to memory; overloads differ
// by parameter types). An implementation's member matches by name alone (params zero): it replaces the member of
// its name of the base it implements, whatever the base's own spelling of its types (Self).
func memberMatch(name string, params model.KeyHash) model.KeyHash {
	return digest([]byte("member match"), []byte(name), params[:])
}

// statedMatch is the key of a member whose slot its language states (model.Decls.Match, model.Syms.Match): members of
// one stated key replace each other, whatever their parameters' own types.
func statedMatch(match string) model.KeyHash {
	return digest([]byte("stated member match"), []byte(match))
}

// slotKey is the key of type owner's slot for match key match.
func slotKey(owner, match model.KeyHash) model.KeyHash {
	return digest([]byte("member slot"), owner[:], match[:])
}

// paramsKey is the location-free key of the parameter types of function type t (model.TypeKeys.LocationFreeKey).
func paramsKey(tab *tables, fr *model.FileFragment, t model.TypeIx) model.KeyHash {
	parts := [][]byte{[]byte("params")}
	if t != model.NoType && int(t) < len(fr.Types.Kind) && fr.Types.Kind[t] == model.TypeFunc {
		sp := fr.Types.Members[t]
		for m := sp.Off; m < sp.Off+sp.N; m++ {
			if fr.TypeMembers.Kind[m] == model.MemberParam {
				k := tab.LocationFreeKey(fr.TypeMembers.Type[m])
				parts = append(parts, k[:])
			}
		}
	}
	return digest(parts...)
}

// nominalRows are the completeness rows nominalRelations wrote of types that have instances of their own (no interface, no
// abstract type: noBody 0), by type. The row's tkey is the key of the type in the unit's type surface, what derive across
// names a creation of the type by: the implementer a nominal node's candidate run by the type's instances is for
// (DispatchCandidates.Recv), which a call narrowed to the types its receiver is made as selects by. A type the surface
// lists has no other row to come: hierarchy writes none for a nominal type.
func (l *linker) nominalRows() map[model.KeyHash][]int {
	out := map[model.KeyHash][]int{}
	for i := range l.hier {
		if r := &l.hier[i]; r.kind == model.HierarchyContract && r.noBody == 0 {
			out[r.key] = append(out[r.key], i)
		}
	}
	return out
}

// nominalRelations writes the hierarchy rows of file fr's nominal declarations: per nominal type its completeness
// row (Open OutsideCode when code outside the repository can name it, so it may declare a subtype — unless a
// Requires base of it is a repository type outside code cannot name: sealed; NoBody when the type is never
// instantiated itself) and its declared bases in linearisation order (HierarchyBase: its Extends rows
// in the language's precedence, then its Implements rows; a base that is no repository declaration with the reason
// its members are not known); per implementation of a nominal type (a base row naming its type by Recv) its
// HierarchyImpl row; per member of either its match key (HierarchyMember) and its slot (HierarchySlot). A closure
// with bases (Java's lambda, converted to its functional interface) is a type of its own, keyed by the closure, with
// those bases and one member, itself, of the slots its Match states.
func (l *linker) nominalRelations(fr *model.FileFragment) {
	d := &fr.Decls
	tab := fileTables(fr)
	ex := &l.lk.r.Exports
	nominal := func(x model.DeclIx) bool {
		return x != model.NoDecl && int(x) < len(d.Kind) && d.Kind[x] == model.DeclTypeDecl && d.Flags[x]&model.DeclNominal != 0
	}
	// a closure with bases (model.DeclBase under a closure): an instance of a type of its own, keyed by the closure,
	// whose one member is the closure
	closure := func(x model.DeclIx) bool {
		return x != model.NoDecl && int(x) < len(d.Kind) && d.Kind[x] == model.DeclCallable &&
			model.CallableKind(d.Sub[x]) == model.CallableClosure
	}
	typed := map[model.DeclIx]bool{}
	extends := map[model.DeclIx]uint32{} // per nominal type its number of Extends rows (its Implements rows follow them)
	sealed := map[model.DeclIx]bool{}    // nominal types with a Requires base code outside the repository cannot name
	for di, k := range d.Kind {
		if k != model.DeclBase || !nominal(d.Parent[di]) && !closure(d.Parent[di]) {
			continue
		}
		if closure(d.Parent[di]) {
			typed[d.Parent[di]] = true
		}
		switch model.BaseKind(d.Sub[di]) {
		case model.BaseExtends:
			extends[d.Parent[di]]++
		case model.BaseRequires:
			if l.unnameableOutside(fr, tab, d.Type[di]) {
				sealed[d.Parent[di]] = true
			}
		case model.BaseInvalid, model.BaseImplements, model.BaseDefines, model.BasePrepends:
		}
	}
	impl := map[model.DeclIx]bool{}             // the base rows that are implementations of a nominal type
	implOf := map[model.DeclIx]sym{}            // per implementation, the nominal type it implements
	defines := map[model.DeclIx]model.KeyHash{} // the definition blocks of a nominal type outside its declaration
	for di, k := range d.Kind {
		x := model.DeclIx(di)
		switch {
		case k == model.DeclTypeDecl && nominal(x):
			r := hierRow{key: d.Key[di], kind: model.HierarchyContract, sub: d.Key[di]}
			if d.Flags[di]&model.DeclOutside != 0 && !sealed[x] {
				// code outside may name it and declare a subtype — unless implementing it needs a base only the
				// repository can name (a sealed trait)
				r.reason = model.ReasonOutsideCode
			}
			if model.TypeDeclKind(d.Sub[di]) == model.TypeDeclInterface || d.Flags[di]&model.DeclAbstract != 0 {
				r.noBody = 1
			}
			if d.Flags[di]&model.DeclMixesIn != 0 {
				r.order = 1
			}
			l.hier = append(l.hier, r)
		case k == model.DeclBase && nominal(d.Parent[di]) && model.BaseKind(d.Sub[di]) == model.BaseRequires:
			// a bound on implementers, no inheritance: no linearisation row (sealing is read above)
		case k == model.DeclBase && (nominal(d.Parent[di]) || typed[d.Parent[di]]):
			p := d.Parent[di]
			order := d.Order[di]
			if model.BaseKind(d.Sub[di]) == model.BaseImplements {
				order += extends[p]
			}
			from := len(l.hier)
			l.nominalBase(fr, tab, d.Key[p], d.Type[di], d.Site[di], order, d.Prov[di])
			if model.BaseKind(d.Sub[di]) == model.BasePrepends {
				for i := range l.hier[from:] {
					l.hier[from+i].kind = model.HierarchyBefore
				}
			}
			if typed[p] {
				l.closureSub(fr, tab, d.Key[p], d.Type[di])
			}
		case k == model.DeclBase && d.Parent[di] == model.NoDecl && model.BaseKind(d.Sub[di]) == model.BaseDefines:
			s := baseSym(fr, d.Type[di])
			if s == model.NoSym {
				continue
			}
			for _, t := range l.lk.resolve(nil, tab.sym(s)) {
				if t.repo && ex.Kind[t.row] == model.DeclTypeDecl && ex.Flags[t.row]&model.ExportNominal != 0 {
					defines[x] = t.key
				}
			}
		case k == model.DeclBase && d.Parent[di] == model.NoDecl && d.Recv[di] != model.NoStr:
			s := baseSym(fr, d.Type[di])
			if s == model.NoSym {
				continue
			}
			for _, t := range l.lk.resolve(nil, tab.sym(s)) {
				if !t.repo || ex.Kind[t.row] != model.DeclTypeDecl || ex.Flags[t.row]&model.ExportNominal == 0 {
					continue
				}
				r := hierRow{key: t.key, kind: model.HierarchyImpl, sub: d.Key[di]}
				if d.Prov[di].Compl == model.CompletenessOpen {
					r.reason = d.Prov[di].Why // an implementation the language does not establish
				}
				l.hier = append(l.hier, r)
				impl[x] = true
				implOf[x] = tab.sym(s)
			}
		}
	}
	for di, k := range d.Kind {
		if k != model.DeclCallable {
			continue
		}
		switch model.CallableKind(d.Sub[di]) {
		case model.CallableMethod, model.CallableInterfaceMethod, model.CallableImplicitGetter, model.CallableModifier,
			model.CallableConstructor:
			// a modifier is a member a derived type may override like a function (its invocation dispatches); a
			// constructor is the member a super constructor call names (the next type's in the instance's
			// linearisation that declares one)
		case model.CallableClosure:
			if !typed[model.DeclIx(di)] {
				continue // a function value: called through its flow
			}
		case model.CallableInvalid, model.CallableFunction, model.CallableInitFunc, model.CallablePackageInit,
			model.CallableGetter, model.CallableSetter, model.CallableReceive, model.CallableFallback:
			continue // no slot: called by no member call
		}
		p := d.Parent[di]
		var owner, params model.KeyHash
		switch {
		case typed[model.DeclIx(di)]:
			// its own type, instantiated where the closure is made; no code outside derives from it
			owner, params = d.Key[di], paramsKey(tab, fr, d.Type[di])
			l.hier = append(l.hier, hierRow{key: owner, kind: model.HierarchyContract, sub: owner})
		case nominal(p):
			owner, params = d.Key[p], paramsKey(tab, fr, d.Type[di])
		case p != model.NoDecl && defines[p] != model.KeyHash{}:
			owner, params = defines[p], paramsKey(tab, fr, d.Type[di]) // a member defined outside its type: the type's own
		case p != model.NoDecl && impl[p]:
			owner = d.Key[p]
			l.implements(d.Key[di], implOf[p], tab.str(d.Name[di]))
		default:
			continue
		}
		if model.CallableKind(d.Sub[di]) == model.CallableConstructor {
			params = model.KeyHash{} // every type's constructor is one slot, whatever its parameters
		}
		var noBody uint8
		if d.Flags[di]&model.DeclHasBody == 0 {
			noBody = 1
		}
		matches := []model.KeyHash{memberMatch(tab.str(d.Name[di]), params)}
		if d.Match[di] != model.NoStr {
			matches = matches[:0]
			for m := range strings.SplitSeq(tab.str(d.Match[di]), "\n") {
				matches = append(matches, statedMatch(m))
			}
		}
		for _, match := range matches {
			l.hier = append(l.hier, hierRow{key: d.Key[di], kind: model.HierarchyMember, sub: match, owner: owner, noBody: noBody},
				hierRow{key: slotKey(owner, match), kind: model.HierarchySlot, sub: d.Key[di], owner: owner, noBody: noBody})
		}
	}
}

// implements writes the EdgeTOverrides row from member key of an implementation of nominal type of (Rust's
// `impl Trait for T`, T any type: a primitive, another crate's) to the member of its name that type declares: the
// member it implements (functions(implements:) follows it). An item the type does not declare (an impl's associated
// item of no member of the trait: rustc refuses it) writes none.
func (l *linker) implements(key model.KeyHash, of sym, name string) {
	for _, t := range l.lk.resolve(nil, sym{kind: model.SymMethod, pkg: of.pkg, recv: of.name, name: name}) {
		if !t.repo {
			continue
		}
		prov, reason := l.targetProv(t)
		if reason == model.ReasonDeclarationWithoutBody {
			prov, reason = exact, model.ReasonInvalid // a required member is implemented all the same
		}
		prov.Basis = model.BasisResolved
		l.add(edge{kind: model.EdgeTOverrides, src: model.FullRef{Unit: 0, Key: key}, dst: l.ref(t, 0), prov: prov, reason: reason})
	}
}

// hiddenDecls writes the unit's HierarchyHidden row for the first file-level not-modelled record of fr that leaves
// declarations open (model.LayerDecl: an unexpanded macro, a syntax gap): code there may declare a subtype, a method
// or an implementation of a type its code can name (nominalReader.openHidden, virtualNode, sealHiddenOf). The rows
// of one unit and reason are one (hierarchyPostings drops repeats).
func (l *linker) hiddenDecls(fr *model.FileFragment) {
	o := &fr.Opaques
	for k := range o.Kind {
		if o.Op[k] == model.NoOp && o.Open[k]&model.LayerDecl != 0 {
			l.hier = append(l.hier, hierRow{kind: model.HierarchyHidden, reason: o.Reason[k]})
			return
		}
	}
}

// unnameableOutside reports a base type t that resolves only to repository declarations code outside the repository
// cannot name (no ExportOutside): an unresolved or library base is nameable as far as the rows know (false).
func (l *linker) unnameableOutside(fr *model.FileFragment, tab *tables, t model.TypeIx) bool {
	s := baseSym(fr, t)
	if s == model.NoSym {
		return false
	}
	if ty := &fr.Types; t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypeUnresolved {
		return false
	}
	ts := l.lk.resolve(nil, tab.sym(s))
	if len(ts) == 0 {
		return false
	}
	for _, x := range ts {
		if !x.repo || l.lk.r.Exports.Flags[x.row]&model.ExportOutside != 0 {
			return false
		}
		if _, why := l.targetProv(x); why != model.ReasonInvalid {
			return false
		}
	}
	return true
}

// nominalBase writes the HierarchyBase rows of a declared base of nominal type key, at position order: one per
// declaration the base's type resolves to; a base that is no repository declaration (a library's, a missing one, one
// whose type could not be established) names it with the reason its own bases and members are not known, and a base
// the declaration states Open (stated) with the declaration's reason.
func (l *linker) nominalBase(fr *model.FileFragment, tab *tables, key model.KeyHash, t model.TypeIx, at model.Site, order uint32, stated model.Provenance) {
	s := baseSym(fr, t)
	if s == model.NoSym {
		l.hier = append(l.hier, hierRow{key: key, kind: model.HierarchyBase, order: order, reason: unresolvedTypeReason(fr, model.NoSym, at)})
		return
	}
	if ty := &fr.Types; t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypeUnresolved {
		l.hier = append(l.hier, hierRow{key: key, kind: model.HierarchyBase, order: order, reason: unresolvedTypeReason(fr, s, at)})
		return
	}
	ts := l.lk.resolve(nil, tab.sym(s))
	if len(ts) == 0 {
		l.hier = append(l.hier, hierRow{key: key, kind: model.HierarchyBase, order: order, reason: model.ReasonMissingType})
	}
	for _, x := range ts {
		r := hierRow{key: key, kind: model.HierarchyBase, sub: x.key, order: order}
		switch _, why := l.targetProv(x); {
		case why != model.ReasonInvalid:
			r.reason = why
		case !x.repo:
			r.reason = model.ReasonOutsideCode // a library's type: its bases and members are not in the generation
		case stated.Compl == model.CompletenessOpen:
			r.reason = stated.Why // a base the language does not establish
		}
		l.hier = append(l.hier, r)
	}
}

// closureSub writes the HierarchySub row of a closure's type (key, the closure's) under each type its base t
// resolves to; a type declaration's are written with its type relations (typeRelation), which a closure has none of.
func (l *linker) closureSub(fr *model.FileFragment, tab *tables, key model.KeyHash, t model.TypeIx) {
	s := baseSym(fr, t)
	if s == model.NoSym {
		return
	}
	if ty := &fr.Types; int(t) < len(ty.Kind) && ty.Kind[t] == model.TypeUnresolved {
		return
	}
	for _, x := range l.lk.resolve(nil, tab.sym(s)) {
		l.hier = append(l.hier, hierRow{key: x.key, kind: model.HierarchySub, sub: key})
	}
}

// nominalCall links a call through member reference ref (symbol s, resolving to ts) of a nominal type when the
// member may be replaced by a subtype's — an interface's member, an overridable one, or the target of a super call
// — and the receiver's value may be of more than one type: one row, to the node of mode for the receiver's class
// (its nominal type when the receiver's type is one, else the member's owner), whose candidates and completeness
// the node's range unit finds generation-wide. A receiver of a repository type that is not nominal (a concrete
// type, its member stated by the language) is no dispatch: false, and the call is linked statically.
func (l *linker) nominalCall(f *fn, i int, ref, recv uint32, s sym, ts []target, aux uint32, super bool) bool {
	if len(ts) != 1 || !ts[0].repo {
		return false
	}
	t := ts[0]
	ex := &l.lk.r.Exports
	if ex.Kind[t.row] != model.DeclCallable {
		return false
	}
	owner, ok := l.nominalType(s.pkg, s.recv)
	if !ok {
		return false
	}
	if !super && model.CallableKind(ex.Sub[t.row]) != model.CallableInterfaceMethod && ex.Flags[t.row]&model.ExportVirtual == 0 {
		return false
	}
	cls, dispatch := l.receiverClass(f, recv)
	if !dispatch {
		return false
	}
	if cls.key == (model.KeyHash{}) {
		cls = owner
	}
	mode, kind := model.RequestNominalVirtual, model.DispatchVirtual
	switch {
	case super:
		mode = model.RequestNominalSuper
	case model.TypeDeclKind(ex.Sub[cls.row]) == model.TypeDeclInterface:
		mode, kind = model.RequestNominal, model.DispatchInterface
	}
	key := nominalNodeKey(mode, cls.key, t.key)
	l.nominal[key] = nominalNode{mode: mode, class: cls.key, target: t.key}
	pkg, typ := l.lk.unitID(cls.unit).path, l.lk.str(ex.Name[cls.row])
	if super {
		// a super call never runs the class's own member, and which member runs is each instance's: its node is the
		// class's super member (Left.super.hook), never named as a member of the class or of one base
		typ += ".super"
	}
	n := nodeRef{kind: kind, key: key, pkg: pkg, typ: typ, name: s.name, match: s.name, overload: s.overload,
		compl: model.CompletenessClosedSet}
	if aux&model.AuxCreation == 0 { // a member taken as a value is not a call of it
		l.post(t.key, model.IndexCallee, f, i)
	}
	prov, reason := throughRef(f.body.Ops.Prov[ref], exact, model.ReasonInvalid)
	l.add(edge{kind: model.EdgeKInterface, src: self(f, uint32(i)), dst: l.dispatchNode(n), aux: aux, prov: prov, reason: reason})
	if aux&model.AuxCreation == 0 {
		l.dispatchedLabels(f, i, t)
	}
	return true
}

// libraryNominalCall links a call through member s of a library's nominal type that a subtype may replace, the
// language stating its slot (model.SymNominal), target t no catalogue rule names: one row to the node of the library
// type's subtree, whose candidates are the members of that slot the repository's subtypes of it run (they declare
// the type as a base, which link keys by its library identity). The set is Open (OutsideCode): code outside the
// repository declares subtypes too, the library's own type among them.
func (l *linker) libraryNominalCall(f *fn, i int, ref uint32, s sym, t target, aux uint32) {
	cls := externalKey(s.pkg, "", s.recv)
	mode := model.RequestNominalVirtual
	key := nominalNodeKey(mode, cls, t.key)
	l.nominal[key] = nominalNode{mode: mode, class: cls, target: t.key}
	n := nodeRef{kind: model.DispatchVirtual, key: key, pkg: s.pkg, typ: s.recv, name: s.name, match: s.match, overload: s.overload,
		compl: model.CompletenessOpen, reason: model.ReasonOutsideCode}
	if aux&model.AuxCreation == 0 {
		l.post(t.key, model.IndexCallee, f, i)
	}
	prov, reason := throughRef(f.body.Ops.Prov[ref], exact, model.ReasonInvalid)
	l.add(edge{kind: model.EdgeKInterface, src: self(f, uint32(i)), dst: l.dispatchNode(n), aux: aux, prov: prov, reason: reason})
}

// nominalType is the repository type declaration (pkg, name) when it is nominal.
func (l *linker) nominalType(pkg, name string) (target, bool) {
	ex := &l.lk.r.Exports
	for _, t := range l.lk.resolve(nil, sym{kind: model.SymType, pkg: pkg, name: name}) {
		if t.repo && ex.Kind[t.row] == model.DeclTypeDecl && ex.Flags[t.row]&model.ExportNominal != 0 {
			return t, true
		}
	}
	return target{}, false
}

// receiverClass is the class a call on receiver value recv dispatches over: its type's declaration when that is a
// nominal repository type (through pointers); none (zero) when the receiver's type is not a declared repository
// type (an interface value, a type parameter, a library's pointer type such as a box), so the member's owner is the
// class. dispatch is false for a receiver of a repository type that is not nominal: its member is the language's
// static choice.
func (l *linker) receiverClass(f *fn, recv uint32) (cls target, dispatch bool) {
	o := &f.body.Ops
	if recv == uint32(model.NoOp) || recv >= uint32(len(o.Kind)) {
		return target{}, true
	}
	ty := &f.body.Types
	t := o.Type[recv]
	for t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer {
		t = ty.Elem[t]
	}
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeNamed && ty.Kind[t] != model.TypeInstance {
		return target{}, true
	}
	s := f.tab.sym(ty.Sym[t])
	ex := &l.lk.r.Exports
	for _, x := range l.lk.resolve(nil, sym{kind: model.SymType, pkg: s.pkg, recv: s.recv, name: s.name}) {
		if !x.repo || ex.Kind[x.row] != model.DeclTypeDecl {
			continue
		}
		if ex.Flags[x.row]&model.ExportNominal != 0 {
			return x, true
		}
		return target{}, false
	}
	return target{}, true
}

// statedTarget is the target key of a nominal node whose member is the slots match states (link nominalCallback):
// no declaration's key, so buildNominal reads its slot from match, through a repository class too.
func statedTarget(match string) model.KeyHash {
	return digest([]byte("stated slot target"), []byte(match))
}

// nominalCallback links method m of operand x (operand slot) of library call op i, a callback whose rule states the
// method's slot (catalog.Callback.Match), prov the rule's: the method the operand's class runs in that slot, found
// as a call of m through the operand's static type is —
//   - a closure the call is passed (a lambda, a method reference): one EdgeKCallback row to it, the rule's prov;
//   - an object the operand makes of a library class: the class's own method, the library's code: no row;
//   - an operand of a nominal type: one EdgeKCallback row to the dispatch node of the slot over the type's subtree
//     (buildNominal, the slot as stated), ClosedSet for a repository type, Open (OutsideCode) for a library one
//     (code outside the repository declares its subtypes, the library's own type among them);
//   - any other operand (a type link does not read as nominal): an Open break to m, MissingType.
func (l *linker) nominalCallback(f *fn, i int, x, slot uint32, m catalog.Callee, match string, prov model.Provenance) {
	o := &f.body.Ops
	for steps := 0; steps < len(o.Kind) && o.Kind[x] == model.OpConvert && uint32(o.A[x]) < uint32(len(o.Kind)); steps++ {
		x = uint32(o.A[x]) // the value converted (a lambda given its functional interface): its own class runs
	}
	if o.Kind[x] == model.OpClosure {
		s := f.tab.sym(model.SymIx(o.A[x]))
		s.recv = l.closureOwner(f)
		for _, t := range l.lk.resolve(nil, s) {
			if t.repo {
				l.add(edge{kind: model.EdgeKCallback, src: self(f, uint32(i)), dst: l.ref(t, 0), aux: slot, prov: prov})
				l.post(t.key, model.IndexCallee, f, i)
			}
		}
		return
	}
	t := staticOperandType(f, x)
	ty := &f.body.Types
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeNamed && ty.Kind[t] != model.TypeInstance {
		l.callbackBreak(f, i, slot, m, model.ReasonMissingType)
		return
	}
	s := f.tab.sym(ty.Sym[t])
	name := s.name
	if s.recv != "" {
		name = s.recv + "." + s.name
	}
	target := statedTarget(match)
	mode, kind := model.RequestNominalVirtual, model.DispatchVirtual
	n := nodeRef{pkg: s.pkg, typ: name, name: m.Name, match: match}
	var cls model.KeyHash
	switch c, ok := l.nominalType(s.pkg, name); {
	case ok:
		cls = c.key
		n.name, _, _ = strings.Cut(m.Name, "(") // a repository type's member is named as the repository's are, by name
		if model.TypeDeclKind(l.lk.r.Exports.Sub[c.row]) == model.TypeDeclInterface {
			mode, kind = model.RequestNominal, model.DispatchInterface
		}
		n.compl = model.CompletenessClosedSet
	case l.lk.repo[s.pkg]:
		l.callbackBreak(f, i, slot, m, model.ReasonMissingType)
		return
	case o.Kind[x] == model.OpConstructObject:
		return // a library class's own object: its method is the library's code
	default:
		cls = externalKey(s.pkg, "", name)
		n.compl, n.reason = model.CompletenessOpen, model.ReasonOutsideCode
	}
	n.kind, n.key = kind, nominalNodeKey(mode, cls, target)
	l.nominal[n.key] = nominalNode{mode: mode, class: cls, target: target}
	l.add(edge{kind: model.EdgeKCallback, src: self(f, uint32(i)), dst: l.dispatchNode(n), aux: slot, prov: prov})
}
