package memgraph

import (
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A registration inside a wrapper (TASKS E-R2): goshs's CustomMux.Handle(pattern, handler) calls
// http.ServeMux.Handle(pattern, final), so the stored item's path is Handle's parameter, and every route is a call of
// Handle (or of HandleFunc, which passes its own parameter on). The wiring run expands such an item at each call
// that reaches it with a constant path: an instance holds the call, the path (split from its method token where the
// item's rule writes one) and the callables its handler argument is. Nothing is computed beyond the stored rows: the
// item's PathParam and HandlerParam (derive), the call rows into the function, each call's operands and the
// creation rows of the handler argument.

// wiringInst is one instance of an item.
type wiringInst struct {
	fn, op   uint32
	path     string
	method   model.RequestMethod
	handlers []uint32
}

// instFrame is one function to expand at: the parameter positions its path and handler are, and the handlers a
// deeper call already resolved (when the handler was no parameter there).
type instFrame struct {
	callee           uint32
	pathPos, handler uint32
	resolved         []uint32
}

// wiringInstances are the instances of item row i of callable c (f its facts), and whether they are complete: every
// call of each function on the way is a stored call, and each instance's path is a constant and its handler known.
func (gr *Graph) wiringInstances(c uint32, f *fnInfo, i uint32) (out []wiringInst, compl model.Completeness, why model.Reason) {
	w := &f.x.Wiring
	prefixed, method := w.MethodPrefixed[i] == 1, w.Method[i]
	compl = model.CompletenessExact
	open := func(r model.Reason) {
		if compl != model.CompletenessOpen {
			compl, why = model.CompletenessOpen, r
		}
	}
	type frameKey struct {
		callee, pathPos, handler uint32
		resolved                 string // the handlers a deeper call resolved, in order: two paths into one frame with
		// different resolved handlers are two frames, each keeping its instances
	}
	seen := map[frameKey]bool{}
	var walk func(fr instFrame)
	walk = func(fr instFrame) {
		key := frameKey{callee: fr.callee, pathPos: fr.pathPos, handler: fr.handler, resolved: fmt.Sprint(fr.resolved)}
		if seen[key] {
			return
		}
		seen[key] = true // a recursive wrapper: each (function, positions, resolved handlers) is expanded once
		if gr.callerSetOpen(fr.callee) {
			open(gr.callerReason(fr.callee)) // the reach run's reason, or its record's absence
		}
		for _, site := range gr.callsOfCallable(fr.callee) {
			gr.expandAt(site, fr, prefixed, walk, &out, open)
		}
	}
	handler := w.HandlerParam[i]
	if handler == model.NoIndex {
		// the handler reaching the registration is no parameter itself (goshs: the parameter wrapped by middleware in
		// a loop) but its stored object set holds one: the handler the caller passes is what the route serves,
		// through what wraps it
		handler = gr.flowParam(f, w.HandlerOp[i], w.HandlerSlot[i])
	}
	walk(instFrame{callee: c, pathPos: w.PathParam[i], handler: handler})
	for k := range out {
		if out[k].method == model.MethodAny && method.Valid() && method != model.MethodNone {
			out[k].method = method // the registration's own: no call gives one
		}
	}
	return out, compl, why
}

// callsOfCallable are the call values that run callable c: those whose stored call rows call it directly, then the
// calls through a function value each creation of c reaches as the callee (FamCreationCall, the reach record's
// reading of the value-flow record), each once. Whether these are all of c's calls is
// its caller set's (callerSetOpen).
func (gr *Graph) callsOfCallable(c uint32) []uint32 {
	var out []uint32
	seen := map[uint32]bool{}
	add := func(v uint32) {
		if !seen[v] {
			seen[v] = true
			out = append(out, v)
		}
	}
	gr.Rev.Edges(c, graphaccess.FamLink, func(e uint32) {
		v := gr.Rev.To[e]
		if !callKinds[gr.Rev.Kind[e]] || gr.Kinds[v] != KindValue {
			return
		}
		if gr.Rev.Aux[e]&model.AuxCreation == 0 {
			add(v)
			return
		}
		gr.Fwd.Edges(v, FamCreationCall, func(k uint32) { add(gr.Fwd.To[k]) })
	})
	return out
}

// expandAt expands frame fr at call site: an instance when the path argument is a constant there, a deeper frame
// when it is the caller's own parameter.
func (gr *Graph) expandAt(site uint32, fr instFrame, prefixed bool, walk func(instFrame), out *[]wiringInst,
	open func(model.Reason)) {
	caller := gr.Owner[site]
	_, op, ok := gr.opOf(site)
	if !ok {
		open(model.ReasonInternalFailure)
		return
	}
	handlers, handlerParam := fr.resolved, model.NoIndex
	if fr.handler != model.NoIndex {
		arg, err := gr.argumentOf(site, int(fr.handler))
		if err != nil {
			open(model.ReasonNotBuilt)
			return
		}
		if p, ok := gr.passedParam(arg); ok {
			handlerParam = p
		} else if handlers = gr.createdCallables(arg); len(handlers) == 0 {
			open(model.ReasonDynamicName)
		}
	}
	arg, err := gr.argumentOf(site, int(fr.pathPos))
	if err != nil {
		open(model.ReasonNotBuilt)
		return
	}
	if p, ok := gr.paramPosition(arg); ok {
		walk(instFrame{callee: caller, pathPos: p, handler: handlerParam, resolved: handlers})
		return
	}
	raw, ok := gr.stringLit(arg)
	if !ok {
		open(model.ReasonDynamicName)
		return
	}
	in := wiringInst{fn: caller, op: op, path: raw, method: model.MethodAny, handlers: handlers}
	if prefixed {
		if token, rest, cut := strings.Cut(raw, " "); cut {
			if m, known := catalog.RequestMethodOfToken(token); known {
				in.method, in.path = m, strings.TrimSpace(rest)
			}
		}
	}
	*out = append(*out, in)
}

// paramPosition is the position of the positional parameter value v is, directly or through its one Exact
// definition.
func (gr *Graph) paramPosition(v uint32) (uint32, bool) {
	f, op, ok := gr.opOf(v)
	if !ok {
		return 0, false
	}
	o := &f.b.Ops
	if o.Kind[op] == model.OpUse {
		def, found := uint32(0), false
		for r, to := range f.d.DefUse.To {
			if uint32(to) == op && f.d.DefUse.Reason[r] == model.DefUseExact && f.d.DefUse.From[r] != model.NoIndex {
				def, found = f.d.DefUse.From[r], true
			}
		}
		if !found || def >= uint32(len(o.Kind)) {
			return 0, false
		}
		op = def
	}
	if o.Kind[op] != model.OpParam || model.ParamKind(o.Sub[op]) != model.ParamPositional {
		return 0, false
	}
	return uint32(o.B[op]), true
}

// createdCallables are the callables value v makes as a function value (its creation rows), through as many
// conversions as the code writes (T(http.HandlerFunc(f))); a value met again makes none.
func (gr *Graph) createdCallables(v uint32) []uint32 {
	var out []uint32
	var seen []uint32
	for !slices.Contains(seen, v) {
		seen = append(seen, v)
		gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
			if callKinds[gr.Fwd.Kind[e]] && gr.Fwd.Aux[e]&model.AuxCreation != 0 && gr.Kinds[gr.Fwd.To[e]] == KindCallable {
				out = append(out, gr.Fwd.To[e])
			}
		})
		f, op, ok := gr.opOf(v)
		if len(out) > 0 || !ok || f.b.Ops.Kind[op] != model.OpConvert {
			return out
		}
		x, err := gr.operandOf(v, 0)
		if err != nil {
			return out
		}
		v = x
	}
	return out
}

