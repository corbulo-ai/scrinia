package memgraph

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A read of a call's fresh result (derive-across.md, "Exposure": a reader that knows the base's object is one its
// callee made and kept from other code reads that no other code reached the cell before the read): the read's base
// is objects a call's fresh result names (the callees' escape summary, model.BelowRecord.Fresh: an object the callee
// made and none holds after the call), or objects held in place inside them, and its OtherCode row says no op of its
// function handed that object on before the read (model.AcrossHops.Given: GivenOnly or GivenOthers). No other code
// can then have reached the cell between the call and the read: a call on the read's other-code chain writes none of
// it, and the read's own variables' entry holds what the callees left in the result (memcall.go resultCells).

// contained reports whether read node read (a value read of its own function) is such a read, memoised per question.
func (r *run) contained(read uint32) bool {
	if v, ok := r.containedAt[read]; ok {
		return v
	}
	v := r.containedOnce(read)
	if r.containedAt == nil {
		r.containedAt = map[uint32]bool{}
	}
	r.containedAt[read] = v
	return v
}

func (r *run) containedOnce(read uint32) bool {
	gr := r.gr
	if read == noRead || int(read) >= len(gr.Kinds) || gr.Kinds[read] != KindValue || !gr.Fn(gr.Owner[read]) {
		return false
	}
	f := gr.fns[gr.Owner[read]]
	if f.absent {
		return false
	}
	x := f.x
	if !givenOnlyAt(x, gr.Local(read)) {
		return false
	}
	rcs := r.objFn(gr.Owner[read]).reads[read]
	if len(rcs) == 0 {
		return false
	}
	for _, rc := range rcs {
		if x.Sets.Reason[rc.set] != model.ReasonInvalid {
			return false
		}
		ms := cellbind.Members(x, rc.set)
		if len(ms) == 0 {
			return false
		}
		for _, m := range ms {
			if !gr.freshObject(f, m, map[uint32]bool{}) {
				return false
			}
		}
	}
	return true
}

// creates reports whether call value site makes an object read node read's cells hold (the call whose result it is,
// or holds in place): that call writes them, and is decided as any call.
func (r *run) creates(read, site uint32) bool {
	gr := r.gr
	f := gr.fns[gr.Owner[read]]
	x := f.x
	for _, rc := range r.objFn(gr.Owner[read]).reads[read] {
		for _, m := range resultsHolding(x, rc.set) {
			if f.value(cellbind.ResultCall(f.b, x.Objects.Op[m])) == site {
				return true
			}
		}
	}
	return false
}

// givenOnlyAt reports whether read op u's OtherCode row says no op of its function handed the base's object on before
// it (GivenOnly, GivenOthers).
func givenOnlyAt(x *model.AcrossFacts, u uint32) bool {
	oc := cellbind.OtherCodeVar(x)
	if oc == model.NoIndex {
		return false
	}
	h := &x.Hops
	for r, op := range x.Reads.Op {
		if uint32(op) != u {
			continue
		}
		sp := x.Reads.Hops[r]
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			if h.Partition[i] == oc {
				return h.Given[i] == model.GivenOnly || h.Given[i] == model.GivenOthers
			}
		}
	}
	return false
}

// freshObject reports whether object m of f is a call's fresh result (every callee of the call returns a fresh
// object in its slot), or held in place inside such objects (an interior object whose parents all are).
func (gr *Graph) freshObject(f *fnInfo, m uint32, seen map[uint32]bool) bool {
	x, b := f.x, f.b
	if seen[m] {
		return false // a chain of interior objects that comes back to m: no fresh result below it
	}
	seen[m] = true
	switch x.Objects.Kind[m] {
	case model.ObjResult:
	case model.ObjInterior:
		p := x.Objects.Parent[m]
		if p == model.SetID(model.NoIndex) || x.Sets.Reason[p] != model.ReasonInvalid {
			return false
		}
		ps := cellbind.Members(x, p)
		for _, pm := range ps {
			if !gr.freshObject(f, pm, seen) {
				return false
			}
		}
		return len(ps) > 0
	case model.ObjInvalid, model.ObjAlloc, model.ObjBound, model.ObjCapture, model.ObjClosure, model.ObjFunction,
		model.ObjGlobal, model.ObjParam, model.ObjRead, model.ObjStorage, model.ObjUnbound:
		return false // no call's result
	}
	rec := gr.below.rec
	if rec == nil || len(rec.Fresh) == 0 {
		return false // a generation written before the summary: no result is known fresh
	}
	op := x.Objects.Op[m]
	call := cellbind.ResultCall(b, op)
	if b.Ops.Kind[call] != model.OpCall || model.CallMode(b.Ops.Sub[call]) != model.CallPlain {
		return false
	}
	if _, gap := gapReason(x, call); gap {
		return false
	}
	site := f.value(call)
	if gr.Flags[site]&FlagIndirect != 0 || gr.anyTarget(site, func(t uint32) bool { return !gr.Fn(t) || gr.fns[t].absent }) {
		return false
	}
	slot := uint32(0)
	if b.Ops.Kind[op] == model.OpExtract {
		slot = uint32(b.Ops.B[op])
	}
	fresh, some := true, false
	gr.callTargets(site, func(t uint32) {
		some = true
		if int(t) >= len(rec.Fresh) {
			fresh = false
			return
		}
		sp := rec.Fresh[t]
		slots := rec.FreshSlot[sp.Off : sp.Off+sp.N]
		i := sort.Search(len(slots), func(i int) bool { return slots[i] >= slot })
		fresh = fresh && i < len(slots) && slots[i] == slot
	})
	return some && fresh
}
