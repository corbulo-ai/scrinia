package golang

import "go/ast"

// nesting is a walk's place in one callable's control structures, from which the callable's nesting depth is the
// deepest level reached: the deepest stack of control structures written in its body. An if, a for (with or without
// range), a switch, a type switch and a select each add a level; the cases of a switch or select add none; an else-if
// continues its chain at the chain's depth, while an if written inside an else block is one level deeper. A function
// literal is its own callable: its body adds nothing to the enclosing one's (the walk starts a new nesting there).
// Statements in sequence do not stack, so guard clauses one after the other are depth 1. elseIf is the if that
// continues the chain of the if being walked.
type nesting struct {
	depth  uint32
	elseIf *ast.IfStmt
}

// enter is the nesting of n's children, and whether n is a control structure (a level, at the returned depth).
func (v nesting) enter(n ast.Node) (nesting, bool) {
	switch x := n.(type) {
	case *ast.IfStmt:
		d := v.depth + 1
		if x == v.elseIf {
			d = v.depth
		}
		next := nesting{depth: d}
		if e, ok := x.Else.(*ast.IfStmt); ok {
			next.elseIf = e
		}
		return next, true
	case *ast.ForStmt, *ast.RangeStmt, *ast.SwitchStmt, *ast.TypeSwitchStmt, *ast.SelectStmt:
		return nesting{depth: v.depth + 1}, true
	}
	return v, false
}
