package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A library load (spec 8 §5.2): a call whose rule row reads what lies below an operand — a declared cell
// (catalog.Cell: atomic.Value.Load, sync.Map.Load), or the cells a slice's elements or a pointer's pointee are
// (bytes.Equal) — is a read of that cell's variable, stored by derive across as the call's Reads row and its Hops
// (derive/across/libraryrows.go libraryReads, cellAccesses), and the row's Read names the variable. A row whose read
// uses no one variable (a map's values and keys together) is no load here, and keeps the FlagLibBelow break; an
// element or a key of a map (PassElement, PassKey) is one.

// libLoad is one load row of a call: the Library row, the result slot it fills and the partition of its cell.
type libLoad struct {
	row  int
	slot uint32
	part uint32
}

// resultLoad reports whether library row n is a load into a result's own value: End EndResult from a source operand,
// passing what it points at (PassBelow: what a catalogue cell load states, catalog.CellOf, and a read of what an
// operand points at) or an element or a key of it (PassElement, PassKey: an array's pop, a Map's get), never into what
// the result points at or its parts (LibBelowResult: the result itself is no load — a child context's cancellation
// cell is its parent's, the child is made).
func resultLoad(l *model.AcrossLibrary, n int) bool {
	return l.End[n] == model.EndResult && l.From[n] != model.NoIndex && l.Flags[n]&model.LibBelowResult == 0 &&
		(l.Pass[n] == model.PassBelow || l.Pass[n] == model.PassElement || l.Pass[n] == model.PassKey || model.ElemOfElem(l.Pass[n]))
}

// libLoads are call c's load rows the stored rows support: resultLoad rows with a Read variable that is one of the
// call's hop partitions (its Reads row's), never the other-code one.
func libLoads(x *model.AcrossFacts, c uint32) []libLoad {
	rd, ok := cellbind.ReadRow(x, c)
	if !ok {
		return nil
	}
	var loads []libLoad
	l := &x.Library
	sp := x.Reads.Hops[rd]
	lo, hi := cellbind.LibRows(x, c)
	for n := lo; n < hi; n++ {
		if !resultLoad(l, n) || l.Read[n] == model.NoIndex {
			continue // a row into what the result points at (LibBelowResult) is no load into the result's own value
		}
		part := l.Read[n]
		if x.Partitions.Kind[part] == model.PartitionOtherCode {
			continue
		}
		for h := sp.Off; h < sp.Off+sp.N; h++ {
			if x.Hops.Partition[h] == part {
				loads = append(loads, libLoad{row: n, slot: l.To[n], part: part})
				break
			}
		}
	}
	return loads
}

// passKinds are the variables a library row's source reads below its operand, by what it passes on (the old
// reader's passedCell): an element, a key, what the operand points at.
var passKinds = map[model.PassKind][]model.PartitionKind{
	model.PassElement:     {model.PartitionElem, model.PartitionMapVal},
	model.PassKey:         {model.PartitionMapKey},
	model.PassBelow:       {model.PartitionDeref},
	model.PassElemElement: {model.PartitionElem, model.PartitionMapVal}, // below the operand's elements (derive across: by their type)
	model.PassElemKey:     {model.PartitionMapKey},
}

