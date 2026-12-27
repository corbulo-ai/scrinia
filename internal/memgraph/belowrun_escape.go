package memgraph

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The below run's callee escape summary (model.BelowRecord.Kept, Held, Fresh): per callable, which objects handed in
// through its parameters, receiver and captures it keeps (an object handed in may stay reachable by other code after
// the call returns), which of them a library-written cell carried in is read only where the memory follow reaches
// (the held-write fact's callee part, calleeKept), and which result slots return an object it makes and keeps from
// other code. Bottom-up over the call layer, from each callable's stored origin rows (derive across), never from
// source. One rule decides whether a row hands an object on, the held-write fact's (libheld.go objectsKept): any row
// that may hold the object or one related to it (inside or around it) hands it on — a store, a capture, an operand
// of a library or opaque call, of a call with a gap, of a call the follow does not enter, a return — but an access
// of it and a hand-over of it to a call whose every callee the follow enters (followEnters). For the escape (the
// identity: identity mode) a copy of an aggregate hands on no address, an aggregate held in place in the object may
// be handed to such a call too, and a returned object made here is the result:
//   - an object is kept when such a row hands it on, or a callee it is handed to keeps it (propagated over the
//     hand-overs until nothing changes, so a cycle of calls ends);
//   - it is held (the held-write fact) when no row hands it on in the held-write sense and every read and op of the
//     callable is modelled (readsModelled);
//   - a result slot is fresh when every value every return exit returns in it is an allocation or a local's storage
//     the callable makes, or a call's result whose every callee returns a fresh object in that slot, and none of
//     them is kept (the greatest such assignment: a slot is dropped until nothing changes).
// A caller reads the summary of a call's callees: an object a call's fresh result names is no object any code held
// before the call, and none holds it after (memcontained.go); a library-written cell enters a callee at a held object
// alone (memforward_calls.go libCalleeKept).

// escapeFn is one callable's part of the summary: its objects of interest with their direct keeping and their
// bindings to callee objects, its held objects, and per result slot the returned objects.
type escapeFn struct {
	kept    map[uint32]bool       // object → kept
	held    []uint32              // the parameter and capture objects the held-write fact holds in it
	binds   []fwdBind             // an object of interest handed to a callee's parameter or capture object
	returns map[uint32][]escRet   // result slot → the returned objects
	results map[uint32][]resultOf // a returned call result object → the call's callees and slot
}

// escRet is a returned object, and whether it is one the callable makes (an allocation or a local's storage).
type escRet struct {
	obj  uint32
	made bool
}

// resultOf is a callee whose result slot a returned call result object is; any false: the call's callees are not
// all repository callables with facts.
type resultOf struct {
	callee, slot uint32
	any          bool
}

