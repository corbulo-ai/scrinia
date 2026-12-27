package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// creationTargets visits each repository callable the value op made at node made is: a creation row into the
// callable itself, or a creation row into a dispatch node (an interface method value: link's KInterface creation
// row) and each candidate of that node. open reports that the target is a candidate of a set that is not closed:
// the creation row is Open, or the dispatch node's candidate set is (an implementer outside the repository may be
// what the value is). A callable whose facts are absent is visited too: its values carry FlagAbsent, so a
// question reaching it names the failure (its absent break), never skips it.
func (gr *Graph) creationTargets(made uint32, visit func(t uint32, open bool)) {
	seen := map[uint32]bool{}
	one := func(t uint32, open bool) {
		if gr.Fn(t) && !seen[t] {
			seen[t] = true
			visit(t, open)
		}
	}
	gr.Fwd.Edges(made, graphaccess.FamLink, func(e uint32) {
		t := gr.Fwd.To[e]
		if !callKinds[gr.Fwd.Kind[e]] || callFlags(gr.Fwd.Kind[e], gr.Fwd.Aux[e])&model.AuxCreation == 0 || gr.Kinds[t] != KindCallable {
			return
		}
		open := gr.Fwd.Compl[e] == model.CompletenessOpen
		if gr.Fn(t) {
			one(t, open)
			return
		}
		open = open || !closedCompl(gr.cl.Nodes.Compl[t])
		gr.callRows(&gr.Fwd, t, gr.codeAt(made), func(r uint32) { one(gr.Fwd.To[r], open) })
	})
}

// callTakers visits the values of the call at node site taking its result slot j: the call's own value for slot 0,
// each Extract of slot j (derived.go's consumers, at a call given by its node).
func (gr *Graph) callTakers(site, j uint32, visit func(c uint32)) {
	if j == 0 {
		visit(site)
	}
	f := gr.fns[gr.Owner[site]]
	gr.Fwd.Edges(site, graphaccess.FamOperand, func(e uint32) {
		x := gr.Fwd.To[e]
		if gr.Fwd.Slot[e] == 0 && gr.Kinds[x] == KindValue && gr.Op[x] == model.OpExtract && uint32(f.b.Ops.B[gr.Local(x)]) == j {
			visit(x)
		}
	})
}

// dispatchCandidates visits each callable with facts the call at node v reaches through a dispatch node
// its call row names (link's row into a call-layer node that is not itself a callable with facts), with that node's
// completeness and reason and the candidate row's kind: the candidates the dispatch hubs' FamRet and FamArg rows bind
// by position (dispatch_hub.go). openRow is the call row's own reason when that row is Open (the call's resolution to
// the node rests on a type the language does not check), ReasonInvalid otherwise. Read from the stored rows, so every
// load phase follows the same candidates. Every candidate is visited, with its decision (reach, the candidate row's flag): the rows a
// visitor binds carry it, so each question applies its code to them (candidateRuns). back is the operand whose method
// a library calls by the call row (backSlot).
func (gr *Graph) dispatchCandidates(v uint32, visit func(tf *fnInfo, kind model.EdgeKind, compl model.Completeness, reason, openRow model.Reason, reach uint8, back uint32)) {
	gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
		x := gr.Fwd.To[k]
		if !callKinds[gr.Fwd.Kind[k]] || gr.Kinds[x] != KindCallable || gr.Fn(x) {
			return
		}
		compl, reason := gr.cl.Nodes.Compl[x], gr.cl.Nodes.Reason[x]
		openRow := model.ReasonInvalid
		if gr.Fwd.Compl[k] == model.CompletenessOpen {
			openRow = gr.Fwd.Reason[k]
		}
		gr.callRows(&gr.Fwd, x, WithTestCode, func(r uint32) {
			if tf := gr.fns[gr.Fwd.To[r]]; tf != nil {
				visit(tf, gr.Fwd.Kind[r], compl, reason, openRow, gr.Fwd.Flag[r], backSlot(gr.Fwd.Kind[k], gr.Fwd.Aux[k]))
			}
		})
	})
}

// closedCompl reports whether a completeness states every candidate (one proven target, or a closed set).
func closedCompl(c model.Completeness) bool {
	return c == model.CompletenessExact || c == model.CompletenessClosedSet
}

