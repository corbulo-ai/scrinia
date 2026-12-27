package golang

import (
	"go/ast"
	"go/types"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// caseChain tests clause conditions in source order: a true test enters the clause body, the last false one goes
// to the default body or out of the statement. test emits one condition in the current block.
func (f *fn) caseChain(clauses []*ast.CaseClause, bodies []model.BlockIx, test func(e ast.Expr) model.ValIx) {
	dflt := model.NoBlock
	type item struct {
		e    ast.Expr
		body model.BlockIx
	}
	var items []item
	for i, c := range clauses {
		if c.List == nil {
			dflt = bodies[i]
			continue
		}
		for _, e := range c.List {
			items = append(items, item{e, bodies[i]})
		}
	}
	otherwise := func() model.BlockIx {
		if dflt != model.NoBlock {
			return dflt
		}
		b, err := f.b.BreakTarget("")
		if err != nil {
			f.fail("%v", err)
		}
		return b
	}
	if len(items) == 0 {
		f.b.Ops().Jump(model.Site{}, typedExact, model.EdgeCNext, otherwise())
		return
	}
	for k, it := range items {
		cond := test(it.e)
		var next model.BlockIx
		if k+1 < len(items) {
			next = f.b.Block()
		} else {
			next = otherwise()
		}
		f.b.Ops().Branch(f.site(it.e), typedExact, cond, it.body, next)
		if k+1 < len(items) {
			f.b.Start(next)
		}
	}
}

func caseClauses(b *ast.BlockStmt) []*ast.CaseClause {
	var out []*ast.CaseClause
	for _, s := range b.List {
		if c, ok := s.(*ast.CaseClause); ok {
			out = append(out, c)
		}
	}
	return out
}

// clauseBodies translates each clause body in its reserved block; a body falling out leaves the statement.
func (f *fn) clauseBodies(clauses []*ast.CaseClause, bodies []model.BlockIx, bind func(i int, c *ast.CaseClause)) model.RegionFlags {
	var flags model.RegionFlags
	saved := f.fall
	for i, c := range clauses {
		if c.List == nil {
			flags |= model.RegionHasDefault
		}
		f.b.Start(bodies[i])
		f.fall = model.NoBlock
		if i+1 < len(bodies) {
			f.fall = bodies[i+1]
		}
		if bind != nil {
			bind(i, c)
		}
		f.stmts(c.Body)
		if n := len(c.Body); n > 0 {
			if br, ok := c.Body[n-1].(*ast.BranchStmt); ok && br.Tok.String() == "fallthrough" {
				flags |= model.RegionFallthrough
			}
		}
		if f.b.Live() {
			to, err := f.b.BreakTarget("")
			if err != nil {
				f.fail("%v", err)
				return flags
			}
			f.b.Ops().Jump(f.site(c), typedExact, model.EdgeCNext, to)
		}
	}
	f.fall = saved
	return flags
}

func (f *fn) reserve(n int) []model.BlockIx {
	out := make([]model.BlockIx, n)
	for i := range out {
		out[i] = f.b.Block()
	}
	return out
}

// switchStmt evaluates its tag once and tests the cases in source order.
func (f *fn) switchStmt(x *ast.SwitchStmt, label string) {
	f.row(rS15)
	if x.Init != nil {
		f.stmt(x.Init, "")
	}
	f.b.Ensure()
	head := f.b.Current()
	tag, tagType := model.NoOp, types.Type(nil)
	if x.Tag != nil {
		tag, tagType = f.expr(x.Tag), f.t.info.TypeOf(x.Tag)
	}
	clauses := caseClauses(x.Body)
	bodies := f.reserve(len(clauses))
	f.b.PushLoop(label, false, model.NoBlock, model.NoBlock)
	f.caseChain(clauses, bodies, func(e ast.Expr) model.ValIx {
		if tag == model.NoOp {
			return f.expr(e)
		}
		v := f.exprTo(e, tagType)
		return f.b.Ops().Operator(f.head(e, types.Typ[types.Bool]), model.OperatorEq, tag, v)
	})
	flags := f.clauseBodies(clauses, bodies, nil)
	after := f.b.PopLoop()
	f.b.Ops().AddRegion(model.RegionSwitch, head, after, f.label(label), flags, f.site(x))
	if after != model.NoBlock {
		f.b.Start(after)
	}
}

// typeSwitch tests the subject's dynamic type case by case; nil compares with nil.
func (f *fn) typeSwitch(x *ast.TypeSwitchStmt, label string) {
	f.row(rS16)
	if x.Init != nil {
		f.stmt(x.Init, "")
	}
	f.b.Ensure()
	head := f.b.Current()
	var ta *ast.TypeAssertExpr
	switch a := x.Assign.(type) {
	case *ast.ExprStmt:
		ta, _ = a.X.(*ast.TypeAssertExpr)
	case *ast.AssignStmt:
		ta, _ = a.Rhs[0].(*ast.TypeAssertExpr)
	}
	if ta == nil {
		f.fail("type switch without a type assertion")
		return
	}
	subj, st := f.expr(ta.X), f.t.info.TypeOf(ta.X)
	clauses := caseClauses(x.Body)
	bodies := f.reserve(len(clauses))
	f.b.PushLoop(label, false, model.NoBlock, model.NoBlock)
	f.caseChain(clauses, bodies, func(e ast.Expr) model.ValIx {
		if f.isNil(e) {
			n := f.b.Ops().Literal(f.head(e, st), f.b.Lit(model.LitNil, 0, ""), model.NoSym)
			return f.b.Ops().Operator(f.head(e, types.Typ[types.Bool]), model.OperatorEq, subj, n)
		}
		return f.b.Ops().TypeAssert(f.head(e, types.Typ[types.Bool]), model.AssertTest, subj, f.typ(f.t.info.TypeOf(e)))
	})
	flags := f.clauseBodies(clauses, bodies, func(i int, c *ast.CaseClause) {
		obj := f.t.info.Implicits[c]
		if obj == nil {
			return
		}
		l := f.declare(obj, model.LocalVar, c)
		sem, p := f.semantics(obj.Type())
		h := model.OpHead{Site: f.site(c), Prov: p, Type: model.NoType}
		if len(c.List) == 1 && !f.isNil(c.List[0]) {
			t := f.t.info.TypeOf(c.List[0])
			v := f.b.Ops().TypeAssert(f.head(c, t), model.AssertCaseBind, subj, f.typ(t))
			f.b.Ops().Define(h, sem, l, v)
			return
		}
		f.b.Ops().Define(h, sem, l, subj)
	})
	after := f.b.PopLoop()
	f.b.Ops().AddRegion(model.RegionTypeSwitch, head, after, f.label(label), flags, f.site(x))
	if after != model.NoBlock {
		f.b.Start(after)
	}
}