// passedCells are the KindLibPassed nodes of facts x (spec 8 §4.1a), in library-row order: one per (call, source
// operand, pass) of an EndCallbackParam row, or a part store row (model.PartStore), passing an element, a key, a part
// of an element or what the operand points at; one per
// memory row loading a declared cell below its source (LibFieldFrom) and per row reading one for the callee's own use
// (EndRead), and per callback row invoking a member of its
// operand (model.AcrossLibrary.InvokesMember), whose read uses one variable (its Read); and one per (call, result
// slot) of a PassIndex row: the index object the call makes in the result's elements, a value the library makes
// (FlagLibMade), no read.
func passedCells(x *model.AcrossFacts) []passedCell {
	var out []passedCell
	l := &x.Library
	for r := range l.Call {
		p := passedCell{call: uint32(l.Call[r]), from: l.From[r], pass: l.Pass[r], row: -1}
		switch {
		case l.Pass[r] == model.PassIndex:
			p.from = l.To[r] // the index object the call makes in the elements of result To: its node (indexNode)
		case l.From[r] != model.NoIndex && l.MemberPart(r) && l.End[r] != model.EndMemory && model.PartStore(l.End[r], l.Flags[r]) &&
			len(passKinds[l.Pass[r]]) > 0:
			if l.Read[r] == model.NoIndex {
				continue // the load uses no one variable (the member is not read): its call's gap stays
			}
			p.row = r // a part of the source operand's member: its own load, the variable its stored Read names
		case l.From[r] == model.NoIndex:
			continue
		case l.End[r] == model.EndMemory && l.Flags[r]&model.LibFieldFrom != 0, l.End[r] == model.EndRead:
			if l.Read[r] == model.NoIndex {
				continue // the load uses no one variable: the row keeps its operand source (libraryWrites)
			}
			p.row = r
		case cellLoadRow(l, r):
			// a declared cell loaded below the operand and passed on (a promise's rejection a handler receives) or
			// stored (a then's rejection carried to its new promise): the variable its Read names
			if l.Read[r] == model.NoIndex {
				continue
			}
			p.row = r
		case l.End[r] == model.EndCallback && l.InvokesMember(r):
			// the member whose function the library invokes, loaded under the operand (its Read): the node the
			// call's callback row names (rows.go)
			if l.Read[r] == model.NoIndex {
				continue
			}
			p.row = r
		case l.End[r] != model.EndCallbackParam && !model.PartStore(l.End[r], l.Flags[r]) || len(passKinds[l.Pass[r]]) == 0:
			continue // (a part store passes on what it reads under its source too: partStoreRows)
		}
		seen := false
		for _, q := range out {
			seen = seen || q == p
		}
		if !seen {
			out = append(out, p)
		}
	}
	return out
}

// cellLoadRow reports whether library row r of l is a callback parameter row or a part store (model.PartStore) whose
// source is a declared cell below its operand (PassBelow with LibFieldPath): its passed node reads that cell's
// variable (its Read), never what the operand points at.
func cellLoadRow(l *model.AcrossLibrary, r int) bool {
	return (l.End[r] == model.EndCallbackParam || model.PartStore(l.End[r], l.Flags[r])) && l.From[r] != model.NoIndex &&
		l.Pass[r] == model.PassBelow && l.Flags[r]&model.LibFieldPath != 0
}

// passedRow is the row a passed node of library row r of l is keyed by (passedNode): r for a cell load (cellLoadRow)
// and for a part of the source operand's member (MemberPart, its own load: passedCells), -1 for a callback's or a
// part store's passed cell.
func passedRow(l *model.AcrossLibrary, r int) int {
	if cellLoadRow(l, r) || l.MemberPart(r) && l.End[r] != model.EndMemory {
		return r
	}
	return -1
}

// passedKind reports whether partition kind k is a variable some pass reads below an operand.
func passedKind(k model.PartitionKind) bool {
	for _, ks := range passKinds {
		for _, x := range ks {
			if x == k {
				return true
			}
		}
	}
	return false
}

