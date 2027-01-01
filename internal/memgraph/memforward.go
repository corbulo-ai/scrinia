package memgraph

import (
	"encoding/binary"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The forward follow (the memory-cells design, "the forward narrowing"): a question following what a write stores
// (reach, value-calls) carries, from the write's memory node on, the write's cell: the objects of the write's base
// set under the variable identity of its chain (cellWritten), on any variable but other code (a variable private to
// one object holds that object's cell alone). On the write's own function's variables:
//   - "memory before" read in (the next node of the chain, ObjectNarrow) narrows the cell: a later write that wholly
//     replaces one exact object (its Prev row Strong, its base set that one object) removes that object from the
//     carried objects, and the follow stops where none is left; a write to another object is passed;
//   - "memory read" read in, and a library load's read (ObjectMeets), is taken when the read's base set may name one
//     of the carried objects (cellbind.Index.MayNameAny).
//
// For a write whose base set is not stored or is open, and for a fact carrying no written cell, the stored chain
// decides: the follow stops before a Strong write and takes every read. Nothing of it is
// computed before a question asks.
//
// A written cell carries a member path (memmember.go, cellRead): a read of another member of the cell's own objects
// is not taken, a read of the path's head member or of the whole objects is.

// writtenOnto is the written cell a forward rule's "memory written" step from a stored value, carried by read, onto
// memory node m carries (false: none, the stored chain decides): m is a write's node on a variable a cell is carried
// on (not other code) whose base set is stored and closed. The cell's path is the one the write gives the stored
// value's (writtenPath; none when the write forgets it).
func (r *run) writtenOnto(ru *Rule, read, m uint32) (uint32, bool) {
	gr := r.gr
	if ru.Fam != FamMemValue || ru.Adj != Out || gr.Kinds[m] != KindMemory || !gr.Fn(gr.Owner[m]) || gr.fns[gr.Owner[m]].absent {
		return 0, false
	}
	f := gr.fns[gr.Owner[m]]
	mk := f.keys[m-f.off[2]]
	if mk.kind != model.MemDef || !carried(f.x, mk.part, cellbind.OtherCodeVar(f.x)) {
		return 0, false
	}
	ws, ok := cellbind.WriteSet(f.b, f.x, mk.ref)
	if !ok || f.x.Sets.Reason[ws] != model.ReasonInvalid || len(cellbind.Members(f.x, ws)) == 0 {
		return 0, false
	}
	v := cellbind.VarOf(f.x, mk.part)
	path := ""
	if r.members {
		path = gr.writtenPath(f.value(mk.ref), v, gr.memberPath(read))
	}
	// an element cell of allocations made here: the question follows every reference to them (MemberInside)
	_, member := gr.pathAccessOf(f.value(mk.ref))
	refs := r.inside && (member == elemMember || inElements(path)) && allAllocs(f.x, cellbind.Members(f.x, ws))
	gone := ""
	if gr.carriedOf(f).replaced[mk.ref] {
		gone = goneAdd("", cellbind.Members(f.x, ws)[0]) // a member copy right after the write replaces it
	}
	return gr.cellOf(cellKey{owner: gr.Owner[m], set: ws, v: v, role: cellWritten, path: path, refs: refs, gone: gone}), true
}

// written is the written cell carried id names on memory node n of its own function, with the objects still carried
// (false: id carries no written cell there).
func (r *run) written(id, n uint32) (cellKey, []uint32, bool) {
	gr := r.gr
	c, ok := gr.cellAt(id)
	if !ok || c.role != cellWritten || gr.Kinds[n] != KindMemory || gr.Owner[n] != c.owner {
		return cellKey{}, nil, false
	}
	if c.spent {
		return c, nil, true // no object of it is named again
	}
	f := gr.fns[c.owner]
	var left []uint32
	for _, o := range cellbind.Members(f.x, c.set) {
		if !goneHas(c.gone, o) {
			left = append(left, o)
		}
	}
	return c, left, true
}

// forwardHolds is forward check c of edge k (adjacency a) from memory node n for a fact carrying id.
func (r *run) forwardHolds(c ObjectCheck, id, n uint32, a *Adj, k uint32) bool {
	wc, left, ok := r.written(id, n)
	if !ok {
		if r.gr.isHeldCell(id) {
			return false // it moves by its own steps alone (memheld.go)
		}
		return c != ObjectNarrow || a.Flag[k] == 0 // the stored chain: on only past a write that is not Strong
	}
	m := a.To[k]
	if wc.spent {
		return c == ObjectNarrow // on along the chain; no read takes it
	}
	if r.gr.otherCode(n) {
		if c == ObjectNarrow {
			return len(r.opReplaced(wc, left, m)) < len(left)
		}
		return r.otherCodeTakes(wc, left, id, n, m)
	}
	if c == ObjectNarrow {
		_, gone := r.replacedOne(wc, m)
		return !gone || len(left) > 1
	}
	o := r.objFn(wc.owner)
	some := false
	if r.partAsWhole(wc, n) && !r.partAtEntry(wc, m) {
		return false // the function wrote the part before this read: that state's own chain holds the cell
	}
	for _, rc := range r.ownReads(wc, n, m) {
		some = true
		if r.writtenReadHolds(wc, m) && r.aliasMeets(o.ix.MeetAny(left, rc.set), o.ix.OpenReason(rc.set), n, m) {
			if take, _ := r.cellRead(o, wc, rc.set, m); take {
				r.elementCandidate(wc, n, id, m)
				return true
			}
		}
	}
	return !some // a read the predicate does not decide on this variable (its base set is not closed): a candidate
}

// partAsWhole reports whether written cell wc is a part's, carried at node n on the variable of the whole (entrySiblings).
func (r *run) partAsWhole(wc cellKey, n uint32) bool {
	f := r.gr.fns[wc.owner]
	w := cellbind.VarOf(f.x, f.keys[n-f.off[2]].part)
	return wc.v.Flavor == model.FlavorPart && w.Flavor == model.FlavorWhole && w.Kind == wc.v.Kind && w.Key == wc.v.Key
}

// partAtEntry reports whether the state read m sees of part cell wc's variable is its function's entry: no stored row
// gives it another.
func (r *run) partAtEntry(wc cellKey, m uint32) bool {
	f := r.gr.fns[wc.owner]
	at := true
	r.gr.Fwd.Edges(m, graphaccess.FamHops, func(k uint32) {
		if n := r.gr.Fwd.To[k]; r.gr.Kinds[n] == KindMemory && cellbind.VarOf(f.x, f.keys[n-f.off[2]].part) == wc.v {
			at = false
		}
	})
	return at
}

// ownReads are the cells read node m reads on memory node n's variable, n a node of written cell wc's own function.
func (r *run) ownReads(wc cellKey, n, m uint32) []readCell {
	f := r.gr.fns[wc.owner]
	p := f.keys[n-f.off[2]].part
	var out []readCell
	for _, rc := range r.objFn(wc.owner).reads[m] {
		if rc.part == p {
			out = append(out, rc)
		}
	}
	return out
}

// forwardReadPath is the member path the value read node m reads from memory node n holds, for a fact carrying id
// whose read forwardHolds took: the path each cell m reads that may hold the carried objects gives it (cellRead), a
// place not known when they differ or none decides, the value itself when the fact carries no written cell.
func (r *run) forwardReadPath(id, n, m uint32) string {
	wc, left, ok := r.written(id, n)
	if !ok || wc.spent || wc.path == "" || wc.path == pathUnknown {
		return wc.path
	}
	o := r.objFn(wc.owner)
	var rcs []readCell
	if r.gr.otherCode(n) {
		rcs = r.otherCodeReads(wc, o, o.reads[m])
	} else {
		rcs = r.ownReads(wc, n, m)
	}
	path, some := "", false
	for _, rc := range rcs {
		if !r.writtenReadHolds(wc, m) || o.ix.MeetAny(left, rc.set) == cellbind.MeetNone {
			continue
		}
		take, p := r.cellRead(o, wc, rc.set, m)
		switch {
		case !take:
		case !some:
			path, some = p, true
		case p != path:
			return pathUnknown
		}
	}
	if !some {
		return pathUnknown // a read the predicate does not decide (forwardHolds' candidate)
	}
	return path
}

// replacedOne is the object written cell wc carries that the write at memory node m wholly replaces (its base set
// exactly that object, and its Prev row Strong or the write a store through a pointer to one run-time object), and
// whether there is one.
func (r *run) replacedOne(wc cellKey, m uint32) (uint32, bool) {
	gr := r.gr
	if gr.Kinds[m] != KindMemory || gr.Owner[m] != wc.owner {
		return 0, false
	}
	f := gr.fns[wc.owner]
	mk := f.keys[m-f.off[2]]
	if mk.kind != model.MemDef {
		return 0, false
	}
	pr, ok := cellbind.PrevRow(f.x, mk.ref, mk.part)
	if !ok {
		return 0, false
	}
	ws, ok := cellbind.WriteSet(f.b, f.x, mk.ref)
	if !ok || f.x.Sets.Reason[ws] != model.ReasonInvalid {
		return 0, false
	}
	ms := cellbind.Members(f.x, ws)
	if len(ms) != 1 || goneHas(wc.gone, ms[0]) || !slices.Contains(cellbind.Members(f.x, wc.set), ms[0]) {
		return 0, false
	}
	// a store through a pointer (*b = v) replaces the whole object it names, every cell of it on every variable of its
	// storage: when that is one run-time object (ObjSingle), as for a Strong row (derive across: a row of the write's
	// own variable or of a part it covers)
	whole := f.b.Ops.Kind[mk.ref] == model.OpStore && f.x.Objects.Flags[ms[0]]&model.ObjSingle != 0
	if f.x.Prev.Strong[pr] == 0 && !whole && !r.sameField(wc, f, mk.ref) {
		return 0, false
	}
	return ms[0], true
}

// sameField reports whether write w of f certainly replaces the field that written cell wc's path starts at, on a variable
// the type's fields share: it writes that field, and its row on the field's own variable is Strong.
func (r *run) sameField(wc cellKey, f *fnInfo, w uint32) bool {
	if wc.v.Kind == model.PartitionField {
		return false
	}
	head, _, ok := pathHead(wc.path)
	if !ok || wc.path == pathUnknown || isKeyMember(head) {
		return false
	}
	acc, name := r.gr.accessOf(f.value(w))
	own, ok := cellbind.FirstPrev(f.x, w)
	return ok && acc == accessMember && name == head && f.x.Prev.Strong[own] != 0
}

// replacedAt reports whether a fact carrying id at memory node n of its written cell's own function ends at the next
// write m of the chain: m wholly replaces the last object the cell carries (replacedOne), so no state after m holds
// the written value, and the follow stops with nothing left to break on.
func (r *run) replacedAt(id, n, m uint32) bool {
	wc, left, ok := r.written(id, n)
	if !ok || wc.spent || r.gr.otherCode(n) || len(left) != 1 {
		return false
	}
	o, gone := r.replacedOne(wc, m)
	return gone && o == left[0]
}

// narrowWritten is what a fact carrying id carries onto memory node m by "memory before" read in: the written cell less
// the object m's write replaces (forwardHolds keeps the step only while one is left).
func (r *run) narrowWritten(id, m uint32) uint32 {
	wc, ok := r.gr.cellAt(id)
	if !ok || wc.role != cellWritten || wc.spent {
		return id
	}
	if r.gr.otherCode(m) {
		_, left, _ := r.written(id, m)
		for _, o := range r.opReplaced(wc, left, m) {
			wc.gone = goneAdd(wc.gone, o)
		}
		return r.gr.cellOf(wc)
	}
	o, gone := r.replacedOne(wc, m)
	if !gone {
		return id
	}
	wc.gone = goneAdd(wc.gone, o)
	return r.gr.cellOf(wc)
}

// goneHas reports whether object o is among gone's.
func goneHas(gone string, o uint32) bool {
	for i := 0; i+4 <= len(gone); i += 4 {
		if binary.LittleEndian.Uint32([]byte(gone[i:i+4])) == o {
			return true
		}
	}
	return false
}

// goneAdd is gone with object o, ascending.
func goneAdd(gone string, o uint32) string {
	var os []uint32
	for i := 0; i+4 <= len(gone); i += 4 {
		os = append(os, binary.LittleEndian.Uint32([]byte(gone[i:i+4])))
	}
	os = append(os, o)
	slices.Sort(os)
	b := make([]byte, 0, 4*len(os))
	for _, x := range os {
		b = binary.LittleEndian.AppendUint32(b, x)
	}
	return string(b)
}

// forwardCheckOf is the forward check a rule's "object" names (objectCheckOf), on the family and adjacency it reads.
func forwardCheckOf(name string, fam graphaccess.Family, adj Adjacency) (ObjectCheck, bool, error) {
	switch name {
	case "meets":
		if fam != graphaccess.FamHops && fam != FamLibLoad || fam == graphaccess.FamHops && adj != In || fam == FamLibLoad && adj != Out {
			return 0, true, errObject(name, "hops read in or lib-load read out")
		}
		return ObjectMeets, true, nil
	case "narrow":
		if fam != graphaccess.FamPrev || adj != In {
			return 0, true, errObject(name, "prev read in")
		}
		return ObjectNarrow, true, nil
	}
	return 0, false, nil
}

// otherCodeTakes reports whether a read hopping onto other-code node n (read node m) takes the written cell wc with
// the objects left: some cell the read reads is the cell's (otherCodeReads), may name a carried object, reads the
// cell's member (cellRead), and its own variable was not replaced since n.
func (r *run) otherCodeTakes(wc cellKey, left []uint32, id, n, m uint32) bool {
	if r.chainEnded(m, n) {
		return false
	}
	o := r.objFn(wc.owner)
	for _, rc := range r.otherCodeReads(wc, o, o.reads[m]) {
		if r.writtenReadHolds(wc, m) && r.aliasMeets(o.ix.MeetAny(left, rc.set), o.ix.OpenReason(rc.set), n, m) {
			if take, _ := r.cellRead(o, wc, rc.set, m); take {
				r.elementCandidate(wc, n, id, m)
				return true
			}
		}
	}
	return r.untypedTakes(wc, left, id, n, m)
}

// detailUntypedRead is the detail of the break at a read through a value whose type is not established, after a write
// that may have replaced the cell.
const detailUntypedRead = "a read through a value whose type is not known may read the written cell: whether a write before it replaced the cell is not known"

// untypedTakes is otherCodeTakes for a read through a value of no known type (objFn.untyped). The read takes the cell
// where nothing in its function wrote the member before it. After such a write the follow breaks: a write through a
// value of no known type states no replacement.
func (r *run) untypedTakes(wc cellKey, left []uint32, id, n, m uint32) bool {
	o := r.objFn(wc.owner)
	for _, u := range o.untyped[m] {
		if len(r.otherCodeReads(wc, o, []readCell{u.readCell})) == 0 || o.ix.MeetAny(left, u.set) == cellbind.MeetNone || !r.writtenReadHolds(wc, m) {
			continue
		}
		if !u.written {
			return true
		}
		r.forwardBreak(n, id, model.ReasonMissingType, detailUntypedRead)
	}
	return false
}

// otherCodeReads are the cells of rcs, which a read node reads, that are written cell wc's (its variable's identity, or what a
// library row writes through the read's objects), read hopping onto an other-code node.
func (r *run) otherCodeReads(wc cellKey, o *objFn, rcs []readCell) []readCell {
	f := r.gr.fns[wc.owner]
	var out []readCell
	for _, rc := range rcs {
		v := cellbind.VarOf(f.x, rc.part)
		if wc.lib != 0 {
			if !noCell(wc.lib) {
				row, lx := int(wc.lib-1), r.gr.fns[wc.libFn].x
				if writesOtherCell(lx, uint32(lx.Library.Call[row]), row, v) {
					continue
				}
			}
			if bs, open := o.ix.Relate(wc.set, cellbind.Cell{Var: v, Set: rc.set}); len(bs) == 0 && !open {
				continue
			}
		} else if !varMeets(v, wc.v) {
			continue
		}
		out = append(out, rc)
	}
	return out
}

// opReplaced are the carried objects of written cell wc (left) the writes other-code node m's op set lists wholly
// replace: each a Strong write of a variable of the cell's identity whose base set is that one object.
func (r *run) opReplaced(wc cellKey, left []uint32, m uint32) []uint32 {
	gr := r.gr
	if wc.lib != 0 || gr.Kinds[m] != KindMemory || gr.Owner[m] != wc.owner || !gr.otherCode(m) {
		return nil
	}
	f := gr.fns[wc.owner]
	x := f.x
	mk := f.keys[m-f.off[2]]
	if mk.kind != model.MemDef {
		return nil
	}
	oc := cellbind.OtherCodeVar(x)
	before := cellbind.OtherCodeBefore(x, mk.ref, oc)
	var out []uint32
	for e, op := range x.Calls.Op {
		if uint32(op) != mk.ref {
			continue
		}
		cellbind.ForPairs(x, x.Calls.Set[e], func(k uint32) {
			p, w := x.CallPairs.Partition[k], x.CallPairs.Ref[k]
			if x.CallPairs.Kind[k] != model.MemDef || !varMeets(cellbind.VarOf(x, p), wc.v) {
				return
			}
			pr, ok := cellbind.PrevRow(x, w, p)
			if !ok || x.Prev.Strong[pr] == 0 {
				return
			}
			if after, _ := cellbind.CodeAfter(x, oc, before, cellbind.Node{Kind: model.MemDef, Ref: w}); len(after) > 0 {
				return
			}
			ws, ok := cellbind.WriteSet(f.b, x, w)
			if !ok || x.Sets.Reason[ws] != model.ReasonInvalid {
				return
			}
			if ms := cellbind.Members(x, ws); len(ms) == 1 && slices.Contains(left, ms[0]) && !slices.Contains(out, ms[0]) {
				out = append(out, ms[0])
			}
		})
	}
	return out
}

// forwardTables makes the question's table of made forward steps on its first use.
func (r *run) forwardTables() {
	if r.fw == nil {
		r.fw = &forwardEdges{at: map[forwardKey][]uint32{}, listed: map[uint32]map[memKey][]uint32{}, breaks: map[[2]uint32][]forwardBreak{}, gated: map[[2]uint32]*gatedSteps{}, kept: map[[2]uint32]heldWhy{}, keptBy: map[[2]uint32]keeping{}, before: map[[2]uint32][]bool{}, defs: map[uint32]map[uint32][]uint32{}, held: map[[2]uint32]bool{},
			given: map[given][]uint32{}, handed: map[uint32]map[uint32][]holdingSlot{}, private: map[given]bool{}, later: map[uint32]*chainLater{}, exits: map[[2]uint32]*exitNodes{}, returns: map[uint32]map[model.BlockIx][]int{}, bySite: map[forwardSite][]uint32{},
			objects: map[uint32]*heldObjects{}, stops: map[uint32]map[uint32][]heldStop{}, ways: map[uint32]*variableWays{}, copies: map[[2]uint32][]int{}, holdings: map[uint32]*holdings{}, holds: newHoldTable(), alike: map[uint32]map[uint32][]uint32{}, alikeOut: map[alikeKey]alikeHeld{}, single: map[[2]uint32]setLess{}, states: map[uint32]stateWrite{}, returned: map[uint32]map[uint32]map[uint32]bool{}}
	}
}