// localValueCompl is the completeness of the rows of an indirect call resolved inside its function (derive across's
// FuncValues): exact when the callee value is one value made there and nothing else (made rows of the call, one
// target), a closed set's member when it is one of several and nothing else, Open when it may also come from outside
// the function (only: the call's Resolve row is ResolveLocal with no reason) or when a target is a candidate of a set
// that is not closed (open: creationTargets).
func localValueCompl(only, open bool, made, targets int) model.Completeness {
	switch {
	case !only || open:
		return model.CompletenessOpen
	case made == 1 && targets == 1:
		return model.CompletenessExact
	default:
		return model.CompletenessClosedSet
	}
}

// valueCallees visits the call-layer nodes the local function-value rows of call node site name: per value made in
// the calling function that the callee value can be (derive across's FuncValues rows of the call), each creation
// row's target — a callable, or the dispatch node of an interface method value — with the made value's form and the
// completeness localCallRows gives the call's rows. A call through a function value has no call row of its own (its
// link row is the fallback's), so a load-time join that needs the callees of a call reads them here; a callee
// resolved only across functions (FlagIndirect) is no row here: it is the question's (indirect_edges.go).
func (gr *Graph) valueCallees(site uint32, visit func(t uint32, form model.FuncRefForm, compl model.Completeness)) {
	if gr.Kinds[site] != KindValue || !gr.hasFallback(site) {
		return // only an indirect call has a fallback row
	}
	f := gr.fns[gr.Owner[site]]
	if f == nil || f.absent {
		return
	}
	x, b, i := f.x, f.b, gr.Local(site)
	only := false
	if r, ok := cellbind.ResolveRow(x, i); ok {
		only = x.Resolve.Kinds[r] == model.ResolveLocal && x.Resolve.Reason[r] == model.ReasonInvalid
	}
	lo, hi := cellbind.FuncValueRows(x, i) // the call's rows, read as a run: both tables are in call order
	made := hi - lo
	for r := lo; r < hi; r++ {
		m := uint32(x.FuncValues.Made[r])
		form := model.FuncRefInvalid
		if b.Ops.Kind[m] == model.OpFuncRef {
			form = model.FuncRefForm(b.Ops.Sub[m])
		}
		var ts []uint32
		open := false
		gr.Fwd.Edges(f.value(m), graphaccess.FamLink, func(e uint32) {
			if t := gr.Fwd.To[e]; callKinds[gr.Fwd.Kind[e]] && callFlags(gr.Fwd.Kind[e], gr.Fwd.Aux[e])&model.AuxCreation != 0 && gr.Kinds[t] == KindCallable {
				ts = append(ts, t)
				open = open || gr.Fwd.Compl[e] == model.CompletenessOpen || !gr.Fn(t) && !closedCompl(gr.cl.Nodes.Compl[t])
			}
		})
		compl := localValueCompl(only, open, made, len(ts))
		for _, t := range ts {
			visit(t, form, compl)
		}
	}
}

// hasFallback reports whether call node n has a fallback row (FamFallbackOf: a call through a function value).
func (gr *Graph) hasFallback(n uint32) bool {
	some := false
	gr.Fwd.Edges(n, FamFallbackOf, func(uint32) { some = true })
	return some
}

// captureObject is the callee's Objects row of the cell a capture takes from f: the ObjCapture at the
// callee's capture op the stored link capture row (an EdgeVCaptureIn row at the creation op, its Aux the
// position) names. ok is false when the row or the object is absent.
func (gr *Graph) captureObject(f, g *fnInfo, cp cellbind.Capture) (uint32, bool) {
	op, ok := gr.captureOp(f, g, cp)
	if !ok {
		return 0, false
	}
	for m := range g.x.Objects.Kind {
		if g.x.Objects.Kind[m] == model.ObjCapture && uint32(g.x.Objects.Op[m]) == op {
			return uint32(m), true
		}
	}
	return 0, false
}