// passedOwn is the one hop row of call c's read (span sp) on a variable of pass's kinds that may hold the cell
// under operand slot from: a shared variable, or a private one whose object is one the operand can be (another
// operand's private variable is that operand's cell, never this one's). It is the passed cell's own variable (spec
// 8 §4.1a). ok is false when the read has none (the operand's variable is at its entry state, so the read stores
// no row of it), or several (two cells of different types: no row says which is this operand's).
func passedOwn(x *model.AcrossFacts, c uint32, sp model.Span, p passedCell) (uint32, bool) {
	if p.row >= 0 { // a declared cell's load: the variable the row's stored Read names
		for h := sp.Off; h < sp.Off+sp.N; h++ {
			if x.Hops.Partition[h] == x.Library.Read[p.row] {
				return h, true
			}
		}
		return 0, false
	}
	set, closed := passedSet(x, c, p)
	own, n := uint32(0), 0
	for h := sp.Off; h < sp.Off+sp.N; h++ {
		part := x.Hops.Partition[h]
		kind := false
		for _, k := range passKinds[p.pass] {
			kind = kind || x.Partitions.Kind[part] == k
		}
		if !kind {
			continue
		}
		if o := x.Partitions.Owner[part]; o != model.NoIndex {
			if !closed || x.Sets.Reason[set] != model.ReasonInvalid || !member(x, set, o) {
				continue
			}
		}
		own, n = h, n+1
	}
	return own, n == 1
}

// passedSet is the set of the objects passed cell p of call c is read under: the source operand's origins, or for a
// part of the operand's elements (model.ElemOfElem) or member (MemberPart) the objects the call's first load
// gives, its row's stored Base (derive across's twoLoads); ok false when it has none.
func passedSet(x *model.AcrossFacts, c uint32, p passedCell) (model.SetID, bool) {
	if p.row >= 0 && x.Library.MemberPart(p.row) {
		return cellbind.LibBase(x, c, p.row, p.from) // a part of the operand's member: under the objects its load gives
	}
	if !model.ElemOfElem(p.pass) {
		return cellbind.OriginSet(x, c, p.from)
	}
	l := &x.Library
	lo, hi := cellbind.LibRows(x, c)
	for n := lo; n < hi; n++ {
		if l.From[n] == p.from && l.Pass[n] == p.pass && n < len(l.Base) && l.Base[n] != model.SetID(model.NoIndex) {
			return l.Base[n], true
		}
	}
	return 0, false
}

// member reports whether object o is in origin set s.
func member(x *model.AcrossFacts, s model.SetID, o uint32) bool {
	for _, m := range cellbind.Members(x, s) {
		if m == o {
			return true
		}
	}
	return false
}

// libPassedRows appends the FamLibLoad rows of f's KindLibPassed nodes of call op i (node v), the §5.2 join applied
// to a passed cell (spec 8 §4.1a): from the memory node of the call's hop row on the cell's own variable (passedOwn)
// and of each hop row on a variable no pass reads (other code, part and whole writes, field and pointer stores) to
// the node. Slot is the call's node. A node whose own hop is not stated gets none (its FlagLibBelow break holds).
func (gr *Graph) libPassedRows(out []row, f *fnInfo, i, v uint32) []row {
	x := f.x
	rd, ok := cellbind.ReadRow(x, i)
	if !ok {
		return out
	}
	sp := x.Reads.Hops[rd]
	for k, p := range f.passed {
		if p.call != i || p.pass == model.PassIndex {
			continue // an index object is made by the call: it reads nothing
		}
		own, ok := passedOwn(x, i, sp, p)
		if !ok {
			continue
		}
		n := f.off[8] + uint32(k)
		for h := sp.Off; h < sp.Off+sp.N; h++ {
			part := x.Hops.Partition[h]
			if h != own && p.row >= 0 && x.Library.End[p.row] == model.EndRead {
				if x.Library.Flags[p.row]&model.LibSettled != 0 || x.Hops.Kind[h] == model.MemEntry || !fieldContext(f, part) {
					continue // what a settled read finds is its own variable's; a container nothing here writes (derive across keeps no such row of the program's own reads: record.go), or no container
				}
			} else if h != own && passedKind(x.Partitions.Kind[part]) {
				continue
			}
			if h != own && p.row >= 0 && (otherCell(x, i, p.row, part) || belowLoad(x, p.row) && !belowContext(x, part)) {
				continue // another load's cell, or a handle level the cell is reached through (as libLoadRows)
			}
			if h != own && readsField(x, p) && x.Partitions.Kind[part] == model.PartitionField {
				continue // another member's variable: it never holds this member's value
			}
			if m, ok := f.mem[memKey{x.Hops.Kind[h], x.Hops.Ref[h], part}]; ok {
				out = append(out, row{from: f.off[2] + m, to: n, fam: FamLibLoad, slot: v, compl: model.CompletenessClosedSet})
			}
		}
	}
	return out
}

