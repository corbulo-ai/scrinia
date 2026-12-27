package python

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// deleteTarget is one target of del statement n, as Python runs it (reference, "The del statement"):
//   - a property of a value of a fixed class with a deleter: a call of the deleter on the value;
//   - x[k]: the entry k removed from x (x.__delitem__(k)), stored as the removal of key B from collection A
//     (Invalidate MapDelete, what Go's delete(m, k) is): for a list the element at index k is removed and those
//     after it move down, which no other stored form states either. The KeyError or IndexError an absent key raises
//     is not marked: an Invalidate carries no may-fail mark in the model; on a collection of no established type
//     the removal is followed by an open call of __delitem__ on it (its class decides what runs);
//   - x.a: the member a removed from x (Invalidate Member of x and the name, as TypeScript's delete o.a is);
//   - a tuple or list of targets: each removed in turn, left to right.
//
// Any other target stays not modelled: del x of a variable unbinds it (a later read raises), for which the model
// has no op (no write gives a variable "no value"), and del x[a:b] removes a slice.
func (x *fn) deleteTarget(n, t *Node) []*ctree.Stmt {
	if s, ok := x.propertyDelete(t); ok {
		return []*ctree.Stmt{s}
	}
	at := site(t)
	switch t.C {
	case "Tuple", "List":
		var out []*ctree.Stmt
		for _, e := range t.List("elts") {
			out = append(out, x.deleteTarget(n, e)...)
		}
		return out
	case "Subscript":
		if t.Node("slice").C != "Slice" {
			coll := x.expr(t.Node("value"))
			e := &ctree.Expr{Kind: ctree.ExprExt, Site: at, Type: ctree.Void(), X: coll, Y: x.key(t),
				Ext: removeOp{form: model.InvalidateMapDelete}}
			if x.runsMember(t.Node("value"), coll) {
				e.Dunder, e.Row = "__delitem__", x.row(t)
			}
			return []*ctree.Stmt{{Kind: ctree.StmtExpr, Site: at, X: e}}
		}
	case "Attribute":
		name := &ctree.Expr{Kind: ctree.ExprLit, Site: at, Type: ctree.Basic(model.BasicString, 0), Lit: model.LitString, Text: t.Str("attr")}
		return []*ctree.Stmt{{Kind: ctree.StmtExpr, Site: at, X: &ctree.Expr{Kind: ctree.ExprExt, Site: at, Type: ctree.Void(),
			X: x.expr(t.Node("value")), Y: name, Ext: removeOp{form: model.InvalidateMember}}}}
	}
	return []*ctree.Stmt{{Kind: ctree.StmtOpaque, Site: at, Row: x.row(n), Reason: model.ReasonUnsupportedConstruct, Exprs: x.reads(t)}}
}

// removeOp removes key Y from collection or object X (Invalidate of its form); it has no value.
type removeOp struct{ form model.InvalidateForm }

// Lower writes the removal: the collection, then the key, evaluated in order.
func (r removeOp) Lower(l ctree.Lowerer, e *ctree.Expr) model.ValIx {
	coll, key := l.Expr(e.X), l.Expr(e.Y)
	h := l.Head(e)
	h.Type = model.NoType // a statement: no value
	l.Ops().Invalidate(h, r.form, coll, key)
	if e.Dunder != "" { // a collection of no established type, or of a class of the repository: its class's __delitem__ runs
		l.OpenMember(e, e.Dunder, coll, key)
	}
	return model.NoOp
}
