package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What a tabulation holds beside its facts' cost (capacity.TabulationCost, capacity.RelationTabulationCost: the fact
// table and each fact's answer, per fact) is stated from its shape, at each charge (meter): the sets its answers own
// (subLog.namedBytes), the answers it gave the questions asking it (subRun.ansBytes), and its run's tables of the
// edges and decisions it made (tabTables), whose size is what the facts met, not their count. Each table is stated
// by its length (mapBytes, a column by its capacity), so a charge costs the tables there are, never their entries; a
// table of lists states its lists at a minimal allocation each and four bytes per edge they index.

// adjBytes is what made edges' columns hold.
func adjBytes(a *Adj) int64 {
	return capacity.AllocBytes(4*int64(cap(a.Off))) + capacity.AllocBytes(4*int64(cap(a.To))) + capacity.AllocBytes(int64(cap(a.Fam))) +
		capacity.AllocBytes(int64(cap(a.Kind))) + capacity.AllocBytes(int64(cap(a.Compl))) + capacity.AllocBytes(int64(cap(a.Reason))) +
		capacity.AllocBytes(int64(cap(a.Flag))) + capacity.AllocBytes(4*int64(cap(a.Slot))) + capacity.AllocBytes(4*int64(cap(a.Aux)))
}

// listsBytes is a table of n lists indexing edges edges: a minimal allocation per list and four bytes per edge.
func listsBytes(n, edges int) int64 { return 8*int64(n) + 4*int64(edges) }

// mapBytes is what map m holds, without what its keys and values point to.
func mapBytes[K comparable, V any](m map[K]V) int64 {
	return capacity.MapBytes(len(m), capacity.SlotOf[K, V]())
}

// sliceHeld is what the backing array of s holds, as allocated.
func sliceHeld[T any](s []T) int64 {
	return capacity.AllocBytes(int64(cap(s)) * capacity.SizeOf[T]())
}

// listsHeld is what map m of lists holds, its lists counted one by one: for a table charged once, as it is made.
func listsHeld[K comparable, T any](m map[K][]T) int64 {
	n := mapBytes(m)
	for _, l := range m {
		n += sliceHeld(l)
	}
	return n
}

// forwardBytes is what the forward follow's tables hold: the steps, each table's map by its length, and what the entries
// hold past their slots (forwardEdges.made). TestForwardBytes_countsEveryTable holds every table to it.
func forwardBytes(fw *forwardEdges) int64 {
	n := adjBytes(&fw.adj) + fw.made + listsBytes(len(fw.at)+len(fw.bySite), 2*len(fw.adj.To)) + mapBytes(fw.at) + mapBytes(fw.bySite)
	n += mapBytes(fw.breaks) + mapBytes(fw.listed) + mapBytes(fw.gated) + mapBytes(fw.keptBy) + mapBytes(fw.before) + mapBytes(fw.kept) + mapBytes(fw.defs) + mapBytes(fw.held)
	n += mapBytes(fw.given) + mapBytes(fw.handed) + mapBytes(fw.private) + mapBytes(fw.later) + mapBytes(fw.exits) + mapBytes(fw.returns)
	n += mapBytes(fw.objects) + mapBytes(fw.stops) + mapBytes(fw.ways) + mapBytes(fw.states) + mapBytes(fw.single)
	n += mapBytes(fw.alike) + mapBytes(fw.alikeOut) + mapBytes(fw.holdings) + mapBytes(fw.returned) + mapBytes(fw.copies)
	if fw.holds != nil {
		n += fw.holds.bytes()
	}
	return n
}

