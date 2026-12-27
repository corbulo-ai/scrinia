package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// yulCond is the condition a word gives an if, a for or a switch: a comparison's own result, else the word being
// non-zero.
func (x *bx) yulCond(e treesitter.Node, v model.ValIx) model.ValIx {
	if t := x.typeOf(v); t != nil && t.is("bool") {
		return v
	}
	v = x.yulWord(e, v)
	zero := x.typedV(x.b.Ops().Literal(x.implicit(e, tWord), x.b.Lit(model.LitInt, 0, "0"), model.NoSym), tWord)
	return x.typedV(x.b.Ops().Operator(x.head(e, tBool), model.OperatorNe, v, zero), tBool)
}

// yulIf is `if c { … }`.
func (x *bx) yulIf(s treesitter.Node) {
	ns := x.named(s)
	c := x.yulCond(ns[0], x.yulExpr(ns[0]))
	then, after := x.b.Block(), x.b.Block()
	x.b.Ops().Branch(x.site(ns[0]), syn, c, then, after)
	x.b.Start(then)
	x.yulStmt(ns[1])
	if x.b.Live() {
		x.b.Ops().Jump(x.site(s), syn, model.EdgeCNext, after)
	}
	x.b.Start(after)
}

// before every iteration; continue goes to post, break leaves.
func (x *bx) yulFor(s treesitter.Node) {
	ns := x.named(s)
	x.push()
	for _, st := range x.named(ns[0]) {
		x.yulStmt(st)
	}
	head, bb, cont, after := x.b.Block(), x.b.Block(), x.b.Block(), x.b.Block()
	x.b.Ops().Jump(x.site(s), syn, model.EdgeCNext, head)
	x.b.Start(head)
	c := x.yulCond(ns[1], x.yulExpr(ns[1]))
	x.b.Ops().Branch(x.site(ns[1]), syn, c, bb, after)
	x.loops++
	x.b.PushLoop("", true, after, cont)
	x.b.Start(bb)
	x.yulStmt(ns[3])
	x.b.PopLoop()
	x.loops--
	if x.b.Live() {
		x.b.Ops().Jump(x.site(s), syn, model.EdgeCNext, cont)
	}
	x.b.Start(cont)
	x.yulStmt(ns[2])
	if x.b.Live() {
		x.b.Ops().Jump(x.site(s), syn, model.EdgeCBack, head)
	}
	x.pop()
	x.b.Ops().AddRegion(model.RegionForLoop, head, after, model.NoStr, 0, x.site(s))
	x.b.Start(after)
}

// yulJump is break or continue of the innermost Yul for.
func (x *bx) yulJump(s treesitter.Node) {
	to, err := x.b.ContinueTarget("")
	edge := model.EdgeCContinue
	if x.w.kind(s) == "yul_break" {
		to, err = x.b.BreakTarget("")
		edge = model.EdgeCBreak
	}
	if err != nil {
		x.fail("line %d: %v", x.w.line(s.Start()), err)
		return
	}
	x.b.Ops().Jump(x.site(s), syn, edge, to)
}

// default (or nothing) when none equals; a Switch region.
func (x *bx) yulSwitch(s treesitter.Node) {
	ns := x.named(s)
	v := x.yulWord(ns[0], x.yulExpr(ns[0]))
	head, after := x.b.Block(), x.b.Block()
	x.b.Ops().Jump(x.site(s), syn, model.EdgeCNext, head)
	x.b.Start(head)
	var flags model.RegionFlags
	rest := ns[1:]
	for len(rest) > 0 {
		if len(rest) >= 2 && x.w.kind(rest[1]) == "yul_block" && x.w.kind(rest[0]) != "yul_block" {
			lit := x.yulExpr(rest[0])
			eq := x.typedV(x.b.Ops().Operator(x.head(rest[0], tBool), model.OperatorEq, v, lit), tBool)
			arm, next := x.b.Block(), x.b.Block()
			x.b.Ops().Branch(x.site(rest[0]), syn, eq, arm, next)
			x.b.Start(arm)
			x.yulStmt(rest[1])
			if x.b.Live() {
				x.b.Ops().Jump(x.site(s), syn, model.EdgeCNext, after)
			}
			x.b.Start(next)
			rest = rest[2:]
			continue
		}
		flags |= model.RegionHasDefault // default { … }
		x.yulStmt(rest[0])
		rest = rest[1:]
	}
	if x.b.Live() {
		x.b.Ops().Jump(x.site(s), syn, model.EdgeCNext, after)
	}
	x.b.Ops().AddRegion(model.RegionSwitch, head, after, model.NoStr, flags, x.site(s))
	x.b.Start(after)
}
