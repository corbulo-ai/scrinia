package lower

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// declare lowers a local's declaration: the variable, defined by its initialiser when it has one. A variable
// declared with no initialiser has no op of its own, so one that only closures of the callable name (ctree.HeldOnly:
// a Python name a function annotates or a comprehension's assignment expression binds, a C++ variable a lambda
// takes by reference) would be held by them with nothing of the body naming it: its address is taken where it is
// declared — what a closure sharing a variable holds — and no value is defined, so a read before any store reaches
// none.
func (l *lowerer) declare(lc *ctree.Local) {
	lx := l.b.Local(nil, lc.Name, l.typ(lc.Type), model.LocalVar, l.site(lc.Site))
	l.locals[lc.ID] = lx
	if lc.Init != nil {
		v := l.Expr(lc.Init)
		l.b.Ops().Define(l.stmtHead(lc.Site), model.AssignCopy, lx, v)
	}
	if lc.Construct != nil {
		l.Expr(lc.Construct)
	}
	if lc.Init != nil || lc.Construct != nil {
		return
	}
	if l.held == nil {
		l.held = ctree.HeldOnly(l.fn.Body)
	}
	if l.held[lc.ID] {
		v := &ctree.Expr{Kind: ctree.ExprLocal, Site: lc.Site, Type: lc.Type, Local: lc.ID}
		l.addr(&ctree.Expr{Kind: ctree.ExprAddr, Site: lc.Site, Type: ctree.PointerTo(lc.Type), X: v})
	}
}
