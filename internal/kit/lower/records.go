package lower

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// convertHead is a conversion's head h with its value open for reason why when the front end leaves it open
// (ctree.Expr.Reason; ReasonInvalid: as typed).
func convertHead(h model.OpHead, why model.Reason) model.OpHead {
	if why != model.ReasonInvalid && h.Prov.Compl == model.CompletenessExact {
		h.Prov = model.ProvOpen(model.BasisTyped, why)
	}
	return h
}

// record is a record with each of e.Fields set to its Args value (ctree.ExprRecord): written in the place e.Target
// points to (the value is that pointer), else a new object of e's type.
func (l *lowerer) record(e *ctree.Expr) model.ValIx {
	if e.Target != nil {
		p := l.Expr(e.Target)
		l.SetFields(e, p)
		return p
	}
	h := l.Head(e)
	if e.AllSet {
		h.Flags |= model.OpAllSet
	}
	obj := l.b.Ops().ConstructObject(h, model.ObjectValue)
	l.SetFields(e, obj)
	return obj
}

// SetFields writes each of record e's Fields with its Args value, in order, into the object obj is or points to (a
// record held in place in a field is written whole, its value its own literal).
func (l *lowerer) SetFields(e *ctree.Expr, obj model.ValIx) {
	if len(e.Fields) != len(e.Args) {
		l.fail("a record of %d fields and %d values", len(e.Fields), len(e.Args))
		return
	}
	for i, f := range e.Fields {
		a := e.Args[i]
		l.b.Ops().FieldWrite(l.stmtHead(a.Site), model.AssignCopy, obj, l.sym(f), l.Expr(a))
	}
}
