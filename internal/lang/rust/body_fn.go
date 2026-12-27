package rust

import (
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// translate builds the task's body: a function's parameters and block (its value returned), or the file's
// initialisers (each const's or static's value stored to it, each discriminant evaluated).
func (x *bx) translate() (*model.Body, error) {
	tk := x.tasks[x.task]
	if n, ok := x.node(tk.start, tk.end); ok && tk.kind != taskInit {
		defer x.enclosingBlocks(n, x.tasks)() // a callable declared in a body names the items of the blocks around it
	}
	x.itemScope, x.itemsAt = taskScope(x.tasks, x.task), nil
	if n, ok := x.node(tk.start, tk.end); ok {
		if tk.kind != taskInit {
			x.itemsAt = x.fe.items[x.task]
		}
		x.openScope(n)
	} else {
		x.openScope(treesitter.Node{})
	}
	x.start(x.b.Block())
	switch tk.kind {
	case taskInit:
		for _, in := range tk.inits {
			n, ok := x.node(in.start, in.end)
			if !ok {
				return nil, errNoNode(in.start)
			}
			x.tc, x.blocks = in.tc, in.blocks
			x.constant++
			v := x.exprWant(n, in.t)
			x.constant--
			if in.sym != nil && v != model.NoOp {
				x.b.Ops().GlobalWrite(x.stmt(n, syn), x.semantics(in.t), x.b.Sym(*in.sym), v)
			}
		}
		x.b.Ops().Return(model.Site{}, syn)
	default:
		n, ok := x.node(tk.start, tk.end)
		if !ok {
			return nil, errNoNode(tk.start)
		}
		x.result = tk.result
		x.params(n)
		body, ok := x.child(n, "body")
		if !ok {
			return nil, errNoNode(tk.start)
		}
		if i := x.lastExpr(body, false); i >= 0 {
			if c, ok := body.NamedChild(i); ok {
				if x.w.kind(c) == "expression_statement" {
					c, _ = c.NamedChild(0)
				}
				x.expectAt(c, x.result) // the tail is the returned value
			}
		}
		x.ret(body, x.blockValue(body, x.result))
	}
	x.closeScope()
	if x.err == nil {
		x.err = x.missing
	}
	if x.err != nil {
		return nil, x.err
	}
	x.addTries()
	return x.finished()
}

// finished is the body x wrote, a function's or a closure's, the ops that an expansion's own tokens produced marked.
func (x *bx) finished() (*model.Body, error) {
	body, err := x.b.Finish()
	if err != nil {
		return nil, err
	}
	for i, s := range body.Ops.Site {
		if x.expSites[s] {
			body.Ops.Flags[i] |= model.OpExpanded
		}
	}
	return body, nil
}

// ret returns v (none for a unit result) at the end of a body, when control reaches it.
func (x *bx) ret(at treesitter.Node, v model.ValIx) {
	if !x.b.Live() {
		return
	}
	x.dropsFrom(0, at)
	if v == model.NoOp || x.result != nil && x.result.kind == model.TypeTuple && len(x.result.mems) == 0 {
		x.b.Ops().Return(x.site(at), syn)
		return
	}
	x.b.Ops().Return(x.site(at), syn, v)
}

// params defines a callable's parameters: each a Param op defining its slot (the receiver's role Receiver); a
// parameter whose pattern is no name is a temporary its pattern destructures.
func (x *bx) params(n treesitter.Node) {
	next := 0 // the position of the next parameter after the receiver: a call's arguments bind them from 0 (link)
	for _, p := range x.typer.params(n, x.tc) {
		role, name := model.LocalParam, p.name
		pos := next
		if p.sub == model.ParamReceiver {
			role, pos = model.LocalReceiver, 0
		} else {
			next++
		}
		var l local
		if name == "" {
			l = x.temp(p.t, p.at)
		} else {
			l = x.bind(name, p.t, role, p.at)
		}
		v := x.b.Ops().Param(x.head(p.at, p.t), p.sub, l.ix, uint32(pos))
		x.typedV(v, p.t)
		if name == "" && p.hasPat {
			x.irrefutable(p.pat, x.typedV(x.b.Ops().Use(x.head(p.pat, p.t), l.ix), p.t))
		}
	}
}

// closure translates a closure or async block inside its parent: its own body (parameters, body, return), whose
// uses of the parent's variables capture them; the parent's op is a Closure naming the closure's callable with the
// captured slots in capture order.
func (x *bx) closure(n treesitter.Node, want *rt) model.ValIx {
	k := -1
	for i, tk := range x.tasks {
		if tk.kind == taskClosure && tk.start == n.Start() && tk.end == n.End() {
			k = i
		}
	}
	if k < 0 {
		if orig, ok := x.node(n.Start(), n.End()); !ok || x.w.kind(orig) != x.w.kind(n) {
			// a closure in a macro's arguments: the declarations did not see it (they do not parse token trees)
			return x.opaque(n, model.ReasonNotBuilt, x.rowOfNode(n))
		}
		x.fail("closure at %d was not declared", n.Start())
		return model.NoOp
	}
	c := newBx(x.typer, x.e, x.tasks, k, x.nodes, x.fc.fe)
	c.parent, c.bodies, c.tc, c.move, c.self, c.fc, c.us = x, x.bodies, x.tc, x.hasToken(n, "move"), n, x.fc, x.us
	c.droppable = map[model.LocalIx]*dropLocal{}
	c.inf = x.inf
	defer func(s string, at map[uint32]string) { x.itemScope, x.itemsAt = s, at }(x.itemScope, x.itemsAt)
	// the items of the closure's blocks are the closure's (closuresAt declared them so)
	c.itemScope, c.itemsAt = taskScope(x.tasks, k), x.fe.items[k]
	c.openScope(n)
	c.start(c.b.Block())
	var body treesitter.Node
	var ft *rt // a closure's function type: its parameters' types and its body's (an async block's value is a future)
	if x.w.kind(n) == "async_block" {
		body = n // the grammar gives an async block's block no field: it is the block child
		for i := range n.NamedChildCount() {
			if ch, ok := n.NamedChild(i); ok && x.w.kind(ch) == "block" {
				body = ch
			}
		}
		c.ret(body, c.blockValue(body, nil))
	} else {
		ft = &rt{kind: model.TypeFunc}
		for _, t := range c.closureParams(n, x.expected(want)) {
			ft.mems = append(ft.mems, rmem{kind: model.MemberParam, t: t})
		}
		body, _ = x.child(n, "body")
		declared := x.fieldType(n, "return_type", x.tc)
		v := c.exprWant(body, declared)
		switch res := declared; {
		case res != nil:
			ft.mems = append(ft.mems, rmem{kind: model.MemberResult, t: res})
		case v != model.NoOp:
			if res = c.typeOf(v); res == nil {
				res = unresolvedT()
			}
			ft.mems = append(ft.mems, rmem{kind: model.MemberResult, t: res})
		}
		c.ret(body, v)
	}
	c.closeScope()
	if c.err == nil {
		c.err = c.missing
	}
	if c.err == nil {
		c.addTries()
	}
	if c.err != nil {
		x.fail("%s: %w", x.tasks[k].name, c.err)
		return model.NoOp
	}
	b, err := c.finished()
	if err != nil {
		x.fail("%s: %w", x.tasks[k].name, err)
		return model.NoOp
	}
	x.bodies[k] = b
	caps := make([]model.LocalIx, len(c.capt))
	for i, cp := range c.capt {
		caps[i] = cp.outer
	}
	return x.typedV(x.b.Ops().Closure(x.headP(n, ft, syn), x.b.Sym(x.tasks[k].sym), caps...), ft)
}

// closureParams defines a closure's parameters: a name, or a pattern destructuring the argument; a parameter with
// no type annotation takes the type of the signature the closure is expected to have (the Fn bound of the
// parameter it is passed to, R16) when that is established, else it has none: MissingType.
func (x *bx) closureParams(n treesitter.Node, sig *rt) []*rt {
	expected, _ := funcParts(sig)
	ps, ok := x.child(n, "parameters")
	if !ok {
		return nil
	}
	var types []*rt
	pos := 0
	for i := range ps.NamedChildCount() {
		c, ok := ps.NamedChild(i)
		if !ok || c.IsError() {
			continue
		}
		pat, t := c, (*rt)(nil)
		if x.w.kind(c) == "parameter" {
			pat, _ = x.child(c, "pattern")
			t = x.fieldType(c, "type", x.tc)
		}
		if t == nil && pos < len(expected) && complete(expected[pos]) {
			t = expected[pos]
		}
		h := x.head(c, t)
		if t == nil {
			h.Prov = open(model.ReasonMissingType)
		}
		var l local
		if x.w.kind(pat) == "identifier" {
			l = x.bind(x.w.text(pat), t, model.LocalParam, pat)
		} else {
			l = x.temp(t, c)
		}
		v := x.typedV(x.b.Ops().Param(h, model.ParamPositional, l.ix, uint32(pos)), t)
		if x.w.kind(pat) != "identifier" {
			x.irrefutable(pat, v)
		}
		if t == nil {
			t = unresolvedT() // an unannotated parameter: its type is the call site's to infer
		}
		types = append(types, t)
		pos++
	}
	return types
}

// captureOf is the closure's cell for a variable of its parent, captured on first use: by value in a move closure,
// else by reference (the Reference's capture modes, whole variables: Rust 2021's disjoint field captures are
// stored as the variable's).
func (x *bx) captureOf(name string, outer local) local {
	for _, cp := range x.capt {
		if cp.name == name {
			return cp.inner
		}
	}
	mode := model.CaptureByReference
	if x.move {
		mode = model.CaptureByValue
	}
	in := local{ix: x.b.Local(nil, name, x.tyOf(outer.t), model.LocalCapture, model.Site{}), t: outer.t}
	x.b.Ops().CaptureIn(model.OpHead{Site: x.site(x.self), Prov: syn, Type: x.tyOf(outer.t)}, mode, in.ix, uint32(len(x.capt)))
	x.parent.b.Mark(outer.ix, model.LocalCaptured)
	if x.move {
		x.parent.moveOut(outer) // a move closure takes the value: the enclosing body no longer drops it
	}
	x.capt = append(x.capt, capture{name: name, outer: outer.ix, inner: in, mode: mode})
	if x.inf != nil {
		if v := x.inf.vars[localKey{x.parent.b, outer.ix}]; v != nil {
			x.inf.vars[localKey{x.b, in.ix}] = v // a closure's use of the binding is the binding's
		}
	}
	return in
}

// markWritten marks a captured variable the closure writes.
func (x *bx) markWritten(l local) {
	for _, cp := range x.capt {
		if cp.inner.ix == l.ix && x.parent != nil {
			x.parent.b.Mark(cp.outer, model.LocalCapturedWritten)
		}
	}
}

// errNoNode is a task whose syntax is not found again.
func errNoNode(at uint32) error { return &noNodeError{at: at} }

type noNodeError struct{ at uint32 }

func (e *noNodeError) Error() string { return "no syntax at offset " + strconv.Itoa(int(e.at)) }
