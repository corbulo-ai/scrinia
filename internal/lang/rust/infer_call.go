package rust

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// callGen infers a generic callee's own type parameters at one call (R16, R17): each argument whose type is
// established binds the parameters its parameter's declared type names (an argument site coerces only to a known
// type: against a parameter it unifies); a closure argument takes its parameters' types from the Fn, FnMut or
// FnOnce bound of the parameter it is passed to, and its type binds the bound's result. The call's result is the
// declared result with what was bound; a parameter nothing binds stays unknown (never guessed).
type callGen struct {
	b *binding
}

// newCallGen starts the binding of the callee's own parameters (those the body cannot name) over the declared
// parameter and result types, on top of pre (an impl's parameters the receiver bound; nil for none).
func (x *bx) newCallGen(params []*rt, res *rt, pre map[string]*rt) *callGen {
	own := map[string]bool{}
	var walk func(t *rt)
	walk = func(t *rt) {
		if t == nil {
			return
		}
		if t.kind == model.TypeParam && !x.visible(t) {
			own[paramKey(t.sym.Recv, t.sym.Name)] = true
			for _, bd := range x.fnBounds(t) {
				walk(bd)
			}
		}
		walk(t.elem)
		for _, m := range t.mems {
			walk(m.t)
		}
	}
	for _, p := range params {
		walk(p)
	}
	walk(res)
	g := &callGen{b: newBinding(own)}
	for k, t := range pre {
		g.b.set[k] = t
	}
	return g
}

// visible reports a type parameter the body names (its own, or Self).
func (x *bx) visible(t *rt) bool {
	for _, ps := range x.tc.params {
		if owner, ok := ps[t.sym.Name]; ok && owner == t.sym.Recv {
			return true
		}
	}
	return x.tc.self != nil && t.sym.Name == "Self"
}

// want is the type an argument for parameter p takes: p with what is bound; for a parameter whose type is a
// callee's parameter with a closure-trait bound, that bound's signature.
func (x *bx) want(g *callGen, p *rt) *rt {
	if p != nil && p.kind == model.TypeParam {
		if _, bound := g.b.set[paramKey(p.sym.Recv, p.sym.Name)]; !bound {
			if fs := x.fnBounds(p); len(fs) == 1 {
				return x.visibleParams(g.b.subst(fs[0]))
			}
		}
	}
	return x.visibleParams(g.b.subst(p))
}

// bindArg binds what the argument's type at says of parameter p (and of a closure-trait bound's signature).
func (x *bx) bindArg(g *callGen, p, at *rt) {
	if !complete(at) && (at == nil || at.kind != model.TypeFunc) {
		return
	}
	try := func(p *rt) {
		nb := newBinding(g.b.vars)
		for k, t := range g.b.set {
			nb.set[k] = t
		}
		if nb.unify(p, at) && !nb.unknown {
			for k, t := range nb.set {
				if complete(t) {
					g.b.set[k] = t
				}
			}
		}
	}
	if p != nil && p.kind == model.TypeParam && at.kind == model.TypeFunc {
		if fs := x.fnBounds(p); len(fs) > 0 {
			for _, f := range fs {
				try(funcTail(f, at))
			}
			return
		}
		// a parameter with no closure-trait bound takes the function value's own type (Box::new(f): Box<F>)
	}
	if complete(at) {
		try(p)
	}
}

// funcTail is a bound's signature with only the members the closure's type states (a closure whose result is not
// known binds its parameters only).
func funcTail(sig, closure *rt) *rt {
	_, res := funcParts(closure)
	if complete(res) {
		return sig
	}
	c := *sig
	c.mems = nil
	for _, m := range sig.mems {
		if m.kind != model.MemberResult {
			c.mems = append(c.mems, m)
		}
	}
	return &c
}

// callResult is the call's result type: the declared result with what the call bound, the rest unknown.
func (x *bx) callResult(g *callGen, res *rt) *rt {
	return x.visibleParams(g.b.subst(res))
}

// argValsGen translates a generic call's arguments against the declared parameters, binding as it goes.
func (x *bx) argValsGen(as []treesitter.Node, params []*rt, g *callGen) []model.ValIx {
	out := make([]model.ValIx, 0, len(as))
	for i, a := range as {
		var p *rt
		if i < len(params) {
			p = params[i]
		}
		w := x.want(g, p)
		x.expectAt(a, w)
		v := x.unitOperand(a, x.exprWant(a, w)) // a unit argument keeps its position
		if x.diverged() {
			return out // the call never happens (its caller sees control gone)
		}
		x.bindArg(g, p, x.typeOf(v))
		out = append(out, v)
	}
	return out
}

// fnBounds are the closure-trait bounds (Fn, FnMut, FnOnce) of a type parameter, as function types.
func (x *bx) fnBounds(t *rt) []*rt {
	pe := x.envOf(t.sym.Pkg)
	if pe == nil {
		return nil
	}
	var out []*rt
	for _, bd := range pe.bounds[paramKey(t.sym.Recv, t.sym.Name)] {
		if f := x.fnSigOf(bd); f != nil {
			out = append(out, f)
		}
	}
	return out
}

// fnSigOf is the signature a closure-trait bound or an `impl Fn…` type states (nil for any other type).
func (x *bx) fnSigOf(t *rt) *rt {
	if t == nil {
		return nil
	}
	if t.kind == model.TypeInterface {
		for _, m := range t.mems {
			if f := x.fnSigOf(m.t); f != nil {
				return f
			}
		}
		return nil
	}
	if (t.kind == model.TypeNamed || t.kind == model.TypeInstance) &&
		(x.isItem(t.sym, "ops::Fn") || x.isItem(t.sym, "ops::FnMut") || x.isItem(t.sym, "ops::FnOnce")) {
		for _, a := range t.args() {
			if a.kind == model.TypeFunc {
				return a
			}
		}
	}
	return nil
}

// expected is the signature a closure is expected to have: a function type, or a closure-trait bound's (nil for
// none).
func (x *bx) expected(want *rt) *rt {
	if want != nil && want.kind == model.TypeFunc {
		return want
	}
	return x.fnSigOf(want)
}

// exactExpect is the type the expression n must have exactly (an exact expectation no coercion reaches), nil when
// none is recorded.
func (x *bx) exactExpect(n treesitter.Node) *rt {
	if x.inf == nil {
		return nil
	}
	if t, ok := x.inf.expect[span{n.Start(), n.End()}]; ok && exactTarget(t) {
		return t
	}
	return nil
}

// argVals translates arguments, each taking its parameter's type.
func (x *bx) argVals(as []treesitter.Node, params []*rt) []model.ValIx {
	out := make([]model.ValIx, 0, len(as))
	for i, a := range as {
		var w *rt
		if i < len(params) {
			w = params[i]
		}
		x.expectAt(a, w)
		v := x.unitOperand(a, x.exprWant(a, w)) // a unit argument keeps its position
		if x.diverged() {
			return out // the call never happens (its caller sees control gone)
		}
		out = append(out, v)
	}
	return out
}
