package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Ownership through a member path (model.SameOwned): the object an access is of is reached from the object a held
// lock belongs to (its owner: what the lock's anchor names) through a chain the function's stored facts state, every
// step known:
//   - a read chain: the object is read or held inside its parent object by a field, an element or a map value (the
//     object table's Parent, KeyKind and Key), its parent owned in turn, down to the owner itself; an element is a
//     wildcard step, so r.held[k1] and r.held[k2] are both r's;
//   - a store: an object made in the function is owned when a field or element write stores exactly that object into
//     an object owned by the owner (the write's base owned, as above) and every path from where it is made to the
//     access passes that write (the write dominates the access on the object's own paths: where the access joins the
//     made object with another, the other side is owned on its own);
//   - a parameter: a parameter's object is owned by the object another parameter (or the receiver) points to when the
//     function's caller set is complete and every caller runs it at once on its thread, passing an argument owned by
//     what it passes for that other parameter (ownedParams, a meet over the stored calls as held-at-entry's);
//   - a call's result: the object a call returns is owned by what the caller passes the callee at position p when the
//     call has one callee, a repository function called directly at once, and every value that function returns in
//     that result slot is owned by its own parameter (or receiver) p (acquire returning r.held[id], or a holder it
//     stores into r.held[id] on every path to the return, is owned by r).
//
// Anything else (an open set, an object several anchors reach, a read through a pointer store, a spawn or a callback
// run later) is not owned: the access stays NotDecided.

// ownerSteps are the keys a read chain steps by: a field, a collection element, a map value.
var ownerSteps = map[model.PartitionKind]bool{model.PartitionField: true, model.PartitionElem: true, model.PartitionMapVal: true}

// ownership is the run's owned-parameter relation: per function, per parameter position, the positions (NoIndex the
// receiver) whose objects own that parameter's object.
type ownership struct {
	params map[uint32]map[uint32][]uint32
	// results: per function, per result slot, the positions (NoIndex the receiver) whose objects own every value it
	// returns in that slot
	results map[uint32]map[uint32][]uint32
	gr      *Graph
	fns     map[uint32]*syncFn
}

// ownedBy reports whether object ob of sf is owned by the object anchor (a, pos) names in sf, at access op at: the
// object itself, or reached from it as above. seen guards a cycle of parents.
func (sf *syncFn) ownedBy(ob uint32, a model.SyncAnchor, pos uint32, at model.OpIx, seen map[uint32]bool) bool {
	if seen[ob] {
		return false
	}
	seen[ob] = true
	o := &sf.f.x.Objects
	if x, p := sf.anchorOf(ob); x == a && p == pos {
		return true // the owner itself
	}
	switch k := o.Kind[ob]; {
	case k == model.ObjRead || k == model.ObjInterior:
		if !ownerSteps[o.KeyKind[ob]] {
			return false
		}
		parent, ok := single(sf.f.x, o.Parent[ob])
		return ok && sf.ownedBy(parent, a, pos, at, seen)
	case freshObject(k):
		return sf.storedInto(ob, a, pos, at, seen)
	case k == model.ObjResult && sf.own != nil:
		return sf.resultOwned(ob, a, pos, at, seen)
	case k == model.ObjParam && a == model.AnchorParam && sf.own != nil:
		q, ok := sf.paramOf[uint32(o.Op[ob])]
		if !ok {
			return false
		}
		for _, p := range sf.own.params[sf.c][q] {
			if p == pos {
				return true
			}
		}
	}
	return false
}

// resultOwned reports whether call result object ob is owned by anchor (a, pos): its call has one callee, a repository
// function called directly and at once, whose returned values in the slot are owned by its position p, and the
// object the call passes at p is owned by (a, pos).
func (sf *syncFn) resultOwned(ob uint32, a model.SyncAnchor, pos uint32, at model.OpIx, seen map[uint32]bool) bool {
	b := sf.f.b
	call, slot := uint32(sf.f.x.Objects.Op[ob]), uint32(0)
	if call >= uint32(len(b.Ops.Kind)) {
		return false
	}
	if b.Ops.Kind[call] == model.OpExtract {
		call, slot = uint32(b.Ops.A[call]), uint32(b.Ops.B[call])
		if call >= uint32(len(b.Ops.Kind)) {
			return false
		}
	}
	t, ok := sf.own.gr.directCallee(sf.f, call)
	if !ok {
		return false
	}
	for _, p := range sf.own.results[t][slot] {
		set, ok := sf.origins[[2]uint32{call, argSlot(p)}]
		if !ok {
			continue
		}
		arg, ok := single(sf.f.x, set)
		if !ok {
			continue
		}
		sub := map[uint32]bool{}
		for k := range seen {
			sub[k] = true
		}
		if sf.ownedBy(arg, a, pos, at, sub) {
			return true
		}
	}
	return false
}

