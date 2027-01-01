package memgraph

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A caller's cell's segments and other-code chain (memcaller.go, FamCellSegment), and the break checks of its entry
// decision.

// segment is one variable's segment of a caller's cell before an other-code op: the node the op's set lists, and
// the cell its follow carries.
type segment struct {
	node uint32
	cell cellKey
}

// segmentOf are the segments of caller cell c (on the other-code chain) before other-code op op of f: per variable
// holding the cell (callerVars), its node op's set lists; replaced: one of them is a write that replaces the cell, and
// what other code ran after it is among the segments (cellbind.CodeAfter): the chain before op is not followed.
func (r *run) segmentOf(f *fnInfo, op uint32, c cellKey) (segs []segment, replaced bool) {
	before := cellbind.OtherCodeBefore(f.x, op, cellbind.OtherCodeVar(f.x))
	return r.segmentsOf(f, c, before, func(p uint32) (cellbind.Node, bool) { return cellbind.CallPair(f.x, op, p) })
}

// segmentsOf is segmentOf where state gives each variable's node (an op's set, an exit's), and before the other-code
// node there.
func (r *run) segmentsOf(f *fnInfo, c cellKey, before cellbind.Node, state func(p uint32) (cellbind.Node, bool)) (segs []segment, replaced bool) {
	x, b := f.x, f.b
	var last []cellbind.Node // the writes that replace the cell
	for _, p := range r.callerVars(f, c) {
		nd, ok := state(p)
		if !ok {
			continue
		}
		at, ok := f.mem[memKey{nd.Kind, nd.Ref, p}]
		if !ok {
			continue
		}
		sc := c
		sc.at = f.off[2] + at + 1 // the cell keeps its identity on a whole variable's chain (entryAt)
		segs = append(segs, segment{f.off[2] + at, sc})
		// a write of one member replaces no whole cell: the other members are as earlier code left them
		part := x.Partitions.Flavor[p] == model.FlavorPart && c.v.Flavor == model.FlavorWhole
		if !part && nd.Kind == model.MemDef && cellbind.Replaces(b, x, nd.Ref, p, c.set) {
			last = append(last, nd)
		}
	}
	if len(last) == 0 {
		return segs, false
	}
	oc := cellbind.OtherCodeVar(x)
	after, _ := cellbind.CodeAfter(x, oc, before, last...)
	for _, nd := range after {
		at, ok := f.mem[memKey{nd.Kind, nd.Ref, oc}]
		if !ok {
			return segs, false // a node with no row of its own: the stored chain holds it
		}
		segs = append(segs, segment{f.off[2] + at, c})
	}
	return segs, true
}

// segmentAt are the FamCellSegment edges of the caller's cell read carries at other-code node n of its function: the
// segments before n's op, none where the call replaces the cell.
func (r *run) segmentAt(n, read uint32) []uint32 {
	gr := r.gr
	c, ok := gr.cellAt(read)
	if !ok || c.role != cellCaller || c.at != 0 || gr.Owner[n] != c.owner || !gr.otherCode(n) {
		return nil
	}
	f := gr.fns[c.owner]
	mk := f.keys[n-f.off[2]]
	if mk.kind != model.MemDef {
		return nil
	}
	r.callerTables()
	key := [2]uint32{n, read}
	if ks, ok := r.ce.seg[key]; ok {
		return ks
	}
	var ks []uint32
	if !r.callReplaces(n, read) {
		segs, _ := r.segmentOf(f, mk.ref, c)
		for _, sg := range segs {
			a := &r.ce.out
			ks = append(ks, uint32(len(a.To)))
			a.To, a.Fam, a.Kind = append(a.To, sg.node), append(a.Fam, FamCellSegment), append(a.Kind, model.EdgeKStatic)
			a.Compl, a.Reason, a.Flag = append(a.Compl, model.CompletenessClosedSet), append(a.Reason, model.ReasonInvalid), append(a.Flag, 0)
			a.Slot, a.Aux = append(a.Slot, 0), append(a.Aux, gr.cellOf(sg.cell))
		}
	}
	r.ce.seg[key] = ks
	return ks
}

