package link

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// catalogued is the provenance of a row rule e states, of completeness compl (Exact, or ClosedSet when the rule is
// applied at an assumed version): the evidence of the rule's own key (Catalogue for an exact identity, also when
// unset; Convention or NameHeuristic when the rule says so), never a fixed Catalogue.
func catalogued(e *catalog.Entry, compl model.Completeness) model.Provenance {
	b := e.Basis
	if b == model.BasisInvalid {
		b = model.BasisCatalogue
	}
	return model.Prov(b, compl)
}

// callbackMethods links the methods a library callee calls on its operands (spec 5 row 38 (c)): for every callback
// of the callee's rule that names a method M of an operand, by the operand's static type seen through a
// conversion to an interface (a generic instance as its generic type; a type parameter as its constraint, as an
// ordinary call through it is linked) —
//   - a repository type whose method set has M: one EdgeKCallback row from the call to the method it reaches (its
//     own, or one promoted from an embedded type; Aux: the operand slot, 1 the receiver, 3+k argument k, a packed
//     argument by model.PackedSlot), of completeness compl (Exact, or ClosedSet for a rule applied at an assumed
//     version), and the method's callee posting, so its callers include the library call;
//   - an interface that has M, or a type whose M is promoted from an embedded interface: one EdgeKCallback row to
//     the dispatch node of M on that interface, with the node's completeness, as a call of M through it has; no row
//     per candidate;
//   - an operand whose dynamic type the call site does not know beyond that (any, an interface literal, an
//     interface without M — an optional method its dynamic value may have —, a constraint that is no named
//     interface), or a type whose method set link does not hold (no surface row; a library interface; a type the
//     body does not state): an Open break, a row to M itself with the reason (callbackBreak), never the node of M's
//     own interface, whose candidates are every method of that name;
//   - a type without M (a basic type, a library concrete type — one whose underlying type is stated and no interface,
//     or one model.TypeExact marks —, a repository type whose method set lacks it): no row.
//
// A callback stating the method's slot (catalog.Callback.Match: a nominal language's) is linked by nominalCallback.
// The targets are fixed by static types and method sets, which link holds. A rule that names no method writes no
// row here (derive across states the call's gap).
func (l *linker) callbackMethods(f *fn, i int, callee catalog.Callee, args []model.Operand, recv uint32, compl model.Completeness) {
	o := &f.body.Ops
	nops := uint32(len(o.Kind))
	for _, e := range l.rules(callee).Entries {
		s := e.Summary
		if s == nil {
			continue
		}
		prov := catalogued(e, compl)
		for n := range s.Callbacks {
			cb := &s.Callbacks[n]
			if cb.Method == nil {
				continue
			}
			on := func(x, slot uint32) {
				if cb.Match != "" {
					l.nominalCallback(f, i, x, slot, *cb.Method, cb.Match, prov)
					return
				}
				l.callbackMethod(f, i, x, slot, *cb.Method, prov)
			}
			switch cb.Function.Kind {
			case model.PositionReceiver:
				if recv != uint32(model.NoOp) && recv < nops {
					on(recv, 1)
				}
			case model.PositionArg:
				k := int(cb.Function.Index)
				if k >= len(args) || uint32(args[k]) >= nops {
					continue
				}
				if elems := f.body.PackedElems(model.OpIx(i)); s.Variadic && cb.Function.Index+1 == s.Params && k == len(args)-1 && len(elems) > 0 {
					// the variadic parameter's elements: each argument the call packs (model.PackedSlot)
					for j, x := range elems {
						if uint32(x) < nops {
							on(uint32(x), model.PackedSlot(uint32(len(args)), uint32(j)))
						}
					}
					continue
				}
				on(uint32(args[k]), 3+uint32(k))
			case model.PositionInvalid, model.PositionResult, model.PositionWhole:
			}
		}
	}
}

