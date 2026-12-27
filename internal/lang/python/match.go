package python

import (
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// match evaluates its subject once and runs the first case whose pattern matches and whose guard holds:
//
//	subject = EXPR; matched = False
//	if not matched: if TEST1: BIND1; if GUARD1: matched = True; BODY1
//	if not matched: …
//
// A literal or value pattern is an equality test, a capture or wildcard always matches (a capture binds the
// subject), and a class, sequence, mapping, star or or-pattern is a test the index does not decide: its arm stays
// reachable and the names it binds hold a value of the subject it does not fix.
func (x *fn) match(n *Node) *ctree.Stmt {
	at := site(n)
	subj := x.tempLocal("subject", n, x.expr(n.Node("subject")))
	matched := x.tempLocal("matched", n, x.boolLit(n, false))
	out := &ctree.Stmt{Kind: ctree.StmtBlock, Site: at, Row: x.row(n), List: []*ctree.Stmt{subj, matched}}
	for _, c := range n.List("cases") {
		p := c.Node("pattern")
		test, binds := x.pattern(p, subj)
		arm := &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(p), List: append(binds, x.setTemp(matched, x.boolLit(p, true)))}
		arm.List = append(arm.List, x.block(c.List("body"), site(p)))
		if g := c.Node("guard"); g != nil {
			arm = &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(p), List: append(binds,
				&ctree.Stmt{Kind: ctree.StmtIf, Site: site(g), X: x.test(g),
					Then: &ctree.Stmt{Kind: ctree.StmtBlock, Site: site(p), List: []*ctree.Stmt{x.setTemp(matched, x.boolLit(p, true)),
						x.block(c.List("body"), site(p))}}})}
		}
		if test != nil {
			arm = &ctree.Stmt{Kind: ctree.StmtIf, Site: site(p), X: test, Then: arm}
		}
		out.List = append(out.List, &ctree.Stmt{Kind: ctree.StmtIf, Site: site(p),
			X:    &ctree.Expr{Kind: ctree.ExprOperator, Site: site(p), Type: ctree.Basic(model.BasicBool, 0), Op: model.OperatorNot, X: x.useTemp(matched)},
			Then: arm})
	}
	return out
}

// pattern is a pattern's test of the subject (nil: it always matches) and the bindings it makes.
func (x *fn) pattern(p *Node, subj *ctree.Stmt) (*ctree.Expr, []*ctree.Stmt) {
	at := site(p)
	switch p.C {
	case "MatchValue":
		test := x.eqTest(p, x.expr(p.Node("value")), subj)
		test.Overloadable = !plainType(subj.Local.Type) // the subject's __eq__; None, True and False are told by identity
		return test, nil
	case "MatchSingleton":
		return x.eqTest(p, x.singleton(p), subj), nil
	case "MatchAs":
		var test *ctree.Expr
		var binds []*ctree.Stmt
		if inner := p.Node("pattern"); inner != nil {
			test, binds = x.pattern(inner, subj)
		}
		if name := p.Str("name"); name != "" {
			binds = append(binds, x.bindName(name, at, x.useTemp(subj)))
		}
		return test, binds
	}
	// a pattern the index does not decide: an opaque test that still evaluates the expressions written in it, and
	// every name it captures bound to a value of the subject it does not fix
	var ins []*ctree.Expr
	var names []string
	var visit func(n *Node)
	visit = func(n *Node) {
		for _, c := range n.Children() {
			if x.u.l.isExpr[c.C] {
				ins = append(ins, x.expr(c))
				continue
			}
			visit(c)
		}
		switch n.C {
		case "MatchAs", "MatchStar":
			if name := n.Str("name"); name != "" {
				names = append(names, name)
			}
		case "MatchMapping":
			if rest := n.Str("rest"); rest != "" {
				names = append(names, rest)
			}
		}
	}
	visit(p)
	test := &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: x.u.l.byName["Match"], Reason: model.ReasonUnsupportedConstruct,
		Type: ctree.Basic(model.BasicBool, 0), Args: append([]*ctree.Expr{x.useTemp(subj)}, ins...)}
	var binds []*ctree.Stmt
	for _, name := range names {
		v := &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: x.u.l.byName["Match"], Reason: model.ReasonUnsupportedConstruct,
			Type: unknownType(), Args: []*ctree.Expr{x.useTemp(subj)}}
		binds = append(binds, x.bindName(name, at, v))
	}
	return test, binds
}

func (x *fn) eqTest(p *Node, v *ctree.Expr, subj *ctree.Stmt) *ctree.Expr {
	return &ctree.Expr{Kind: ctree.ExprOperator, Site: site(p), Type: ctree.Basic(model.BasicBool, 0), Op: model.OperatorEq, X: x.useTemp(subj), Y: v}
}

// singleton is a None, True or False pattern's value.
func (x *fn) singleton(p *Node) *ctree.Expr {
	at := site(p)
	switch v := p.Value(); v {
	case "true", "false":
		b := uint64(0)
		if v == "true" {
			b = 1
		}
		return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: ctree.Basic(model.BasicBool, 0), Lit: model.LitBool, Text: v, Bits: b}
	case "null":
		return &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: unknownType(), Lit: model.LitNil, Text: "None"}
	}
	p.fail("singleton pattern %s", strconv.Quote(p.Value()))
	return &ctree.Expr{Kind: ctree.ExprOpaque, Site: at, Row: x.u.l.byName["Match"], Reason: model.ReasonInternalFailure, Type: unknownType()}
}

// bindName assigns v to a name a pattern captures: a local of the function, or a module variable at module level.
func (x *fn) bindName(name string, at ctree.Site, v *ctree.Expr) *ctree.Stmt {
	t := x.nameTarget(name, at)
	if t == nil {
		return &ctree.Stmt{Kind: ctree.StmtOpaque, Site: at, Row: x.u.l.byName["Match"], Reason: model.ReasonUnsupportedConstruct, Exprs: []*ctree.Expr{v}}
	}
	return &ctree.Stmt{Kind: ctree.StmtExpr, Site: at, X: &ctree.Expr{Kind: ctree.ExprAssign, Site: at, Target: t, Y: v}}
}