// callerPast decides the step past other-code node n for a fact carrying a caller's cell (ok false: read is none, or
// n no node of its other-code chain), or a callee's: the follow goes on unless n's call or the segment before it replaces the cell.
func (r *run) callerPast(read, n uint32) (past, ok bool) {
	gr := r.gr
	c, isCell := gr.cellAt(read)
	if isCell && c.role == cellEntered && gr.Owner[n] == c.owner && gr.otherCode(n) {
		return false, true // a callee's library call writing the cell (libraryCells): its chains hold the state before it
	}
	if !isCell || c.role != cellCaller || c.at != 0 || gr.Owner[n] != c.owner || !gr.otherCode(n) {
		return false, false
	}
	f := gr.fns[c.owner]
	mk := f.keys[n-f.off[2]]
	if mk.kind != model.MemDef {
		return true, true
	}
	k := [2]uint32{n, read}
	past, known := r.memo.past[k]
	if !known {
		past = r.callerPastOnce(f, c, n, mk.ref, read)
		r.memo.past[k] = past
		gr.prof.Count("steps past a call decided", 1)
	}
	return past, true
}

// callerPastOnce is callerPast's decision at the other-code op op of f, node n, for cell c, which read carries: by the two
// alone.
func (r *run) callerPastOnce(f *fnInfo, c cellKey, n, op, read uint32) bool {
	if call, ok := r.gr.madeByCall(f, c.set); ok && call == op {
		return false // the call made the cell's objects: none was one before it (resultCells at the call)
	}
	if r.callReplaces(n, read) {
		return false
	}
	_, replaced := r.segmentOf(f, op, c)
	return !replaced
}

// callReplaces reports whether the call at other-code node n replaces the caller's cell read carries on every path:
// its one callee, a repository callable with facts, is entered for the cell (memcall.go) only at writes that replace
// it (cellbind.Replaces through the objects the callee's cell names), none of them a write of a part of it (partOf).
func (r *run) callReplaces(n, read uint32) bool {
	gr := r.gr
	if c, ok := gr.cellAt(read); !ok || c.hidden {
		return false
	}
	site := gr.writeValue(n)
	if site == n || gr.Kinds[site] != KindValue {
		return false
	}
	targets := 0
	one := true
	gr.callTargets(site, func(t uint32) {
		targets++
		one = one && gr.Fn(t) && !gr.fns[t].absent
	})
	if targets != 1 || !one {
		return false
	}
	a, ks := r.cellCallEdges(fact{node: n, read: read})
	if a == nil || len(ks) == 0 {
		return false
	}
	for _, k := range ks {
		m := a.To[k]
		cc, ok := gr.cellAt(a.Aux[k])
		g := gr.fns[gr.Owner[m]]
		mk := g.keys[m-g.off[2]]
		if !ok || mk.kind != model.MemDef || !cellbind.Replaces(g.b, g.x, mk.ref, mk.part, cc.set) {
			return false
		}
		if c, _ := gr.cellAt(read); partOf(g.x, mk.part, c.v) {
			return false
		}
	}
	return true
}

// partOf reports whether a write on variable p writes a part of the cell of identity v, not the cell: p is of another
// key, and not the storage held whole that holds the cell. What the rest of the cell held is still there after it.
func partOf(x *model.AcrossFacts, p uint32, v cellbind.Var) bool {
	w := cellbind.VarOf(x, p)
	return (w.Kind != v.Kind || w.Key != v.Key) && !storageVar(x, p)
}

// pastCall is the read a fact carries past other-code node n: a caller's cell becomes hidden past the call that
// first hands its objects to other code (an operand whose origin set holds every one of them, exposed to no other
// code before the call).
func (r *run) pastCall(n, read uint32) uint32 {
	gr := r.gr
	c, ok := gr.cellAt(read)
	if !ok || c.role != cellCaller || c.at != 0 || c.hidden || gr.Owner[n] != c.owner || !gr.otherCode(n) {
		return read
	}
	f := gr.fns[c.owner]
	mk := f.keys[n-f.off[2]]
	if mk.kind != model.MemDef || !handsOver(f.x, mk.ref, c.set) {
		return read
	}
	c.hidden = true
	return gr.cellOf(c)
}