// captureOp is g's capture op index of position pos of the closure f's creation op makes.
func (gr *Graph) captureOp(f, g *fnInfo, cp cellbind.Capture) (uint32, bool) {
	found, op := false, uint32(0)
	gr.Fwd.Edges(f.value(cp.Create), graphaccess.FamLink, func(e uint32) {
		if !found && gr.Fwd.Kind[e] == model.EdgeVCaptureIn && gr.Fwd.Aux[e] == cp.Pos {
			if n := gr.Fwd.To[e]; n >= g.off[0] && n < g.off[0]+g.n[0] {
				op, found = n-g.off[0], true
			}
		}
	})
	return op, found
}

// closureOf reports whether g is the callable the creation op names (its creation row's target).
func (gr *Graph) closureOf(f *fnInfo, create uint32, g *fnInfo) bool {
	found := false
	gr.Fwd.Edges(f.value(create), graphaccess.FamLink, func(e uint32) {
		if gr.Fwd.Kind[e] == model.EdgeKStatic && gr.Fwd.Aux[e]&model.AuxCreation != 0 && gr.Fwd.To[e] < uint32(len(gr.fns)) {
			found = found || gr.fns[gr.Fwd.To[e]] == g
		}
	})
	return found
}

// bindCallees visits the repository callees with facts of call node site: a static row's callee, each candidate of a
// dispatch node a row names (viaSet), each with the operand whose method it is where a library calls it by the row
// (back), and the callables a call through a function value can call by its local function-value rows (valueCallees;
// viaSet unless the row is exact). A method expression's callee is not visited: its first argument is the receiver, so
// its arguments sit one position off a direct call's; its entry reads are Open (valueCalledUnbound). A callee only
// resolved across functions is no row here (valueCalledUnbound).
func (gr *Graph) bindCallees(site uint32, visit func(c callee)) {
	seen := map[[2]uint32]bool{}
	one := func(t uint32, viaSet bool, back uint32) {
		k := [2]uint32{t, back}
		if !gr.Fn(t) || seen[k] {
			return
		}
		seen[k] = true
		if g := gr.fns[t]; !g.absent {
			visit(callee{f: g, viaSet: viaSet, back: back})
		}
	}
	gr.Fwd.Edges(site, graphaccess.FamLink, func(k uint32) {
		t := gr.Fwd.To[k]
		if !callKinds[gr.Fwd.Kind[k]] || gr.Kinds[t] != KindCallable {
			return
		}
		back := backSlot(gr.Fwd.Kind[k], gr.Fwd.Aux[k])
		if gr.Fn(t) {
			one(t, false, back)
			return
		}
		gr.callRows(&gr.Fwd, t, gr.codeAt(site), func(r uint32) { one(gr.Fwd.To[r], true, back) })
	})
	gr.valueCallees(site, func(t uint32, form model.FuncRefForm, compl model.Completeness) {
		if form == model.FuncRefMethodExpr {
			return
		}
		if gr.Fn(t) {
			one(t, compl != model.CompletenessExact, noSlot)
			return
		}
		gr.callRows(&gr.Fwd, t, gr.codeAt(site), func(r uint32) { one(gr.Fwd.To[r], true, noSlot) })
	})
}

// valueCalledUnbound marks the callables some call binds no entry row for although it calls them: a method
// expression's callee (bindCallees does not visit it), and every callable an indirect call resolved across functions
// calls (the reach run's Indirect: such a call's callees are the question's, no load-time join sees the call). Their
// parameter objects' entry decisions are Open (decideEntry). Read once per load, before the cell rows.
func (gr *Graph) valueCalledUnbound() map[uint32]bool {
	out := map[uint32]bool{}
	if gr.reach != nil {
		for c, ind := range gr.reach.Indirect {
			if ind != 0 {
				out[uint32(c)] = true
			}
		}
	}
	for _, f := range gr.fns {
		if f == nil || f.absent {
			continue
		}
		for _, call := range f.x.FuncValues.Call {
			gr.valueCallees(f.value(uint32(call)), func(t uint32, form model.FuncRefForm, _ model.Completeness) {
				if form != model.FuncRefMethodExpr {
					return
				}
				if gr.Fn(t) {
					out[t] = true
					return
				}
				// every candidate: a mark that opens a parameter's entry decision is only ever more open
				gr.callRows(&gr.Fwd, t, WithTestCode, func(r uint32) { out[gr.Fwd.To[r]] = true })
			})
		}
	}
	return out
}
