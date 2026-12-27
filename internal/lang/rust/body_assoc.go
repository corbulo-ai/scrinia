package rust

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// Associated items written as paths: Type::item and Trait::item, chosen among impls by argument types.

// assocRef is Type::name: an associated function of the crate's type (an inherent method or associated function
// found in its declarations: Exact), else the member of a trait in scope the type's impl declares or inherits
// (Exact when exactly one trait has it); Trait::name is the trait's member, the impl chosen by the inferred Self
// (traitPathRef); nothing found: Open NotBuilt (a derived impl); a type of another crate: Open
// MissingDependency.
func (x *bx) assocRef(n treesitter.Node, e entry, assoc []string) model.ValIx {
	name := strings.Join(assoc, "::")
	if c, several, ok := x.assocConst(e, name); several {
		return x.unresolvedValue(n, model.ReasonMissingType)
	} else if ok {
		return x.globalRead(x.site(n), c)
	}
	if e.kind != eTrait && !e.external {
		if v, ok := x.traitConst(n, x.anyInstance(e), name); ok {
			return v
		}
	}
	sym := translate.SymSpec{Kind: model.SymMethod, Pkg: e.crate, Recv: e.path, Name: name}
	var t *rt
	p := open(model.ReasonNotBuilt)
	form := model.FuncRefFunction
	ce := x.envOf(e.crate)
	var s *fnSig
	ok := false
	if ce != nil {
		s, ok = ce.fns[methodKey(e.path, name)]
	}
	switch {
	case e.external || ce == nil:
		p = open(model.ReasonMissingDependency)
	case ok && e.kind == eTrait && len(assoc) == 1:
		return x.traitPathRef(n, e, name, nil, false) // Trait::m: Self from the arguments
	case ok:
		p, t = x.stubProv(e.crate, typed), sigType(s)
		if s.recv != nil {
			form, t = model.FuncRefMethodExpr, methodExprType(s)
		}
	case len(assoc) == 1:
		switch found := x.traitMember(e, name); len(found) {
		case 0:
		case 1:
			s := found[0]
			sym, p, t = s.sym, x.stubProv(s.sym.Pkg, typed), sigType(s)
			sym, p = x.generatedRef(s, sym, p)
			if s.recv != nil {
				form, t = model.FuncRefMethodExpr, methodExprType(s)
			}
		default:
			if pick, ok := x.byArgs(found, x.argTypes); ok { // a call: the impl its arguments select (From<&str>)
				sym, p, t = pick.sym, x.stubProv(pick.sym.Pkg, typed), sigType(pick)
				sym, p = x.generatedRef(pick, sym, p)
				if pick.recv != nil {
					form, t = model.FuncRefMethodExpr, methodExprType(pick)
				}
			} else {
				sym, p = found[0].sym, open(model.ReasonMissingType) // the impl is chosen by types inference settles
			}
		}
	}
	if p, ok := x.genericSelf(n); ok && t != nil {
		t = x.withSelf(t, sym, name, x.expand(x.typ(p, x.tc)))
	}
	v := x.typedV(x.b.Ops().FuncRef(x.headP(n, t, p), form, x.b.Sym(sym), model.NoOp), t)
	x.provs[v] = p
	return v
}

// assocConst is the constant name an inherent impl of type e declares (`impl T { const N: u8 = 1; }`, T::N).
// A type has one inherent value of a name (Reference, "Inherent implementations"), a generic type one for each of its
// instances: several reports that more than one impl states the name, for other arguments or under another cfg, and
// which one the path means is not decided here.
func (x *bx) assocConst(e entry, name string) (c entry, several, ok bool) {
	ce := x.envOf(e.crate)
	if ce == nil || e.external || e.kind == eTrait {
		return entry{}, false, false
	}
	vs, ok := ce.vars[e.path+"::"+name]
	if !ok {
		return entry{}, false, false
	}
	return entry{kind: eConst, ns: nsValue, crate: e.crate, path: e.path + "::" + name}, vs.several, true
}