// tabTables is what tabulation run r's tables hold: the memory follow's made steps (cellCalls, callerEntries,
// partCalls, defUseMade, forwardEdges), its indirect edges, its call decisions, its functions' object facts, and
// its entries' callers and summaries.
func tabTables(r *run) int64 {
	n := capacity.MapBytes(len(r.inc), capacity.SlotOf[entryKey, []incoming]()) + capacity.MapBytes(len(r.summary), capacity.SlotOf[entryKey, []popAt]()) +
		capacity.MapBytes(len(r.sumSeen), capacity.SlotOf[popKey, bool]()) + capacity.MapBytes(len(r.decided), capacity.SlotOf[[2]uint32, callDecision]()) +
		capacity.AllocBytes(int64(cap(r.queue))*capacity.SizeOf[fact]())
	// each entry's callers: a list each, its callers at the most 5/4 of its length once it grows (append)
	n += int64(len(r.inc))*16 + r.incoming*capacity.SizeOf[incoming]()*5/4
	n += int64(len(r.summary)) * 16 // a summary's pops: most hold one or two
	n += capacity.MapBytes(len(r.told.at), capacity.SlotOf[entryKey, map[uint32]*toldCall]())
	n += r.memo.bytes()
	if cc := r.cc; cc != nil {
		n += adjBytes(&cc.adj) + capacity.MapBytes(len(cc.at), capacity.SlotOf[[2]uint32, []uint32]()) + capacity.MapBytes(len(cc.lib), capacity.SlotOf[[2]uint32, []uint32]()) +
			capacity.MapBytes(len(cc.brk), capacity.SlotOf[[2]uint32, []ResBreak]()) + listsBytes(len(cc.at)+len(cc.lib), len(cc.adj.To))
	}
	if ce := r.ce; ce != nil {
		n += adjBytes(&ce.out) + adjBytes(&ce.in) + capacity.MapBytes(len(ce.at), capacity.SlotOf[uint32, *callerEntry]()) +
			capacity.MapBytes(len(ce.raw), capacity.SlotOf[uint32, *callerEntry]()) + capacity.MapBytes(len(ce.seg), capacity.SlotOf[[2]uint32, []uint32]()) +
			int64(len(ce.at)+len(ce.raw))*capacity.AllocBytes(capacity.SizeOf[callerEntry]()) + listsBytes(len(ce.seg)+len(ce.at)+len(ce.raw), len(ce.out.To)+len(ce.in.To))
	}
	if ind := r.ind; ind != nil {
		n += adjBytes(&ind.fwd) + adjBytes(&ind.rev) + capacity.MapBytes(len(ind.at), capacity.SlotOf[indirectKey, []uint32]()) +
			capacity.MapBytes(len(ind.edges), capacity.SlotOf[indirectEdge, uint32]()) + capacity.MapBytes(len(ind.pending), capacity.SlotOf[entryKey, []fact]()) +
			capacity.MapBytes(len(ind.isPending), capacity.SlotOf[factKey, bool]()) + listsBytes(len(ind.at), len(ind.edges))
	}
	if pc := r.pc; pc != nil {
		n += adjBytes(&pc.in) + adjBytes(&pc.out) + capacity.MapBytes(len(pc.at), capacity.SlotOf[[2]uint32, []uint32]()) + listsBytes(len(pc.at), len(pc.in.To)+len(pc.out.To))
	}
	if du := r.du; du != nil {
		n += adjBytes(&du.adj) + capacity.MapBytes(len(du.at), capacity.SlotOf[[2]uint32, uint32]())
	}
	if fw := r.fw; fw != nil {
		n += forwardBytes(fw)
	}
	return n + capacity.MapBytes(len(r.objs), capacity.SlotOf[uint32, *objFn]()) + r.objHeld.Load() + identityTables(r)
}

// identityTables is what the run's identity tables hold (objects.go): the object types by node and the entered
// objects' types by key (the lists and keys counted in idTypes), and each body's type keys with the keys they have
// computed.
func identityTables(r *run) int64 {
	n := capacity.MapBytes(len(r.objTyped), capacity.SlotOf[uint32, []model.KeyHash]()) + capacity.MapBytes(len(r.typeKeys), capacity.SlotOf[*fnInfo, *model.TypeKeys]()) +
		capacity.MapBytes(len(r.enteredIdx), capacity.SlotOf[string, uint32]()) + capacity.AllocBytes(int64(cap(r.enteredTypes))*capacity.SizeOf[[]model.KeyHash]()) +
		r.idTypes + int64(len(r.typeKeys))*capacity.AllocBytes(capacity.SizeOf[model.TypeKeys]())
	for _, tk := range r.typeKeys {
		n += capacity.MapBytes(tk.Memoized(), capacity.SlotOf[model.TypeIx, model.KeyHash]())
	}
	return n
}

// relLogBytes is what a relation's tabulation's rows log holds: its items, their ids and each fact's items.
func relLogBytes(rl *relLog) int64 {
	return capacity.MapBytes(len(rl.ids), capacity.SlotOf[relItem, uint32]()) + capacity.AllocBytes(int64(cap(rl.items))*capacity.SizeOf[relItem]()) +
		capacity.MapBytes(len(rl.at), capacity.SlotOf[uint32, []uint32]()) + listsBytes(len(rl.at), 0) + capacity.MapBytes(len(rl.taint), capacity.SlotOf[uint32, bool]())
}

// subAnswerBytes is what a sub-query answer a tabulation gave holds: its record and its sets.
func subAnswerBytes(a *SubAnswer) int64 {
	return capacity.AllocBytes(capacity.SizeOf[SubAnswer]()) + capacity.MapBytes(len(a.Ends), capacity.SlotOf[string, bool]()) + capacity.MapBytes(len(a.Named), capacity.SlotOf[uint32, bool]()) +
		capacity.MapBytes(len(a.Made), capacity.SlotOf[uint32, bool]()) + capacity.MapBytes(len(a.Sites), capacity.SlotOf[uint32, bool]()) +
		capacity.MapBytes(len(a.Created), capacity.SlotOf[model.KeyHash, bool]()) + capacity.AllocBytes(8*int64(cap(a.defectFrom)))
}

// heldBesideFacts is what tabulation s holds beside its facts' cost (above).
func (s *subRun) heldBesideFacts() int64 { return s.r.log.namedBytes + s.ansBytes + tabTables(s.r) }