// callbackMethod links method m of operand x (operand slot) of library call op i; prov is the rule's (catalogued).
func (l *linker) callbackMethod(f *fn, i int, x, slot uint32, m catalog.Callee, prov model.Provenance) {
	ty := &f.body.Types
	t := staticOperandType(f, x)
	if t == model.NoType || int(t) >= len(ty.Kind) {
		l.callbackBreak(f, i, slot, m, model.ReasonMissingType)
		return
	}
	switch ty.Kind[t] {
	case model.TypeNamed, model.TypeInstance:
		s := f.tab.sym(ty.Sym[t])
		name := s.name
		if s.recv != "" {
			name = s.recv + "." + s.name
		}
		row, ok := l.lk.typ(s.pkg, name)
		if ok && l.lk.r.Types.Flags[row]&model.SurfaceInterface != 0 && l.dependencySlice(s.pkg) {
			// a dependency's interface held by its library slice: its implementers are the library's and the
			// program's outside the repository's surfaces (a slice posts none), so its method set is not link's to
			// dispatch over, as for a library interface no slice holds
			l.callbackBreak(f, i, slot, m, model.ReasonMissingType)
			return
		}
		if ok {
			l.callbackOn(f, i, row, slot, m, prov)
			return
		}
		if u := ty.Elem[t]; !l.lk.repo[s.pkg] && ty.Kind[t] == model.TypeNamed && u != model.NoType && int(u) < len(ty.Kind) &&
			ty.Kind[u] != model.TypeInterface && ty.Kind[u] != model.TypeUnresolved && ty.Kind[u] != model.TypeInvalid {
			return // a library concrete type: its method is the library's own code
		}
		if !l.lk.repo[s.pkg] && ty.Flags[t]&model.TypeExact != 0 {
			return // a library type no other type is a subtype of: its method is the library's own code
		}
		if l.lk.repo[s.pkg] && ty.Flags[t]&model.TypeExact != 0 && l.traitImplCallback(f, i, s.pkg, name, slot, m, prov) {
			return
		}
		// a repository type with no surface row, a library interface the surfaces do not hold, or a type whose
		// underlying type is not stated: its method set is not link's
		l.callbackBreak(f, i, slot, m, model.ReasonMissingType)
	case model.TypeParam:
		if row, ok := l.constraintIface(f, f.tab.sym(ty.Sym[t]).name); ok {
			l.callbackOn(f, i, row, slot, m, prov)
			return
		}
		// a constraint that is no named interface of the surfaces (any, a literal, a union): the dynamic type is
		// not known at the call site
		l.callbackBreak(f, i, slot, m, model.ReasonOpenDispatch)
	case model.TypeInterface:
		// an interface that is no named type of the surfaces (any, an interface literal): the call site does not
		// know the dynamic type — unknown is not every method of M's name
		l.callbackBreak(f, i, slot, m, model.ReasonOpenDispatch)
	case model.TypeUnresolved, model.TypeInvalid, model.TypeIntersection, model.TypeLiteral, model.TypeMemberType, model.TypeMeta,
		model.TypeVariant:
		// a type whose method set link does not read
		l.callbackBreak(f, i, slot, m, model.ReasonMissingType)
	case model.TypeBasic, model.TypePointer, model.TypeSlice, model.TypeArray, model.TypeMap, model.TypeChan, model.TypeFunc,
		model.TypeStruct, model.TypeTuple, model.TypeUnion:
		// no method set: no row
	}
}

// staticOperandType is the type whose method a library call runs on operand x of body f: the static type of the value
// its conversions to an interface box, its pointers followed; model.NoType when it has none.
func staticOperandType(f *fn, x uint32) model.TypeIx {
	o := &f.body.Ops
	ty := &f.body.Types
	if x >= uint32(len(o.Kind)) {
		return model.NoType
	}
	for steps := 0; steps < len(o.Kind) && o.Kind[x] == model.OpConvert && model.ConvertKind(o.Sub[x]) == model.ConvertToInterface &&
		uint32(o.A[x]) < uint32(len(o.Kind)); steps++ {
		x = uint32(o.A[x]) // the value the conversion boxes: its static type decides the method
	}
	t := o.Type[x]
	for steps := 0; t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer && steps < len(ty.Kind); steps++ {
		t = ty.Elem[t]
	}
	return t
}

