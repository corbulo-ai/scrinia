package python

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// opaqueStmt records statement n as not modelled on row: a not-modelled row's reason, or (a form of a modelled
// row the translation does not cover: a tuple target, an assignment to a name the source does not fix) unsupported.
// What is inside it is still translated: the values it reads (a store target is no read: only what it reads to
// find the place), and the statements of its bodies, which may run (an undecided condition guards them).
func (x *fn) opaqueStmt(n *Node, row uint16) *ctree.Stmt {
	if row == 0 || int(row) > len(x.u.l.rows) {
		n.fail("node class %s is in no row of the construct table", n.C)
		return &ctree.Stmt{Kind: ctree.StmtNull, Site: site(n)}
	}
	why := x.u.l.rows[row-1].Reason
	if why == model.ReasonInvalid {
		why = model.ReasonUnsupportedConstruct
	}
	if n.C == "TypeAlias" {
		// `type X = v`: v is evaluated when the alias's __value__ is first read, never here (its names are those of
		// its type parameters' scope); the statement binds a TypeAliasType, which no rule models
		return &ctree.Stmt{Kind: ctree.StmtOpaque, Site: site(n), Row: row, Reason: why}
	}
	var ins []*ctree.Expr
	var body []*ctree.Stmt
	var visit func(c *Node)
	visit = func(c *Node) {
		if x.u.l.isExpr[c.C] {
			ins = append(ins, x.reads(c)...)
			return
		}
		if _, stmt := x.u.l.byName[c.C]; stmt {
			body = append(body, x.stmt(c))
			return
		}
		for _, k := range c.Children() { // an except handler, a match case, a with item, a keyword: their parts
			visit(k)
		}
	}
	for _, c := range n.Children() {
		visit(c)
	}
	out := &ctree.Stmt{Kind: ctree.StmtOpaque, Site: site(n), Row: row, Reason: why, Exprs: ins}
	if len(body) == 0 {
		return out
	}
	undecided := &ctree.Expr{Kind: ctree.ExprOpaque, Site: site(n), Row: row, Reason: why, Type: ctree.Basic(model.BasicBool, 0)}
	return &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(n), List: []*ctree.Stmt{out,
		{Kind: ctree.StmtIf, Site: site(n), X: undecided, Then: &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(n), List: body}}}}
}

// reads are the values expression e reads: e itself, or for a store or delete target only what finding its place
// reads (the object of an attribute, the container and the key of a subscript, the parts of a tuple target).
func (x *fn) reads(e *Node) []*ctree.Expr {
	ctx := e.Node("ctx")
	if ctx == nil || ctx.C == "Load" {
		return []*ctree.Expr{x.expr(e)}
	}
	switch e.C {
	case "Attribute":
		return []*ctree.Expr{x.expr(e.Node("value"))}
	case "Subscript":
		return x.exprs([]*Node{e.Node("value"), e.Node("slice")})
	case "Starred":
		return x.reads(e.Node("value"))
	case "Tuple", "List":
		var out []*ctree.Expr
		for _, el := range e.List("elts") {
			out = append(out, x.reads(el)...)
		}
		return out
	}
	return nil // a name stored: nothing read
}

// loopElse is a loop with an else part: the else part runs when the loop ends without a break.
//
//	broke = False; LOOP (each break of it: broke = True; break); if not broke: ELSE
func (x *fn) loopElse(n *Node, loop *ctree.Stmt) *ctree.Stmt {
	els := n.List("orelse")
	if len(els) == 0 {
		return loop
	}
	broke := x.tempLocal("broke", n, x.boolLit(n, false))
	markBreaks(loop.Body, func(b *ctree.Stmt) *ctree.Stmt {
		return &ctree.Stmt{Kind: ctree.StmtBlock, Site: b.Site, List: []*ctree.Stmt{x.setTemp(broke, x.boolLit(n, true)), b}}
	})
	return &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(n), Row: loop.Row, List: []*ctree.Stmt{broke, loop,
		{Kind: ctree.StmtIf, Site: site(els[0]), X: &ctree.Expr{Kind: ctree.ExprOperator, Site: site(els[0]), Type: ctree.Basic(model.BasicBool, 0),
			Op: model.OperatorNot, X: x.useTemp(broke)}, Then: x.block(els, site(els[0]))}}}
}

// markBreaks replaces each break of the loop whose body s is (not a nested loop's) by what f makes of it.
func markBreaks(s *ctree.Stmt, f func(*ctree.Stmt) *ctree.Stmt) {
	if s == nil {
		return
	}
	switch s.Kind {
	case ctree.StmtWhile, ctree.StmtFor, ctree.StmtForEach, ctree.StmtDoWhile:
		return // a nested loop's breaks are its own
	}
	for i, c := range s.List {
		if c != nil && c.Kind == ctree.StmtBreak {
			s.List[i] = f(c)
			continue
		}
		markBreaks(c, f)
	}
	for _, p := range []**ctree.Stmt{&s.Then, &s.Else, &s.Body, &s.Init, &s.Finally} {
		if *p != nil && (*p).Kind == ctree.StmtBreak {
			*p = f(*p)
			continue
		}
		markBreaks(*p, f)
	}
	for _, c := range s.Catches {
		if c.Body != nil && c.Body.Kind == ctree.StmtBreak {
			c.Body = f(c.Body)
			continue
		}
		markBreaks(c.Body, f)
	}
}
