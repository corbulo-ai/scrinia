package cfamily

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
)

// Expansion is the macro expansion that wrote a node (Node.Mx): the macro's name, the checkout-relative file of its
// definition ("" outside the checkout), the token's offset and line there, and which expansion of the declaration it
// is (the emitter numbers a declaration's expansions in the order it meets them).
type Expansion struct {
	M  string `json:"m"`
	F  string `json:"f"`
	At uint32 `json:"at"`
	Ln uint32 `json:"ln"`
	I  uint32 `json:"i"`
}

// written is where node n's own token was written.
func written(n *Node) *ctree.Written {
	if n.Mx == nil {
		return ctree.InFile
	}
	return &ctree.Written{Macro: n.Mx.M, File: n.Mx.F, At: n.Mx.At, Line: n.Mx.Ln, Expansion: n.Mx.I}
}

// Expr translates a node as an expression through its class's row. The expression it makes for the node is written
// where the node's own token is (ctree.Expr.Written); one a child's translation returned keeps the child's.
func (c *Ctx) Expr(n *Node) *ctree.Expr {
	if n == nil {
		return nil
	}
	c.returned = append(c.returned, nil)
	e := c.expr(n)
	kids := c.returned[len(c.returned)-1]
	c.returned = c.returned[:len(c.returned)-1]
	if e != nil && e.Written == nil && !slices.Contains(kids, e) {
		e.Written = written(n)
	}
	if k := len(c.returned); k > 0 {
		c.returned[k-1] = append(c.returned[k-1], e)
	}
	return e
}
