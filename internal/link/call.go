package link

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// call links one call: its callee candidates, arguments, receiver and results.
func (l *linker) call(f *fn, i int) {
	b := f.body
	o := &b.Ops
	aux := modeAux(model.CallMode(o.Sub[i]))
	callee := uint32(o.A[i])
	sp := o.Extra[i]
	args := b.Operands[sp.Off : sp.Off+sp.N]
	recv := uint32(model.NoOp)
	if o.B[i] != model.NoOperand {
		recv = uint32(o.B[i])
	}
	if l.baseArgs(f, i) {
		args = nil // each is written for a base's constructor, and none binds this callee's parameters by its position
	}
	if l.narrowedCall(f, i, args, aux) {
		return
	}
	if !o.IndirectCall(i) {
		l.direct(f, i, callee, args, recv, aux, model.EdgeKStatic)
		return
	}
	l.fallback(f, i, aux)
	l.calledTypeLabels(f, i)
	l.outsideConstructs(f, i) // the function value may be library code's
}

// direct links a call whose callee value is a function reference or closure (op ref of body f).
func (l *linker) direct(f *fn, i int, ref uint32, args []model.Operand, recv, aux uint32, kind model.EdgeKind) {
	o := &f.body.Ops
	s := f.tab.sym(model.SymIx(o.A[ref]))
	if o.Kind[ref] == model.OpClosure {
		s.recv = l.closureOwner(f) // a function called where it is written: (() => …)()
	}
	ruledIface := false // a ruled method of a library slice's interface: a library call, linked by its identity
	if o.Kind[ref] == model.OpFuncRef {
		switch form := model.FuncRefForm(o.Sub[ref]); {
		case form == model.FuncRefMethod:
			t, ok := l.lk.typ(s.pkg, s.recv)
			iface := ok && l.lk.r.Types.Flags[t]&model.SurfaceInterface != 0
			ruledIface = iface && l.ruledLibraryMethod(s)
			if iface && !ruledIface {
				// The set is the receiver's own interface: a method declared by an embedded interface is called on
				// the embedding one, whose implementers are fewer. A receiver whose interface is not a named type of
				// the surfaces keeps the declaring interface's set, marked Open.
				force := model.ReasonInvalid
				if rt, ok := l.receiverIface(f, recv); ok {
					if l.ifaceMethodRow(rt, s) >= 0 || l.ifaceMethodRow(t, s) < 0 || l.libraryPackage(s.pkg) {
						t = rt // else its language lists an interface's own methods only: the declaring interface's node
					}
				} else {
					force = model.ReasonOpenDispatch
					l.counts.Add(run.CountIfaceUnnamedReceiver, "", 1)
				}
				l.dispatch(f, i, t, s, aux, force)
				return
			}
		case form == model.FuncRefMethodExpr && len(args) > 0:
			recv, args = uint32(args[0]), args[1:]
		case form == model.FuncRefMethodValue && o.B[ref] != model.NoOperand:
			recv = uint32(o.B[ref])
		}
	}
	ts := l.ruledStubs(l.lk.resolve(nil, s), s)
	if len(ts) == 0 && o.Kind[ref] == model.OpFuncRef && model.FuncRefForm(o.Sub[ref]) == model.FuncRefMethod && l.lk.repo[s.pkg] {
		// a method the receiver's type does not declare: the one its method set holds, inherited from a base of any
		// depth (a TypeScript class whose base's base is a module the calling module names nothing of); the scan's
		// member rows touched its declaring package (memberPackages)
		ts = l.memberOf(s.pkg, s.recv, s.name)
	}
	if ruledIface {
		ts = []target{libraryTarget(s.pkg, s)}
		if pub := l.cat.Named(catalog.Callee{Pkg: s.pkg, Recv: s.recv, Name: s.catalogueName()}); pub.Pkg != s.pkg {
			ts = []target{libraryTarget(pub.Pkg, sym{kind: s.kind, pkg: pub.Pkg, recv: pub.Recv, name: pub.Name})} // the published name's (ruledStubs)
		}
	}
	if o.Kind[ref] == model.OpFuncRef && s.flags&model.SymStatic == 0 {
		switch model.FuncRefForm(o.Sub[ref]) {
		case model.FuncRefMethod:
			if s.flags&model.SymNominal != 0 {
				if kind == model.EdgeKStatic && len(ts) == 1 && !ts[0].repo && !l.ruledMethod(s) {
					l.libraryNominalCall(f, i, ref, s, ts[0], aux)
					return
				}
				s.match = "" // a ruled library method, or one the repository declares: linked by its identity
			}
			if cls, ok := l.overridable(s, ts); ok && kind == model.EdgeKStatic {
				l.virtualCall(f, i, ref, s, cls, ts[0], aux)
				return
			}
			if kind == model.EdgeKStatic && l.nominalCall(f, i, ref, recv, s, ts, aux, false) {
				return
			}
		case model.FuncRefSuper:
			if kind == model.EdgeKStatic && l.nominalCall(f, i, ref, recv, s, ts, aux, true) {
				return
			}
			named := ts
			var done bool
			if ts, done = l.superTargets(f, i, ref, s, aux); done {
				if len(named) == 1 && !named[0].repo && kind == model.EdgeKStatic {
					l.dispatchedLabels(f, i, named[0]) // the symbol names a library's member: which one follows is the instance's
				}
				return
			}
		case model.FuncRefMethodExpr:
			// a nominal member called by path with its receiver first (Rust's Trait::m(x), <T as Trait>::m(x) when
			// Self is the value's): dispatched like a member call on that receiver
			if kind == model.EdgeKStatic && l.nominalCall(f, i, ref, recv, s, ts, aux, false) {
				return
			}
		case model.FuncRefFunction:
			// an interface's member with no receiver called by path (Rust's T::new() with T: Trait): which
			// implementation's runs is the type's, dispatched over the interface's implementations
			if kind == model.EdgeKStatic && l.interfaceMember(ts) && l.nominalCall(f, i, ref, recv, s, ts, aux, false) {
				return
			}
		case model.FuncRefInvalid, model.FuncRefMethodValue, model.FuncRefUnbound:
		}
	}
	if len(ts) > 1 {
		aux |= model.AuxAlternative
	}
	if o.Kind[ref] == model.OpFuncRef && model.FuncRefForm(o.Sub[ref]) == model.FuncRefMethod && literalMethod(s, ts) {
		l.structural(f, i, ref, s, aux)
		return
	}
	if len(ts) == 0 {
		l.noDeclaration(f, i, ref, s, kind, aux)
	}
	l.callRows(f, i, ref, o.Prov[ref], ts, args, recv, aux, kind)
}