// callbackOn links method m of an operand whose type is surface type row t: through t's method set row of M — the
// dispatch node of M when t is an interface or M is promoted from an embedded interface, the repository method it
// reaches otherwise; no row when a concrete t's method set lacks M, an Open break when an interface's does (an
// optional method its dynamic value may have).
func (l *linker) callbackOn(f *fn, i, t int, slot uint32, m catalog.Callee, prov model.Provenance) {
	r := l.lk.r
	iface := r.Types.Flags[t]&model.SurfaceInterface != 0
	found := false
	for mr := r.Types.MethFirst[t]; mr < r.Types.MethFirst[t]+r.Types.MethCount[t]; mr++ {
		if l.lk.str(r.Methods.Method[mr]) != m.Name {
			continue
		}
		found = true
		if r.Methods.Unit[mr] == model.NoIndex {
			l.callbackBreak(f, i, slot, m, model.ReasonMissingType) // the declaring method did not resolve
			continue
		}
		decl := sym{kind: model.SymMethod, pkg: l.lk.unitID(r.Methods.Unit[mr]).path, recv: l.lk.str(r.Methods.Recv[mr]), name: m.Name}
		if iface {
			l.dispatchRow(f, i, t, decl, slot, model.ReasonInvalid, model.EdgeKCallback)
			continue
		}
		if row, ok := l.iface(decl.pkg, decl.recv); ok {
			// promoted from an embedded interface: the method the embedded value's dynamic type has
			l.dispatchRow(f, i, row, decl, slot, model.ReasonInvalid, model.EdgeKCallback)
			continue
		}
		if !l.lk.repo[decl.pkg] {
			continue // promoted from an embedded library type: the library's own code
		}
		for _, target := range l.lk.resolve(nil, decl) {
			if !target.repo || r.Exports.Flags[target.row]&model.ExportLibrary != 0 {
				// every alternative of a method declared once per build condition; a library slice's concrete type is
				// the library's own code, as one outside the run is: no row
				continue
			}
			l.add(edge{kind: model.EdgeKCallback, src: self(f, uint32(i)), dst: l.ref(target, 0), aux: slot, prov: prov})
			l.post(target.key, model.IndexCallee, f, i)
		}
	}
	if !found && iface {
		// an optional method the interface does not have (fmt's Error on a Stringer): its dynamic value may have it,
		// and the call site does not know that value's type
		l.callbackBreak(f, i, slot, m, model.ReasonOpenDispatch)
	}
}

// traitImplCallback links method m, a method of a trait of another package (m.Recv in m.Pkg), of an operand whose
// type is repository type name of package pkg that no other type is a subtype of (model.TypeExact: a Rust struct,
// enum or union, whose language states no method set link holds): the type's own implementation of the trait, the
// member the front end declares under rustc's qualified owner <Type as crate::Trait> (lang/rust implItem), which the
// orphan rule puts in the type's own package. One EdgeKCallback row per declaration of it (every alternative of a
// member declared once per build condition), Exact, with its callee posting; false when the package declares none
// (a blanket or a derived implementation the front end states no member of: callbackMethod's Open break stands).
func (l *linker) traitImplCallback(f *fn, i int, pkg, name string, slot uint32, m catalog.Callee, prov model.Provenance) bool {
	if m.Recv == "" || m.Pkg == pkg {
		return false
	}
	decl := sym{kind: model.SymMethod, pkg: pkg, recv: "<" + name + " as " + m.Pkg + "::" + m.Recv + ">", name: m.Name}
	found := false
	for _, target := range l.lk.resolve(nil, decl) {
		if !target.repo {
			continue // the package's link failed: no declaration of it is known
		}
		found = true
		if l.lk.r.Exports.Flags[target.row]&model.ExportLibrary != 0 {
			continue // a library slice's implementation is the library's own code, as callbackOn has it: no row
		}
		l.add(edge{kind: model.EdgeKCallback, src: self(f, uint32(i)), dst: l.ref(target, 0), aux: slot, prov: prov})
		l.post(target.key, model.IndexCallee, f, i)
	}
	return found
}

// iface is the row of named interface type (pkg, name) of the surfaces.
func (l *linker) iface(pkg, name string) (int, bool) {
	row, ok := l.lk.typ(pkg, name)
	return row, ok && l.lk.r.Types.Flags[row]&model.SurfaceInterface != 0
}

// callbackBreak writes the Open row of a callback whose target link cannot fix from the operand's static type: a
// row to M itself (the method the rule states, of its own declaring type), with why — a stop with its reason, never
// a candidate list. M's package is among the unit's touches (touchPaths: the packages its touched packages' rules'
// callbacks name).
func (l *linker) callbackBreak(f *fn, i int, slot uint32, m catalog.Callee, why model.Reason) {
	s := sym{kind: model.SymMethod, pkg: m.Pkg, recv: m.Recv, name: m.Name}
	ts := l.lk.resolve(nil, s) // every alternative of a method declared once per build condition
	if len(ts) == 0 {
		ts = []target{{ext: unitID{path: m.Pkg, kind: model.LinkUnitMissing}, key: externalKey(m.Pkg, m.Recv, m.Name), recv: m.Recv, name: m.Name}}
	}
	for _, t := range ts {
		l.add(edge{kind: model.EdgeKCallback, src: self(f, uint32(i)), dst: l.ref(t, 0), aux: slot, prov: open, reason: why})
	}
}
