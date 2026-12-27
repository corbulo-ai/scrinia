package solidity

import (
	"fmt"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// tCont is a continuation's type: a function of no parameters and no results (the callable's parameters and
// result cells are its captures).
var tCont = &st{k: kFunc}

// finish records a translated body: counted, stored by task, its unchecked values reported.
func (x *bx) finish(b *model.Body, err error) error {
	if err != nil {
		return err
	}
	x.file.stats.CountBody(b)
	x.count(x.file.stats)
	if uncheckedProbe != nil {
		uncheckedProbe(x.tk.name, b, x.unchecked)
	}
	x.file.bodies[x.ix] = b
	return nil
}

// thisLocal is the receiver: the body's own, or captured from the callable a continuation belongs to.
func (x *bx) thisLocal() (local, bool) {
	if x.this != nil {
		return *x.this, true
	}
	if x.parent == nil {
		return local{}, false
	}
	return x.lookupLocal("this")
}

// captureOf is the continuation's cell for a variable of its parent, captured on first use, by reference (a
// continuation runs the callable's own code: its writes are the callable's).
func (x *bx) captureOf(name string, outer local) local {
	for _, c := range x.capt {
		if c.name == name {
			return c.inner
		}
	}
	self, _ := x.node(x.tk.start, x.tk.end)
	in := local{ix: x.b.Local(nil, displayName(name), x.p.intern(outer.t, x.b), model.LocalCapture, model.Site{}), t: outer.t}
	x.b.Ops().CaptureIn(model.OpHead{Site: x.site(self), Prov: syn, Type: x.p.intern(outer.t, x.b)}, model.CaptureByReference, in.ix,
		uint32(len(x.capt)))
	x.parent.b.Mark(outer.ix, model.LocalCaptured)
	x.capt = append(x.capt, capture{name: name, outer: outer.ix, inner: in})
	return in
}

// displayName is a variable's name in the locals table: a result cell's scope key (#r<i>) names no variable.
func displayName(key string) string {
	if strings.HasPrefix(key, "#") {
		return ""
	}
	return key
}

// markWritten marks a captured variable a continuation writes, in every body up to the one declaring it.
func (x *bx) markWritten(l local) {
	for _, c := range x.capt {
		if c.inner.ix == l.ix && x.parent != nil {
			x.parent.b.Mark(c.outer, model.LocalCapturedWritten)
			x.parent.markWritten(local{ix: c.outer})
		}
	}
}

// rootTask is the modified callable's task index (the callable itself, or the one a continuation belongs to).
func (x *bx) rootTask() int {
	if x.tk.kind == taskChain {
		return x.tk.parent
	}
	return x.ix
}

// modifiers are the modified callable's modifier invocations, in written order.
func (x *bx) modifiers() []treesitter.Node {
	t := x.file.tasks[x.rootTask()]
	n, ok := x.node(t.start, t.end)
	if !ok {
		x.fail("no syntax at offset %d", t.start)
		return nil
	}
	mods, _ := x.p.invocations(x.w, x.f, t.contract, n)
	return mods
}

// cutLast is a dotted name's part before its last name, and the last; named false for a name alone.
func cutLast(name string) (base, last string, named bool) {
	i := strings.LastIndexByte(name, '.')
	return name[:max(i, 0)], name[i+1:], i > 0
}

// runModifier evaluates modifier k's arguments (0-based, where solc evaluates them: when the modifier is entered,
// after the previous modifier's code before its `_`) and calls it on this with continuation k+1.
func (x *bx) runModifier(k int) {
	mods := x.modifiers()
	if k >= len(mods) {
		x.fail("modifier %d of %d", k, len(mods))
		return
	}
	inv := mods[k]
	x.roots = append(x.roots, inv)
	name := x.w.invocationName(inv)
	var fns []fnRef
	why := model.ReasonInvalid
	// B.m names the modifier m of base B (Solidity documentation, "Function Modifiers": without virtual lookup): the
	// one B has, whatever replaces it in the instance
	base, short, named := cutLast(name)
	in := ckey{x.f, x.tk.contract}
	if named {
		t, miss := x.p.lookupType(x.f, x.tk.contract, base)
		if why = miss; miss == model.ReasonInvalid {
			in, name = ckey{t.file, t.name}, short
		}
	}
	if x.tk.contract != "" && why == model.ReasonInvalid {
		lin := x.p.linearize(in)
		why = lin.why
		for _, c := range lin.declaring(in) {
			cf := x.p.contractOf(c)
			if cf == nil {
				continue
			}
			for _, f := range x.p.funcsOf(c.file, c.name, name) {
				if f.Kind == fnModifier {
					fns = append(fns, fnRef{owner: c, kind: cf.Kind, f: f})
				}
			}
		}
	}
	if named && len(fns) > 0 && fns[0].owner == in {
		why = model.ReasonInvalid // B declares it: a base of B that is not known does not matter
	}
	args := x.callArgs(inv)
	if len(fns) == 0 {
		if why == model.ReasonInvalid {
			why = model.ReasonTypeCheckError // no modifier of the name: solc refuses the callable
		}
		sym := x.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Name: name})
		x.b.Unresolved(model.UnresolvedCallee, name, why, x.site(inv), sym, model.NoOp)
		var vals []model.ValIx
		for _, a := range args {
			vals = append(vals, x.expr(a.n))
		}
		vals = append(vals, x.continuation(k+1))
		x.typedV(x.b.OpaqueCall(translate.OpaqueSpec{Row: translate.Row{No: rModifierInvocation}, Kind: model.OpaqueCall,
			Reason: why, Open: model.LayerValue | model.LayerCall | model.LayerControl, Site: x.site(inv), Sym: sym,
			Type: x.p.intern(tVoid, x.b)}, open(why), model.CallPlain, model.NoOp, vals...), tVoid)
		return
	}
	m := fns[0] // the most derived: what runs unless it is virtual and overridden below
	ps := make([]*st, 0, len(m.f.Params))
	for _, p := range m.f.Params {
		ps = append(ps, x.p.stText(p.Type, m.owner.file, m.owner.name, p.Loc))
	}
	vals := make([]model.ValIx, 0, len(args)+1)
	for i, a := range args {
		var w *st
		if i < len(ps) {
			w = ps[i]
		}
		vals = append(vals, x.exprWant(a.n, w))
	}
	cont := x.continuation(k + 1)
	vals = append(vals, cont)
	// a virtual modifier is named Resolved like a virtual function: link dispatches it over the instances'
	// linearisations (a nominal contract's node)
	prov := resolved
	if why != model.ReasonInvalid {
		prov = open(why)
		x.pendingNode(inv, rDispatchedCall)
	}
	sym := translate.SymSpec{Kind: model.SymMethod, Pkg: x.p.pkg(m.owner.file), Recv: m.owner.name, Name: name, Ord: x.p.funcOrd(m),
		Overload: overloadKey(m.f)}
	if named {
		sym.Flags |= model.SymStatic
	}
	form, tv := model.FuncRefMethod, model.NoOp
	if m.kind == declLibrary {
		// a library's modifier, invoked by a function of the library: no instance (a library has no state and its
		// callables no receiver), the library's callable by name, as a library function is
		sym.Kind, form = model.SymFunction, model.FuncRefFunction
	} else {
		this, ok := x.thisLocal()
		if !ok {
			x.fail("line %d: modifier %s outside a contract's member", x.w.line(inv.Start()), name)
			return
		}
		tv = x.typedV(x.b.Ops().Use(x.head(inv, this.t), this.ix), this.t)
	}
	ft := &st{k: kFunc, mems: append(append([]*st{}, ps...), tCont)}
	fr := x.b.Ops().FuncRef(model.OpHead{Site: x.site(inv), Prov: prov, Type: x.p.intern(ft, x.b)}, form, x.b.Sym(sym), model.NoOp)
	h := x.head(inv, tVoid)
	h.Prov = prov
	x.typedV(x.b.Ops().Call(h, model.CallPlain, fr, tv, vals...), tVoid)
}