// traitConst reads the constant name a trait in scope gives type t: the one its impl for t states, else the trait's
// default (Reference, "Associated constants"). false when no trait in scope implemented for t declares such a constant;
// an opaque value when which one it is is not known (several, a blanket impl whose bounds are not decided).
func (x *bx) traitConst(n treesitter.Node, t *rt, name string) (model.ValIx, bool) {
	var found []entry
	known := true
	for _, key := range sortedNames(x.inScope) {
		crate, path, _ := strings.Cut(key, "::")
		te := x.envOf(crate)
		if te == nil {
			continue
		}
		if _, ok := te.vars[path+"::"+name]; !ok {
			continue
		}
		for _, r := range x.implsOf(traitID{crate: crate, path: path}) {
			b := newBinding(r.vars)
			if !b.unify(r.pat, t) {
				continue
			}
			met, decided := x.blanketMet(r, b)
			if decided && !met {
				continue
			}
			known = known && decided
			c := entry{kind: eConst, ns: nsValue, crate: crate, path: path + "::" + name}
			if own := x.envOf(r.crate); own != nil {
				if _, ok := own.vars[r.recv()+"::"+name]; ok {
					c.crate, c.path = r.crate, r.recv()+"::"+name
				}
			}
			found = append(found, c)
		}
	}
	switch {
	case len(found) == 0:
		return model.NoOp, false
	case len(found) > 1 || !known:
		return x.unresolvedValue(n, model.ReasonMissingType), true
	}
	return x.globalRead(x.site(n), found[0]), true
}

// withSelf is the function type t of the associated function sym, named name, of a type written with its arguments
// (`Vec::<u64>::new`): the parameters of the impl that declares it are bound to them. An argument left to inference
// (`_`) binds nothing.
func (x *bx) withSelf(t *rt, sym translate.SymSpec, name string, self *rt) *rt {
	for _, r := range x.methodImpls(name) {
		if s, ok := r.methods[name]; !ok || s.sym != sym {
			continue
		}
		b := newBinding(r.vars)
		if !b.unify(r.pat, self) {
			continue
		}
		for k, v := range b.set {
			if v == nil || v.kind == model.TypeUnresolved {
				delete(b.set, k)
			}
		}
		return b.subst(t)
	}
	return t
}

// generatedRef is what a call of s names (sym) and its provenance (p), unchanged except for an item of a trait impl
// of this crate declared without a body — an impl a third-party derive states (derive_table.go: clap's
// CommandFactory::command), whose generated body the index does not have (a written trait impl's items always have
// bodies). Such a call runs the generated item: it names the trait's member, as a call of an impl of a library trait
// does, Open GeneratedCodeAbsent, so its caller's callees are open there and never read as calling nothing.
func (x *bx) generatedRef(s *fnSig, sym translate.SymSpec, p model.Provenance) (translate.SymSpec, model.Provenance) {
	if s == nil || s.body || s.sym.Pkg != x.unitID || s.trait == (traitID{}) {
		return sym, p
	}
	if te := x.envOf(s.trait.crate); te != nil {
		if m, ok := te.fns[methodKey(s.trait.path, s.sym.Name)]; ok {
			sym = m.sym
		}
	}
	return sym, open(model.ReasonGeneratedCodeAbsent)
}

// methodExprType is a method's type as a function taking its receiver first.
func methodExprType(s *fnSig) *rt {
	t := sigType(s)
	t.mems = append([]rmem{{kind: model.MemberParam, t: s.recv}}, t.mems...)
	return t
}

// traitMember is name as declared or inherited by the impls of traits in scope for the type e (Type::name for a
// trait's member): one signature per impl that has it.
func (x *bx) traitMember(e entry, name string) []*fnSig {
	if x.envOf(e.crate) == nil {
		return nil
	}
	return x.implMembers(x.anyInstance(e), name)
}

// anyInstance is the type e names, its arguments not known.
func (x *bx) anyInstance(e entry) *rt {
	t := entryT(e)
	ce := x.envOf(e.crate)
	if ce == nil {
		return t
	}
	if ps := ce.generics[e.path]; len(ps) > 0 {
		t.kind = model.TypeInstance
		for range ps {
			t.mems = append(t.mems, rmem{kind: model.MemberTypeArg, t: unresolvedT()})
		}
	}
	return t
}

