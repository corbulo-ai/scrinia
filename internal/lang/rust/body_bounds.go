package rust

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// Trait bounds: whether a type implements a trait, as the impls the unit reads state it.

// blanketMet reports whether the types an impl's parameters were bound to meet the parameters' bounds: the self type
// one is (impl<T: B> Tr for T) and the ones inside it (impl<I: Iterator> Iterator for &mut I: a &mut of a type that
// is no Iterator is none); known is false when a bound is a trait the unit reads no impls of for that type. A
// parameter the match left unbound, or bound to a type whose impls are not decided here (boundDecidable), is not
// checked.
func (x *bx) blanketMet(r *implRec, b *binding) (met, known bool) {
	te := x.envOf(r.crate)
	if te == nil {
		return true, false
	}
	known = true
	for _, k := range sortedNames(r.vars) {
		t := b.set[k]
		if !x.boundDecidable(t) {
			continue
		}
		for _, bound := range te.bounds[k] {
			tr := traitOfBound(bound)
			if compilerImplemented[tr] {
				continue
			}
			ok, kn := x.implements(t, tr, map[*implRec]bool{r: true})
			if !ok && kn {
				return false, true
			}
			known = known && kn
			// an associated type the bound states (Expression<SqlType = Untyped>): t's must be it
			for _, m := range bound.mems {
				if m.kind != model.MemberTypeArg || m.name == "" || !x.boundDecidable(m.t) {
					continue
				}
				if got := x.projected(t, m.name, map[[2]string]bool{}); x.boundDecidable(got) && !sameType(got, m.t) {
					return false, true
				}
			}
		}
		// the bounds of its associated types (T::SqlType: BoolOrNullableBool): checked on t's, where an impl states it
		for _, pb := range te.projBounds[k] {
			tr := traitOfBound(pb.bound)
			if compilerImplemented[tr] {
				continue
			}
			pt := x.projected(t, pb.assoc, map[[2]string]bool{})
			if !x.boundDecidable(pt) {
				continue
			}
			ok, kn := x.implements(pt, tr, map[*implRec]bool{r: true})
			if !ok && kn {
				return false, true
			}
			known = known && kn
		}
	}
	return true, known
}

// projected is associated type name of type t (<t as _>::name): the type the impls for t state for it, through
// further projections (Grouped<T>'s SqlType is T's); nil when no impl states it, the impls disagree, the type is not
// decided here, or the projection is reached again through its own (onPath: the projections being read, by type text).
func (x *bx) projected(t *rt, name string, onPath map[[2]string]bool) *rt {
	if t == nil {
		return nil
	}
	k := [2]string{rtText(t), name}
	if onPath[k] || !x.boundDecidable(t) || t.kind == model.TypeParam || t.kind == model.TypeInterface {
		return nil
	}
	onPath[k] = true // a projection reached again through its own (T::X = <T::X as Tr>::X): not decided
	defer delete(onPath, k)
	var out *rt
	for _, e := range x.reachEnvs() {
		for _, r := range e.byAssoc[name] {
			b := newBinding(r.vars)
			if !b.unify(r.pat, t) || b.unknown {
				continue
			}
			at := e.assoc[r.recv()+"::"+name]
			if at == nil {
				continue
			}
			got := b.subst(at)
			if got != nil && got.kind == model.TypeMemberType && got.elem != nil && got.sym != nil {
				got = x.projected(got.elem, got.sym.Name, onPath)
			}
			if got == nil {
				return nil
			}
			if out != nil && !sameType(out, got) {
				return nil // impls stating it differently: which applies is not decided here
			}
			out = got
		}
	}
	return out
}

// boundDecidable reports whether the impls of type t decide its bounds here: the language's types and the nominal
// types a crate the unit reads declares. Not an unbound parameter, an unknown type, a projection (<T as Tr>::X,
// whose type is not resolved here), or an alias (vaultwarden's `type Pass = String`: the alias names no impls).
func (x *bx) boundDecidable(t *rt) bool {
	if t == nil {
		return false
	}
	switch t.kind {
	case model.TypeNamed, model.TypeInstance:
		if t.sym == nil {
			return false
		}
		e := x.envOf(t.sym.Pkg)
		if e == nil {
			return false
		}
		_, alias := e.aliases[t.sym.Name]
		return !alias
	case model.TypeBasic, model.TypePointer, model.TypeArray, model.TypeSlice, model.TypeTuple, model.TypeParam, model.TypeInterface:
		return true
	case model.TypeChan, model.TypeFunc, model.TypeIntersection, model.TypeLiteral, model.TypeMap, model.TypeMemberType, model.TypeMeta,
		model.TypeStruct, model.TypeUnion, model.TypeUnresolved, model.TypeVariant:
	}
	return false
}