// callRows links call op i of body f, whose callee value is op ref, to its resolved targets ts: per target its call
// row (through a reference of provenance refProv), the callee posting, the argument, receiver and result rows of a
// repository callee and the rules of a library one.
func (l *linker) callRows(f *fn, i int, ref uint32, refProv model.Provenance, ts []target, args []model.Operand, recv, aux uint32,
	kind model.EdgeKind) {
	if len(ts) == 0 || slices.ContainsFunc(ts, func(t target) bool { return !t.repo }) {
		l.outsideConstructs(f, i) // a callee with no repository body may make what it returns
	}
	argsWhy := positionalOpen(f.body, i, ref)
	for _, t := range ts {
		why := argsWhy
		if t.repo && l.lk.r.Exports.Flags[t.row]&(model.ExportRest) != 0 {
			why = model.ReasonInvalid // a rest parameter takes every trailing argument
		}
		prov, reason, assumed := l.targetRow(t)
		if assumed == 0 || refProv.Why != model.ReasonStubVersion {
			// a reference open for the version of its stub alone says of the call what a rule applied at an assumed
			// version says of it already: its row is closed as a set and marked, not open with no rule
			prov, reason = throughRef(refProv, prov, reason)
		}
		dst := l.ref(t, 0)
		l.add(edge{kind: kind, src: self(f, uint32(i)), dst: dst, aux: aux | assumed, prov: prov, reason: reason})
		l.post(t.key, model.IndexCallee, f, i)
		if t.repo && prov.Compl != model.CompletenessOpen && kind == model.EdgeKStatic {
			l.repositoryRuled(f, i, t, dst, args, recv)
		}
		aprov, areason := prov, reason
		if why != model.ReasonInvalid && aprov.Compl != model.CompletenessOpen {
			aprov, areason = open, why
		}
		l.values(f, i, t, args, recv, aprov, areason)
		if !t.repo && t.ext.kind != model.LinkUnitFailed {
			// the rule's labels carry the call row's completeness, and so do the rows its callbacks and
			// registrations state when the row is closed as a set: a rule applied at an assumed version is never exact, but one
			// of the language's own library, which does the same at any version of its major line
			callee := t.callee(t.ext.path)
			labels, ruled := prov.Compl, model.CompletenessExact
			switch {
			case prov.Compl == model.CompletenessClosedSet && assumed&model.AuxOwnLibrary != 0:
				labels = model.CompletenessExact
			case prov.Compl == model.CompletenessClosedSet:
				ruled = model.CompletenessClosedSet
			}
			if l.library(f, i, callee, labels) {
				l.callbackMethods(f, i, callee, args, recv, ruled)
				l.registeredMethods(f, i, callee, args, recv, ruled)
			}
		}
	}
}

