package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// whileStmt tests before every iteration.
func (x *bx) whileStmt(n treesitter.Node) {
	cond, _ := n.Field(x.fl.condition)
	body, _ := n.Field(x.fl.body)
	head, bb, after := x.b.Block(), x.b.Block(), x.b.Block()
	x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, head)
	x.b.Start(head)
	c := x.exprWant(cond, tBool)
	x.b.Ops().Branch(x.site(cond), syn, c, bb, after)
	x.loops++
	x.b.PushLoop("", true, after, head)
	x.b.Start(bb)
	x.scoped(body)
	if x.b.Live() {
		x.b.Ops().Jump(x.site(n), syn, model.EdgeCBack, head)
	}
	x.b.PopLoop()
	x.loops--
	x.b.Ops().AddRegion(model.RegionForLoop, head, after, model.NoStr, 0, x.site(n))
	x.b.Start(after)
}

// doStmt runs its body first and tests after it; continue goes to the test.
func (x *bx) doStmt(n treesitter.Node) {
	cond, _ := n.Field(x.fl.condition)
	body, _ := n.Field(x.fl.body)
	bb, test, after := x.b.Block(), x.b.Block(), x.b.Block()
	x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, bb)
	x.loops++
	x.b.PushLoop("", true, after, test)
	x.b.Start(bb)
	x.scoped(body)
	if x.b.Live() {
		x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, test)
	}
	x.b.PopLoop()
	x.loops--
	x.b.Start(test)
	c := x.exprWant(cond, tBool)
	back := x.b.Block()
	x.b.Ops().Branch(x.site(cond), syn, c, back, after)
	x.b.Start(back)
	x.b.Ops().Jump(x.site(n), syn, model.EdgeCBack, bb)
	x.b.Ops().AddRegion(model.RegionForLoop, bb, after, model.NoStr, 0, x.site(n))
	x.b.Start(after)
}

// infinite loop), continue to the update.
func (x *bx) forStmt(n treesitter.Node) {
	x.push()
	if in, ok := n.Field(x.fl.initial); ok && x.w.kind(in) != ";" {
		x.statement(in)
	}
	head, bb := x.b.Block(), x.b.Block()
	after := model.NoBlock // reserved by the test, or by the first break of an infinite loop
	x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, head)
	x.b.Start(head)
	kind := model.RegionInfiniteLoop
	if c, ok := n.Field(x.fl.condition); ok && x.w.kind(c) == "expression_statement" {
		kind, after = model.RegionForLoop, x.b.Block()
		e := x.named(c)[0]
		v := x.exprWant(e, tBool)
		x.b.Ops().Branch(x.site(e), syn, v, bb, after)
	} else {
		x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, bb)
	}
	cont := head
	upd, hasUpd := n.Field(x.fl.update)
	if hasUpd {
		cont = x.b.Block()
	}
	x.loops++
	x.b.PushLoop("", true, after, cont)
	x.b.Start(bb)
	body, _ := n.Field(x.fl.body)
	x.scoped(body)
	brk := x.b.PopLoop()
	x.loops--
	if brk != model.NoBlock {
		after = brk
	}
	if hasUpd {
		if x.b.Live() {
			x.b.Ops().Jump(x.site(n), syn, model.EdgeCNext, cont)
		}
		x.b.Start(cont)
		x.expr(upd)
	}
	if x.b.Live() {
		x.b.Ops().Jump(x.site(n), syn, model.EdgeCBack, head)
	}
	x.pop()
	x.b.Ops().AddRegion(kind, head, after, model.NoStr, 0, x.site(n))
	if after != model.NoBlock {
		x.b.Start(after) // an infinite loop nothing breaks out of: control never reaches what follows
	}
}

// jumpStmt is break or continue.
func (x *bx) jumpStmt(n treesitter.Node) {
	var to model.BlockIx
	var err error
	edge := model.EdgeCBreak
	if x.w.kind(n) == "break_statement" {
		to, err = x.b.BreakTarget("")
	} else {
		edge = model.EdgeCContinue
		to, err = x.b.ContinueTarget("")
	}
	if err != nil {
		x.fail("line %d: %v", x.w.line(n.Start()), err)
		return
	}
	x.b.Ops().Jump(x.site(n), syn, edge, to)
}