// directCallee is the one callee of call op i of f when its only call row is a static call, run at once on the
// caller's thread, of a repository function with facts.
func (gr *Graph) directCallee(f *fnInfo, i uint32) (uint32, bool) {
	if f.isDeferred(i) {
		return 0, false
	}
	var t uint32
	n, ok := 0, true
	gr.Fwd.Edges(f.value(i), graphaccess.FamLink, func(k uint32) {
		kind := gr.Fwd.Kind[k]
		if !callKinds[kind] {
			return
		}
		n++
		aux := callFlags(kind, gr.Fwd.Aux[k])
		if kind != model.EdgeKStatic || aux&(model.AuxSpawn|model.AuxDefer|model.AuxCreation) != 0 || !gr.Fn(gr.Fwd.To[k]) {
			ok = false
		}
		t = gr.Fwd.To[k]
	})
	return t, ok && n == 1
}

// argSlot is the call operand slot of callee position p (NoIndex the receiver).
func argSlot(p uint32) uint32 {
	if p == model.NoIndex {
		return 1
	}
	return p + 3
}

// returnsOwned are the positions of function sf whose objects own every value it returns in result slot slot: every
// reachable return's value there is a closed set of objects each owned by the position's object at the return.
func (sf *syncFn) returnsOwned(slot uint32, positions []uint32) []uint32 {
	r := &sf.f.x.Returns
	var got []uint32
	for _, p := range positions {
		all, some := true, false
		for k := range r.Block {
			if r.Slot[k] != slot {
				continue
			}
			sp := sf.f.b.Blocks.Ops[r.Block[k]]
			if sp.N == 0 {
				all = false
				break
			}
			some = true
			if !sf.ownedSet(r.Set[k], model.AnchorParam, p, model.OpIx(sp.Off+sp.N-1)) {
				all = false
				break
			}
		}
		if all && some {
			got = append(got, p)
		}
	}
	return got
}

// storedInto reports whether made object ob is stored, by a field or element write every path from ob's making to op
// at passes (cuts), into an object owned by anchor (a, pos): the write's stored value is exactly ob.
func (sf *syncFn) storedInto(ob uint32, a model.SyncAnchor, pos uint32, at model.OpIx, seen map[uint32]bool) bool {
	b := sf.f.b
	for w, k := range b.Ops.Kind {
		if k != model.OpFieldWrite && k != model.OpElemWrite {
			continue
		}
		v, ok := sf.origins[[2]uint32{uint32(w), 2}]
		if !ok {
			continue
		}
		if x, ok := single(sf.f.x, v); !ok || x != ob {
			continue
		}
		if !sf.cuts(sf.f.x.Objects.Op[ob], model.OpIx(w), at) {
			continue
		}
		base, ok := sf.origins[[2]uint32{uint32(w), 0}]
		if !ok {
			continue
		}
		into, ok := single(sf.f.x, base)
		if !ok {
			continue
		}
		sub := map[uint32]bool{}
		for k := range seen {
			sub[k] = true
		}
		if sf.ownedBy(into, a, pos, at, sub) {
			return true
		}
	}
	return false
}

// cuts reports whether every path of the body from op made to op at passes op w: at is not reached from made when w
// stops the walk (the stored block successors, from the op after made).
func (sf *syncFn) cuts(made, w, at model.OpIx) bool {
	b := sf.f.b
	start, ok := sf.blockOf(made)
	if !ok {
		return false
	}
	seen := map[uint32]bool{}
	type pos struct{ blk, from uint32 }
	stack := []pos{{start, uint32(made) + 1}}
	for len(stack) > 0 {
		p := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		sp := b.Blocks.Ops[p.blk]
		cut := false
		for i := p.from; i < sp.Off+sp.N; i++ {
			if model.OpIx(i) == w {
				cut = true
				break
			}
			if model.OpIx(i) == at {
				return false
			}
		}
		if cut {
			continue
		}
		ss := b.Blocks.Succs[p.blk]
		for k := ss.Off; k < ss.Off+ss.N; k++ {
			to := uint32(b.Succs.To[k])
			if !seen[to] {
				seen[to] = true
				stack = append(stack, pos{to, b.Blocks.Ops[to].Off})
			}
		}
	}
	return true
}

// blockOf is the block holding op i.
func (sf *syncFn) blockOf(i model.OpIx) (uint32, bool) {
	for blk, sp := range sf.f.b.Blocks.Ops {
		if uint32(i) >= sp.Off && uint32(i) < sp.Off+sp.N {
			return uint32(blk), true
		}
	}
	return 0, false
}

// ownedSet reports whether every object of the closed set s of sf is owned by anchor (a, pos) at op at.
func (sf *syncFn) ownedSet(s model.SetID, a model.SyncAnchor, pos uint32, at model.OpIx) bool {
	obs, closed := members(sf.f.x, s)
	if !closed || len(obs) == 0 {
		return false
	}
	for _, ob := range obs {
		if !sf.ownedBy(ob, a, pos, at, map[uint32]bool{}) {
			return false
		}
	}
	return true
}