// handsOver reports whether op c hands every object of set to other code for the first time: an operand whose origin
// set is closed and holds each of them, exposed to no other code before c.
func handsOver(x *model.AcrossFacts, c uint32, set model.SetID) bool {
	want := cellbind.Members(x, set)
	if len(want) == 0 {
		return false
	}
	o := &x.Origins
	for k := sort.Search(len(o.Op), func(i int) bool { return uint32(o.Op[i]) >= c }); k < len(o.Op) && uint32(o.Op[k]) == c; k++ {
		if o.Operand[k] == model.OperandSelf || o.Before[k] != model.ExposureNone || x.Sets.Reason[o.Set[k]] != model.ReasonInvalid {
			continue
		}
		in := map[uint32]bool{}
		for _, m := range cellbind.Members(x, o.Set[k]) {
			in[m] = true
		}
		all := true
		for _, m := range want {
			all = all && in[m]
		}
		if all {
			return true
		}
	}
	return false
}

// segmentEnds reports whether a fact carrying read ends (exclusive) at node n: read is a caller's cell on a segment
// of one of its variables, and n, not the segment's start, is a node some call's set lists, with other code after n on
// every path to the node from the follow steps from (cellbind.CodeAfter): the follow reaches n through that code. On a
// path around it n is what the cell holds, and the call it is listed at may replace the cell.
func (r *run) segmentEnds(read, from, n uint32) bool {
	gr := r.gr
	c, ok := gr.cellAt(read)
	if !ok || c.role != cellCaller || c.at == 0 || c.at-1 == n || gr.Owner[n] != c.owner || gr.Kinds[n] != KindMemory {
		return false
	}
	r.callerTables()
	ls, ok := r.ce.listed[c.owner]
	if !ok {
		f := gr.fns[c.owner]
		x := f.x
		ls = map[uint32]bool{}
		for i := range x.Calls.Op {
			cellbind.ForPairs(x, x.Calls.Set[i], func(k uint32) {
				if at, ok := f.mem[memKey{x.CallPairs.Kind[k], x.CallPairs.Ref[k], x.CallPairs.Partition[k]}]; ok {
					ls[f.off[2]+at] = true
				}
			})
		}
		r.ce.listed[c.owner] = ls
	}
	if !ls[n] || gr.Owner[from] != c.owner || gr.Kinds[from] != KindMemory {
		return false
	}
	f := gr.fns[c.owner]
	mk, fk := f.keys[n-f.off[2]], f.keys[from-f.off[2]]
	to, oc := cellbind.Node{Kind: mk.kind, Ref: mk.ref}, cellbind.OtherCodeVar(f.x)
	for _, at := range cellbind.OtherCodeAt(f.x, oc, cellbind.Node{Kind: fk.kind, Ref: fk.ref}, to) {
		if _, stands := cellbind.CodeAfter(f.x, oc, at, to); stands {
			return false
		}
	}
	return true
}

// callerVars are caller f's variables holding the cell of identity v over set's objects: its variables of the
// identity (cellbind.CellVars: per object its private variable, else the shared one) and each variable of an
// object's storage (storageVar), of another identity, shared or private to one of the objects, some write of which may
// be of the objects (a write of the storage holds the cell as its part). A cell read whole holds its members too:
// the writes of its members are on the identity's part variable, which a whole read inside one function reads beside
// the whole one.
func callerVars(f *fnInfo, o *objFn, v cellbind.Var, set model.SetID) []uint32 {
	x, b := f.x, f.b
	var out []uint32
	vars := []cellbind.Var{v}
	if v.Flavor == model.FlavorWhole {
		part := v
		part.Flavor = model.FlavorPart
		vars = append(vars, part)
	}
	for _, v := range vars {
		for _, p := range cellbind.CellVars(x, v, set) {
			if p != model.NoIndex {
				out = append(out, p)
			}
		}
	}
	members := map[uint32]bool{}
	for _, m := range cellbind.Members(x, set) {
		members[m] = true
	}
	whole := map[uint32]bool{}
	for n, w := range x.Prev.Def {
		q := x.Prev.Partition[n]
		if whole[q] || !storageVar(x, q) || cellbind.VarOf(x, q) == v {
			continue
		}
		if own := x.Partitions.Owner[q]; own != model.NoIndex && !members[own] {
			continue
		}
		if byType[v.Kind] && x.Partitions.Key[q] != v.Key && storesBytes(f, uint32(w)) {
			continue // a byte is no storage of an element of another type: C's vsnprintf(msg + len, …) writes no address into a list
		}
		if ws, ok := cellbind.WriteSet(b, x, uint32(w)); !ok || o.ix.MayName(ws, set) {
			whole[q] = true
			out = append(out, q)
		}
	}
	return out
}