// interfaceMember reports a call's one target being a repository interface's member declaration.
func (l *linker) interfaceMember(ts []target) bool {
	if len(ts) != 1 || !ts[0].repo {
		return false
	}
	ex := &l.lk.r.Exports
	return ex.Kind[ts[0].row] == model.DeclCallable && model.CallableKind(ex.Sub[ts[0].row]) == model.CallableInterfaceMethod
}

// throughRef is the provenance of a call row through a reference of provenance ref to a target whose row is prov
// with reason: an Open reference (an override may run instead; an unknown type) makes an Exact row Open, for the
// reason the reference states (model validation refuses an Open callee reference that states none).
func throughRef(ref, prov model.Provenance, reason model.Reason) (model.Provenance, model.Reason) {
	if ref.Compl == model.CompletenessOpen && prov.Compl != model.CompletenessOpen {
		return open, ref.Why
	}
	return prov, reason
}

// iterate links iteration op i of a range over a function (spec 5 row 25) as a call whose callee operand is the
// ranged value (operand A) and whose one argument is the loop's yield function, the iteration op itself: to a
// function reference or closure, a static row marked AuxIterate and, to a repository callee, an argument row to its
// parameter 0 marked AuxYield; any other value is an indirect call: the row to its fallback node, as any
// function-value call (one argument, the yield function). An iterator returns nothing: no result row.
func (l *linker) iterate(f *fn, i int) {
	o := &f.body.Ops
	aux := modeAux(model.CallIterate)
	callee := uint32(o.A[i])
	if !o.IndirectCall(i) {
		s := f.tab.sym(model.SymIx(o.A[callee]))
		if o.Kind[callee] == model.OpClosure {
			s.recv = l.closureOwner(f)
		}
		ts := l.lk.resolve(nil, s)
		if len(ts) == 0 {
			l.noDeclaration(f, i, callee, s, model.EdgeKStatic, aux)
		}
		for _, t := range ts {
			prov, reason := l.targetProv(t)
			prov, reason = throughRef(o.Prov[callee], prov, reason)
			l.add(edge{kind: model.EdgeKStatic, src: self(f, uint32(i)), dst: l.ref(t, 0), aux: aux, prov: prov, reason: reason})
			if t.repo {
				l.add(edge{kind: model.EdgeVArgParam, src: self(f, uint32(i)), dst: l.ref(t, 0), aux: 0 | model.AuxYield, prov: prov, reason: reason})
			}
		}
		return
	}
	l.fallback(f, i, aux)
}

// noDeclaration adds the row of op i of body f whose function reference ref (symbol s) resolves to no declaration:
// to a missing callee, Open with why (the reason of the symbol's unresolved record, else a type that could not be
// established), so a reader finds a stored row for every call and every function value made, and never reasons
// from its absence.
func (l *linker) noDeclaration(f *fn, i int, ref uint32, s sym, kind model.EdgeKind, aux uint32) {
	l.counts.Add(run.CountNoDeclaration, "", 1)
	reason := model.ReasonMissingType
	u := &f.body.Unresolveds
	for k, sy := range u.Sym {
		if sy == model.SymIx(f.body.Ops.A[ref]) && u.Reason[k] != model.ReasonInvalid {
			reason = u.Reason[k]
			break
		}
	}
	t := target{ext: unitID{path: s.pkg, kind: model.LinkUnitMissing}, key: externalKey(s.pkg, s.recv, s.name), recv: s.recv, name: s.name}
	l.add(edge{kind: kind, src: self(f, uint32(i)), dst: l.ref(t, 0), aux: aux, prov: open, reason: reason})
}

