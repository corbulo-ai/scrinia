package cpp

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang/cfamily"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// tryStmt is a try block with its handlers in order: a handler catches the thrown object's type (a reference
// handler the type it refers to), catch (...) every object.
func tryStmt(x *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
	s := &ctree.Stmt{Kind: ctree.StmtTry, Site: cfamily.Site(n)}
	x.InTry(func() { s.Body = x.Stmt(n.Body) })
	for _, h := range n.N {
		if h == nil || h.C != "CXXCatchStmt" {
			x.Fail("try at %d: a handler of class %v", n.S, h)
			continue
		}
		c := &ctree.Catch{Site: cfamily.Site(h)}
		x.InHandler(func() { c.Body = x.Stmt(h.Body) })
		if v := h.CatchVar; v != nil {
			t := v.T
			if t != nil && (t.Class == "LValueReference" || t.Class == "RValueReference") {
				t = t.Elem
			}
			ty := x.Type(t)
			c.Types = []*ctree.TypeRef{ty}
			if v.Name != "" {
				c.Local = &ctree.Local{Name: v.Name, ID: ctree.LocalID(v.Local), Type: ty, Site: ctree.Site{Start: v.S, End: v.E}}
			}
		}
		s.Catches = append(s.Catches, c)
	}
	return s
}

// throwStmt raises its operand, or (throw;) again the object being handled.
// A throw; outside every handler of its function raises again the object a handler further up the call
// stack is handling (a function a catch block calls), or, with none, calls std::terminate ([except.throw]/9): either
// way control does not continue past it. It raises a value the function does not state (not modelled).
func throwStmt(x *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
	if n.Value == nil && !x.Handling() {
		return &ctree.Stmt{Kind: ctree.StmtThrow, Site: cfamily.Site(n), X: x.NotModeled(n, 0, model.ReasonUnsupportedConstruct)}
	}
	return &ctree.Stmt{Kind: ctree.StmtThrow, Site: cfamily.Site(n), X: x.Expr(n.Value)}
}

// throwExpr is a throw inside an expression (a conditional's arm): not modelled, its operand still evaluated.
func throwExpr(x *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprOpaque, Site: cfamily.Site(n), Row: x.RowNo(n.C), Reason: model.ReasonUnsupportedConstruct,
		Type: x.Type(n.T), Args: x.Exprs([]*cfamily.Node{n.Value})}
}
