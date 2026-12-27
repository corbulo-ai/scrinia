package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What the sync run's held-lock pass holds of its own (run_charge.go): the functions it indexes (syncFns), the call
// sites its meet rests on and the locks it holds per function, op and callee entry (heldPass).

// syncFnsBytes is what the held-lock pass's index of the functions holds.
func syncFnsBytes(fns map[uint32]*syncFn) int64 {
	n := capacity.MapBytes(len(fns), capacity.SlotOf[uint32, *syncFn]())
	for _, sf := range fns {
		n += capacity.SizeOf[syncFn]() + capacity.MapBytes(len(sf.origins), capacity.SlotOf[[2]uint32, model.SetID]()) +
			capacity.MapBytes(len(sf.events), capacity.SlotOf[model.OpIx, []int]()) + capacity.MapBytes(len(sf.roots), capacity.SlotOf[int, []uint32]()) +
			capacity.MapBytes(len(sf.decided), capacity.SlotOf[int, bool]()) + capacity.MapBytes(len(sf.paramOf), capacity.SlotOf[uint32, uint32]())
		for _, rs := range sf.events {
			n += 8 * int64(cap(rs))
		}
		for _, rs := range sf.roots {
			n += 4 * int64(cap(rs))
		}
	}
	return n
}

// callSitesBytes is what call sites by callee hold (callersOfFns, heldSites).
func callSitesBytes(sites map[uint32][]callSite) int64 {
	n := capacity.MapBytes(len(sites), capacity.SlotOf[uint32, []callSite]())
	for _, ss := range sites {
		n += int64(cap(ss)) * capacity.SizeOf[callSite]()
	}
	return n
}

// itemSetBytes is what a set of held locks holds.
func itemSetBytes(s itemSet) int64 { return int64(cap(s)) * capacity.SizeOf[syncItem]() }

// bytes is what the held-lock pass holds: its sites, its callees' meets, the locks held at each entry and before each
// op, and each caller's calls into the meets.
func (h *heldPass) bytes() int64 {
	n := capacity.SizeOf[heldPass]() + callSitesBytes(h.sites) + capacity.MapBytes(len(h.entry), capacity.SlotOf[uint32, itemSet]()) +
		capacity.MapBytes(len(h.at), capacity.SlotOf[uint32, map[model.OpIx]itemSet]()) + capacity.MapBytes(len(h.meets), capacity.SlotOf[uint32, *entryMeet]()) +
		capacity.MapBytes(len(h.callsOf), capacity.SlotOf[uint32, [][2]uint32]())
	for _, s := range h.entry {
		n += itemSetBytes(s)
	}
	for _, ops := range h.at {
		n += capacity.MapBytes(len(ops), capacity.SlotOf[model.OpIx, itemSet]())
		for _, s := range ops {
			n += itemSetBytes(s)
		}
	}
	for _, m := range h.meets {
		n += capacity.SizeOf[entryMeet]() + int64(cap(m.held))*capacity.SizeOf[itemSet]() + capacity.MapBytes(len(m.count), capacity.SlotOf[lockKey, int]()) +
			capacity.MapBytes(len(m.taken), capacity.SlotOf[lockKey, map[uint32]int]())
		for _, s := range m.held {
			n += itemSetBytes(s)
		}
		for _, t := range m.taken {
			n += capacity.MapBytes(len(t), capacity.SlotOf[uint32, int]())
		}
	}
	for _, cs := range h.callsOf {
		n += 8 * int64(cap(cs))
	}
	return n
}