// rModifierInvocation is the modifier invocation row (rows_units.go).
const rModifierInvocation uint16 = 44

// continuation translates continuation k of the modified callable (a closure of the body creating it: the next
// modifier's call, or the body proper) and is the Closure value of it, capturing what it uses.
func (x *bx) continuation(k int) model.ValIx {
	root := x.rootTask()
	ci := -1
	for i, t := range x.file.tasks {
		if t.kind == taskChain && t.parent == root && t.step == k {
			ci = i
		}
	}
	if ci < 0 {
		x.fail("continuation %d of %s was not declared", k, x.file.tasks[root].name)
		return model.NoOp
	}
	tk := x.file.tasks[ci]
	c := newBx(x.p, x.f, x.w, x.fl, x.nodes, tk)
	c.file, c.ix, c.parent = x.file, ci, x
	c.result, c.resKeys = x.result, x.resKeys
	if err := c.finish(c.translateChain()); err != nil {
		x.fail("%s: %w", tk.name, err)
		return model.NoOp
	}
	caps := make([]model.LocalIx, len(c.capt))
	for i, cp := range c.capt {
		caps[i] = cp.outer
	}
	self, _ := x.node(tk.start, tk.end)
	root0 := x.file.tasks[root]
	sym := translate.SymSpec{Kind: model.SymFunction, Pkg: x.p.pkg(x.f), Recv: chainKey(root0), Ord: uint32(k)}
	return x.typedV(x.b.Ops().Closure(model.OpHead{Site: x.site(self), Prov: syn, Type: x.p.intern(tCont, x.b)}, x.b.Sym(sym), caps...), tCont)
}