// compilerImplemented are the traits the compiler implements, no impl stating which types do: core's auto traits
// (`auto trait`: a type has them unless a component opts out), the sized hierarchy (Sized: MetaSized: PointeeSized)
// and Destruct (every type is destructible; core's own impls bound `[const] Destruct`). A bound of one is taken as
// met; the index reads no opt-outs (anyhow's `impl<T, E> Context<T, E> for Result<T, E> where E: StdError + Send +
// Sync`).
var compilerImplemented = map[traitID]bool{
	{"core", "marker::Send"}:                      true,
	{"core", "marker::Sync"}:                      true,
	{"core", "marker::Unpin"}:                     true,
	{"core", "marker::Sized"}:                     true,
	{"core", "marker::MetaSized"}:                 true,
	{"core", "marker::PointeeSized"}:              true,
	{"core", "marker::Destruct"}:                  true,
	{"core", "marker::Freeze"}:                    true,
	{"core", "panic::unwind_safe::UnwindSafe"}:    true,
	{"core", "panic::unwind_safe::RefUnwindSafe"}: true,
}

// implements reports whether t implements trait tr: by a bound (a type parameter, a dyn type), or by a stated impl
// (a blanket one when t meets its bounds); known is false when no crate the unit reads holds the trait's
// declaration (its impls cannot all be known).
func (x *bx) implements(t *rt, tr traitID, visiting map[*implRec]bool) (ok, known bool) {
	// The answer is kept per (type, trait, the impl whose bounds are being checked) for the body: blanketMet asks
	// with that one impl visiting, and every method call's bounds ask again.
	var k implAsk
	memo := len(visiting) <= 1
	if memo {
		k = implAsk{t: rtKey(t), tr: tr}
		for r := range visiting {
			k.skip = r
		}
		if a, seen := x.implemented[k]; seen {
			return a[0], a[1]
		}
	}
	ok, known = x.implementsOnce(t, tr, visiting)
	if memo {
		if x.implemented == nil {
			x.implemented = map[implAsk][2]bool{}
		}
		x.implemented[k] = [2]bool{ok, known}
	}
	return ok, known
}

// implementsOnce answers implements without the memo.
func (x *bx) implementsOnce(t *rt, tr traitID, visiting map[*implRec]bool) (ok, known bool) {
	if t == nil || t.kind == model.TypeUnresolved {
		return false, false
	}
	if t.kind == model.TypeParam || t.kind == model.TypeInterface {
		for _, b := range x.boundTraits(t) {
			if b == tr {
				return true, true
			}
		}
	}
	for _, r := range x.implsOf(tr) {
		if visiting[r] {
			continue
		}
		x.probes++
		b := newBinding(r.vars)
		if !b.unify(r.pat, t) {
			continue
		}
		visiting[r] = true
		met, k := x.blanketMet(r, b)
		delete(visiting, r)
		if met {
			return true, k
		}
	}
	te := x.envOf(tr.crate)
	if te == nil {
		return false, false
	}
	_, declared := te.traits[tr.path]
	return false, declared
}

// boundTraits are the traits a type parameter's bounds or a dyn type name, with their supertraits.
func (x *bx) boundTraits(t *rt) []traitID {
	var roots []*rt
	switch t.kind {
	case model.TypeParam:
		if t.sym.Name == "Self" {
			if te := x.envOf(t.sym.Pkg); te != nil {
				if _, ok := te.traits[t.sym.Recv]; ok {
					roots = append(roots, namedT(translate.SymSpec{Kind: model.SymType, Pkg: t.sym.Pkg, Name: t.sym.Recv}))
				}
			}
		}
		if pe := x.envOf(t.sym.Pkg); pe != nil {
			roots = append(roots, pe.bounds[paramKey(t.sym.Recv, t.sym.Name)]...)
		}
	case model.TypeInterface:
		for _, m := range t.mems {
			roots = append(roots, m.t)
		}
	case model.TypeArray, model.TypeBasic, model.TypeChan, model.TypeFunc, model.TypeInstance, model.TypeIntersection, model.TypeLiteral, model.TypeMap, model.TypeMemberType, model.TypeMeta, model.TypeNamed, model.TypePointer, model.TypeSlice, model.TypeStruct, model.TypeTuple, model.TypeUnion, model.TypeUnresolved, model.TypeVariant: // every other kind: none
	}
	var out []traitID
	seen := map[traitID]bool{}
	var walk func(b *rt)
	walk = func(b *rt) {
		id := traitOfBound(b)
		if id == (traitID{}) || seen[id] {
			return
		}
		seen[id] = true
		out = append(out, id)
		if te := x.envOf(id.crate); te != nil {
			if tr, ok := te.traits[id.path]; ok {
				for _, s := range tr.supers {
					walk(s)
				}
			}
		}
	}
	for _, r := range roots {
		walk(r)
	}
	return out
}

// traitOfBound is the trait a bound names (zero for a bound that names none).
func traitOfBound(b *rt) traitID {
	s := b.symOfT()
	if s == nil {
		return traitID{}
	}
	return traitID{s.Pkg, s.Name}
}
