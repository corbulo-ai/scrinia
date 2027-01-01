package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The forward follow's gate at a call (the below run's read-below sets and escapes, belowrun_forward.go). A written
// cell pushed into a callee is followed there only for three things: a read of its key at or below the callee takes
// it, a call of code with no facts at or below it handed the cell's object breaks it, and at the callee's exit it is
// handed back to the call that pushed it. So a callee whose read-below set lacks the cell's key is not entered: the
// break an object handed in through its parameter would meet below is raised at the call, with the reason the inner
// break has, and what the callee hands back after the call is stepped to directly (handedBack), as its exit would
// pop it to this call. A callee is entered as before when the generation holds no below record, when its set holds
// the key, for a binding that names the callee's own variable (exact) and for a library row's cell (its variable is
// no key).

// gatedSteps are the made steps of one fact's calls: the pushes into callees entered, and the steps back to what a
// callee not entered hands back.
type gatedSteps struct {
	push, back []madeStep
	brk        []ResBreak // recorded each time the steps are taken (replay)
}

type madeStep struct{ to, site, cell uint32 }

// detailNoFacts is the detail of a written cell's break at a call of code with no facts.
const detailNoFacts = "the written cell is handed to a call of code the index holds no facts of"

// gated is the made steps from memory node n for the written cell id carries, made once per (node, id).
func (r *run) gated(n, id uint32) *gatedSteps {
	k := [2]uint32{n, id}
	if s, ok := r.fw.gated[k]; ok {
		r.replay(s.brk)
		return s
	}
	s := &gatedSteps{}
	r.calleesEntered(n, id, func(to, site, cell uint32) { s.push = append(s.push, madeStep{to, site, cell}) },
		func(to, site, cell uint32) { s.back = append(s.back, madeStep{to, site, cell}) },
		func(b ResBreak) { s.brk = append(s.brk, b) })
	r.fw.gated[k] = s
	r.fw.made += capacity.AllocBytes(capacity.SizeOf[gatedSteps]()) + sliceHeld(s.push) + sliceHeld(s.back) + sliceHeld(s.brk)
	for _, b := range s.brk {
		r.fw.made += sliceHeld(b.Candidates)
	}
	r.replay(s.brk)
	return s
}

// enterCallee carries the written cell wc, bound to callee g's object pm by bn at call op c of f (from memory node n,
// the fact carrying id), into g, or applies the gate; it reports whether g's exit can hand the cell back to the call.
func (r *run) enterCallee(f *fnInfo, c, n, id uint32, g *fnInfo, pm uint32, wc cellKey, bn cellbind.Binding, push, back func(to, site, cell uint32)) bool {
	gr := r.gr
	site := f.value(c)
	oc := cellbind.OtherCodeVar(g.x)
	_, entry := g.mem[memKey{model.MemEntry, cellbind.EntryNode.Ref, oc}]
	returns := entry && oc != model.NoIndex && bn.Kind != cellbind.BindBelow
	r.lostInside = false
	defer func() {
		if r.lostInside {
			r.addForwardBreak(n, id, forwardBreak{reason: model.ReasonNotBuilt, detail: detailLostInside, at: site})
		}
	}()
	if bn.Kind == cellbind.BindExact || bn.Kind == cellbind.BindBelow || wc.lib != 0 || !r.d.MatchSites {
		r.entryCells(g, pm, wc, bn, site, push)
		return returns
	}
	callee := gr.callableOf(g)
	if holds, known := gr.readBelow(callee, wc.v); !known || holds {
		r.entryCells(g, pm, wc, bn, site, push)
		return returns
	}
	if why := gr.escapeBelow(callee, pm); why != model.ReasonInvalid {
		// one break at the call, whichever of the cell's nodes before it the follow meets it from
		r.addForwardBreak(n, id, forwardBreak{reason: why, detail: detailNoFacts, at: site})
	}
	if returns {
		r.handedBack(g, pm, wc, bn, site, back)
	}
	return returns
}