// targetRow is the provenance of a row to resolved target t, with the mark of a library callee read at another version: one
// of the language's own library, or one whose rule is
// applied at another version (AuxVersionAssumed, else 0): its declarations (the stub) or its rule set were read at
// another version of the required major line than the one required, or the version required is not known (Versions). Such a row is closed as a set, never exact: the rule is a guess at the callee's version. A callee whose
// rule sets are all of another major line, or several of whose sets hold the version, is a gap (StubVersion), as a
// stub of another major line is.
func (l *linker) targetRow(t target) (model.Provenance, model.Reason, uint32) {
	if l.cat != nil && !t.repo && t.ext.kind != model.LinkUnitMissing && t.ext.kind != model.LinkUnitFailed {
		// The lookup is one of the unit's (a rule added or removed redoes it).
		callee := t.callee(t.ext.path)
		key := catalog.Key(callee.String())
		l.lookups[key] = l.cat.Digest(key)
		rs := l.rules(callee)
		switch {
		case rs.Missing != nil:
			return open, model.ReasonStubVersion, 0
		case l.ownNear[t.ext.path]:
			// A language keeps what its own library declares through a major line, name and type, and what it does: the
			// function named runs, though no rule says what it does. Between Go 1.25.7 and 1.26.12 no exported function of a
			// public package went or changed its type.
			return closedSet, model.ReasonInvalid, model.AuxVersionAssumed | model.AuxOwnLibrary
		case len(rs.Entries) > 0 && (l.stubNear[t.ext.path] || rs.Assumed != nil):
			// another version of the required major line, or an unknown one: a callee the catalogue has a rule of is
			// closed as a set and marked
			return closedSet, model.ReasonInvalid, model.AuxVersionAssumed
		}
	}
	prov, reason := l.targetProv(t)
	return prov, reason, 0
}

// targetProv is the provenance of a row to resolved target t: exact unless what t declares is not known.
func (l *linker) targetProv(t target) (model.Provenance, model.Reason) {
	switch {
	case t.ext.kind == model.LinkUnitMissing:
		return open, model.ReasonMissingDependency
	case t.ext.kind == model.LinkUnitFailed:
		return open, model.ReasonInternalFailure
	case !t.repo && l.stubOpen[t.ext.path]:
		return open, model.ReasonStubVersion
	case t.repo && l.lk.r.Exports.Flags[t.row]&model.ExportBodyNotImported != 0:
		return open, model.ReasonLibraryBodyNotImported
	case t.repo && l.lk.r.Exports.Flags[t.row]&model.ExportNoBody != 0:
		return open, model.ReasonDeclarationWithoutBody
	}
	return exact, model.ReasonInvalid
}

