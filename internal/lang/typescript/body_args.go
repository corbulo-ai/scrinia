package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// callArgs are a call's argument values in order, and the positions of the spread ones (callArgRows).
type callArgs struct {
	vals    []model.ValIx
	spreads []uint32
}

// callArgs evaluates an arguments list left to right; a spread argument is spreadArg's.
func (f *fn) callArgs(n nid) callArgs {
	s := f.s
	var out callArgs
	list := s.children(n)
	for _, a := range list {
		if s.k(a) == "spread_element" {
			out.spreads = append(out.spreads, uint32(len(out.vals)))
			out.vals = append(out.vals, f.spreadArg(a))
			continue
		}
		out.vals = append(out.vals, f.expr(a))
	}
	return out
}

// taggedArgs are a tagged template's arguments (ECMA-262 GetTemplateObject): the array of its cooked strings,
// then its substitutions in order.
func (f *fn) taggedArgs(n nid) callArgs {
	f.kindRow(n)
	strs, subs := f.templateParts(n)
	arr := f.typed(f.b.Ops().ConstructCollection(f.head(n, f.sliceOf(f.str()), syntaxExact), model.CollectionSliceLiteral,
		model.NoOp, model.NoOp), f.sliceOf(f.str()))
	for i, str := range strs {
		v := f.strLit(n, str)
		idx := f.numLit(n, float64(i))
		f.b.Ops().ElemWrite(f.stmtHead(n, syntaxExact), model.StoreIndex, arr, idx, v)
	}
	out := callArgs{vals: []model.ValIx{arr}}
	for _, e := range subs {
		v := f.expr(e)
		f.keep(e, v)
		out.vals = append(out.vals, v)
	}
	return out
}

// guard is a type predicate or assertion of a callable of the file: the parameter it guards (-1: the receiver)
// and the type it proves (NoType: truthiness).
type guard struct {
	param  int
	typ    model.TypeIx
	assert bool
}

// guardOf is callable d's guard, when its result is a TypeGuard or Assertion row.
func (f *fn) guardOf(d int) (guard, bool) {
	m := f.m
	for j := d + 1; j < len(m.decls) && m.decls[j].parent == d; j++ {
		r := &m.decls[j]
		if r.kind != model.DeclResult || (r.sub != uint8(model.ResultTypeGuard) && r.sub != uint8(model.ResultAssertion)) {
			continue
		}
		g := guard{param: -1, typ: model.NoType, assert: r.sub == uint8(model.ResultAssertion)}
		if r.typ == tyNode {
			g.typ = f.w.declType(j)
		}
		if r.name != "this" {
			g.param = -2
			for k := d + 1; k < len(m.decls) && m.decls[k].parent == d; k++ {
				if p := &m.decls[k]; p.kind == model.DeclParam && p.sub != uint8(model.ParamReceiver) && p.name == r.name {
					g.param = int(p.order)
				}
			}
		}
		return g, g.param != -2
	}
	return guard{}, false
}

// refine refines the value a guard holds of (an argument, or the receiver) to its proven type: a refinement
// resting on a type TypeScript does not check in the guard's body (AssertRefine, Typed, Open).
func (f *fn) refine(n nid, g guard, recv model.ValIx, args []model.ValIx) {
	if g.typ == model.NoType {
		return
	}
	v := recv
	if g.param >= 0 {
		if g.param >= len(args) {
			return
		}
		v = args[g.param]
	}
	if v == model.NoOp {
		return
	}
	f.typed(f.b.Ops().TypeAssert(f.head(n, g.typ, typedOpen), model.AssertRefine, v, g.typ), g.typ)
}

// assertion refines after the call of an assertion function (it returns only when its argument holds the type).
func (f *fn) assertion(n nid, c callee, args []model.ValIx) {
	if g, ok := f.calleeGuard(c); ok && g.assert {
		f.refine(n, g, c.recv, args)
	}
}

// calleeGuard is the guard of a call's callee: a callable of the module (its result rows), or one declared in
// another module or a stub (the declaration's result row: an imported guard).
func (f *fn) calleeGuard(c callee) (guard, bool) {
	if c.decl >= 0 {
		return f.guardOf(c.decl)
	}
	if len(c.fds) == 0 {
		return guard{}, false
	}
	return f.foreignGuard(c.fds[0])
}

// foreignGuard is declaration l's guard, when its result is a TypeGuard or Assertion row of its fragment.
func (f *fn) foreignGuard(l tloc) (guard, bool) {
	d := &l.fr.f.Decls
	kids := l.fr.children(model.DeclIx(l.row))
	for _, j := range kids {
		if d.Kind[j] != model.DeclResult || (d.Sub[j] != uint8(model.ResultTypeGuard) && d.Sub[j] != uint8(model.ResultAssertion)) {
			continue
		}
		g := guard{param: -1, typ: model.NoType, assert: d.Sub[j] == uint8(model.ResultAssertion)}
		if d.Type[j] != model.NoType {
			g.typ = f.ftype(l.fr, d.Type[j], nil)
		}
		if name := l.fr.str(d.Name[j]); name != "this" {
			g.param = -2
			for _, k := range kids {
				if d.Kind[k] == model.DeclParam && d.Sub[k] != uint8(model.ParamReceiver) && l.fr.str(d.Name[k]) == name {
					g.param = int(d.Order[k])
				}
			}
		}
		return g, g.param != -2
	}
	return guard{}, false
}

// condition evaluates a branch's test; when the test is a type guard's call (or its negation), the returned
// functions emit the refinement at the start of the branch where the guard holds.
func (f *fn) condition(n nid) (cond model.ValIx, onTrue, onFalse func()) {
	s := f.s
	none := func() {}
	inner := s.unwrapParens(n)
	if s.k(n) == "parenthesized_expression" {
		f.kindRow(n)
	}
	negated := false
	if s.k(inner) == "unary_expression" && f.opText(inner) == "!" {
		negated, inner = true, s.unwrapParens(s.child(inner, "argument"))
	}
	if s.k(inner) != "call_expression" {
		return f.expr(n), none, none
	}
	if negated {
		f.kindRow(s.unwrapParens(n))
	}
	v := f.call(inner)
	g, recv, args, ok := f.lastGuard(inner)
	if negated {
		v = f.operator(n, model.OperatorNot, f.truth(inner, v), model.NoOp)
	}
	if !ok || g.assert {
		return v, none, none
	}
	refine := func() { f.refine(inner, g, recv, args) }
	if negated {
		return v, none, refine
	}
	return v, refine, none
}

// lastCall is a call as translated: its node, callee and argument values.
type lastCall struct {
	n    nid
	c    callee
	args []model.ValIx
}

// lastGuard is the guard of call n when it was the call translated last and its callee is a guard (of the file,
// or imported).
func (f *fn) lastGuard(n nid) (g guard, recv model.ValIx, args []model.ValIx, ok bool) {
	lc := f.lastC
	if lc.n != n {
		return guard{}, model.NoOp, nil, false
	}
	g, ok = f.calleeGuard(lc.c)
	return g, lc.c.recv, lc.args, ok
}
