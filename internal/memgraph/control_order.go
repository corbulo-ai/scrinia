package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// callsBeforeDefer are the call-layer nodes (callables and dispatch nodes) that callable f's calls name only from
// ops that cannot run after the deferred call at node site is registered (Derived.BeforeDefer): a panic they raise
// unwinds before the deferred call exists, so it never reaches that call's recover. The site's own call targets are
// the deferred callable: a panic it raises itself is never a value of its own recover. A call-layer node an op after
// the site also names, or one no op of f names, is kept.
func (gr *Graph) callsBeforeDefer(f *fnInfo, site uint32) map[uint32]bool {
	bd := &f.d.BeforeDefer
	d := model.OpIx(site - f.value(0))
	lo, found := slices.BinarySearch(bd.Defer, d)
	if !found {
		return nil // no op runs only before the site
	}
	before := make([]bool, len(f.b.Ops.Kind))
	for r := lo; r < len(bd.Defer) && bd.Defer[r] == d; r++ {
		if op := bd.Op[r]; int(op) < len(before) {
			before[op] = true
		}
	}
	early, after := map[uint32]bool{}, map[uint32]bool{}
	for i := range f.b.Ops.Kind {
		set := after
		if before[i] {
			set = early
		}
		gr.Fwd.Edges(f.value(uint32(i)), graphaccess.FamLink, func(k uint32) {
			if x := gr.Fwd.To[k]; callKinds[gr.Fwd.Kind[k]] && gr.Kinds[x] == KindCallable && callFlags(gr.Fwd.Kind[k], gr.Fwd.Aux[k])&model.AuxCreation == 0 {
				set[x] = true
			}
		})
	}
	for x := range after {
		delete(early, x)
	}
	return early
}

// noValueFlags marks (FlagNoValue) each op value of f that yields no value by its stored type (NoType, or a tuple of
// no results), and each call value of f, with each Extract of its results, whose call never returns by the stored
// rows: an Exact cut row of a leaving kind (a Hook row may return, an Invalid row is unknown, and both are Open), or
// call rows that all name a dispatch node whose candidate set is closed and empty.
func (gr *Graph) noValueFlags(f *fnInfo) {
	ty := &f.b.Types
	for i, t := range f.b.Ops.Type {
		if t == model.NoType || (int(t) < len(ty.Kind) && ty.Kind[t] == model.TypeTuple && ty.Members[t].N == 0) {
			gr.Flags[f.value(uint32(i))] |= FlagNoValue
		}
	}
	mark := func(v uint32) {
		gr.Flags[v] |= FlagNoValue
		gr.Fwd.Edges(v, graphaccess.FamOperand, func(e uint32) {
			if x := gr.Fwd.To[e]; gr.Fwd.Slot[e] == 0 && gr.Kinds[x] == KindValue && gr.Op[x] == model.OpExtract {
				gr.Flags[x] |= FlagNoValue
			}
		})
	}
	if f.d != nil && f.d.Head.Status == model.DeriveComplete {
		ct := &f.d.Cuts
		for r, op := range ct.Op {
			if k := ct.Kind[r]; uint32(op) < uint32(len(f.b.Ops.Kind)) && ct.Prov[r].Compl == model.CompletenessExact &&
				k.Valid() && k != model.LeaveHook {
				mark(f.value(uint32(op)))
			}
		}
	}
	for i, k := range f.b.Ops.Kind {
		if k != model.OpCall {
			continue
		}
		v := f.value(uint32(i))
		rows, empty := 0, 0
		gr.Fwd.Edges(v, graphaccess.FamLink, func(e uint32) {
			x := gr.Fwd.To[e]
			if !callKinds[gr.Fwd.Kind[e]] || callFlags(gr.Fwd.Kind[e], gr.Fwd.Aux[e])&model.AuxCreation != 0 {
				return
			}
			rows++
			if gr.Kinds[x] != KindCallable || gr.Fn(x) || gr.cl.Nodes.Kind[x] != model.LinkUnitDispatch {
				return
			}
			cands := 0
			gr.callRows(&gr.Fwd, x, gr.codeAt(v), func(uint32) { cands++ })
			if cands == 0 && closedCompl(gr.cl.Nodes.Compl[x]) { // an open set with no candidate stored may run code outside
				empty++
			}
		})
		if rows > 0 && rows == empty {
			mark(v)
		}
	}
}