// creation links function reference op i of body f whose value is used other than as a callee (spec 1 row 33):
// one row, marked AuxCreation, to the function or concrete method it names, or, for a method value or method
// expression of an interface method, to the dispatch node of that method (the receiver's own interface, as a call
// through it has). The callers of what it names are then also the calls its value reaches. A method value of a
// repository method also has its receiver row, marked AuxBound (row 32); one of an interface method has none per
// candidate: the reader binds the Bound operand to each candidate's receiver through the node.
func (l *linker) creation(f *fn, i int) {
	o := &f.body.Ops
	s := f.tab.sym(model.SymIx(o.A[i]))
	form := model.FuncRefForm(o.Sub[i])
	if form != model.FuncRefFunction {
		if t, ok := l.lk.typ(s.pkg, s.recv); ok && l.lk.r.Types.Flags[t]&model.SurfaceInterface != 0 {
			force := model.ReasonInvalid
			if form == model.FuncRefMethodValue {
				if rt, ok := l.receiverIface(f, uint32(o.B[i])); ok {
					t = rt
				} else {
					force = model.ReasonOpenDispatch
					l.counts.Add(run.CountIfaceUnnamedReceiver, "", 1)
				}
			}
			l.dispatch(f, i, t, s, model.AuxCreation, force)
			return
		}
	}
	ts := l.lk.resolve(nil, s)
	if (form == model.FuncRefFunction || form == model.FuncRefMethodExpr) && l.interfaceMember(ts) &&
		l.nominalCall(f, i, uint32(i), uint32(model.NoOp), s, ts, model.AuxCreation, false) {
		// a nominal interface's member taken as a value (Rust's T::m passed on, T: Trait): which implementation's
		// runs is the type's, so the value is the member's dispatch node, as a call of it is
		return
	}
	switch {
	case form != model.FuncRefFunction && literalMethod(s, ts):
		l.structural(f, i, uint32(i), s, model.AuxCreation)
		return // the structural node is the value's only row
	case len(ts) == 0:
		l.noDeclaration(f, i, uint32(i), s, model.EdgeKStatic, model.AuxCreation)
	}
	for _, t := range ts {
		prov, reason := l.targetProv(t)
		prov, reason = throughRef(o.Prov[i], prov, reason) // the value made is no more certain than its reference
		l.add(edge{kind: model.EdgeKStatic, src: self(f, uint32(i)), dst: l.ref(t, 0), aux: model.AuxCreation, prov: prov, reason: reason})
		// A method value runs on the receiver bound when it is made (spec 1 row 32): its receiver row is from the
		// reference, whose Bound operand is the receiver value.
		if t.repo && form == model.FuncRefMethodValue && uint32(o.B[i]) < uint32(len(o.Kind)) {
			l.add(edge{kind: model.EdgeVReceiverParam, src: self(f, uint32(i)), dst: l.ref(t, model.SubReceiver), aux: model.AuxBound, prov: prov, reason: reason})
		}
	}
}

// dispatch links a call through interface type row t: one row, to the node of the interface's method (its
// candidates are the node's, stored once by its nodes unit: no row per implementer, no argument, receiver or result row
// per implementer). The row's completeness is the node's: closed only for a sealed interface. The posting is the
// interface method's: who calls an implementer is a lookup through the node.
func (l *linker) dispatch(f *fn, i, t int, s sym, aux uint32, force model.Reason) {
	l.dispatchRow(f, i, t, s, aux, force, model.EdgeKInterface)
}

// dispatchRow is dispatch with the row's kind: a call through the interface (EdgeKInterface), or a library callee
// calling the method on an operand (EdgeKCallback).
func (l *linker) dispatchRow(f *fn, i, t int, s sym, aux uint32, force model.Reason, kind model.EdgeKind) {
	r := l.lk.r
	prov, reason := exact, model.ReasonInvalid
	switch {
	case force != model.ReasonInvalid:
		prov, reason = open, force
		l.counts.Add(run.CountIfaceOpen, reason.String(), 1)
	case r.Types.Closed[t] == 0:
		prov, reason = open, r.Types.Reason[t]
		l.counts.Add(run.CountIfaceOpen, reason.String(), 1)
	default:
		l.counts.Add(run.CountIfaceClosed, "", 1)
	}
	for _, d := range l.lk.resolve(nil, s) {
		if aux&model.AuxCreation == 0 { // a method value made is not a call of the method
			l.post(d.key, model.IndexCallee, f, i)
		}
	}
	// The method's match key is the language's (the interface's own method row of the surface): implementers'
	// methods match on it.
	qual, sig, found := "", model.KeyHash{}, false
	if m := l.ifaceMethodRow(t, s); m >= 0 {
		qual, sig, found = l.lk.str(r.Methods.Name[m]), r.Methods.Sig[m], true
	}
	pkg, typ := l.lk.str(r.Types.Pkg[t]), l.lk.str(r.Types.Name[t])
	if !found {
		// No method row of the interface names the member (a property of a function type, called): no node is built
		// for it (the nodes step builds one per method row), so the row reaches the member as a missing declaration,
		// Open: which callable runs is not known.
		l.counts.Add(run.CountIfaceNoMethodRow, "", 1)
		miss := target{ext: unitID{path: pkg, kind: model.LinkUnitMissing}, key: externalKey(pkg, typ, s.name), recv: typ, name: s.name}
		l.add(edge{kind: kind, src: self(f, uint32(i)), dst: l.ref(miss, 0), aux: aux, prov: open, reason: model.ReasonMissingType})
		return
	}
	// The row reaches exactly this node; the node's set is closed (a sealed interface) or open.
	compl := model.CompletenessClosedSet
	if prov.Compl != model.CompletenessExact {
		compl = model.CompletenessOpen
	}
	// A sealed interface's node is the one of the units of its package this unit's build holds (its own variant's
	// candidates, never another variant's).
	var view []unitID
	if r.Types.Closed[t] != 0 {
		view = sealedView(l.view, pkg)
	}
	n := nodeRef{kind: model.DispatchInterface, key: ifaceNodeKey(pkg, typ, qual, view), pkg: pkg, typ: typ, name: s.name, match: qual,
		sig: sig, compl: compl, reason: reason}
	l.add(edge{kind: kind, src: self(f, uint32(i)), dst: l.dispatchNode(n), aux: aux, prov: prov, reason: reason})
}