// chainKey is the key receiver the continuations of a callable are declared under (its member key: decl_chain.go).
func chainKey(t bodyTask) string { return t.key }

// translateChain builds a continuation's body: the next modifier's call, or the body proper (its return writes the
// callable's result cells and leaves the continuation).
func (x *bx) translateChain() (*model.Body, error) {
	x.push()
	x.b.Start(x.b.Block())
	tk := x.tk
	if tk.step < tk.steps {
		x.runModifier(tk.step)
		x.b.Ops().Return(model.Site{}, syn)
	} else {
		n, ok := x.node(tk.fnStart, tk.fnEnd)
		if !ok {
			return nil, fmt.Errorf("no syntax at offset %d", tk.fnStart)
		}
		body, ok := n.Field(x.fl.body)
		if !ok {
			return nil, fmt.Errorf("no body at offset %d", tk.fnStart)
		}
		x.chainBody = true
		x.roots = append(x.roots, body)
		x.block(body)
		if x.b.Live() {
			x.b.Ops().Return(x.site(x.closing(body)), syn)
		}
	}
	x.pop()
	if x.err != nil {
		return nil, x.err
	}
	return x.b.Finish()
}

// chainReturn is `return …;` in the body proper of a modified callable: the values are written to the callable's
// result cells, and the continuation returns (the modifiers' code after `_` still runs: proof solidity-order-3c).
func (x *bx) chainReturn(n treesitter.Node, vals []model.ValIx) {
	for i, v := range vals {
		if i >= len(x.resKeys) || v == model.NoOp {
			continue
		}
		l, ok := x.lookupLocal(x.resKeys[i])
		if !ok {
			x.fail("line %d: no result cell %d", x.w.line(n.Start()), i)
			return
		}
		x.b.Ops().Assign(x.stmt(n, syn), semantics(l.t, x.typeOf(v), true), l.ix, v)
		x.markWritten(l)
	}
	x.b.Ops().Return(x.site(n), syn)
}

// placeholderCall is `_` in a modifier: the call of its continuation parameter (the rest of the chain). A run after
// the first (a second `_`, or one in a loop) is Open NotBuilt: its inputs are not modelled right.
func (x *bx) placeholderCall(n treesitter.Node) model.ValIx {
	l, ok := x.lookupLocal(placeholder)
	if !ok {
		x.fail("line %d: _ outside a modifier", x.w.line(n.Start()))
		return model.NoOp
	}
	u := x.typedV(x.b.Ops().Use(x.head(n, tCont), l.ix), tCont)
	x.ctxRow(n, rPlaceholder)
	h := x.head(n, tVoid)
	if x.runs > 0 || x.loops > 0 {
		// A later run of the continuation: solc starts it from the result values the modifier received (proof
		// solidity-order-3c), not from the result cells an earlier run left, which is what this form passes.
		h.Prov = open(model.ReasonNotBuilt)
	}
	x.runs++
	return x.typedV(x.b.Ops().Call(h, model.CallPlain, u, model.NoOp), tVoid)
}

// resultKey is the scope key of unnamed result i's cell.
func resultKey(i int) string { return "#r" + strconv.Itoa(i) }