// fieldContext reports whether a write on variable part of f may replace a field of an object the callee reads for its
// own use (EndRead): the whole of what holds it, by its container's variable or that of every whole write, other code,
// and a store through a pointer. The field's type is not stated in the body, so a store through a pointer of the
// field's own type is seen as the write of a part it also is, where the function makes such a store; without one a
// write of a part is another field's.
func fieldContext(f *fnInfo, part uint32) bool {
	t := &f.x.Partitions
	switch t.Kind[part] {
	case model.PartitionOtherCode, model.PartitionWholeWrite, model.PartitionPointerStore:
		return true
	case model.PartitionDeref:
		return t.Flavor[part] == model.FlavorWhole
	case model.PartitionPartWrite:
		return slices.Contains(f.b.Ops.Kind, model.OpStore)
	case model.PartitionInvalid, model.PartitionField, model.PartitionElem, model.PartitionMapVal, model.PartitionMapKey,
		model.PartitionChanElem, model.PartitionFieldStore:
	}
	return false
}

// readsField reports whether passed cell p is one field of its operand's objects: a member whose function the library
// invokes, or a cell the callee reads for its own use (EndRead).
func readsField(x *model.AcrossFacts, p passedCell) bool {
	return p.row >= 0 && (x.Library.InvokesMember(p.row) || x.Library.End[p.row] == model.EndRead)
}

// otherCell reports whether partition p of call c's variables is the cell another declared-cell row of c names
// (its key that row's Field, not row n's): a hop row on it is another read of the call, not a container of row n's
// cell (the old reader's otherCell, walk/value_libcell.go).
func otherCell(x *model.AcrossFacts, c uint32, n int, p uint32) bool {
	if x.Partitions.Kind[p] == model.PartitionOtherCode {
		return false
	}
	l := &x.Library
	key := x.Partitions.Key[p]
	lo, hi := cellbind.LibRows(x, c)
	for m := lo; m < hi; m++ {
		if cellbind.CellRow(l, m) && l.Field[m] == key && l.Field[m] != l.Field[n] {
			return true
		}
	}
	return false
}

// libLoadRows appends the FamLibLoad rows of call op i (node v) of f, a join of its stored rows: for each load row,
// from each memory node the call's hop rows name — on the cell's own partition, and on every other partition but
// another load's cell (the context: other code, whole and part writes, the container's levels, which may have
// replaced the cell) — to each value taking the row's result slot (loadTakers). Slot is the call's node.
func (gr *Graph) libLoadRows(out []row, f *fnInfo, i, v uint32, consumers func(call, slot uint32) []uint32) []row {
	loads := libLoads(f.x, i)
	if len(loads) == 0 {
		return out
	}
	var hops []uint32 // the call's hop nodes
	gr.Fwd.Edges(v, graphaccess.FamHops, func(e uint32) { hops = append(hops, gr.Fwd.To[e]) })
	for _, ld := range loads {
		cs := loadTakers(consumers(i, ld.slot), v)
		for _, m := range hops {
			p := f.keys[m-f.off[2]].part
			if p != ld.part && (otherCell(f.x, i, ld.row, p) || belowLoad(f.x, ld.row) && !belowContext(f.x, p)) {
				continue
			}
			for _, c := range cs {
				out = append(out, row{from: m, to: c, fam: FamLibLoad, slot: v, compl: model.CompletenessClosedSet})
			}
		}
	}
	return out
}