// stringLit is the string constant value v is.
func (gr *Graph) stringLit(v uint32) (string, bool) {
	f, op, ok := gr.opOf(v)
	if !ok || f.b.Ops.Kind[op] != model.OpLiteral {
		return "", false
	}
	l := model.LitIx(f.b.Ops.A[op])
	if int(l) >= len(f.b.Lits.Kind) || f.b.Lits.Kind[l] != model.LitString || f.b.Lits.Text[l] == model.NoStr {
		return "", false
	}
	return f.b.Strings.At(f.b.Lits.Text[l]), true
}

// packInstances appends item node it's instances to rec (an item whose path is no parameter has none, InstCompl
// Invalid).
func (gr *Graph) packInstances(rec *model.WiringRecord, strs *model.Interner, it uint32) {
	c := gr.Owner[it]
	f := gr.fns[c]
	i := gr.Local(it)
	w := &f.x.Wiring
	off := uint32(len(rec.InstFn))
	if w.PathParam[i] == model.NoIndex {
		rec.Inst = append(rec.Inst, model.Span{Off: off})
		rec.InstCompl, rec.InstReason = append(rec.InstCompl, model.CompletenessInvalid), append(rec.InstReason, model.ReasonInvalid)
		return
	}
	insts, compl, why := gr.wiringInstances(c, f, i)
	for _, in := range insts {
		rec.InstFn, rec.InstOp = append(rec.InstFn, in.fn), append(rec.InstOp, in.op)
		rec.InstPath, rec.InstMethod = append(rec.InstPath, strs.Intern(in.path)), append(rec.InstMethod, in.method)
		rec.InstHandlers = append(rec.InstHandlers, model.Span{Off: uint32(len(rec.InstHandlerTo)), N: uint32(len(in.handlers))})
		rec.InstHandlerTo = append(rec.InstHandlerTo, in.handlers...)
	}
	rec.Inst = append(rec.Inst, model.Span{Off: off, N: uint32(len(insts))})
	rec.InstCompl, rec.InstReason = append(rec.InstCompl, compl), append(rec.InstReason, why)
}

