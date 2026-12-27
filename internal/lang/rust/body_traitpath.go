package rust

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// Trait path calls (the Reference, "Paths": qualified paths, and "Call expressions": disambiguating function-call
// syntax): Trait::m(x) and <T as Trait>::m(x) name a trait's member with Self inferred from the arguments (the first,
// for a method) or written. A known Self selects the impl, statically: the item that impl declares, else the
// trait's default. A generic, dyn or unknown Self leaves the impl to the value: the call is the trait method's,
// Typed, a method expression whose first argument is the receiver — link dispatches it like a dyn method call.

// qualifiedPath reads `<X as Tr>::name`: X's type node, the trait's path node and the name; false for any other path.
func (x *bx) qualifiedPath(n treesitter.Node) (self, trait treesitter.Node, name string, ok bool) {
	if x.w.kind(n) != "scoped_identifier" {
		return self, trait, "", false
	}
	br, ok := x.child(n, "path")
	if !ok || x.w.kind(br) != "bracketed_type" {
		return self, trait, "", false
	}
	for i := range br.NamedChildCount() {
		c, ok := br.NamedChild(i)
		if !ok || x.w.kind(c) != "qualified_type" {
			continue
		}
		s, okS := x.child(c, "type")
		a, okA := x.child(c, "alias")
		if !okS || !okA {
			return self, trait, "", false
		}
		if x.w.kind(a) == "generic_type" { // Tr<A>: the trait's path
			if p, ok := x.child(a, "type"); ok {
				a = p
			}
		}
		return s, a, x.w.text(x.must(n, "name")), true
	}
	return self, trait, "", false
}

// paramPath reads `T::name`, T a generic parameter in scope (or a trait's Self): T's type and the name; false for
// any other path. The name is a member of a trait among T's bounds (paramRef).
func (x *bx) paramPath(n treesitter.Node) (self *rt, name string, ok bool) {
	if x.w.kind(n) != "scoped_identifier" {
		return nil, "", false
	}
	segs, ok := x.typeSegments(n)
	if !ok || len(segs) != 2 {
		return nil, "", false
	}
	t, ok := x.local(segs[0], x.tc)
	if !ok || t.kind != model.TypeParam {
		return nil, "", false
	}
	return t, segs[1], true
}

// paramRef is `T::name`: the member name of the one trait among T's bounds (and their supertraits) that declares
// it, with Self the written T (the Reference, "Paths": a type parameter's associated items are its bounds'), as
// `<T as Tr>::name` is. No bound declaring it: rustc refuses the path (TypeCheckError), unless a bound is a trait
// whose declarations the unit does not read (MissingDependency); several: ambiguous (E0034, TypeCheckError).
func (x *bx) paramRef(n treesitter.Node, self *rt, name string) model.ValIx {
	var found []traitID
	unread := false
	for _, id := range x.boundTraits(self) {
		ce := x.envOf(id.crate)
		if ce == nil {
			unread = true
			continue
		}
		if _, ok := ce.fns[methodKey(id.path, name)]; ok {
			found = append(found, id)
		}
	}
	switch {
	case len(found) == 1:
		return x.traitPathRef(n, entry{kind: eTrait, ns: nsType, crate: found[0].crate, path: found[0].path}, name, self, true)
	case len(found) == 0 && unread:
		return x.unresolvedValue(n, model.ReasonMissingDependency)
	}
	return x.unresolvedValue(n, model.ReasonTypeCheckError)
}

// traitPath reports a path call whose callee is a trait's member (Trait::m, <X as Tr>::m, T::m): its arguments are
// typed before the callee (they infer Self).
func (x *bx) traitPath(f treesitter.Node) bool {
	if _, _, _, ok := x.qualifiedPath(f); ok {
		return true
	}
	if _, _, ok := x.paramPath(f); ok {
		return true
	}
	if x.w.kind(f) != "scoped_identifier" {
		return false
	}
	r, ok := x.valuePath(f)
	e, picked := pick(r.entries)
	return ok && picked && len(r.assoc) == 1 && e.kind == eTrait
}

