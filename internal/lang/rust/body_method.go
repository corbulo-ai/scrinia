package rust

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// recvCur is the receiver while the lookup's steps are applied: a place (read or addressed as the probe needs) or
// a value.
type recvCur struct {
	pl      place
	isPlace bool
	v       model.ValIx
	at      treesitter.Node
	shared  bool // borrowed & where its address is taken (place.shared)
}

// value is the receiver's value (a place read).
func (x *bx) value(c recvCur) model.ValIx {
	if c.isPlace {
		return x.read(c.pl)
	}
	return c.v
}

// address is the receiver's address: a place's (a deref place's pointer: a reborrow), else a temporary's.
func (x *bx) address(c recvCur) model.ValIx {
	if c.isPlace {
		c.pl.shared = c.shared
		return x.addrOf(c.pl)
	}
	return x.borrow(c.at, c.v, c.shared)
}

// methodCall is recv.m(args): the method lookup finds the callee (methods of the crate's and std's types Exact, a
// trait's method on a dyn or generic receiver Typed — link dispatches it over the trait's impls), the receiver is
// passed as the probe reached it (deref steps applied, a Deref impl's deref called implicitly, then
// by value or borrowed), the arguments take the callee's parameter types and the result its declared type with
// Self and the impl's parameters bound. A receiver of unknown type, or a type without the method, is Open.
func (x *bx) methodCall(n, f treesitter.Node, as []treesitter.Node) model.ValIx {
	m := x.must(f, "field")
	return x.invoke(n, m, x.must(f, "value"), strings.TrimSpace(x.w.text(m)), func(params []*rt, g *callGen) []model.ValIx {
		if g == nil {
			return x.argVals(as, params)
		}
		return x.argValsGen(as, params, g)
	})
}

// invoke calls method name on the receiver expression base (the callee anchored at m, the call at n); args
// translates the arguments given the callee's parameter types (nil when unknown).
func (x *bx) invoke(n, m, base treesitter.Node, name string, args func([]*rt, *callGen) []model.ValIx) model.ValIx {
	cur := recvCur{at: base}
	var t *rt
	if pl, ok := x.operandPlace(base); ok {
		cur.pl, cur.isPlace, t = pl, true, pl.t
	} else {
		cur.v = x.expr(base)
		t = x.typeOf(cur.v)
	}
	if x.diverged() {
		return model.NoOp
	}
	h, found := x.lookup(t, name)
	if !found {
		return x.unknownMethod(n, m, name, t, x.value(cur), args)
	}
	for _, st := range h.steps {
		cur = x.applyStep(cur, st)
	}
	var rv model.ValIx
	if h.autoref == 0 {
		if cur.isPlace && cur.pl.kind == "local" {
			x.moveOut(cur.pl.l) // a method taking self by value moves the receiver
		}
		rv = x.value(cur)
	} else {
		cur.shared = h.autoref == 1
		rv = x.address(cur)
	}
	g := x.newCallGen(h.sig.params, h.sig.result, h.bind) // the method's own parameters: bound by the arguments
	ft := sigType(h.sig)
	callee := x.b.Ops().FuncRef(x.headP(m, ft, h.prov), model.FuncRefMethod, x.b.Sym(h.sym), rv)
	vals := args(h.sig.params, g)
	if x.diverged() {
		return model.NoOp
	}
	if w := x.exactExpect(n); w != nil {
		x.bindArg(g, h.sig.result, w) // the expected result binds what only the result names (`let s: String = x.into()`)
	}
	res := x.callResult(g, h.sig.result)
	if cur.isPlace && cur.pl.kind == "local" && len(vals) == len(h.sig.params) {
		ats := make([]*rt, len(vals))
		for i, v := range vals {
			ats[i] = x.typeOf(v)
		}
		x.solveReceiver(cur.pl.l, h, ats) // R16: typed arguments fix the receiver's unknown parameters
	}
	hd := x.headP(n, res, h.prov)
	if h.prov.Compl == model.CompletenessExact {
		hd = x.head(n, res)
	}
	x.libraryOverflow(&hd, h.sym, t, res)
	return x.neverReturns(n, hd, x.typedV(x.b.Ops().Call(hd, model.CallPlain, callee, rv, vals...), res))
}

// applyStep takes the receiver one auto-deref step: through a reference or Box (the place it points to), or
// through a Deref impl (its deref called implicitly with the receiver's address; the place its result points to).
func (x *bx) applyStep(c recvCur, st step) recvCur {
	switch st.kind {
	case stepRef, stepBox:
		ptr := x.value(c)
		return recvCur{pl: place{kind: "deref", base: ptr, t: st.to, at: c.at, prov: typed}, isPlace: true, at: c.at}
	case stepDeref:
		p := typed
		if st.std {
			p = open(model.ReasonMissingDependency)
		}
		return x.derefCall(c, translate.SymSpec{Kind: model.SymMethod, Pkg: st.pkg, Recv: st.recv, Name: "deref"}, st.to, p)
	case stepUnsize:
		if c.isPlace {
			c.pl.t = st.to
		}
	}
	return c
}

// derefCall is an overloaded dereference of the receiver c: the impl's method sym (Deref::deref, DerefMut::deref_mut)
// called implicitly with c's address, and the place its result points to, of type to.
func (x *bx) derefCall(c recvCur, sym translate.SymSpec, to *rt, p model.Provenance) recvCur {
	c.shared = sym.Name != "deref_mut"
	addr := x.address(c)
	pt := ptrT(to)
	pt.mut, pt.shared = !c.shared, c.shared
	callee := x.b.Ops().FuncRef(x.headP(c.at, nil, p), model.FuncRefMethod, x.b.Sym(sym), addr)
	ch := x.headP(c.at, pt, p)
	ch.Flags = model.OpImplicit
	ret := x.typedV(x.b.Ops().Call(ch, model.CallPlain, callee, addr), pt)
	return recvCur{pl: place{kind: "deref", base: ret, t: to, at: c.at, prov: p}, isPlace: true, at: c.at}
}

// unknownMethod is a call whose method the lookup does not find: on a type of another crate (std's) named by the
// type and method, Open MissingDependency; on a type of the crate (a method a derive or another crate's trait
// impl gives it), Open NotBuilt; on a value of unknown type, Open MissingType.
func (x *bx) unknownMethod(n, m treesitter.Node, name string, t *rt, rv model.ValIx, args func([]*rt, *callGen) []model.ValIx) model.ValIx {
	sym := translate.SymSpec{Kind: model.SymUnknown, Pkg: x.unitID, Name: name}
	p := open(model.ReasonMissingType)
	if t != nil && t.kind != model.TypeUnresolved {
		p = open(model.ReasonNotBuilt)
		for _, c := range x.candidates(t) {
			if c.t == nil || x.ownMethods(c.t) {
				continue
			}
			if pkg, head, ok := headOf(c.t); ok {
				sym, p = translate.SymSpec{Kind: model.SymMethod, Pkg: pkg, Recv: head, Name: name}, open(model.ReasonMissingDependency)
			}
			break
		}
	}
	callee := x.b.Ops().FuncRef(x.headP(m, nil, p), model.FuncRefMethod, x.b.Sym(sym), rv)
	vals := args(nil, nil)
	return x.b.Ops().Call(x.headP(n, nil, p), model.CallPlain, callee, rv, vals...)
}
