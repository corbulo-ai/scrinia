package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// tryHook protects the call of a try statement: the call op alone is in the protected block (Solidity
// documentation, "try/catch": only a failure of the external call itself is caught, not one of the expressions
// evaluating its receiver and arguments, nor one in the success block).
type tryHook struct {
	region    model.RegionIx
	protected model.BlockIx
	success   model.BlockIx
	at        [2]uint32 // the span of the try statement's call: a call evaluated in its receiver or arguments is not protected
	used      bool
}

// enterCall starts the protected block right before a call op, when a try statement is translating its call.
func (x *bx) enterCall(n treesitter.Node) {
	h := x.try
	if h == nil || h.used || h.at != [2]uint32{n.Start(), n.End()} {
		return
	}
	h.used = true
	x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, h.protected)
	x.b.Start(h.protected)
}

// leaveCall ends the protected block after the call op.
func (x *bx) leaveCall(n treesitter.Node) {
	h := x.try
	if h == nil || !h.used || h.success == model.NoBlock {
		return
	}
	x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, h.success)
	x.b.Start(h.success)
	h.success = model.NoBlock
}

// tryStmt is `try call returns (T r) { … } catch Error(string memory m) { … } catch Panic(uint c) { … } catch
// (bytes memory d) { … } catch { … }` (Solidity documentation, "try/catch"): the external call (or creation) in a
// protected region; on success the declared returns are bound to the call's results and the block runs; a failure
// goes to the region's handler, whose first op is the raised value (Catch): what order 3b raises — Error(string),
// Panic(uint256), a custom error's record, or bytes. The clauses are tried in order: Error and Panic each test the
// value's type (TypeAssert.Test) and bind it (TypeAssert.CaseBind, its parameter converted from it); a bytes clause
// or a bare catch takes any value; with neither, a value no clause takes is raised again.
func (x *bx) tryStmt(n treesitter.Node) {
	attempt, _ := n.Field(x.fl.attempt)
	body, _ := n.Field(x.fl.body)
	protected, success, handler, after := x.b.Block(), x.b.Block(), x.b.Block(), x.b.Block()
	r := x.b.Ops().AddTryRegion(model.TrySpec{Head: protected, After: after, Handler: handler, Finally: model.NoBlock,
		Parent: model.NoRegion, Site: x.site(n)})
	x.b.Ops().Protect(protected, r)
	saved := x.try
	call := x.unwrap(attempt)
	x.try = &tryHook{region: r, protected: protected, success: success, at: [2]uint32{call.Start(), call.End()}}
	v := x.expr(attempt)
	h := x.try
	x.try = saved
	if !h.used {
		x.fail("line %d: try of a call that is no external call or creation", x.w.line(n.Start()))
		return
	}
	x.leaveTry(h, attempt)
	// success: bind the returns
	x.push()
	var rets []treesitter.Node
	for _, c := range x.named(n) {
		if x.w.kind(c) == "parameter" {
			rets = append(rets, c)
		}
	}
	t := x.typeOf(v)
	for i, p := range rets {
		pt := x.declType(p)
		var rv model.ValIx
		switch {
		case len(rets) == 1 && (t == nil || t.k != kTuple):
			rv = v
		default:
			rv = x.typedV(x.b.Ops().Extract(x.head(p, pt), v, uint32(i)), pt)
		}
		if nm, ok := p.Field(x.fl.name); ok {
			l := x.bind(x.w.text(nm), pt, model.LocalVar, p)
			x.b.Ops().Define(x.stmt(p, syn), semantics(pt, x.typeOf(rv), true), l.ix, rv)
		}
	}
	x.block(body)
	x.pop()
	if x.b.Live() {
		x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, after)
	}
	// failure: the handler
	x.b.Start(handler)
	raised := x.typedV(x.b.Ops().Catch(x.head(n, tEmptyData)), tEmptyData)
	caught := false
	for _, c := range x.named(n) {
		if x.w.kind(c) != "catch_clause" || caught {
			continue
		}
		caught = x.catchClause(c, raised, after)
	}
	if !caught {
		x.raise(n, raised) // no clause takes it: the failure goes on to this call's caller
	}
	x.b.Start(after)
}

// leaveTry closes the protected block after the call (the creation's or call's last op).
func (x *bx) leaveTry(h *tryHook, at treesitter.Node) {
	saved := x.try
	x.try = h
	x.leaveCall(at)
	x.try = saved
}

// catchClause translates one clause; it reports whether the clause takes every value (no later clause runs).
func (x *bx) catchClause(c treesitter.Node, raised model.ValIx, after model.BlockIx) bool {
	body, _ := c.Field(x.fl.body)
	kind := ""
	var param *treesitter.Node
	for _, ch := range x.named(c) {
		switch x.w.kind(ch) {
		case "identifier":
			kind = x.w.text(ch)
		case "parameter":
			p := ch
			param = &p
		}
	}
	x.push()
	defer x.pop()
	var rt, pt *st
	switch kind {
	case "Error":
		rt, pt = tError, tString.withLoc("memory")
	case "Panic":
		rt, pt = tPanic, tUint256
	case "":
	default:
		x.fail("line %d: catch %s", x.w.line(c.Start()), kind)
		return true
	}
	if rt != nil {
		test := x.typedV(x.b.Ops().TypeAssert(x.head(c, tBool), model.AssertTest, raised, x.p.intern(rt, x.b)), tBool)
		match, next := x.b.Block(), x.b.Block()
		x.b.Ops().Branch(x.site(c), syn, test, match, next)
		x.b.Start(match)
		bound := x.typedV(x.b.Ops().TypeAssert(x.head(c, rt), model.AssertCaseBind, raised, x.p.intern(rt, x.b)), rt)
		if param != nil {
			v := x.typedV(x.b.Ops().Convert(x.head(*param, pt), model.ConvertValue, bound), pt)
			x.bindParam(*param, pt, v)
		}
		x.block(body)
		if x.b.Live() {
			x.b.Ops().Jump(x.site(c), syn, model.EdgeCNext, after)
		}
		x.b.Start(next)
		return false
	}
	if param != nil { // catch (bytes memory d): the raw revert data
		x.bindParam(*param, tEmptyData, raised)
	}
	x.block(body)
	if x.b.Live() {
		x.b.Ops().Jump(x.site(c), syn, model.EdgeCNext, after)
	}
	return true
}

// bindParam defines a catch clause's parameter (named) with v.
func (x *bx) bindParam(p treesitter.Node, t *st, v model.ValIx) {
	nm, ok := p.Field(x.fl.name)
	if !ok {
		return
	}
	l := x.bind(x.w.text(nm), t, model.LocalVar, p)
	x.b.Ops().Define(x.stmt(p, syn), semantics(t, x.typeOf(v), true), l.ix, v)
}