// byType are the kinds of variables whose key is the type of what they hold.
var byType = map[model.PartitionKind]bool{model.PartitionElem: true, model.PartitionDeref: true, model.PartitionMapVal: true}

// storesBytes reports whether all that op w of f writes through its operands is bytes: a store through a pointer to one, or what the rule
// of a library call writes where its operands point.
func storesBytes(f *fnInfo, w uint32) bool {
	b := f.b
	if b.Ops.Kind[w] == model.OpStore {
		return pointsAtByte(b, b.Ops.A[w])
	}
	l, some := &f.x.Library, false
	lo, hi := cellbind.LibRows(f.x, w)
	for n := lo; n < hi; n++ {
		if l.End[n] != model.EndMemory {
			continue
		}
		if !writesBytes(b, w, l.To[n]) {
			return false
		}
		some = true
	}
	return some
}

// cellEntryHolds reports whether break check c holds for fact f, and the reason it gives (CellEntryOpen,
// CellEntryOwn: the decision's).
func (r *run) cellEntryHolds(c CellEntryCheck, f fact) (model.Reason, bool) {
	if c == CellEntryAny {
		return model.ReasonInvalid, true
	}
	cell, isCell := r.gr.cellAt(f.read)
	caller := isCell && cell.role == cellCaller
	d, _ := r.entryAt(f.node, f.read)
	switch {
	case d == nil || d == covered:
		return model.ReasonInvalid, false
	case c == CellEntryParams:
		return model.ReasonInvalid, d.params
	case caller != (c == CellEntryOpen):
		return model.ReasonInvalid, false
	}
	return d.reason, d.reason != model.ReasonInvalid
}

// entryDecided reports whether fact f is at an entry memory node whose decision for it is made and not Open: the
// node is the follow's end there, never a node no stored edge leaves. A callee's cell over what it returns is decided
// there object by object, with a break of its own at each it does not decide (memunset.go unsetLeft).
func (r *run) entryDecided(f fact) bool {
	if c, ok := r.gr.cellAt(f.read); ok && c.left && r.gr.Kinds[f.node] == KindMemory && r.gr.Owner[f.node] == c.owner {
		k, _, _, _ := r.gr.MemNode(f.node)
		return k == model.MemEntry
	}
	d, _ := r.entryAt(f.node, f.read)
	return d != nil && d.reason == model.ReasonInvalid
}

// entryReason is the reason a fromEntry break gives fact f at node n: its entry decision's when Open, else the
// node's owner's caller set's (ReasonInvalid: neither, the rule's stated reason).
func (r *run) entryReason(f fact) model.Reason {
	if d, _ := r.entryAt(f.node, f.read); d != nil && d.reason != model.ReasonInvalid {
		return d.reason
	}
	return r.gr.reasonAt(f.node)
}

// readsFromState reports whether read op u's own value (its OperandSelf origins) names an object read from state
// whose parent is base, the read's base set: derive across states what the read gives from other code there (in a
// language of model.UnitInheritedMembers, the member of the object's prototype that no write made its own).
func readsFromState(x *model.AcrossFacts, u uint32, base model.SetID) bool {
	self, ok := cellbind.OriginSet(x, u, model.OperandSelf)
	if !ok {
		return false
	}
	for _, m := range cellbind.Members(x, self) {
		if x.Objects.Kind[m] == model.ObjRead && x.Objects.Parent[m] == base {
			return true
		}
	}
	return false
}

// wholeWritten reports whether some write of f replaces object m's whole storage: a write on a variable of its storage
// (storageVar), Strong, whose base set is m alone.
func wholeWritten(f *fnInfo, m uint32) bool { return wholeWrittenAt(f, m, false) }

// declaredWhole reports whether object m's declaring op (a by-value parameter's, a definition's) itself replaces m's
// whole storage and read op u reaches that write on the storage variable (its Hops row): no read of m comes before
// its declaration, so the read sees no cell of m as it stood at the function's entry; what the declaration wrote is
// on the chain it reads.
func declaredWhole(f *fnInfo, m, u uint32) bool {
	x := f.x
	if !wholeWrittenAt(f, m, true) {
		return false
	}
	for r, op := range x.Reads.Op {
		if uint32(op) != u {
			continue
		}
		sp := x.Reads.Hops[r]
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			if x.Hops.Kind[i] == model.MemDef && x.Hops.Ref[i] == uint32(x.Objects.Op[m]) && storageVar(x, x.Hops.Partition[i]) {
				return true
			}
		}
	}
	return false
}