// handedBack steps to what callee g, not entered, hands back to call site for the written cell wc bound to its
// object pm by bn: the cells g's exits would pop to this site (callersAfter) for the cells entryCells would carry
// in. g names no variable of the cell's key, so nothing in it replaces or reads them: each reaches g's exits.
func (r *run) handedBack(g *fnInfo, pm uint32, wc cellKey, bn cellbind.Binding, site uint32, back func(to, site, cell uint32)) {
	gr := r.gr
	y := g.x
	objs := cellbind.InteriorsBelow(y, pm, bn.Above)
	oc := cellbind.OtherCodeVar(y)
	en := r.exitsOf(g, oc)
	var exits []cellbind.Node
	for e, blk := range y.Exits.Block {
		if blk != model.NoBlock && en.has[e] {
			exits = append(exits, en.node[e])
		}
	}
	if !en.blocks && en.joined {
		exits = append(exits, en.join)
	}
	type handed struct {
		exit  bool
		slots map[uint32]bool
	}
	for _, o := range objs {
		if _, _, ok := r.oneObject(g, o); !ok {
			continue // entryCells carries no cell of it
		}
		left := []uint32{o}
		at1 := map[cellbind.Node]handed{} // many exits share one node of the variable: each node's slots are read once
		for _, at := range exits {
			if at.Kind == model.MemEntry {
				continue // nothing of g's own ran before the exit: its callers' chains hold the cell
			}
			h, ok := at1[at]
			if !ok {
				h.exit, h.slots = r.exitSlots(g, oc, at, left)
				at1[at] = h
			}
			if !h.exit || len(h.slots) == 0 && y.Objects.Kind[o] != model.ObjParam {
				continue
			}
			gr.handBack(g, wc, left, h.slots, site, back)
		}
	}
}

// exitSlots reports whether node at of variable part is g's state at a normal exit, and the result slots whose
// returned objects meet left there. An exit set that lists no node of the variable states the zero node of it. The
// exits whose node of the variable is at, and the return rows of each exit's block, are read off the run's tables
// (exitsOf, returnsOf), never off the stored rows again.
func (r *run) exitSlots(g *fnInfo, part uint32, at cellbind.Node, left []uint32) (exit bool, slots map[uint32]bool) {
	y := g.x
	slots = map[uint32]bool{}
	en := r.exitsOf(g, part)
	rets := r.returnsOf(g)
	for _, e := range en.at[at] {
		exit = true
		for _, k := range rets[y.Exits.Block[e]] {
			if y.Sets.Reason[y.Returns.Set[k]] == model.ReasonInvalid && cellbind.MeetsAny(y, y.Returns.Set[k], left) {
				slots[y.Returns.Slot[k]] = true
			}
		}
	}
	if !en.blocks && en.join == at { // no return exit block: the join's state (exitSets)
		exit = true
		for k, rs := range y.Returns.Slot {
			if y.Sets.Reason[y.Returns.Set[k]] == model.ReasonInvalid && cellbind.MeetsAny(y, y.Returns.Set[k], left) {
				slots[rs] = true
			}
		}
	}
	return exit, slots
}

