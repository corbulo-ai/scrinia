package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/translate"
	"github.com/corbulo-ai/scrinia/internal/translate/treesitter"
)

// selector is X.selector of a function (4 bytes of its signature's hash), a custom error (the same) or an event
// (its topic0, 32 bytes) (Solidity documentation, "Members of Function Types", "Errors", "Events"): a constant.
func (x *bx) selector(n, obj treesitter.Node) (model.ValIx, bool) {
	if c, ok := x.namedFunction(obj); ok {
		ps, _ := x.sigOf(c)
		if sig, ok := x.p.signature(c.f.Name, ps); ok {
			return x.hashConst(n, sig, 4), true
		}
		return model.NoOp, false
	}
	ref, why := x.p.lookupType(x.f, x.tk.contract, x.path(obj))
	if why != model.ReasonInvalid || ref.kind != declError && ref.kind != declEvent {
		return model.NoOp, false
	}
	sig, ok := x.recordSignature(ref)
	if !ok {
		return model.NoOp, false
	}
	if ref.kind == declEvent {
		return x.hashConst(n, sig, 32), true
	}
	return x.hashConst(n, sig, 4), true
}

// recordSignature is an error's or event's canonical signature.
func (x *bx) recordSignature(ref typeRef) (string, bool) {
	tf := x.p.typeOfName(ref.file, ref.owner, ref.name)
	if tf == nil {
		return "", false
	}
	var ps []*st
	for _, f := range tf.Fields {
		ps = append(ps, x.p.stText(f.Type, ref.file, ref.owner, ""))
	}
	return x.p.signature(ref.name, ps)
}

// emit is `emit E(args);` (Solidity documentation, "Events"): the event's record — a fresh value of its type (the
// TypeDecl.Event declaration; its indexed parameters are the log's topics, DeclIndexed) with its parameters written
// from the arguments — logged by the builtin emit, with topic0 (the signature's Keccak-256, a constant) first unless
// the event is anonymous.
func (x *bx) emit(n treesitter.Node) {
	var name treesitter.Node
	var args []arg
	for _, c := range x.named(n) {
		if x.w.kind(c) == "call_argument" {
			if sa := x.named(c); len(sa) > 0 && x.w.kind(sa[0]) == "call_struct_argument" {
				for _, a := range sa {
					nm, _ := a.Field(x.fl.name)
					v, _ := a.Field(x.fl.value)
					args = append(args, arg{n: v, name: x.w.text(nm)})
				}
				continue
			}
			args = append(args, arg{n: c})
			continue
		}
		name = c
	}
	ref, why := x.p.lookupType(x.f, x.tk.contract, x.path(name))
	if why != model.ReasonInvalid || ref.kind != declEvent {
		if why == model.ReasonInvalid {
			why = model.ReasonTypeCheckError
		}
		text := x.path(name)
		sym := x.b.Sym(translate.SymSpec{Kind: model.SymUnknown, Pkg: ref.pkg, Name: text})
		x.b.Unresolved(model.UnresolvedType, text, why, x.site(name), sym, model.NoOp)
		var in []model.ValIx
		for _, a := range args {
			in = append(in, x.expr(a.n))
		}
		x.opaqueStmtWhy(n, rEmit, why, in...)
		return
	}
	// an event's name may be overloaded (one per parameter list): the declaration of the arguments' count
	var tfs []*typeFact
	if h := x.p.headers[ref.file]; h != nil {
		for i := range h.Types {
			if t := &h.Types[i]; t.Kind == declEvent && t.Owner == ref.owner && t.Name == ref.name && len(t.Fields) == len(args) {
				tfs = append(tfs, t)
			}
		}
	}
	if len(tfs) != 1 {
		var in []model.ValIx
		for _, a := range args {
			in = append(in, x.expr(a.n))
		}
		x.pendingNode(n, rDispatchedCall)
		x.opaqueStmtKeep(n, rDispatchedCall, in...)
		return
	}
	tf := tfs[0]
	overloaded := false
	if h := x.p.headers[ref.file]; h != nil {
		k := 0
		for i := range h.Types {
			if t := &h.Types[i]; t.Kind == declEvent && t.Owner == ref.owner && t.Name == ref.name {
				k++
			}
		}
		overloaded = k > 1
	}
	// an overloaded event's record type names it by owner and name: every overload (as an overloaded function's call)
	rec := x.recordValue(n, ref, tf, args, overloaded)
	var vals []model.ValIx
	if !tf.Anonymous {
		var ps []*st
		for _, f := range tf.Fields {
			ps = append(ps, x.p.stText(f.Type, ref.file, ref.owner, ""))
		}
		if sig, ok := x.p.signature(ref.name, ps); ok {
			vals = append(vals, x.hashConst(n, sig, 32))
		}
	}
	vals = append(vals, rec)
	x.builtinCallOf(n, name, "", "emit", tVoid, vals)
	x.ctxRow(n, rEmit)
}

// opaqueStmtWhy records a statement that does not translate for a reason other than NotBuilt.
func (x *bx) opaqueStmtWhy(n treesitter.Node, row uint16, why model.Reason, inputs ...model.ValIx) {
	x.b.OpaqueStmt(translate.OpaqueSpec{Row: translate.Row{No: row}, Kind: model.OpaqueRegion, Reason: why,
		Open: model.LayerValue | model.LayerCall | model.LayerControl, Site: x.site(n), Sym: model.NoSym}, open(why), inputs...)
}