// escapeSummary fills rec's Kept, Held and Fresh columns; it returns its steps.
func (gr *Graph) escapeSummary(ctx context.Context, rec *model.BelowRecord) (int64, error) {
	n := len(gr.cl.Nodes.Unit)
	var work int64
	fns := make([]*escapeFn, n)
	for c, f := range gr.fns {
		if err := ctx.Err(); err != nil {
			return 0, err
		}
		if f == nil || f.absent {
			continue
		}
		fns[c] = gr.escapeOf(f, &work)
	}
	type pair struct{ fn, obj uint32 }
	up := map[pair][]pair{} // a callee object → the caller objects bound to it
	var queue []pair
	for c, e := range fns {
		if e == nil {
			continue
		}
		for _, b := range e.binds {
			work++
			k := pair{b.callee, b.obj}
			up[k] = append(up[k], pair{uint32(c), b.from})
		}
		for o, k := range e.kept {
			if k {
				queue = append(queue, pair{uint32(c), o})
			}
		}
	}
	for len(queue) > 0 {
		p := queue[0]
		queue = queue[1:]
		for _, q := range up[p] {
			work++
			if e := fns[q.fn]; e != nil && !e.kept[q.obj] {
				e.kept[q.obj] = true
				queue = append(queue, q)
			}
		}
	}
	// fresh slots: start from every slot whose returned objects are made or call results, drop until nothing changes
	fresh := make([]map[uint32]bool, n)
	for c, e := range fns {
		if e == nil {
			continue
		}
		for s, rs := range e.returns {
			ok := len(rs) > 0
			for _, r := range rs {
				work++
				_, isResult := e.results[r.obj]
				ok = ok && (r.made || isResult) && !e.kept[r.obj]
			}
			if ok {
				if fresh[c] == nil {
					fresh[c] = map[uint32]bool{}
				}
				fresh[c][s] = true
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for c, e := range fns {
			for s := range fresh[c] {
				for _, r := range e.returns[s] {
					ok := true
					for _, ro := range e.results[r.obj] {
						work++
						ok = ok && ro.any && fresh[ro.callee][ro.slot]
					}
					if !ok {
						delete(fresh[c], s)
						changed = true
						break
					}
				}
			}
		}
	}
	rec.Kept, rec.Held, rec.Fresh = make([]model.Span, n), make([]model.Span, n), make([]model.Span, n)
	for c := range n {
		var kept, held, slots []uint32
		if e := fns[c]; e != nil {
			for o, k := range e.kept {
				if k {
					kept = append(kept, o)
				}
			}
			held = e.held
		}
		for s := range fresh[c] {
			slots = append(slots, s)
		}
		sortU32(kept)
		sortU32(held)
		sortU32(slots)
		var err error
		if rec.Kept[c], rec.KeptObj, err = appendRun(rec.KeptObj, kept); err != nil {
			return 0, err
		}
		if rec.Held[c], rec.HeldObj, err = appendRun(rec.HeldObj, held); err != nil {
			return 0, err
		}
		if rec.Fresh[c], rec.FreshSlot, err = appendRun(rec.FreshSlot, slots); err != nil {
			return 0, err
		}
		work += int64(len(kept) + len(held) + len(slots))
	}
	return work, nil
}

// appendRun appends vs to col and returns their run.
func appendRun(col, vs []uint32) (model.Span, []uint32, error) {
	off, err := u32(len(col))
	if err != nil {
		return model.Span{}, nil, err
	}
	return model.Span{Off: off, N: uint32(len(vs))}, append(col, vs...), nil
}

// escapeOf is f's part of the summary.
func (gr *Graph) escapeOf(f *fnInfo, work *int64) *escapeFn {
	x, b := f.x, f.b
	e := &escapeFn{kept: map[uint32]bool{}, returns: map[uint32][]escRet{}, results: map[uint32][]resultOf{}}
	var ins []uint32 // the objects of interest
	interest := map[uint32]bool{}
	add := func(o uint32) {
		if !interest[o] {
			interest[o] = true
			ins = append(ins, o)
		}
	}
	for m := range x.Objects.Kind {
		if k := x.Objects.Kind[m]; k == model.ObjParam || k == model.ObjCapture {
			add(uint32(m))
		}
	}
	for k := range x.Returns.Slot {
		set, s := x.Returns.Set[k], x.Returns.Slot[k]
		if x.Sets.Reason[set] != model.ReasonInvalid {
			e.returns[s] = append(e.returns[s], escRet{obj: model.NoIndex}) // an Open returned set: no object known
			continue
		}
		for _, m := range cellbind.Members(x, set) {
			*work++
			add(m)
			kind := x.Objects.Kind[m]
			e.returns[s] = append(e.returns[s], escRet{obj: m, made: kind == model.ObjAlloc || kind == model.ObjStorage})
			if kind == model.ObjResult {
				if _, ok := e.results[m]; !ok {
					e.results[m] = gr.resultCallees(f, uint32(x.Objects.Op[m]))
				}
			}
		}
	}
	if len(ins) == 0 {
		return e
	}
	cl := gr.heldLayerOf(f)
	modelled := readsModelled(b, x) == heldYes
	for _, o := range ins {
		*work += int64(len(x.Origins.Op))
		kind := x.Objects.Kind[o]
		id := cl
		id.identity = true
		id.ownReturn = kind != model.ObjParam && kind != model.ObjCapture // a returned object made here is the result
		e.kept[o] = objectsKept(b, x, []uint32{o}, model.NoIndex, id) != heldYes
		if (kind == model.ObjParam || kind == model.ObjCapture) && modelled && objectsKept(b, x, []uint32{o}, model.NoIndex, cl) == heldYes {
			e.held = append(e.held, o)
		}
	}
	// the hand-overs the identity rule leaves to the callee's summary: each object of interest bound to the callee's
	// parameter object
	for _, o := range ins {
		*work += int64(len(x.Origins.Op))
		gr.handedTo(f, o, cl, func(_, callee, pm uint32) {
			e.binds = append(e.binds, fwdBind{from: o, callee: callee, obj: pm})
		})
	}
	return e
}

// handedTo visits, for object o of f, each callee parameter object the identity rule leaves o's hand-over to (the
// callee's summary decides it): an argument naming o handed to a call the follow enters (identityHanded), bound to
// the callee's parameter at that slot; a method bound to o that f runs itself (boundRun), o bound to the receiver of
// each method its running calls and ranges run. f's rule view is cl.
func (gr *Graph) handedTo(f *fnInfo, o uint32, cl heldLayer, visit func(op, callee, pm uint32)) {
	b, x := f.b, f.x
	cl.identity = true
	objs := []uint32{o}
	bindAt := func(site uint32, slot int) {
		gr.bindCallees(site, func(c callee) {
			if pm, ok := c.param(slot); ok {
				visit(gr.Local(site), gr.callableOf(c.f), pm)
			}
		})
	}
	or := &x.Origins
	for r := range or.Op {
		op, slot, set := or.Op[r], or.Operand[r], or.Set[r]
		switch {
		case or.Copy[r] != 0:
		case identityHanded(b, x, op, slot, set, objs, cl):
			bindAt(f.value(uint32(op)), int(slot))
		case slot == cellbind.SlotB && b.Ops.Kind[op] == model.OpFuncRef && boundRun(b, x, op, slot, set, objs, cl):
			for _, c := range runSites(b, uint32(op)) {
				bindAt(f.value(c), cellbind.SlotB)
			}
		}
	}
}

// runSites are the ops of body b that run the function op's value is: a call whose callee it is, a range over it.
func runSites(b *model.Body, op uint32) []uint32 {
	var out []uint32
	for c, k := range b.Ops.Kind {
		if (k == model.OpCall || b.Ops.IteratesFunction(c)) && uint32(b.Ops.A[c]) == op {
			out = append(out, uint32(c))
		}
	}
	return out
}

// heldLayerOf is the call layer's view the held-write rule reads of f's calls and creations.
func (gr *Graph) heldLayerOf(f *fnInfo) heldLayer {
	var other map[uint32]bool // the ops whose value is used but as the function a call or a range runs, made once
	return heldLayer{
		heldValue: func(op uint32) bool { return gr.Flags[f.value(op)]&FlagHeldInPlace != 0 },
		enters:    func(op uint32) bool { return gr.followEnters(f, op) },
		library:   func(c uint32) bool { return gr.libraryOnly(f, c) },
		runOnly: func(op uint32) bool {
			if other == nil {
				other = otherUses(f.b)
			}
			sites := runSites(f.b, op)
			if other[op] || len(sites) == 0 {
				return false
			}
			for _, c := range sites {
				if !gr.runEntered(f, c) {
					return false
				}
			}
			return true
		},
	}
}

// otherUses are the ops of body b whose value is used other than as the function a call or a range over a function
// runs (operand A of either): an operand of any other slot or op, or a value a block exit uses.
func otherUses(b *model.Body) map[uint32]bool {
	out := map[uint32]bool{}
	for i, k := range b.Ops.Kind {
		run := k == model.OpCall || b.Ops.IteratesFunction(i)
		model.ValueOperands(b, i, func(v model.OpIx, slot uint32) {
			if !run || slot != 0 {
				out[uint32(v)] = true
			}
		})
	}
	for _, sp := range b.Blocks.Args {
		for _, a := range b.Operands[sp.Off : sp.Off+sp.N] {
			out[uint32(a)] = true
		}
	}
	return out
}

// runEntered reports whether the follow enters every callable op c of f runs: a call it enters (followEnters), or a
// call or range whose function is a value made in f (derive across resolves it locally, ResolveLocal) running only
// repository callables with facts, at least one, with no across gap.
func (gr *Graph) runEntered(f *fnInfo, c uint32) bool {
	if f.b.Ops.Kind[c] == model.OpCall && gr.followEnters(f, c) {
		return true
	}
	if hasGap(f.x, c) {
		return false
	}
	r, ok := cellbind.ResolveRow(f.x, c)
	if !ok || f.x.Resolve.Kinds[r] != model.ResolveLocal || f.x.Resolve.Reason[r] != model.ReasonInvalid {
		return false
	}
	some, all := false, true
	gr.callTargets(f.value(c), func(t uint32) {
		some = true
		all = all && gr.Fn(t) && !gr.fns[t].absent
	})
	return some && all
}

// resultCallees are the callees whose result slot the call result object of op is: one row per repository callee
// with facts, or one row with any false when a callee is not one (or the call has a gap).
func (gr *Graph) resultCallees(f *fnInfo, op uint32) []resultOf {
	b := f.b
	call := cellbind.ResultCall(b, model.OpIx(op))
	if b.Ops.Kind[call] != model.OpCall {
		return []resultOf{{}}
	}
	if _, gap := gapReason(f.x, call); gap {
		return []resultOf{{}}
	}
	site := f.value(call)
	if gr.Flags[site]&FlagIndirect != 0 || gr.anyTarget(site, func(t uint32) bool { return !gr.Fn(t) || gr.fns[t].absent }) {
		return []resultOf{{}}
	}
	slot := uint32(0)
	if b.Ops.Kind[op] == model.OpExtract {
		slot = uint32(b.Ops.B[op])
	}
	var out []resultOf
	gr.bindCallees(site, func(c callee) {
		if c.givesResult() {
			out = append(out, resultOf{callee: gr.callableOf(c.f), slot: slot, any: true})
		}
	})
	if len(out) == 0 {
		return []resultOf{{}}
	}
	return out
}