// ifaceMethodRow is the row of method s among the methods of interface type row t (-1: it lists none of that name and
// declaring type).
func (l *linker) ifaceMethodRow(t int, s sym) int {
	r := l.lk.r
	for m := r.Types.MethFirst[t]; m < r.Types.MethFirst[t]+r.Types.MethCount[t]; m++ {
		if l.lk.str(r.Methods.Method[m]) == s.name && l.lk.str(r.Methods.Recv[m]) == s.recv {
			return int(m)
		}
	}
	return -1
}

// receiverIface is the named interface type of a call's receiver value, when the surfaces know it.
func (l *linker) receiverIface(f *fn, recv uint32) (int, bool) {
	o := &f.body.Ops
	if recv == uint32(model.NoOp) || recv >= uint32(len(o.Kind)) {
		return 0, false
	}
	ty := &f.body.Types
	t := o.Type[recv]
	if t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypeParam {
		return l.constraintIface(f, f.tab.sym(ty.Sym[t]).name)
	}
	if t == model.NoType || int(t) >= len(ty.Kind) || ty.Kind[t] != model.TypeNamed {
		return 0, false
	}
	s := f.tab.sym(ty.Sym[t])
	name := s.name
	if s.recv != "" {
		name = s.recv + "." + s.name
	}
	row, ok := l.lk.typ(s.pkg, name)
	if !ok || l.lk.r.Types.Flags[row]&model.SurfaceInterface == 0 {
		return 0, false
	}
	return row, true
}

// constraintIface is the interface row of type parameter name's constraint, when the constraint is a named interface
// of the surfaces: the parameter's type arguments are its implementers (R6-6). The parameter is declared by the
// callable or an enclosing declaration, or by the receiver's generic type.
func (l *linker) constraintIface(f *fn, name string) (int, bool) {
	fr := f.frag
	d := &fr.Decls
	owners := map[model.DeclIx]bool{}
	for x := f.decl; x != model.NoDecl && int(x) < len(d.Kind); x = d.Parent[x] {
		owners[x] = true
		if r := d.Recv[x]; r != model.NoStr {
			for i := range d.Kind {
				if d.Kind[i] == model.DeclTypeDecl && d.Name[i] != model.NoStr && fr.Strings.At(d.Name[i]) == fr.Strings.At(r) {
					owners[model.DeclIx(i)] = true
				}
			}
		}
	}
	tab := fileTables(fr)
	for i := range d.Kind {
		if d.Kind[i] != model.DeclTypeParam || !owners[d.Parent[i]] || d.Name[i] == model.NoStr || fr.Strings.At(d.Name[i]) != name {
			continue
		}
		t := d.Type[i]
		if t == model.NoType || int(t) >= len(fr.Types.Kind) || fr.Types.Kind[t] != model.TypeNamed {
			return 0, false
		}
		s := tab.sym(fr.Types.Sym[t])
		row, ok := l.lk.typ(s.pkg, s.name)
		if !ok || l.lk.r.Types.Flags[row]&model.SurfaceInterface == 0 {
			return 0, false
		}
		return row, true
	}
	return 0, false
}

func modeAux(m model.CallMode) uint32 { return modeAuxes[m] }

// modeAuxes are the call-edge flags of call modes.
var modeAuxes = map[model.CallMode]uint32{model.CallDefer: model.AuxDefer, model.CallSpawn: model.AuxSpawn, model.CallIterate: model.AuxIterate}