// loadTakers are the values taking a load row's slot: the slot's Extracts, the call value only when the call has none
// for it (the old reader's libLoaded; a multi-result call's own value is the tuple, which holds no one result).
func loadTakers(cs []uint32, call uint32) []uint32 {
	if len(cs) > 1 && cs[0] == call {
		return cs[1:]
	}
	return cs
}

// libCellParts are the partitions a declared-cell store row of call c may land its written value on (spec 8 §5.2,
// the store side): every variable the call defines but the other-code variable and another declared cell's
// variable — the row's own cell, and the object's whole, part and container variables. ok is false when no
// declared-cell row of c writes from operand from into operand to: the row lands on every variable (R5's candidate).
func libCellParts(x *model.AcrossFacts, c, from, to uint32) (keep func(p uint32) bool, ok bool) {
	l := &x.Library
	lo, hi := cellbind.LibRows(x, c)
	own := -1
	for n := lo; n < hi; n++ {
		if l.End[n] != model.EndMemory || l.From[n] != from || l.To[n] != to {
			continue
		}
		if !cellbind.CellRow(l, n) {
			return nil, false // a row of this operand writes what it does not name: every variable
		}
		if own >= 0 && l.Field[own] != l.Field[n] {
			return nil, false // the operand is written into two cells: no one cell is the row's
		}
		own = n
	}
	if own < 0 {
		return nil, false
	}
	return func(p uint32) bool {
		if belowLoad(x, own) && x.Partitions.Key[p] != l.Field[own] && !belowContext(x, p) {
			return false // a load the cell is reached through: the handle's variables are no place the value lands
		}
		return x.Partitions.Kind[p] != model.PartitionOtherCode && !otherCell(x, c, own, p)
	}, true
}

// writesOtherCell reports whether library row n of call c writes a declared cell other than the read's (its
// variable v is the cell another declared-cell row of c names): that row is no writer of the read.
func writesOtherCell(x *model.AcrossFacts, c uint32, n int, v cellbind.Var) bool {
	l := &x.Library
	if !cellbind.CellRow(l, n) || v.Kind == model.PartitionOtherCode || l.Field[n] == v.Key {
		return false
	}
	lo, hi := cellbind.LibRows(x, c)
	for m := lo; m < hi; m++ {
		if cellbind.CellRow(l, m) && l.Field[m] == v.Key {
			return true
		}
	}
	return false
}

// cellRead is one cell read of a function: its value node, its reading op, its hop rows, its own variable reached at
// node own, its base set (closed), and for a library load its load row (-1 otherwise).
type cellRead struct {
	read    uint32
	op      uint32
	sp      model.Span
	part    uint32
	own     cellbind.Node
	set     model.SetID
	load    int
	passed  bool // a KindLibPassed node's read (spec 8 §4.1a): its own variable and those no pass reads
	field   bool // a passed read of one field for the callee's own use (EndRead): its containers alone are its (fieldContext)
	settled bool // and nothing but its own variable's write may have put there what it finds (LibSettled)
	f       *fnInfo
}

// carries reports whether variable p is one of the read's: any of its hop partitions, but for a library load not
// another declared cell of the call (otherCell: a hop on it is another read of the call).
func (cr cellRead) carries(x *model.AcrossFacts, p uint32) bool {
	if cr.passed {
		return p == cr.part || cr.field && !cr.settled && fieldContext(cr.f, p) || !cr.field && !passedKind(x.Partitions.Kind[p])
	}
	return cr.load < 0 || p == cr.part || !otherCell(x, cr.op, cr.load, p)
}

