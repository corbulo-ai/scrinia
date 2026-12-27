package rust

import (
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// Method lookup (Reference, "Method call expressions"): the receiver's type, then each type it auto-derefs to, is
// probed by value, then by & and by &mut; at each probe the inherent methods of the type come first, then the
// methods of traits in scope that the type implements (an impl of the crate, a blanket impl whose bounds the type
// meets) or, for a type parameter or a dyn type, the methods of its bounds.

// stepKind is how a probe candidate is reached from the one before.
type stepKind uint8

const (
	stepRef    stepKind = iota + 1 // through a reference (built in)
	stepBox                        // through a Box (built in)
	stepDeref                      // through a Deref impl: its deref is called
	stepUnsize                     // an array as a slice
)

// step is one auto-deref step.
type step struct {
	kind stepKind
	to   *rt
	recv string // stepDeref: the Deref impl's members' Recv (<Owner as …Deref>)
	pkg  string // stepDeref: the crate declaring the impl
	std  bool   // stepDeref: a std impl (not the crate's)
}

// cand is one probe candidate: a type and the steps reaching it.
type cand struct {
	t     *rt
	steps []step
}

// hit is the method a lookup found.
type hit struct {
	sym     translate.SymSpec
	sig     *fnSig // nil for a callee whose signature is not known (std's)
	bind    map[string]*rt
	prov    model.Provenance
	autoref int // 0 by value, 1 &, 2 &mut
	steps   []step
	recvPat *rt             // the receiver's type over the impl's parameters (an impl's method; nil otherwise)
	vars    map[string]bool // the impl's parameters (with Self for a trait's default method)
	// chosen: the receiver's type is known and its impl leaves the method to the trait's default, which so runs
	chosen bool
}

// referenceRecursionLimit is the language's default recursion_limit (Reference, "Limits": 128): of a crate that sets
// none, the depth of nested macro expansions and the most auto-deref steps rustc takes (past them it refuses the
// expansion, or the method call: E0055).
const referenceRecursionLimit = 128

// candidates are the probe candidates of t: t, each auto-deref step, then an array's unsized slice.
func (x *bx) candidates(t *rt) []cand {
	t = x.expand(t)
	if t != nil && t.kind == model.TypeVariant && t.elem != nil {
		t = t.elem // a variant's value is its enum's (S::A.m() is S's method): a variant has no methods of its own
	}
	return derefChain(t, x.e.recursionLimit, func(t *rt) (step, bool) {
		st, ok := x.derefStep(t)
		st.to = x.expand(st.to)
		return st, ok
	})
}

// derefChain is the probe candidates from start, next being one auto-deref step. Each step yields a new type value,
// so a repeat is told by shape: a step to a type the chain already holds ends it, since every probe after it repeats
// one already made (pyo3's `impl<T> Deref for Bound<T> where T: DerefToPyAny { type Target = Bound<PyAny>; }`
// steps Bound<PyAny> to itself while the where clause on T is not checked). A chain longer than limit, the crate's
// recursion limit, ends in an unknown candidate: rustc refuses the call, and a lookup reaching it finds no method.
func derefChain(start *rt, limit int, next func(*rt) (step, bool)) []cand {
	out := []cand{{t: start}}
	cur := out[0]
	for cur.t != nil {
		st, ok := next(cur.t)
		if !ok || slices.ContainsFunc(out, func(c cand) bool { return sameShape(c.t, st.to) }) {
			break
		}
		if len(cur.steps) == limit {
			out = append(out, cand{t: unresolvedT(), steps: cur.steps})
			return out
		}
		cur = cand{t: st.to, steps: append(append([]step(nil), cur.steps...), st)}
		out = append(out, cur)
	}
	if last := out[len(out)-1]; last.t != nil && last.t.kind == model.TypeArray {
		st := step{kind: stepUnsize, to: &rt{kind: model.TypeSlice, elem: last.t.elem}}
		out = append(out, cand{t: st.to, steps: append(append([]step(nil), last.steps...), st)})
	}
	return out
}

// derefStep is the type t auto-derefs to: a reference's target, a Box's content (built in), or the Target of a
// Deref impl of t (the crate's, std's, a stub's: its deref is called).
func (x *bx) derefStep(t *rt) (step, bool) {
	switch {
	case t == nil:
		return step{}, false
	case t.kind == model.TypeUnresolved:
		// a type not established derefs to nothing known: an unknown unifies with every Deref impl's self type,
		// so taking one would deref it to that impl's Target without evidence (valence's JavaString, whose
		// Target is not resolved, derefed to an unknown, and the unknown to an unknown again, without end)
		return step{}, false
	case t.kind == model.TypePointer && !t.raw:
		return step{kind: stepRef, to: t.elem}, t.elem != nil
	}
	if a := x.boxArg(t); a != nil {
		return step{kind: stepBox, to: a}, true
	}
	r, b, ok := x.implFor("ops::Deref", t)
	if !ok {
		return step{}, false
	}
	target, ok := x.envOf(r.crate).assoc[r.recv()+"::Target"]
	if !ok {
		return step{}, false
	}
	return step{kind: stepDeref, to: b.subst(target), recv: r.recv(), pkg: r.crate}, true
}

// implFor is the impl of the language trait at path trait (ops::Deref, ops::DerefMut) whose self type t is, with the
// binding of its parameters: the crate's, std's or a stub's; false when no impl applies or its bounds are not known
// to hold. The impl found is kept per (type, trait) for the body (implAsk): every deref step of every method call
// asks again, and only the found impl's binding is made again.
func (x *bx) implFor(trait string, t *rt) (*implRec, *binding, bool) {
	tid := x.langTrait(trait)
	k := implAsk{t: rtKey(t), tr: tid}
	r, seen := x.implFound[k]
	if !seen {
		r = x.findImpl(tid, t)
		if x.implFound == nil {
			x.implFound = map[implAsk]*implRec{}
		}
		x.implFound[k] = r
	}
	if r == nil {
		return nil, nil, false
	}
	b := newBinding(r.vars)
	b.unify(r.pat, t)
	return r, b, true
}

// findImpl is the first impl of trait tid whose self type t is and whose bounds are known to hold (nil: none).
func (x *bx) findImpl(tid traitID, t *rt) *implRec {
	for _, r := range x.implsOf(tid) {
		x.probes++
		b := newBinding(r.vars)
		if !b.unify(r.pat, t) {
			continue
		}
		if met, known := x.blanketMet(r, b); !met || !known {
			continue
		}
		return r
	}
	return nil
}

// implAsk is a question about the impls the body reads: of trait tr, for the type of key t (rtKey), with impl skip
// (the blanket impl whose bounds are being checked: implements) not counted.
type implAsk struct {
	t    string
	tr   traitID
	skip *implRec
}

// rtKey is type t written with every field that tells two types apart (rtText leaves out symbols' owners and
// ordinals, a parameter's crate, flags), so two types of one key answer every impl question alike.
func rtKey(t *rt) string {
	var sb strings.Builder
	var put func(t *rt)
	put = func(t *rt) {
		if t == nil {
			sb.WriteString("~")
			return
		}
		fmt.Fprintf(&sb, "(%d %d %d %d %d %t %t %t %q", t.kind, t.basic, t.bits, t.n, t.flags, t.raw, t.mut, t.lenParam, t.prim)
		if s := t.sym; s != nil {
			fmt.Fprintf(&sb, " %d %q %q %q %d %q %q %q %d", s.Kind, s.Pkg, s.Name, s.Recv, s.Ord, s.Match, s.Seal, s.Overload, s.Flags)
		}
		sb.WriteString(" e")
		put(t.elem)
		for _, m := range t.mems {
			fmt.Fprintf(&sb, " m%d %q", m.kind, m.name)
			put(m.t)
		}
		sb.WriteString(")")
	}
	put(t)
	return sb.String()
}

// boxArg is the content type of a Box (nil for any other type): Box is the language's own pointer.
func (x *bx) boxArg(t *rt) *rt {
	if s := t.symOfT(); s != nil && x.isItem(s, "boxed::Box") && len(t.args()) == 1 {
		return t.args()[0]
	}
	return nil
}

// lookup finds method name for a receiver of type t (false: t is unknown, or no method is found).
func (x *bx) lookup(t *rt, name string) (hit, bool) {
	if t == nil || t.kind == model.TypeUnresolved {
		return hit{}, false
	}
	foreign := false
	for _, c := range x.candidates(t) {
		if c.t == nil || c.t.kind == model.TypeUnresolved {
			return hit{}, false
		}
		if !x.ownMethods(c.t) || c.t.kind == model.TypePointer && c.t.elem != nil && !x.ownMethods(c.t.elem) {
			foreign = true // the probe meets a type of another crate (or the language's), whose own methods are not known
		}
		for _, st := range c.steps {
			foreign = foreign || st.std
		}
		for ar := range 3 {
			p := c.t
			if ar > 0 {
				p = ptrT(c.t)
				p.mut = ar == 2
			}
			hs := x.methodsAt(name, p)
			if len(hs) == 0 {
				continue
			}
			h := hs[0]
			h.autoref, h.steps = ar, c.steps
			// A trait's method on a dyn or generic receiver names the trait's member, Typed: which impl runs is the
			// value's, and link dispatches the call over the trait's implementations (a nominal trait's node).
			switch {
			case len(hs) > 1:
				h.prov = open(model.ReasonTypeCheckError) // two traits' methods at one probe: rustc refuses the call
			case foreign:
				h.prov = open(model.ReasonMissingDependency) // a type of a crate the unit reads no signatures of
			default:
				h.sym, h.prov = x.generatedRef(h.sig, h.sym, x.stubProv(h.sym.Pkg, h.prov))
				if h.chosen && h.prov == typed {
					h.sym.Flags |= model.SymStatic
				}
			}
			return h, true
		}
	}
	return hit{}, false
}

// ownMethods reports a type whose methods the unit reads completely: a nominal type of a crate whose signatures it
// reads (its own, std's, a stub's), type parameters and dyn types (their bounds' methods), and references (the
// language's pointers have no methods of their own).
func (x *bx) ownMethods(t *rt) bool {
	switch t.kind {
	case model.TypeParam, model.TypeInterface, model.TypePointer:
		return true
	case model.TypeNamed, model.TypeInstance:
		return x.envOf(t.sym.Pkg) != nil // a crate whose signatures the unit reads (its own, std's, a stub's)
	case model.TypeBasic, model.TypeArray, model.TypeSlice, model.TypeTuple:
		// the language's types: core declares their inherent methods (int_impl!, impl [T], impl str — expanded,
		// R14) and the std traits' impls for them, in the std shapes
		return x.envOf("core") != nil
	case model.TypeChan, model.TypeFunc, model.TypeIntersection, model.TypeLiteral, model.TypeMap, model.TypeMemberType, model.TypeMeta, model.TypeStruct, model.TypeUnion, model.TypeUnresolved, model.TypeVariant: // every other kind: none
	}
	return false
}

// methodsAt are the methods named name whose receiver type is p: the inherent ones if any, else the traits'.
func (x *bx) methodsAt(name string, p *rt) []hit {
	var inherent, traits []hit
	seen := map[translate.SymSpec]bool{}
	add := func(to *[]hit, h hit) {
		if !seen[h.sym] {
			seen[h.sym] = true
			*to = append(*to, h)
		}
	}
	for _, r := range x.methodImpls(name) {
		if r.trait != "" && !x.inScope[r.tid.key()] && !x.blockTrait(x.tc.mod, r.tid.key()) {
			continue
		}
		sig, ok := r.methods[name]
		selfKey := ""
		if !ok && r.trait != "" {
			if te := x.envOf(r.tid.crate); te != nil {
				sig, ok = te.fns[methodKey(r.tid.path, name)] // the trait's default method, not overridden
			}
			if ok && !sig.body {
				ok = false
			}
			selfKey = paramKey(r.tid.path, "Self")
		}
		if !ok || sig.form == recvNone {
			continue
		}
		b := newBinding(r.vars)
		if selfKey != "" {
			b.vars[selfKey] = true
			b.set[selfKey] = r.pat
		}
		rp := recvType(sig, r.pat, selfKey)
		if !b.unify(rp, p) || b.unknown && selfUnknown(rp, p, r.pat) {
			continue
		}
		h := hit{sym: sig.sym, sig: sig, bind: b.set, prov: typed, recvPat: rp, vars: b.vars, chosen: selfKey != "" && !b.unknown}
		if b.unknown {
			h.prov = open(model.ReasonMissingType)
		}
		if r.trait == "" {
			add(&inherent, h)
			continue
		}
		if met, known := x.blanketMet(r, b); !met {
			continue
		} else if !known {
			h.prov = open(model.ReasonMissingDependency) // a bound on a type no shape states the impls of
		}
		add(&traits, h)
	}
	if len(inherent) > 0 {
		return inherent
	}
	self := p
	if p.kind == model.TypePointer {
		self = p.elem
	}
	for _, s := range []*rt{p, self} {
		if s == nil || s.kind != model.TypeParam && s.kind != model.TypeInterface {
			continue
		}
		for _, tr := range x.boundTraits(s) {
			te := x.envOf(tr.crate)
			if te == nil {
				continue
			}
			sig, ok := te.fns[methodKey(tr.path, name)]
			if !ok || sig.form == recvNone {
				continue
			}
			k := paramKey(tr.path, "Self")
			b := newBinding(map[string]bool{k: true})
			b.set[k] = s
			if b.unify(recvType(sig, s, k), p) {
				add(&traits, hit{sym: sig.sym, sig: sig, bind: b.set, prov: typed}) // link dispatches it over the trait's impls
			}
		}
	}
	return traits
}

// methodImpls are the impls of every crate the unit reads that may give a value the method name: those declaring
// it, and the impls of the traits declaring it as a default method.
func (x *bx) methodImpls(name string) []*implRec {
	var out []*implRec
	for _, e := range x.reachEnvs() {
		out = append(out, e.byName[name]...)
		for _, t := range e.defaults[name] {
			out = append(out, x.implsOf(t)...)
		}
	}
	return out
}

// implsOf are the impls of trait t in every crate the unit reads.
func (x *bx) implsOf(t traitID) []*implRec {
	var out []*implRec
	for _, e := range x.reachEnvs() {
		out = append(out, e.byTrait[t.key()]...)
	}
	return out
}

// reachEnvs are the envs the unit reads: its own first, then std's crates and its stubs in name order; made once per
// body (every impl question reads them).
func (x *bx) reachEnvs() []*env {
	if x.envs != nil {
		return x.envs
	}
	out := []*env{x.e}
	if x.us != nil {
		for _, n := range sortedNames(x.us.envs) {
			if n != x.unitID {
				out = append(out, x.us.envs[n])
			}
		}
	}
	x.envs = out
	return out
}

// recvType is the type a method takes its receiver as, Self being self (selfKey: the Self parameter a trait's
// method is written with; "" for an impl's method, written with the impl's own self type).
func recvType(sig *fnSig, self *rt, selfKey string) *rt {
	switch sig.form {
	case recvValue:
		return self
	case recvRef, recvRefMut:
		p := ptrT(self)
		p.mut = sig.form == recvRefMut
		return p
	case recvNone, recvTyped:
	}
	if selfKey == "" {
		return sig.recv
	}
	b := newBinding(nil)
	b.set[selfKey] = self
	return b.subst(sig.recv)
}