// byArgs picks the one signature whose parameters the argument types match (nil types: unknown, matching);
// false when none or several do.
func (x *bx) byArgs(sigs []*fnSig, args []*rt) (*fnSig, bool) {
	if args == nil {
		return nil, false
	}
	var hit *fnSig
	for _, s := range sigs {
		if len(s.params) != len(args) {
			continue
		}
		b := newBinding(nil)
		ok := true
		for i, p := range s.params {
			if args[i] == nil || !b.unify(p, args[i]) {
				ok = false
				break
			}
		}
		if ok {
			if hit != nil {
				return nil, false
			}
			hit = s
		}
	}
	return hit, hit != nil
}

// primitivePath reads `u64::from` (a primitive type's associated item): the type's name and the item's; false for
// any other path, or when the name is shadowed by a module item or type of the scope (Reference, "Names": the
// primitive types are in the language prelude, below every other name).
func (x *bx) primitivePath(n treesitter.Node) (prim, name string, ok bool) {
	segs, ok := x.typeSegments(n)
	if !ok || len(segs) != 2 {
		return "", "", false
	}
	if _, prim := basics[segs[0]]; !prim {
		return "", "", false
	}
	if len(x.t.lookup(x.tc.mod, segs[0], nsType)) > 0 {
		return "", "", false
	}
	return segs[0], segs[1], true
}

// primitiveRef is a primitive type's associated item: core's inherent one (int_impl!), else the member of the trait
// impl for the type its arguments select (u64::from(x) with x: u16 is <u64 as From<u16>>::from), Exact; several
// and none selected: Open MissingType.
func (x *bx) primitiveRef(n treesitter.Node, prim, name string) model.ValIx {
	b := basics[prim]
	t := basicT(b.k, b.b)
	t.prim = prim
	ce := x.envOf("core")
	if ce != nil {
		if _, ok := ce.vars[prim+"::"+name]; ok { // u32::MAX
			return x.globalRead(x.site(n), entry{kind: eConst, ns: nsValue, crate: "core", path: prim + "::" + name})
		}
		if v, ok := x.traitConst(n, t, name); ok {
			return v
		}
	}
	sym := translate.SymSpec{Kind: model.SymMethod, Pkg: "core", Recv: prim, Name: name}
	p := open(model.ReasonTypeCheckError)
	var target *fnSig
	if ce != nil {
		if s, ok := ce.fns[methodKey(prim, name)]; ok {
			target = s
		}
	}
	if target == nil {
		found := x.implMembers(t, name)
		switch {
		case len(found) == 1:
			target = found[0]
		case len(found) > 1:
			if pick, ok := x.byArgs(found, x.argTypes); ok {
				target = pick
			} else {
				sym, p = found[0].sym, open(model.ReasonMissingType)
			}
		}
	}
	var ft *rt
	form := model.FuncRefFunction
	if target != nil {
		sym, p, ft = target.sym, typed, sigType(target)
		if target.recv != nil {
			form, ft = model.FuncRefMethodExpr, methodExprType(target)
		}
	}
	v := x.typedV(x.b.Ops().FuncRef(x.headP(n, ft, p), form, x.b.Sym(sym), model.NoOp), ft)
	x.provs[v], x.members[v] = p, sym
	return v
}

// implMembers is name as the impls of traits in scope for type t declare or inherit: one signature per impl.
func (x *bx) implMembers(t *rt, name string) []*fnSig {
	var found []*fnSig
	seen := map[*implRec]bool{}
	for _, r := range x.methodImpls(name) {
		b := newBinding(r.vars)
		if seen[r] || r.trait == "" || !x.inScope[r.tid.key()] && !x.blockTrait(x.tc.mod, r.tid.key()) || !b.unify(r.pat, t) {
			continue
		}
		if met, known := x.blanketMet(r, b); !met || !known {
			continue
		}
		seen[r] = true
		s, ok := r.methods[name]
		if !ok {
			if te := x.envOf(r.tid.crate); te != nil {
				s, ok = te.fns[methodKey(r.tid.path, name)]
				ok = ok && s.body
			}
		}
		if ok {
			found = append(found, s)
		}
	}
	return found
}

// primitiveCallee reports a call's callee path naming a primitive type's item (its arguments are typed first).
func (x *bx) primitiveCallee(f treesitter.Node) bool {
	if x.w.kind(f) != "scoped_identifier" {
		return false
	}
	_, _, ok := x.primitivePath(f)
	return ok
}