// forCellReads visits f's cell reads whose rows are not Open and whose base set is closed. A library load
// (libLoads) is a read of its declared cell's variable whose base is the operand the load row reads below (spec 8
// §5.2), visited once per value taking the row's slot; any other read's base is cellbind.ReadBase and its own
// variable its first hop row's.
func forCellReads(f *fnInfo, visit func(cellRead)) {
	x, b := f.x, f.b
	var takers map[uint32][]uint32 // load call op → its Extract ops, made on the first load
	for rd, r := range x.Reads.Op {
		sp := x.Reads.Hops[rd]
		if sp.N == 0 || x.Reads.Compl[rd] == model.CompletenessOpen {
			continue
		}
		if loads := libLoads(x, uint32(r)); len(loads) > 0 {
			if takers == nil {
				takers = extractsOf(b)
			}
			for _, ld := range loads {
				set, ok := cellbind.LibBase(x, uint32(r), ld.row, x.Library.From[ld.row])
				if !ok || x.Sets.Reason[set] != model.ReasonInvalid {
					continue
				}
				for h := sp.Off; h < sp.Off+sp.N; h++ {
					if x.Hops.Partition[h] != ld.part {
						continue
					}
					own := cellbind.Node{Kind: x.Hops.Kind[h], Ref: x.Hops.Ref[h]}
					for _, v := range slotTakers(b, takers, uint32(r), ld.slot) {
						visit(cellRead{read: f.value(v), op: uint32(r), sp: sp, part: ld.part, own: own, set: set, load: ld.row})
					}
				}
			}
			continue
		}
		// a library call's argument cells it passes on: one read per KindLibPassed node, its base the operand
		for k, p := range f.passed {
			if p.call != uint32(r) || p.pass == model.PassIndex {
				continue // an index object reads nothing
			}
			own, ok := passedOwn(x, uint32(r), sp, p)
			if !ok {
				continue
			}
			set, ok := passedSet(x, uint32(r), p)
			if !ok || x.Sets.Reason[set] != model.ReasonInvalid {
				continue
			}
			visit(cellRead{read: f.off[8] + uint32(k), op: uint32(r), sp: sp, part: x.Hops.Partition[own],
				own: cellbind.Node{Kind: x.Hops.Kind[own], Ref: x.Hops.Ref[own]}, set: set, load: -1, passed: true, field: p.row >= 0 && x.Library.End[p.row] == model.EndRead,
				settled: p.row >= 0 && x.Library.Flags[p.row]&model.LibSettled != 0, f: f})
		}
		at, slot := cellbind.ReadBase(b, uint32(r))
		set, ok := cellbind.OriginSet(x, at, slot)
		if !ok || x.Sets.Reason[set] != model.ReasonInvalid {
			continue
		}
		visit(cellRead{read: f.value(uint32(r)), op: uint32(r), sp: sp, part: x.Hops.Partition[sp.Off],
			own: cellbind.Node{Kind: x.Hops.Kind[sp.Off], Ref: x.Hops.Ref[sp.Off]}, set: set, load: -1})
	}
}

// readBase is the operand whose objects read node r reads the cell of: a KindLibPassed node's source operand at
// its call, any other read's cellbind.ReadBase.
func (gr *Graph) readBase(f *fnInfo, r uint32) (op, slot uint32) {
	if gr.Kinds[r] == KindLibPassed {
		p := f.passed[r-f.off[8]]
		return p.call, p.from
	}
	return cellbind.ReadBase(f.b, gr.Local(r))
}

// extractsOf maps each call op of b to its Extract ops.
func extractsOf(b *model.Body) map[uint32][]uint32 {
	o := &b.Ops
	out := map[uint32][]uint32{}
	for i, k := range o.Kind {
		if k == model.OpExtract {
			out[uint32(o.A[i])] = append(out[uint32(o.A[i])], uint32(i))
		}
	}
	return out
}

// slotTakers are the ops taking result slot s of call c: each Extract of the slot, else (slot 0) the call itself
// (as loadTakers).
func slotTakers(b *model.Body, extracts map[uint32][]uint32, c, s uint32) []uint32 {
	var out []uint32
	for _, e := range extracts[c] {
		if uint32(b.Ops.B[e]) == s {
			out = append(out, e)
		}
	}
	if len(out) == 0 && s == 0 {
		out = append(out, c)
	}
	return out
}