// qualifiedRef is `<X as Tr>::name`: Tr's member with Self the written X.
func (x *bx) qualifiedRef(n, selfNode, traitNode treesitter.Node, name string) model.ValIx {
	segs, ok := x.typeSegments(traitNode)
	if !ok {
		return x.unresolvedValue(n, model.ReasonUnsupportedConstruct)
	}
	r := x.resolvePath(x.tc, segs, nsType)
	te, picked := pick(r.entries)
	if !picked || te.kind != eTrait && !te.external {
		reason := r.reason
		if reason == model.ReasonInvalid {
			reason = model.ReasonTypeCheckError
		}
		return x.unresolvedValue(n, reason)
	}
	if te.external || x.envOf(te.crate) == nil {
		return x.assocRef(n, te, []string{name}) // a trait without signatures: Open MissingDependency
	}
	return x.traitPathRef(n, te, name, x.typ(selfNode, x.tc), true)
}

// selfOfArgs is the Self a trait method's first argument states (its receiver: by value, or behind & / &mut);
// nil when the call's arguments are not typed or the method has no plain receiver.
func (x *bx) selfOfArgs(s *fnSig) *rt {
	if len(x.argTypes) == 0 || x.argTypes[0] == nil {
		return nil
	}
	a := x.argTypes[0]
	switch s.form {
	case recvValue:
		return a
	case recvRef, recvRefMut:
		if a.kind == model.TypePointer {
			return a.elem
		}
	case recvNone, recvTyped:
	}
	return nil
}

// traitPathRef is trait te's member name with Self self (written: a qualified path; else inferred, nil unknown):
// a known Self's impl item (or the trait's default), static and Exact; otherwise the trait's member as a method
// expression, Typed (link dispatches); a member without a receiver is the trait's function, Typed when Self is a
// generic parameter (T::new(): link dispatches it over the impls), else Open OpenDispatch (no value says which impl
// runs).
func (x *bx) traitPathRef(n treesitter.Node, te entry, name string, self *rt, written bool) model.ValIx {
	ce := x.envOf(te.crate)
	s, ok := ce.fns[methodKey(te.path, name)]
	if !ok {
		return x.unresolvedValue(n, model.ReasonTypeCheckError) // rustc refuses a member the trait does not declare
	}
	if !written {
		self = x.selfOfArgs(s)
		if self == nil && s.result != nil && s.result.kind == model.TypeParam && s.result.sym.Name == "Self" {
			self = x.resWant // a member returning Self, its result expected exactly (`let c: C = Default::default()`)
		}
	}
	target, p, chosen := s, x.stubProv(te.crate, typed), false
	switch {
	case self != nil && self.kind != model.TypeUnresolved && self.kind != model.TypeParam && self.kind != model.TypeInterface:
		target = x.implItem(traitID{te.crate, te.path}, s, name, self)
		if target == nil {
			target, p = s, open(model.ReasonMissingType) // no impl of the trait the unit reads is for Self
		} else {
			p, chosen = x.stubProv(target.sym.Pkg, typed), target == s // the trait's default, which self's impl does not write
		}
	case s.recv == nil && (self == nil || self.kind != model.TypeParam):
		// no value and no written type say which impl runs (rustc infers it from later use)
		p = open(model.ReasonOpenDispatch)
	}
	sym, p := x.generatedRef(target, target.sym, p)
	if chosen && p == typed {
		sym.Flags |= model.SymStatic
	}
	form, t := model.FuncRefFunction, sigType(target)
	if target.recv != nil {
		form, t = model.FuncRefMethodExpr, methodExprType(target)
	}
	v := x.typedV(x.b.Ops().FuncRef(x.headP(n, t, p), form, x.b.Sym(sym), model.NoOp), t)
	x.provs[v], x.members[v] = p, target.sym
	return v
}

// implItem is the item the impl of trait tid for self runs for member name: the impl's own, else the trait's
// default (s, when it has a body); nil when no impl the unit reads is for self, or several are.
func (x *bx) implItem(tid traitID, s *fnSig, name string, self *rt) *fnSig {
	var found *fnSig
	n := 0
	for _, r := range x.implsOf(tid) {
		b := newBinding(r.vars)
		if !b.unify(r.pat, self) {
			continue
		}
		if met, known := x.blanketMet(r, b); !met || !known {
			continue
		}
		m, own := r.methods[name]
		switch {
		case own:
			found = m
		case s.body:
			found = s
		default:
			continue
		}
		n++
	}
	if n != 1 {
		return nil
	}
	return found
}