// flowParam is the position of the one positional parameter the value at operand slot of op reaches back to over
// its definitions and merges (final := handler; final = mw(final) in a loop: handler); model.NoIndex when none or
// several, or the slot is none.
func (gr *Graph) flowParam(f *fnInfo, op model.OpIx, slot uint32) uint32 {
	if slot == 0 {
		return model.NoIndex
	}
	v, err := gr.operandOf(f.value(uint32(op)), slot)
	if err != nil {
		return model.NoIndex
	}
	found, several := model.NoIndex, false
	seen := map[uint32]bool{}
	queue := []uint32{v}
	for len(queue) > 0 { // within one function: its values bound the walk
		n := queue[0]
		queue = queue[1:]
		if seen[n] {
			continue
		}
		seen[n] = true
		if p, ok := gr.paramPosition(n); ok {
			if found == model.NoIndex {
				found = p
			} else if found != p {
				several = true
			}
			continue
		}
		for _, fam := range []graphaccess.Family{graphaccess.FamDefUse, graphaccess.FamMerge, graphaccess.FamOperand} {
			gr.Rev.Edges(n, fam, func(e uint32) {
				if fam != graphaccess.FamOperand || gr.isDefine(gr.Rev.To[e], n) {
					queue = append(queue, gr.Rev.To[e])
				}
			})
		}
	}
	if several {
		return model.NoIndex
	}
	return found
}

// isDefine reports whether value m is the value op n (a Define or Assign of a local) gives its local: n's operand.
func (gr *Graph) isDefine(m, n uint32) bool {
	f, op, ok := gr.opOf(n)
	if !ok {
		return false
	}
	k := f.b.Ops.Kind[op]
	return (k == model.OpDefine || k == model.OpAssign) && gr.Owner[m] == gr.Owner[n]
}

// passedParam is the position of the positional parameter value v passes on, directly or through as many
// conversions as the code writes (HandleFunc passes its http.HandlerFunc on as an http.Handler); a value met again
// passes none.
func (gr *Graph) passedParam(v uint32) (uint32, bool) {
	var seen []uint32
	for !slices.Contains(seen, v) {
		seen = append(seen, v)
		if p, ok := gr.paramPosition(v); ok {
			return p, true
		}
		f, op, ok := gr.opOf(v)
		if !ok || f.b.Ops.Kind[op] != model.OpConvert {
			return 0, false
		}
		x, err := gr.operandOf(v, 0)
		if err != nil {
			return 0, false
		}
		v = x
	}
	return 0, false
}