// ownedParams computes the owned-parameter relation over the stored calls (sites), to a fixpoint from none: a
// parameter q of a function with a complete caller set, every call of it run at once on the caller's thread with its
// own parameters bound (no library callback), is owned by position p when at every call the argument for q is owned
// by the object the argument for p is (its anchor in the caller).
//
// The fixpoint is a worklist over the functions: a function is evaluated again only when what it reads changed. Its
// result slots read its own parameters' relation and its direct callees' result slots; its parameters read, in each
// caller, the caller's parameters' relation and the caller's callees' result slots. So a function whose parameters
// changed queues itself and its callees, and one whose result slots changed queues its callers and their callees.
func (gr *Graph) ownedParams(fns map[uint32]*syncFn, sites map[uint32][]callSite) *ownership {
	own := &ownership{params: map[uint32]map[uint32][]uint32{}, results: map[uint32]map[uint32][]uint32{}, gr: gr, fns: fns}
	for _, sf := range fns {
		sf.own = own
	}
	callees, callers := map[uint32][]uint32{}, map[uint32][]uint32{}
	for _, t := range mapsKeys(sites) {
		if fns[t] == nil {
			continue
		}
		for _, s := range sites[t] {
			if fns[s.caller] != nil {
				callees[s.caller] = append(callees[s.caller], t)
				callers[t] = append(callers[t], s.caller)
			}
		}
	}
	for _, m := range []map[uint32][]uint32{callees, callers} {
		for c := range m {
			slices.Sort(m[c])
			m[c] = slices.Compact(m[c])
		}
	}
	todo := mapsKeys(fns)
	queued := map[uint32]bool{}
	for _, t := range todo {
		queued[t] = true
	}
	queue := func(ts ...uint32) {
		for _, t := range ts {
			if !queued[t] {
				queued[t] = true
				todo = append(todo, t)
			}
		}
	}
	var evaluated int64
	defer func() { gr.prof.Count("owned params evaluations", evaluated) }()
	for len(todo) > 0 {
		t := todo[0]
		todo, queued[t] = todo[1:], false
		evaluated++
		if own.ownedResults(t) {
			for _, c := range callers[t] {
				queue(c)
				queue(callees[c]...)
			}
		}
		if own.ownedParamsOf(t, sites[t]) {
			queue(t)
			queue(callees[t]...)
		}
	}
	return own
}

// ownedResults updates the result slots every return of function t owns by a position (a call's result,
// resultOwned) and reports whether one grew.
func (own *ownership) ownedResults(t uint32) bool {
	tf := own.fns[t].f
	positions := ownerPositions(tf)
	slots := map[uint32]bool{}
	for _, s := range tf.x.Returns.Slot {
		slots[s] = true
	}
	grew := false
	for _, s := range mapsKeys(slots) {
		if got := own.fns[t].returnsOwned(s, positions); len(got) > len(own.results[t][s]) {
			if own.results[t] == nil {
				own.results[t] = map[uint32][]uint32{}
			}
			own.results[t][s] = got
			grew = true
		}
	}
	return grew
}

// ownerPositions are f's parameter positions, ascending, then its receiver's (NoIndex) when it has one.
func ownerPositions(f *fnInfo) []uint32 {
	positions := mapsKeys(f.params)
	if f.recv != model.NoIndex {
		positions = append(positions, model.NoIndex)
	}
	return positions
}

// ownedParamsOf updates function t's owned parameters over its stored calls ss and reports whether one grew: none
// unless its caller set is complete and every call is a plain call from a function with facts. A caller set is not
// complete where the reach record is Absent (callerSetOpen): the record the run makes then states it lacks the reach
// record (model.SyncHead.Lacks), and every answer reading its lock rows carries that (runBreaks).
func (own *ownership) ownedParamsOf(t uint32, ss []callSite) bool {
	gr, fns := own.gr, own.fns
	if len(ss) == 0 || gr.callerSetOpen(t) {
		return false
	}
	for _, s := range ss {
		if !s.sync || s.globals || fns[s.caller] == nil {
			return false
		}
	}
	tf := fns[t].f
	positions := ownerPositions(tf)
	grew := false
	for _, q := range mapsKeys(tf.params) {
		var got []uint32
		for _, p := range positions {
			if p == q {
				continue
			}
			all := true
			for _, s := range ss {
				cf := fns[s.caller]
				pSet, ok1 := cf.origins[[2]uint32{uint32(s.op), argSlot(p)}]
				qSet, ok2 := cf.origins[[2]uint32{uint32(s.op), argSlot(q)}]
				if !ok1 || !ok2 {
					all = false
					break
				}
				pOb, ok := single(cf.f.x, pSet)
				if !ok {
					all = false
					break
				}
				a, pos := cf.anchorOf(pOb)
				if !cf.ownedSet(qSet, a, pos, s.op) {
					all = false
					break
				}
			}
			if all {
				got = append(got, p)
			}
		}
		if len(got) > len(own.params[t][q]) {
			if own.params[t] == nil {
				own.params[t] = map[uint32][]uint32{}
			}
			own.params[t][q] = got
			grew = true
		}
	}
	return grew
}