// handBack adds the steps from callee g's exit, for its written cell wc of objects left, to the caller's cells at
// call site: a parameter's object is the argument's set at the call, a returned object of a slot the call's result.
// A call the cell cannot be handed back through returns why, with what is not known (ReasonInvalid: none).
func (gr *Graph) handBack(g *fnInfo, wc cellKey, left []uint32, slots map[uint32]bool, site uint32, add func(to, site, cell uint32)) (why model.Reason, detail string) {
	y := g.x
	f := gr.fns[gr.Owner[site]]
	if f == nil || f.absent {
		return model.ReasonNotBuilt, "the written cell is left to a caller the index holds no facts of"
	}
	x := f.x
	call := gr.Local(site)
	if why, gap := gapReason(x, call); gap {
		return why, "the written cell is left to a call the index holds no facts across"
	}
	oc := cellbind.OtherCodeVar(x)
	to, ok := f.mem[memKey{model.MemDef, call, oc}]
	if !ok || oc == model.NoIndex {
		return model.ReasonNotBuilt, "the written cell is left to a caller with no other-code node at the call"
	}
	emit := func(set model.SetID) {
		// a parameter's object is the argument's, a returned object the result's: the same objects, the same path
		add(f.off[2]+to, site, gr.cellOf(cellKey{owner: gr.Owner[site], set: set, v: wc.v, role: wc.role, away: true, held: wc.held, lib: wc.lib, libFn: wc.libFn, path: wc.path, way: wc.way, refs: wc.refs}))
	}
	backs := gr.calledAs(site, gr.callableOf(g))
	results := slices.Contains(backs, noSlot)
	for _, o := range left {
		if y.Objects.Kind[o] != model.ObjParam {
			continue
		}
		slot := paramSlot(g.b, uint32(y.Objects.Op[o]))
		if !results {
			for _, back := range backs {
				if s, ok := callerSlot(slot, back); ok {
					if a, ok := cellbind.OriginSet(x, call, s); ok && x.Sets.Reason[a] == model.ReasonInvalid {
						emit(a)
					}
				}
			}
			continue
		}
		a, ok := cellbind.OriginSet(x, call, slot)
		if !ok && slot == cellbind.SlotB {
			// a call through a method value made in the caller: the receivers the values that call g bound
			var bad model.SetID
			open := false
			if !gr.methodValueReceivers(f, call, gr.callableOf(g), func(s model.SetID) {
				if x.Sets.Reason[s] != model.ReasonInvalid {
					bad, open = s, true
					return
				}
				emit(s)
			}) {
				return model.ReasonNotBuilt, "the written cell is left to a call through a method value whose receiver is not stated"
			}
			if open {
				return x.Sets.Reason[bad], "the written cell is left to a call through a method value whose receiver is not known"
			}
			continue
		}
		if ok && x.Sets.Reason[a] == model.ReasonInvalid {
			emit(a)
		}
	}
	taken := false
	for m := range x.Objects.Kind {
		if !results || x.Objects.Kind[m] != model.ObjResult || cellbind.ResultCall(f.b, x.Objects.Op[m]) != call {
			continue
		}
		rs := uint32(0)
		if f.b.Ops.Kind[x.Objects.Op[m]] == model.OpExtract {
			rs = uint32(f.b.Ops.B[x.Objects.Op[m]])
		}
		if !slots[rs] {
			continue
		}
		if set, ok := cellbind.SingleSet(x, uint32(m)); ok {
			emit(set)
			taken = true
		}
	}
	member := wc.v // the member a copy may leave out
	if wc.role == cellHeld {
		member = cellbind.Var{}
	}
	if !taken && len(slots) > 0 && gr.copiedResult(f, call, member) {
		return model.ReasonNotBuilt, detailMembersCopied // the result is only copied from: the function names no object for it
	}
	if len(slots) > 0 && gr.carriedOf(f).unnamed[call] {
		return model.ReasonMissingType, detailUnnamedRead
	}
	return model.ReasonInvalid, ""
}

// forwardBreak records that the written cell carried id cannot be followed from node n (the first reason stays).
func (r *run) forwardBreak(n, id uint32, why model.Reason, detail string) {
	r.exitBreak(n, id, why, detail, 0)
}

// exitBreak records a break of the written cell carried id at node n that concerns callers (forwardBreak.callers).
func (r *run) exitBreak(n, id uint32, why model.Reason, detail string, callers uint32) {
	r.addForwardBreak(n, id, forwardBreak{reason: why, detail: detail, callers: callers})
}

// addForwardBreak adds break b of the written cell carried id at node n.
func (r *run) addForwardBreak(n, id uint32, b forwardBreak) {
	k := [2]uint32{n, id}
	was := sliceHeld(r.fw.breaks[k])
	r.fw.breaks[k] = append(r.fw.breaks[k], b)
	r.fw.made += sliceHeld(r.fw.breaks[k]) - was
}

// breakConcerns reports whether a break of callers (forwardBreak.callers) concerns a fact under entry e: one about
// the function's callers concerns only a follow that starts in it (the start's context). A follow pushed in returns
// only to the sites that pushed it (popTo): each was a call with facts and no gap (calleesEntered), and one with no
// other-code node after it breaks at the push (pushSiteBreak). The decision reads no entry's incoming sites, which
// grow while the fact is shared.
func breakConcerns(e entryKey, callers uint32) bool {
	return callers == 0 || e == rootEntry
}
