package ctree

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestHeldOnlyReadsExpressionBlocks: a variable an expression block declares with an initialiser is the body's own,
// never held only by the closure capturing it; one no part of the body names but the closure is.
func TestHeldOnlyReadsExpressionBlocks(t *testing.T) {
	clo := func(outer LocalID) *Expr {
		return &Expr{Kind: ExprClosure, Func: &Func{Captures: []Capture{{Outer: outer, Inner: 1}}}}
	}
	lit := &Expr{Kind: ExprLit}
	body := &Stmt{Kind: StmtBlock, List: []*Stmt{
		{Kind: StmtLocal, Local: &Local{ID: 2}}, // held only by the closure below
		{Kind: StmtExpr, X: &Expr{Kind: ExprBlock, X: clo(1), Stmt: &Stmt{Kind: StmtLocal, Local: &Local{ID: 1, Init: lit}}}},
		{Kind: StmtExpr, X: clo(2)},
	}}
	require.Equal(t, map[LocalID]bool{2: true}, HeldOnly(body))
}
