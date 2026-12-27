package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Store functions. A repository function whose store call runs a statement that is one of the function's own
// parameters (a logging wrapper's Get(dest, query, args...) handing query to the driver) states no statement itself:
// each call of the function is the store call, its statement what that call passes. Such a call is read as a store
// call in its own function — the statement operand the argument bound to the parameter, the statement's parameters
// the arguments bound to the parameters the inner call passes as statement parameters (a variadic parameter spread
// into the inner call: the elements the outer call packs) — and is a store function's store call in turn when it
// passes a parameter of its own. The inner call is read through its callers, not at itself; a store function no
// call reaches keeps its call, its statement a gap there.

// storeParam is store call sc of f when its statement is a parameter of f: the parameter's OpParam op; false otherwise.
func storeParam(f *fnInfo, sc storeCall) (model.OpIx, bool) {
	return paramOp(f.b, sc.op, sc.query)
}

// paramOp is the OpParam op the value in operand slot s of call c is, when it is a parameter on entry: the parameter
// itself, or a read of the local it defines when nothing else assigns that local.
func paramOp(b *model.Body, c model.OpIx, s uint32) (model.OpIx, bool) {
	v, ok := b.CallOperand(c, s)
	if !ok {
		return 0, false
	}
	return valueParam(b, v)
}

// elemParam is the OpParam op element e of the list literal in operand slot s of call c is (paramOp).
func elemParam(b *model.Body, c model.OpIx, s, e uint32) (model.OpIx, bool) {
	v, ok := b.CallOperand(c, s)
	if !ok || uint32(v) >= uint32(len(b.Ops.Kind)) {
		return 0, false
	}
	elems, ok := listElems(b, model.OpIx(v), c)
	if !ok || e >= uint32(len(elems)) {
		return 0, false
	}
	return valueParam(b, elems[e])
}

// valueParam is the OpParam op value v is (paramOp).
func valueParam(b *model.Body, v model.Operand) (model.OpIx, bool) {
	if uint32(v) >= uint32(len(b.Ops.Kind)) {
		return 0, false
	}
	o := &b.Ops
	if o.Kind[v] == model.OpParam {
		return model.OpIx(v), true
	}
	if o.Kind[v] != model.OpUse {
		return 0, false
	}
	local, at, found := o.A[v], model.OpIx(0), false
	for i, k := range o.Kind {
		if o.A[i] != local {
			continue
		}
		if k == model.OpDefine || k == model.OpAssign || k == model.OpAddrLocal {
			return 0, false // assigned in the body (or its address taken): not the parameter's value alone
		}
		if k == model.OpParam {
			at, found = model.OpIx(i), true
		}
	}
	return at, found
}

// siteSlot is the operand slot of call site site (op c of sf) whose value the site binds to the parameter at of
// callable fn; false when it binds none.
func (gr *Graph) siteSlot(site, fn uint32, at model.OpIx, sf *fnInfo, c model.OpIx) (uint32, bool) {
	arg, ok := gr.argAt(site, fn, at)
	if !ok {
		return 0, false
	}
	n := argCount(sf.b, c)
	for s := uint32(1); s < 3+n; s++ {
		if v, ok := sf.b.CallOperand(c, s); ok && sf.value(uint32(v)) == arg {
			return s, true
		}
	}
	return 0, false
}

// siteCall is wrapped store call sc of callable fn (f) read at call site site: the site's store call; false when the
// site binds no argument to the statement parameter.
func (pr *persistRun) siteCall(fn uint32, f *fnInfo, sc storeCall, at model.OpIx, site uint32) (*fnInfo, storeCall, bool) {
	gr := pr.gr
	sf, op, ok := gr.opOf(site)
	if !ok {
		return nil, storeCall{}, false
	}
	c := model.OpIx(op)
	q, ok := gr.siteSlot(site, fn, at, sf, c)
	if !ok {
		return nil, storeCall{}, false
	}
	out := storeCall{op: c, query: q, txOperand: model.NoIndex, table: model.NoIndex, fields: model.NoIndex, rows: model.NoIndex}
	for _, p := range sc.params {
		pa, isParam := paramOp(f.b, sc.op, p.slot)
		if p.elem != model.NoIndex {
			pa, isParam = elemParam(f.b, sc.op, p.slot, p.elem)
		}
		if !isParam {
			out.params = append(out.params, paramRef{slot: model.NoIndex, elem: model.NoIndex}) // a value of f's own: not bound at the site
			continue
		}
		s, bound := gr.siteSlot(site, fn, pa, sf, c)
		if !bound {
			s = model.NoIndex
		}
		out.params = append(out.params, paramRef{slot: s, elem: model.NoIndex})
	}
	if f.b.Ops.Flags[sc.op]&model.OpSpread != 0 {
		// the inner call spreads a slice: when it is f's variadic parameter, the site's packed elements continue the
		// statement's parameters
		if pa, isParam := paramOp(f.b, sc.op, 3+argCount(f.b, sc.op)-1); isParam {
			if s, bound := gr.siteSlot(site, fn, pa, sf, c); bound {
				for _, ps := range paramSlots(sf.b, c, s) {
					out.params = append(out.params, paramRef{slot: ps, elem: model.NoIndex})
				}
			}
		}
	}
	return sf, out, true
}
