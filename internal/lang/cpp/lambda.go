package cpp

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang/c"
	"github.com/corbulo-ai/scrinia/internal/lang/cfamily"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// lambda is a closure: its call operator's body as the closure's callable, capturing (explicitly or by default)
// the enclosing function's variables by copy or by reference, and this. Inside the body a captured variable is
// named by the same declaration clang resolved outside, so its local identity is the same on both sides.
func lambda(x *cfamily.Ctx, n *cfamily.Node) *ctree.Expr {
	if n.Lambda == nil {
		x.Fail("lambda at %d without its call operator", n.S)
		return x.NotModeled(n, 0, model.ReasonInternalFailure)
	}
	var caps []ctree.Capture // before the body is translated: it reads an init-captured alias as the variable
	for _, c := range n.Captures {
		cp := ctree.Capture{This: c.This, ByRef: c.ByRef, Name: c.Name, Type: x.Type(c.T), Site: ctree.Site{Start: c.S, End: c.E}}
		switch {
		case c.This:
			cp.Name = "this"
		case c.Local != nil && c.Init != nil && c.ByRef:
			// [&y = x]: y is another name of x — a captured local, or a reference the model does not follow
			ref := c.Init
			for ref != nil && (ref.C == "ImplicitCastExpr" || ref.C == "ParenExpr") && len(ref.N) == 1 {
				ref = ref.N[0]
			}
			if ref == nil || ref.C != "DeclRefExpr" || ref.Ref == nil || ref.Ref.Local == nil {
				return x.NotModeled(n, 0, model.ReasonUnsupportedConstruct)
			}
			cp.Outer, cp.Inner = ctree.LocalID(*ref.Ref.Local), ctree.LocalID(*c.Local)
			if !ref.Ref.RefType || x.ByValue(cp.Outer, false) {
				// y is x itself, shared by the capture: the body reads and writes it as the variable (so a write
				// of y is the closure writing x), not through an address. y naming a reference x stays one.
				x.ByValue(cp.Inner, true)
				if c.T != nil && c.T.Class == "LValueReference" {
					cp.Type = x.Type(c.T.Elem) // the variable's own type, as a [&x] capture's
				}
			}
		case c.Local != nil && c.Init != nil:
			// an init-capture: the variable is the lambda's own, its value computed where the lambda is made
			cp.Outer, cp.Inner, cp.Init = ctree.LocalID(*c.Local), ctree.LocalID(*c.Local), x.Value(c.Init)
		case c.Local != nil && !c.ByRef && cfamily.IsRecord(c.T):
			// a class object captured by copy: the closure's member is a copy of the variable's object as it is when
			// the closure is made, held in a variable of this callable no source names (at the capture's offset, where
			// no declaration starts) — never the variable itself, whose storage later writes change
			v := ctree.LocalID(*c.Local)
			cp.Outer, cp.Inner = ctree.LocalID(c.S), v
			cp.Init = &ctree.Expr{Kind: ctree.ExprLocal, Site: cp.Site, Type: cp.Type, Local: v}
		case c.Local != nil:
			cp.Outer, cp.Inner = ctree.LocalID(*c.Local), ctree.LocalID(*c.Local)
		default:
			x.Fail("lambda at %d captures %q, which is no local", n.S, c.Name)
			continue
		}
		caps = append(caps, cp)
	}
	f := x.Closure(n.Lambda)
	f.Captures = caps
	return &ctree.Expr{Kind: ctree.ExprClosure, Site: cfamily.Site(n), Type: x.Type(n.T), Func: f}
}

// forRange is a range-for with the statement before its loop variable, if it has one (for (init; x : range)): the
// statement runs once, before the loop, in a block that scopes it.
func forRange(x *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
	return c.WithPrelude(x, n, rangeLoop(x, n))
}