// wholeWrittenAt is wholeWritten, by m's declaring op alone when declared. That write need not be Strong: a declaration
// in a loop makes an object each time round, which m stands for together, and each of them was written whole by the
// declaration that made it, so none holds anything from before.
func wholeWrittenAt(f *fnInfo, m uint32, declared bool) bool {
	x, b := f.x, f.b
	for pr, w := range x.Prev.Def {
		q := x.Prev.Partition[pr]
		if declared && w != x.Objects.Op[m] {
			continue
		}
		if !declared && x.Prev.Strong[pr] == 0 || !storageVar(x, q) {
			continue
		}
		if ws, ok := cellbind.WriteSet(b, x, uint32(w)); ok {
			if ms := cellbind.Members(x, ws); len(ms) == 1 && ms[0] == m {
				return true
			}
		}
	}
	return false
}

// storageVar reports whether variable q is one of what a pointer points at held whole: its whole aggregate (Go's value
// local, FlavorWhole) or its one cell (a Rust local's storage holding the struct value, FlavorCell), never a part.
func storageVar(x *model.AcrossFacts, q uint32) bool {
	f := x.Partitions.Flavor[q]
	return x.Partitions.Kind[q] == model.PartitionDeref && (f == model.FlavorWhole || f == model.FlavorCell)
}

// madeByCall is the call op whose result every object of closed set s is (cellbind.ResultCall), when s names only
// such objects of one call (no gap) and the call makes them: each callee it runs is a callable with facts whose every
// return of the slot gives objects it allocated, exposed to no other code before the return (Returns.Before
// ExposureNone, every member ObjAlloc). Such an object does not exist before the call: no code before it reads or
// writes it, and what it holds when the call returns is its callee's exit state (resultCells). A caller's cell of
// such objects walked the other-code chain on to the entry before, through every earlier call, only to bind the same
// exit state there: each of n results made and used in turn walked O(n) calls (the growth matrix's popped_cells
// shape). A result a callee returns that it did not make (a parameter, a package variable's object) keeps the
// walk: what code before the call wrote into it is found there.
func (gr *Graph) madeByCall(f *fnInfo, s model.SetID) (uint32, bool) {
	x, b := f.x, f.b
	if x.Sets.Reason[s] != model.ReasonInvalid {
		return 0, false
	}
	call, some := uint32(0), false
	slots := map[uint32]bool{}
	for _, m := range cellbind.Members(x, s) {
		if x.Objects.Kind[m] != model.ObjResult {
			return 0, false
		}
		op := x.Objects.Op[m]
		c := cellbind.ResultCall(b, op)
		if b.Ops.Kind[c] != model.OpCall || some && c != call || hasGap(x, c) {
			return 0, false
		}
		slot := uint32(0)
		if b.Ops.Kind[op] == model.OpExtract {
			slot = uint32(b.Ops.B[op])
		}
		slots[slot] = true
		call, some = c, true
	}
	if !some {
		return 0, false
	}
	targets, made := 0, true
	gr.callTargets(f.value(call), func(t uint32) {
		targets++
		made = made && gr.Fn(t) && !gr.fns[t].absent && allocatedResults(gr.fns[t].x, slots)
	})
	return call, targets > 0 && made
}

// allocatedResults reports whether every return of y of a slot in slots gives objects the function allocated and
// exposed to no other code before the return, and some return does.
func allocatedResults(y *model.AcrossFacts, slots map[uint32]bool) bool {
	some := false
	for k, rs := range y.Returns.Slot {
		if !slots[rs] {
			continue
		}
		set := y.Returns.Set[k]
		if y.Sets.Reason[set] != model.ReasonInvalid || y.Returns.Before[k] != model.ExposureNone {
			return false
		}
		ms := cellbind.Members(y, set)
		if len(ms) == 0 {
			return false
		}
		for _, m := range ms {
			if y.Objects.Kind[m] != model.ObjAlloc {
				return false
			}
		}
		some = true
	}
	return some
}
