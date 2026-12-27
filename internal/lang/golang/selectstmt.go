package golang

import (
	"go/ast"
	"go/token"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// commOperands are the evaluated channel (and value to send) of one select arm.
type commOperands struct {
	ch, val model.ValIx
}

// selectStmt evaluates every channel operand and every value to send in source order, waits, then the chosen
// arm performs its communication and runs its body.
func (f *fn) selectStmt(x *ast.SelectStmt, label string) {
	f.row(rS17)
	head := f.b.Current()
	var clauses []*ast.CommClause
	for _, s := range x.Body.List {
		if c, ok := s.(*ast.CommClause); ok {
			clauses = append(clauses, c)
		}
	}
	ops := make([]commOperands, len(clauses))
	for i, c := range clauses {
		switch s := c.Comm.(type) {
		case *ast.SendStmt:
			ops[i].ch = f.expr(s.Chan)
			ops[i].val = f.exprTo(s.Value, chanElem(f.t.info.TypeOf(s.Chan)))
		case *ast.ExprStmt:
			ops[i].ch = f.expr(unparen(s.X).(*ast.UnaryExpr).X)
		case *ast.AssignStmt:
			ops[i].ch = f.expr(unparen(s.Rhs[0]).(*ast.UnaryExpr).X)
		}
	}
	blocks := f.reserve(len(clauses))
	var arms []model.BlockIx
	dflt := model.NoBlock
	var flags model.RegionFlags
	for i, c := range clauses {
		if c.Comm == nil {
			dflt, flags = blocks[i], model.RegionHasDefault
			continue
		}
		arms = append(arms, blocks[i])
	}
	if len(clauses) == 0 {
		f.b.Ops().NoReturn(f.site(x), typedExact)
		f.b.Ops().AddRegion(model.RegionSelect, head, model.NoBlock, f.label(label), 0, f.site(x))
		return
	}
	f.b.Ops().Select(f.site(x), typedExact, arms, dflt)
	f.b.PushLoop(label, false, model.NoBlock, model.NoBlock)
	for i, c := range clauses {
		f.b.Start(blocks[i])
		switch s := c.Comm.(type) {
		case *ast.SendStmt:
			f.row(rS05)
			h := f.stmtHead(s)
			h.Panics = model.PanicSendOnClosed
			f.b.Ops().ChanSend(h, ops[i].ch, ops[i].val)
		case *ast.ExprStmt:
			f.row(rE24)
			f.b.Ops().ChanRecv(f.head(s.X, f.t.info.TypeOf(s.X)), model.RecvPlain, ops[i].ch)
		case *ast.AssignStmt:
			f.row(rE24)
			f.selectRecv(s, ops[i].ch)
		}
		f.stmts(c.Body)
		if f.b.Live() {
			to, err := f.b.BreakTarget("")
			if err != nil {
				f.fail("%v", err)
				return
			}
			f.b.Ops().Jump(f.site(c), typedExact, model.EdgeCNext, to)
		}
	}
	after := f.b.PopLoop()
	f.b.Ops().AddRegion(model.RegionSelect, head, after, f.label(label), flags, f.site(x))
	if after != model.NoBlock {
		f.b.Start(after)
	}
}

// selectRecv performs an arm's receive into its targets (defined or assigned when the arm is chosen). The receive is
// the arm block's first op (the arm's communication, model.Validate); the targets' operands are evaluated after it,
// as the language evaluates them once the arm is chosen.
func (f *fn) selectRecv(s *ast.AssignStmt, ch model.ValIx) {
	recv := unparen(s.Rhs[0]).(*ast.UnaryExpr)
	define := s.Tok == token.DEFINE
	elem := chanElem(f.t.info.TypeOf(recv.X))
	if len(s.Lhs) == 1 {
		v := f.b.Ops().ChanRecv(f.head(recv, elem), model.RecvPlain, ch)
		lv := f.target(s.Lhs[0], define)
		f.store(lv, f.convertTo(recv, v, elem, targetType(lv)))
		return
	}
	tup := okTupleType(elem)
	v := f.b.Ops().ChanRecv(f.head(recv, tup), model.RecvCommaOk, ch)
	var vals []model.ValIx
	for i := 0; i < 2; i++ {
		vals = append(vals, f.b.Ops().Extract(f.head(recv, tup.At(i).Type()), v, uint32(i)))
	}
	lvs := make([]lval, len(s.Lhs))
	for i, l := range s.Lhs {
		lvs[i] = f.target(l, define)
	}
	for i, lv := range lvs {
		f.store(lv, vals[i])
	}
}