// rangeLoop is a range-for's loop: each element of the range bound to the loop variable, then the body (the kit's
// for-each over the language's iteration). A loop variable referring to an element of an array is bound to the
// element's address (the kit's for-each by reference); one referring to an element of any other range (a container
// the library iterates) is bound to the element's value, and its writes through the reference are recorded not
// modelled (RowRefLoopVar). A class object declared by value is a copy of the element (forRangeCopy).
func rangeLoop(x *cfamily.Ctx, n *cfamily.Node) *ctree.Stmt {
	v := n.LoopVar
	if v == nil {
		x.Fail("range-for at %d without its loop variable", n.S)
		return &ctree.Stmt{Kind: ctree.StmtNull, Site: cfamily.Site(n)}
	}
	id, at := ctree.LocalID(v.Local), ctree.Site{Start: v.S, End: v.E}
	t := v.T
	ref := t != nil && (t.Class == "LValueReference" || t.Class == "RValueReference")
	if ref {
		t = t.Elem
	} else if cfamily.IsRecord(t) {
		return forRangeCopy(x, n, v, at)
	}
	rng := x.Expr(n.Value)
	if ref && rng.Type != nil && rng.Type.Kind == ctree.TypeArray && isPlace(rng) {
		return &ctree.Stmt{Kind: ctree.StmtForEach, Site: cfamily.Site(n), X: rng, ByRef: true,
			Local: &ctree.Local{Name: v.Name, ID: id, Type: x.Type(v.T), Site: at}, Body: x.Stmt(n.Body)}
	}
	x.ByValue(id, ref)
	s := &ctree.Stmt{Kind: ctree.StmtForEach, Site: cfamily.Site(n), X: iterated(rng), Overloadable: ownRange(rng),
		Local: &ctree.Local{Name: v.Name, ID: id, Type: x.Type(t), Site: at}, Body: x.Stmt(n.Body)}
	if !ref {
		return s
	}
	return &ctree.Stmt{Kind: ctree.StmtBlock, Site: cfamily.Site(n), List: []*ctree.Stmt{
		{Kind: ctree.StmtOpaque, Site: at, Row: cfamily.RowRefLoopVar, Reason: model.ReasonUnsupportedConstruct}, s}}
}

// ownRange reports a range of a class the repository declares: its begin() and end(), or the free functions found for
// it, run on it ([stmt.ranged]). A library's container runs its own.
func ownRange(e *ctree.Expr) bool {
	return e.Type != nil && e.Type.Kind == ctree.TypeNamed && e.Type.Pkg == ""
}

// iterated is what a range-for iterates over: an object of the repository's class by its address, since the range is
// bound by reference (auto &&__range = x), so its begin() has the object, not a copy.
func iterated(rng *ctree.Expr) *ctree.Expr {
	if ownRange(rng) && isPlace(rng) {
		return cfamily.Addr(rng)
	}
	return rng
}

// isPlace reports an expression naming storage: a local, a global, a field, an element, what a pointer points at.
func isPlace(e *ctree.Expr) bool {
	switch e.Kind {
	case ctree.ExprLocal, ctree.ExprGlobal, ctree.ExprField, ctree.ExprIndex, ctree.ExprDeref:
		return true
	}
	return false
}

// forRangeCopy is a range-for whose loop variable is a class object declared by value: each pass binds the element
// (a hidden variable at the statement's offset, which names no declaration), then builds the loop variable from it
// in its own storage — the copy its constructor makes ([stmt.ranged]: auto __x = *__begin), or, with no
// constructor the repository declares, the element's value — and destroys it when the pass ends.
func forRangeCopy(x *cfamily.Ctx, n *cfamily.Node, v *cfamily.Var, at ctree.Site) *ctree.Stmt {
	elem := ctree.LocalID(n.S)
	et := x.Type(v.T)
	src := &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: et, Local: elem}
	lc := &ctree.Local{Name: v.Name, ID: ctree.LocalID(v.Local), Type: et, Init: src, Site: at}
	self := &ctree.Expr{Kind: ctree.ExprLocal, Site: at, Type: et, Local: lc.ID}
	if k := v.Init; k != nil && (k.C == "CXXConstructExpr" || k.C == "CXXTemporaryObjectExpr") && k.Callee != nil && k.Callee.File != "" {
		lc.Init = nil // the constructor gives the variable every value it holds
		lc.Construct = &ctree.Expr{Kind: ctree.ExprConstruct, Site: at, Type: et, Sym: x.FuncSym(k.Callee),
			Args: []*ctree.Expr{cfamily.Addr(src)}, Target: cfamily.Addr(self)}
	}
	if v.Dtor != nil && v.Dtor.File != "" {
		lc.Cleanup = &ctree.Expr{Kind: ctree.ExprCall, Site: ctree.Site{Start: v.E, End: v.E}, Type: ctree.Void(), Static: true,
			Recv: cfamily.Addr(self), Sym: x.FuncSym(v.Dtor)}
	}
	rng := x.Expr(n.Value)
	body := &ctree.Stmt{Kind: ctree.StmtBlock, Site: cfamily.Site(n), List: []*ctree.Stmt{{Kind: ctree.StmtLocal, Site: at, Local: lc}, x.Stmt(n.Body)}}
	return &ctree.Stmt{Kind: ctree.StmtForEach, Site: cfamily.Site(n), X: iterated(rng), Overloadable: ownRange(rng),
		Local: &ctree.Local{Name: "", ID: elem, Type: et, Site: at}, Body: body}
}
