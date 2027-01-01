package lower

import (
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
)

// opaque lowers a not-modelled expression: an opaque call (Call) or an opaque value. Its receiver Recv, when set,
// is evaluated before its arguments and is the call's receiver operand (an opaque value has no receiver operand:
// the object a member is read from is its first input). The record names the member the expression reads or calls
// (memberSym), so a call of `close` is told from a call of `read` on a receiver of no established type.
func (l *lowerer) opaque(e *ctree.Expr) model.ValIx {
	if e.Unread != nil {
		l.stmt(e.Unread)
	}
	recv := l.Expr(e.Recv)
	ins := l.callArgs(e)
	sym := l.memberSym(e)
	if e.Call {
		v := l.b.OpaqueCall(translate.OpaqueSpec{Row: l.opaqueRow(e.Row), Kind: model.OpaqueCall, Reason: e.Reason,
			Open: model.LayerValue | model.LayerCall | model.LayerControl, Site: l.site(e.Site), Sym: sym, Type: l.typ(e.Type)},
			model.ProvOpen(model.BasisSyntax, e.Reason), model.CallPlain, recv, ins...)
		l.argRows(v, e)
		return v
	}
	if recv != model.NoOp {
		ins = append([]model.ValIx{recv}, ins...)
	}
	return l.b.OpaqueValue(translate.OpaqueSpec{Row: l.opaqueRow(e.Row), Kind: model.OpaqueValue, Reason: e.Reason,
		Open: model.LayerValue | model.LayerCall, Site: l.site(e.Site), Sym: sym, Type: l.typ(e.Type)},
		model.ProvOpen(model.BasisSyntax, e.Reason), ins...)
}

// memberStore lowers an assignment whose target is a member of a value of no established type (an ExprOpaque with
// Recv and Sym.Name: v.name = y): the receiver, then for op= the member's old value read as the opaque target reads it,
// the value, and the store recorded not modelled with the member's name (memberSym), its inputs the receiver and
// the value stored, in that order. The member is never read by a plain store. Its value is the value stored.
func (l *lowerer) memberStore(e *ctree.Expr) model.ValIx {
	t := e.Target
	recv := l.Expr(t.Recv)
	sym := l.memberSym(t)
	prov := model.ProvOpen(model.BasisSyntax, t.Reason)
	var v model.ValIx
	if e.Op != model.OperatorInvalid {
		old := l.b.OpaqueValue(translate.OpaqueSpec{Row: l.opaqueRow(t.Row), Kind: model.OpaqueValue, Reason: t.Reason,
			Open: model.LayerValue | model.LayerCall, Site: l.site(t.Site), Sym: sym, Type: l.typ(t.Type)}, prov, recv)
		v = l.b.Ops().Operator(l.Head(e), e.Op, old, l.Expr(e.Y))
	} else {
		v = l.Expr(e.Y)
	}
	l.b.OpaqueStmt(translate.OpaqueSpec{Row: l.opaqueRow(t.Row), Kind: model.OpaqueRegion, Reason: t.Reason,
		Open: model.LayerValue | model.LayerCall, Site: l.site(e.Site), Sym: sym}, prov, recv, v)
	return v
}

// memberSym is the member an opaque expression names: Sym.Name, a member of a value of no established type, read (a
// field) or called (a method). It has no package and no owner: the name is all the source states. NoSym when the
// expression names none.
func (l *lowerer) memberSym(e *ctree.Expr) model.SymIx {
	if e.Class != "" && e.Sym.Name == "" {
		return l.b.Sym(translate.SymSpec{Kind: model.SymType, Pkg: l.env.Pkg, Name: e.Class})
	}
	if e.Sym.Name == "" {
		return model.NoSym
	}
	kind := model.SymField
	if e.Call {
		kind = model.SymMethod
	}
	return l.b.Sym(translate.SymSpec{Kind: kind, Name: e.Sym.Name})
}
