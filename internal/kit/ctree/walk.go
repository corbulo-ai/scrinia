package ctree

// Walk visits every expression of statement s and of the expressions inside it, in source order (pre-order), and
// calls fn on each; fn returning false skips the expression's children. A closure's body is not entered: it is
// its own callable (WalkFunc).
func Walk(s *Stmt, fn func(*Expr) bool) {
	if s == nil {
		return
	}
	walkExpr(s.X, fn)
	if s.Local != nil {
		walkExpr(s.Local.Init, fn)
		walkExpr(s.Local.Construct, fn)
		walkExpr(s.Local.Cleanup, fn)
	}
	for _, x := range s.Exprs {
		walkExpr(x, fn)
	}
	for _, c := range s.List {
		Walk(c, fn)
	}
	Walk(s.Init, fn)
	walkExpr(s.Post, fn)
	for _, c := range []*Stmt{s.Then, s.Else, s.Body} {
		Walk(c, fn)
	}
	for _, c := range s.Catches {
		Walk(c.Body, fn)
	}
	Walk(s.Finally, fn)
}

func walkExpr(e *Expr, fn func(*Expr) bool) {
	if e == nil || !fn(e) {
		return
	}
	for _, x := range []*Expr{e.Recv, e.X, e.Y, e.Then, e.Else, e.Target} {
		walkExpr(x, fn)
	}
	walkExpr(e.Length, fn)
	for i, a := range e.Args {
		if i < len(e.Keys) {
			walkExpr(e.Keys[i], fn) // a map display's entry: its key, then its value
		}
		walkExpr(a, fn)
	}
	for _, a := range e.Keywords {
		walkExpr(a, fn)
	}
	if e.Kind == ExprClosure && e.Func != nil {
		for _, c := range e.Func.Captures {
			walkExpr(c.Init, fn) // an init-capture's value is computed where the closure is made
		}
	}
	if e.Kind == ExprBlock {
		Walk(e.Stmt, fn)
	}
}

// HeldOnly are the locals of the callable whose body is body that a closure made in it holds and that nothing else
// of the body names: no expression reads, writes or takes the address of one, no declaration initialises it and no
// loop or handler binds it. Such a variable is reached only through the closures holding it.
func HeldOnly(body *Stmt) map[LocalID]bool {
	held, named := map[LocalID]bool{}, map[LocalID]bool{}
	var bound func(s *Stmt)
	bound = func(s *Stmt) {
		if s == nil {
			return
		}
		if s.Local != nil && (s.Kind != StmtLocal || s.Local.Init != nil) {
			named[s.Local.ID] = true
		}
		for _, c := range s.List {
			bound(c)
		}
		for _, c := range []*Stmt{s.Init, s.Then, s.Else, s.Body, s.Finally} {
			bound(c)
		}
		for _, c := range s.Catches {
			if c.Local != nil {
				named[c.Local.ID] = true
			}
			bound(c.Body)
		}
	}
	Walk(body, func(e *Expr) bool {
		switch {
		case e.Kind == ExprLocal:
			named[e.Local] = true
		case e.Kind == ExprClosure && e.Func != nil:
			for _, c := range e.Func.Captures {
				if !c.This && c.Init == nil {
					held[c.Outer] = true
				}
			}
		case e.Kind == ExprBlock:
			bound(e.Stmt) // the statements an expression holds bind locals as the body's own do
		}
		return true
	})
	bound(body)
	for id := range named {
		delete(held, id)
	}
	return held
}
