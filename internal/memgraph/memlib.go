package memgraph

import (
	"context"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The memory follow's step at a library call (the memory-cells design, case 5: library containers): a cell read's
// other-code chain, or a caller's cell's (memcaller.go), at a library call takes, per stored memory row of the call's
// rule (AcrossLibrary EndMemory) that writes through an operand whose objects may hold the cell
// (cellbind.Index.Relate), a FamLibCell edge to what the row writes: its source operand's value, or the call's own
// value when the rule states no input. The question makes the edge when it reaches the node (never stored, never
// made at load); Slot is the call. A row writing another declared cell of the call than the cell's own
// (writesOtherCell) is none of the cell's. A library's write of a declared cell on the cell's own variable is a
// write of that chain (libload.go libCellParts) and needs no step here.

// eachLibCell takes fact f's FamLibCell edges for a rule of that family read out (the question makes them).
func (r *run) eachLibCell(dir Adjacency, f fact, fam graphaccess.Family, take func(a *Adj, k uint32)) {
	if fam != FamLibCell || dir != Out {
		return
	}
	if a, ks := r.libCellEdges(f); a != nil {
		for _, k := range ks {
			take(a, k)
		}
	}
}

// libCellEdges are fact f's FamLibCell edges (in the question's made table, cellCalls).
func (r *run) libCellEdges(f fact) (made *Adj, keys []uint32) {
	gr, n := r.gr, f.node
	if gr.Kinds[n] != KindMemory || f.read == noRead || !gr.otherCode(n) || !gr.Fn(gr.Owner[n]) || gr.fns[gr.Owner[n]].absent {
		return nil, nil
	}
	cc := r.cellCallTable()
	key := [2]uint32{n, f.read}
	if ks, ok := cc.lib[key]; ok {
		return &cc.adj, ks
	}
	owner := gr.Owner[n]
	fn := gr.fns[owner]
	mk := fn.keys[n-fn.off[2]]
	var ks []uint32
	if mk.kind == model.MemDef && fn.b.Ops.Kind[mk.ref] == model.OpCall {
		o := r.objFn(owner)
		add := func(from, aux uint32, compl model.Completeness) {
			ks = append(ks, cc.add(from, FamLibCell, fn.value(mk.ref), aux, compl))
		}
		for _, mc := range r.cellsAtCall(fn, o, f.read) {
			gr.libraryWrites(fn, o, mk.ref, mc, add)
		}
	}
	cc.lib[key] = ks
	return &cc.adj, ks
}

// resultOf is the call op whose result op i of f is (i itself, or the call an Extract of slot 0 takes).
func (gr *Graph) resultOf(f *fnInfo, i uint32) uint32 {
	if o := &f.b.Ops; int(i) < len(o.Kind) && o.Kind[i] == model.OpExtract && o.B[i] == 0 {
		return uint32(o.A[i])
	}
	return i
}

// libraryWrites calls add with what each memory row of library call op c of f writes into cell (through an operand, or
// into what the call's result points at: the variable flag.Int returns the address of): the row's source
// operand's value, or the call's value when it states no input (Aux AuxLibExternal when the row says the value comes
// from outside the program). Exact when the operand's objects are the cell's (no open binding) and the row writes a
// stated field path; a candidate otherwise (a write of the whole pointee, or of an operand that may hold the cell). What a write of bytes
// through an operand of unknown objects may hold is no cell an address is read from (C's vsnprintf(msg + len, …) writes no element of argv).
func (gr *Graph) libraryWrites(f *fnInfo, o *objFn, c uint32, cell callCell, add func(from, aux uint32, compl model.Completeness)) {
	x, b := f.x, f.b
	l := &x.Library
	lo, hi := cellbind.LibRows(x, c)
	for n := lo; n < hi; n++ {
		result := belowResultRow(l, n)
		if l.End[n] != model.EndMemory && !result || l.Pass[n] == model.PassSiteState || writesOtherCell(x, c, n, cell.Var) || cellbind.CellRow(l, n) && otherField(f, cell.read, l.Field[n]) || !partWrites(f, c, n, cell.Var) {
			continue // (a setter's write: what its calls pass, the site-state payload rows into the call's definitions)
		}
		open := false
		if result {
			meet := o.ix.BelowResult(b, c, l.To[n], cell.Set)
			if meet != cellbind.MeetProven && meet != cellbind.MeetOpen {
				continue
			}
			open = meet == cellbind.MeetOpen
		} else {
			a, ok := cellbind.LibBase(x, c, n, l.To[n])
			if !ok {
				continue
			}
			var bs []cellbind.Binding
			bs, open = o.ix.Relate(a, cell.Cell)
			if cell.apart {
				bs = slices.DeleteFunc(bs, func(b cellbind.Binding) bool { return b.Kind == cellbind.BindBelow })
			}
			if len(bs) == 0 && open && writesBytes(b, c, l.To[n]) && gr.readsAddress(cell.read) {
				continue
			}
			if len(bs) == 0 && !open && (!cell.whole || !inPlace(x, a, cell.Set)) {
				continue
			}
		}
		from, ok := libRowSource(f, b, c, n)
		if !ok {
			continue
		}
		compl := model.CompletenessExact
		if open || !cellbind.CellRow(l, n) {
			compl = model.CompletenessClosedSet
		}
		add(from, libExternal(l, n)|columnWritten(f, c, l.To[n]), compl)
	}
}

// writesBytes reports whether what operand slot of call op c of b points at is a byte: a C text or buffer.
func writesBytes(b *model.Body, c, slot uint32) bool {
	v, ok := b.CallOperand(model.OpIx(c), slot)
	return ok && pointsAtByte(b, v)
}

// pointsAtByte reports whether value v of b is, by its type, a pointer to a byte.
func pointsAtByte(b *model.Body, v model.Operand) bool {
	if uint32(v) >= uint32(len(b.Ops.Type)) {
		return false
	}
	t := &b.Types
	if p := b.Ops.Type[v]; uint32(p) < uint32(len(t.Kind)) && t.Kind[p] == model.TypePointer {
		e := t.Elem[p]
		return uint32(e) < uint32(len(t.Kind)) && t.Kind[e] == model.TypeBasic && t.Bits[e] == 8
	}
	return false
}

// readsAddress reports whether the value that cell read read gives is an address by its type.
func (gr *Graph) readsAddress(read uint32) bool {
	f, i, ok := gr.opOf(read)
	if !ok {
		return false
	}
	t := f.b.Ops.Type[i]
	return uint32(t) < uint32(len(f.b.Types.Kind)) && f.b.Types.Kind[t] == model.TypePointer
}

// otherField reports whether read is a library call's read of a declared cell for its own use (EndRead) other than cell.
func otherField(f *fnInfo, read uint32, cell model.KeyHash) bool {
	if read < f.off[8] || read-f.off[8] >= uint32(len(f.passed)) {
		return false
	}
	row := f.passed[read-f.off[8]].row
	return row >= 0 && f.x.Library.End[row] == model.EndRead && f.x.Library.Field[row] != cell
}

// libraryResultWrites calls add with what the rule of the library call of f that made object m, its result, puts below
// that result (belowResultRow), as libraryWrites does for a cell of f's own.
func libraryResultWrites(f *fnInfo, m uint32, add func(from, aux uint32)) {
	x, b := f.x, f.b
	if x.Objects.Kind[m] != model.ObjResult {
		return
	}
	op := x.Objects.Op[m]
	c, slot := cellbind.ResultCall(b, op), uint32(0)
	if b.Ops.Kind[op] == model.OpExtract {
		slot = uint32(b.Ops.B[op])
	}
	l := &x.Library
	lo, hi := cellbind.LibRows(x, c)
	for n := lo; n < hi; n++ {
		if !belowResultRow(l, n) || l.To[n] != slot {
			continue
		}
		if from, ok := libRowSource(f, b, c, n); ok {
			add(from, libExternal(l, n))
		}
	}
}

// belowResultRow reports whether library row n puts the value of an operand, or a value from outside the program, into
// what a result of its call points at: the row's source is the cell's value. A row that copies what an operand points
// at (PassBelow: slices.Clone) is not: the operand's value is the object copied from, never what the cell holds, so
// the cell stays unstated.
func belowResultRow(l *model.AcrossLibrary, n int) bool {
	return l.End[n] == model.EndResult && l.Flags[n]&model.LibBelowResult != 0 && (l.Pass[n] == model.PassValue || l.Pass[n] == model.PassExternal)
}

// libExternal is AuxLibExternal when library row n's value comes from outside the program, else 0.
func libExternal(l *model.AcrossLibrary, n int) uint32 {
	if l.From[n] == model.NoIndex && l.Pass[n] == model.PassExternal {
		return AuxLibExternal
	}
	return 0
}

// partWrites reports whether memory row n of library call op c of f may write the cell of variable v through the
// call's other code: any row but a part store (model.PartStore), whose value lands on the definitions derive across
// made of the elements or keys it writes (partStoreRows, a memory step of their own) — or, when it made none (the
// base's type states no such cells), on a cell of the part it names only: its elements (elements, map values, or a
// variable of no part kind: other code) or its keys (map keys, or other code).
func partWrites(f *fnInfo, c uint32, n int, v cellbind.Var) bool {
	l := &f.x.Library
	if !model.PartStore(l.End[n], l.Flags[n]) {
		return true
	}
	if len(callbackDefs(f, c, n)) > 0 {
		return false
	}
	switch v.Kind {
	case model.PartitionElem, model.PartitionMapVal:
		return l.Flags[n]&model.LibPartElem != 0
	case model.PartitionMapKey:
		return l.Flags[n]&model.LibPartKey != 0
	case model.PartitionField, model.PartitionDeref, model.PartitionChanElem, model.PartitionFieldStore:
		return false // a member, a pointee, a channel's elements: no part the row names
	case model.PartitionInvalid, model.PartitionPointerStore, model.PartitionPartWrite, model.PartitionWholeWrite, model.PartitionOtherCode:
	}
	return true
}

// AuxLibExternal marks a FamLibCell edge of a memory row that writes a value from outside the program (AcrossLibrary
// PassExternal, no source operand): the edge reaches the call's value, whose writtenSources name where the value
// comes from — an end of its own (origins.json, lane written-outside), besides what the call's value is.
const AuxLibExternal = 1 << 19

// loadsMember reports whether memory row n of library call op c of f loads, below its source operand, the declared
// cell value node s holds the followed value at: s is the operand and the member path read carries starts at the
// row's cell (keyHolds).
func (r *run) loadsMember(f *fnInfo, c uint32, n int, s, read uint32) bool {
	l := &f.x.Library
	if l.Flags[n]&model.LibFieldFrom == 0 || l.From[n] == model.NoIndex {
		return false
	}
	v, ok := f.b.CallOperand(model.OpIx(c), l.From[n])
	if !ok || f.value(uint32(v)) != s {
		return false
	}
	head, _, ok := pathHead(r.gr.memberPath(read))
	return ok && keyHolds(head, l.Field[n])
}

// libRowSource is the node memory row n of library call op c of f writes from: the declared cell it loads below its
// source operand (LibFieldFrom: the row's KindLibPassed node), the source operand's value, or the call's value when
// the row states no input. ok false when the row names an operand the call does not have.
func libRowSource(f *fnInfo, b *model.Body, c uint32, n int) (uint32, bool) {
	l := &f.x.Library
	if l.From[n] == model.NoIndex {
		return f.value(c), true
	}
	if l.Flags[n]&model.LibFieldFrom != 0 {
		if p, ok := f.passedNode(c, l.From[n], l.Pass[n], n); ok {
			return p, true
		}
	}
	v, ok := b.CallOperand(model.OpIx(c), l.From[n])
	if !ok {
		return 0, false
	}
	return f.value(uint32(v)), true
}

// fieldFromSource is the KindLibPassed node of the memory row of library call op c of f from operand slot from into
// operand slot to that loads a declared cell below its source (LibFieldFrom); ok false when no such row has one.
func fieldFromSource(f *fnInfo, c, from, to uint32) (uint32, bool) {
	l := &f.x.Library
	lo, hi := cellbind.LibRows(f.x, c)
	for n := lo; n < hi; n++ {
		if l.End[n] == model.EndMemory && l.From[n] == from && l.To[n] == to && l.Flags[n]&model.LibFieldFrom != 0 {
			return f.passedNode(c, from, l.Pass[n], n)
		}
	}
	return 0, false
}

// libraryCallNode reports whether memory node n is an other-code node at a library call with rule rows.
func (gr *Graph) libraryCallNode(n uint32) bool {
	if gr.Kinds[n] != KindMemory || !gr.otherCode(n) || !gr.Fn(gr.Owner[n]) || gr.fns[gr.Owner[n]].absent {
		return false
	}
	f := gr.fns[gr.Owner[n]]
	mk := f.keys[n-f.off[2]]
	if mk.kind != model.MemDef || f.b.Ops.Kind[mk.ref] != model.OpCall {
		return false
	}
	lo, hi := cellbind.LibRows(f.x, mk.ref)
	return lo < hi
}

// belowLoad reports whether library row n names a declared cell below the call's loads below its operand (its Base
// is stored: a catalogue endpoint's depth): the loads choose the objects the cell is under, so their variables (what
// the operand and each level point at) hold no value of the cell (spec 8 §5.2, the handle loads).
func belowLoad(x *model.AcrossFacts, n int) bool {
	l := &x.Library
	return n < len(l.Base) && l.Base[n] != model.SetID(model.NoIndex)
}

// belowContext reports whether variable p is one a cell below a load reads besides its own: stores through a
// pointer of its type, part and whole writes, other code — the variables a field-like cell access with no level and
// no root uses (the access table). A dereference or field-store variable is a load's.
func belowContext(x *model.AcrossFacts, p uint32) bool {
	switch x.Partitions.Kind[p] {
	case model.PartitionPointerStore, model.PartitionPartWrite, model.PartitionWholeWrite, model.PartitionOtherCode:
		return true
	case model.PartitionInvalid, model.PartitionField, model.PartitionElem, model.PartitionMapVal, model.PartitionMapKey,
		model.PartitionDeref, model.PartitionChanElem, model.PartitionFieldStore:
	}
	return false
}

// markerDef reports whether node n is the definition node of a marker variable (derive across's markers: part
// writes, whole writes, other code): it says only that some write may have reached a cell, never what it wrote, so
// no stored edge gives its value, and the state before it is all a question follows there.
func (gr *Graph) markerDef(n uint32) bool {
	if gr.Kinds[n] != KindMemory {
		return false
	}
	mk, _, pk, _ := gr.MemNode(n)
	if mk != model.MemDef {
		return false
	}
	switch pk {
	case model.PartitionPartWrite, model.PartitionWholeWrite, model.PartitionOtherCode:
		return true
	case model.PartitionInvalid, model.PartitionField, model.PartitionElem, model.PartitionMapVal, model.PartitionMapKey,
		model.PartitionDeref, model.PartitionChanElem, model.PartitionFieldStore, model.PartitionPointerStore:
	}
	return false
}

// libraryWritten adds the steps from node s to the other-code node of each library call of its function one of
// whose memory rows writes s (its source: an operand's value, or the KindLibPassed node of a declared cell the row
// loads, libRowSource) into no declared cell: the row's written cell, the objects of the operand it writes through.
// A declared cell's store lands on the cell's own variables (libCellParts). A fact on an operand's value whose member
// path starts at the declared cell a LibFieldFrom row loads below that operand (a payload's member: a context's
// body) is that row's source too: the cell's value is what the fact follows. A row that writes a value from outside the
// program (PassExternal: viper.Unmarshal(cfg)) has no source operand: its source is the call, and only for a question of
// what its starts hold (Desc.Content) that starts at it; the value the call returns (its error) is another value.
func (r *run) libraryWritten(s, read uint32, add func(to, site, cell uint32)) {
	gr := r.gr
	if gr.Kinds[s] != KindValue && gr.Kinds[s] != KindLibPassed {
		return
	}
	f := gr.fns[gr.Owner[s]]
	x, b := f.x, f.b
	l := &x.Library
	oc := cellbind.OtherCodeVar(x)
	for n := range l.Call {
		if l.End[n] != model.EndMemory {
			continue
		}
		c := uint32(l.Call[n])
		outside := l.From[n] == model.NoIndex
		if outside {
			if !r.d.Content || l.Pass[n] != model.PassExternal || f.value(c) != s || !slices.Contains(r.res.Starts, s) {
				continue
			}
		} else if src, ok := libRowSource(f, b, c, n); !ok || src != s && !r.loadsMember(f, c, n, s, read) {
			continue
		}
		if _, cell := libCellParts(x, c, l.From[n], l.To[n]); cell {
			continue // a declared cell's store: its value lands on the cell's own variables (memory written)
		}
		if model.PartStore(l.End[n], l.Flags[n]) && len(callbackDefs(f, c, n)) > 0 {
			continue // a part store: its value lands on the part's definitions (partStoreRows, memory written)
		}
		a, ok := cellbind.LibBase(x, c, n, l.To[n])
		if !ok || x.Sets.Reason[a] != model.ReasonInvalid {
			continue
		}
		if at, ok := f.mem[memKey{model.MemDef, c, oc}]; ok && oc != model.NoIndex {
			lib, libFn := uint32(n)+1, gr.Owner[s]
			if outside || !cellbind.CellRow(l, n) && libRowGated(l, n) {
				// a row writing its source's value into no declared cell: which row it is decides nothing
				// (writesOtherCell, writtenReadHolds); a row writing what the source points at keeps it, so the type
				// gate knows the cell holds no value of the start's class
				lib, libFn = libNoCell, 0
				if r.bodyMayKeep(s, read, gr.Owner[s], c) {
					lib = libBodyCell
				}
			}
			add(f.off[2]+at, f.value(c), gr.cellOf(cellKey{owner: gr.Owner[s], set: a, role: cellWritten, lib: lib, libFn: libFn}))
		}
	}
}

// libraryCarried adds, for the written cell carried id names on memory node n, the steps into what each library call
// the node is the state before copies of it: a memory row of the call reading below an operand that names the cell's
// objects (PassBelow, its source no declared cell) and writing into another operand's objects (a copy constructor's
// source, copied into the object it builds) writes the row's written cell at the call's other-code node, as
// libraryWritten steps from a row's source value. A declared cell's store lands on the cell's own variables.
func (r *run) libraryCarried(n, id uint32, add func(to, site, cell uint32)) {
	gr := r.gr
	wc, left, ok := r.written(id, n)
	if !ok || len(left) == 0 || wc.spent {
		return
	}
	f := gr.fns[wc.owner]
	x := f.x
	l := &x.Library
	o := r.objFn(wc.owner)
	cell := cellbind.Cell{Var: wc.v, Set: wc.set}
	for _, c := range r.opsAfter(f, n) {
		if f.b.Ops.Kind[c] != model.OpCall {
			continue
		}
		lo, hi := cellbind.LibRows(x, c)
		for k := lo; k < hi; k++ {
			if !copiedBelow(l, k) {
				continue
			}
			src, ok := cellbind.OriginSet(x, c, l.From[k])
			if !ok {
				continue
			}
			if bs, open := o.ix.Relate(src, cell); !open && len(bs) == 0 {
				continue // the operand names none of the cell's objects
			}
			if _, isCell := libCellParts(x, c, l.From[k], l.To[k]); isCell {
				continue
			}
			a, ok := cellbind.LibBase(x, c, k, l.To[k])
			if !ok || x.Sets.Reason[a] != model.ReasonInvalid || !allCreatedHere(x, a) {
				// copied into objects not made here (a package variable, a caller's): their readers are no step of
				// this follow
				r.forwardBreak(n, id, model.ReasonNoPointsTo, detailCopiedAway)
				continue
			}
			cell := gr.cellOf(cellKey{owner: wc.owner, set: a, role: cellWritten, lib: uint32(k) + 1, libFn: wc.owner})
			for _, at := range r.defsOf(f, wc.owner)[c] {
				// each variable of the copy's objects the call defines that a read, a later write or a merge goes on
				// from: the copy's reads hop onto one of them
				m := f.off[2] + at
				v := cellbind.VarOf(x, f.keys[at].part)
				if bs, open := o.ix.Relate(a, cellbind.Cell{Var: v, Set: a}); len(bs) == 0 && !open {
					continue
				}
				if gr.hasIn(m, graphaccess.FamHops) || gr.hasIn(m, graphaccess.FamPrev) || gr.hasIn(m, graphaccess.FamMemMerge) {
					add(m, 0, cell)
				}
			}
		}
	}
}

// defsOf are, per op of f (callable owner), its memory definition nodes (local indices), made once per question.
func (r *run) defsOf(f *fnInfo, owner uint32) map[uint32][]uint32 {
	if d, ok := r.fw.defs[owner]; ok {
		return d
	}
	d := map[uint32][]uint32{}
	for i, k := range f.keys {
		if k.kind == model.MemDef {
			d[k.ref] = append(d[k.ref], uint32(i))
		}
	}
	r.fw.defs[owner] = d
	r.fw.made += listsHeld(d)
	return d
}

// detailCopiedAway is the detail of a written cell's break at a library call that copies it into objects the follow
// does not carry.
const detailCopiedAway = "a library call copies the cell into objects not made here, whose readers are not followed"

// allCreatedHere reports whether closed set s holds objects this function creates alone (allocations, locals'
// storage), at least one.
func allCreatedHere(x *model.AcrossFacts, s model.SetID) bool {
	ms := cellbind.Members(x, s)
	for _, m := range ms {
		if !createdHere(x.Objects.Kind[m]) {
			return false
		}
	}
	return len(ms) > 0
}

// copiedBelow reports library row k a copy of what lies below its source operand into another operand's objects
// (libraryCarried): a memory row reading below the source (PassBelow, no declared cell of it) into a different operand.
func copiedBelow(l *model.AcrossLibrary, k int) bool {
	return l.End[k] == model.EndMemory && l.Pass[k] == model.PassBelow && l.From[k] != model.NoIndex && l.To[k] != l.From[k] &&
		l.Flags[k]&model.LibFieldFrom == 0
}

// invokeRows appends the rows (FamInvoke) from the source of each parameter a library call of f passes the function
// it invokes (AcrossLibrary EndCallbackParam: parameter Slot of the function in operand To receives operand From;
// LibThis: its receiver does) to that parameter of each repository callable the invoked operand can be
// (invokedCallables); stepped backward from the parameter, a pop through the call. A fold's accumulator
// (LibAccumulated) is a row from the callable's own result slot to the parameter (AuxAccumulated), within it. A delivery with no source operand, and a parameter of an invoked
// callable no row of the call states (spec 8 §4.1), is an edge from the call node, typed in Aux, that the
// description states as an end or a break of the parameter, never as a step. It also appends the rows (FamInvokeResult)
// from each result an invoked callable gives back (EndCallbackResult) to where the library puts it: the memory it
// writes it into (callbackDefs), or the call's own result (the nodes taking that result slot).
func (gr *Graph) invokeRows(f *fnInfo, out []row) ([]row, error) {
	x, b := f.x, f.b
	l := &x.Library
	var consumers func(call, slot uint32) []uint32 // made on the first callback result into a call's own result
	for n := range l.Call {
		c := uint32(l.Call[n])
		site := f.value(c)
		switch l.End[n] {
		case model.EndCallback:
			// the library invokes the function value in operand To: a parameter no EndCallbackParam row of
			// that operand states is passed something the rule does not say (AuxUnstated)
			lo, hi := cellbind.LibRows(x, c)
			gr.invokedRowCallables(f, n, func(g *fnInfo) {
				for _, pos := range g.positions {
					if !statesParam(l, lo, hi, n, pos) {
						out = append(out, row{from: site, to: g.value(g.params[pos]), fam: FamInvoke, slot: site,
							aux: AuxUnstated, compl: model.CompletenessClosedSet})
					}
				}
			})
		case model.EndCallbackParam:
			// where the row delivers in an invoked callable: its receiver (LibThis), else parameter Slot
			target := func(g *fnInfo) (p, elem uint32, ok bool) {
				if l.Flags[n]&model.LibThis != 0 {
					return g.recv, 0, g.recv != model.NoIndex
				}
				return g.paramFor(l.Slot[n])
			}
			if l.Flags[n]&model.LibAccumulated != 0 {
				// each invocation after the first receives the previous one's result: the callable's own result 0
				gr.invokedRowCallables(f, n, func(g *fnInfo) {
					if p, elem, ok := target(g); ok && g.n[7] > 0 {
						out = append(out, row{from: g.off[7], to: g.value(p), fam: FamInvoke, slot: site, aux: AuxAccumulated | elem,
							compl: model.CompletenessClosedSet})
					}
				})
				continue
			}
			if l.From[n] == model.NoIndex {
				// a delivery with no source operand: the library makes the value (PassMade; a call-site state's value,
				// model.SitePass, whose sources the site-state payload rows add), takes it from outside the program
				// (PassExternal), or passes some input it does not name (PassAnyInput) — typed by the row's Pass in Aux
				if l.Pass[n] != model.PassMade && l.Pass[n] != model.PassExternal && l.Pass[n] != model.PassAnyInput &&
					!model.SitePass(l.Pass[n]) {
					return nil, fmt.Errorf("%w: library row %d of call op %d delivers to the function in operand %d with no source operand (%s)",
						store.ErrCorrupt, n, c, l.To[n], l.Pass[n])
				}
				gr.invokedRowCallables(f, n, func(g *fnInfo) {
					if p, elem, ok := target(g); ok {
						out = append(out, row{from: site, to: g.value(p), fam: FamInvoke, slot: site,
							aux: uint32(l.Pass[n]) | elem, compl: model.CompletenessClosedSet})
					}
				})
				continue
			}
			// the source: the operand itself (PassValue), or the cell the call reads under it (an element, a key,
			// what it points at: its KindLibPassed node, spec 8 §4.1a — never the operand's own value)
			var from uint32
			if len(passKinds[l.Pass[n]]) > 0 {
				p, ok := f.passedNode(c, l.From[n], l.Pass[n], passedRow(l, n))
				if !ok {
					return nil, fmt.Errorf("memgraph: library call op %d passes operand %d (%s) with no passed-cell node", c, l.From[n], l.Pass[n])
				}
				from = p
			} else {
				src, ok := b.CallOperand(model.OpIx(c), l.From[n])
				if !ok {
					return nil, fmt.Errorf("%w: library row %d of call op %d names operand slot %d (%s), which the call does not have",
						store.ErrCorrupt, n, c, l.From[n], l.Pass[n])
				}
				from = f.value(uint32(src))
			}
			var computed uint32
			if !passesOperand(l, n) {
				computed = AuxComputed
			}
			gr.invokedRowCallables(f, n, func(g *fnInfo) {
				if p, elem, ok := target(g); ok {
					out = append(out, row{from: from, to: g.value(p), fam: FamInvoke, slot: site, aux: computed | elem, compl: model.CompletenessClosedSet})
				}
			})
		case model.EndCallbackResult:
			if disposerRow(l, n) {
				out = gr.disposerRows(out, f, n) // a function the library invokes later (disposer.go)
				continue
			}
			if l.To[n] == model.NoIndex {
				continue // consumed by the library, or a raise leaving the call (caughtRows, recoverRows)
			}
			if l.Flags[n]&model.LibRaised != 0 {
				// what the invoked callables raise, where the call puts it: its own result, or the memory it writes
				var dests []uint32
				if l.Flags[n]&(model.LibToMemory|model.LibBelowResult) == 0 {
					if consumers == nil {
						consumers = resultConsumers(f)
					}
					dests = consumers(c, l.To[n])
				} else {
					dests = callbackDefs(f, c, n)
				}
				out = gr.raisedRows(out, f, n, site, dests)
				continue
			}
			if l.Flags[n]&(model.LibToMemory|model.LibBelowResult) == 0 {
				// into the call's own result (catalog validation admits no Later invocation here: the call's value is
				// fixed when it returns): each invoked callable's result is a value of the nodes taking that result
				if consumers == nil {
					consumers = resultConsumers(f)
				}
				cs := consumers(c, l.To[n])
				gr.invokedRowCallables(f, n, func(g *fnInfo) {
					if l.Slot[n] >= g.n[7] {
						return // the callable returns fewer results than the row names
					}
					for _, v := range cs {
						out = append(out, row{from: g.off[7] + l.Slot[n], to: v, fam: FamInvokeResult, slot: site, compl: model.CompletenessClosedSet})
					}
				})
				continue
			}
			defs := callbackDefs(f, c, n)
			if len(defs) == 0 {
				continue // no write was made for it (derive across's callbackStores: the row is LibDeep)
			}
			gr.invokedRowCallables(f, n, func(g *fnInfo) {
				if l.Slot[n] >= g.n[7] {
					return // the callable returns fewer results than the row names
				}
				for _, m := range defs {
					out = append(out, row{from: g.off[7] + l.Slot[n], to: m, fam: FamInvokeResult, slot: site, compl: model.CompletenessClosedSet})
				}
			})
		case model.LibraryEndInvalid, model.EndResult, model.EndMemory, model.EndMethod, model.EndIndex, model.EndRead:
		}
	}
	return out, nil
}

// callbackDefs are the memory nodes of library call op c of f that callback result row n, or a part store row
// (model.PartStore), writes (derive across's callbackStores): the definition, at the call, of the declared cell the
// row names, or with no field of each variable below a base by its type (a pointee, elements, map values; into the
// elements, LibPartElem: elements and map values; into the keys, LibPartKey: map keys): never the other-code variable.
func callbackDefs(f *fnInfo, c uint32, n int) []uint32 {
	x := f.x
	l := &x.Library
	cell := l.Flags[n]&model.LibFieldPath != 0
	below := func(kind model.PartitionKind) bool {
		switch {
		case l.Flags[n]&model.LibPartKey != 0:
			return kind == model.PartitionMapKey
		case l.Flags[n]&model.LibPartElem != 0:
			return kind == model.PartitionElem || kind == model.PartitionMapVal
		}
		return kind == model.PartitionDeref || kind == model.PartitionElem || kind == model.PartitionMapVal
	}
	var out []uint32
	pr := &x.Prev
	for k, ok := cellbind.FirstPrev(x, c); ok && k < len(pr.Def) && uint32(pr.Def[k]) == c; k++ {
		p := pr.Partition[k]
		switch kind := x.Partitions.Kind[p]; {
		case kind == model.PartitionOtherCode:
			continue
		case cell && x.Partitions.Key[p] != l.Field[n]:
			continue
		case !cell && !below(kind):
			continue
		}
		if at, ok := f.mem[memKey{model.MemDef, c, p}]; ok {
			out = append(out, f.off[2]+at)
		}
	}
	return out
}

// partStoreRows appends the FamMemValue rows of library call op i (node v) of f writing a value into the elements or
// the keys of an object (model.PartStore rows: a value relation, a write or an external value into a part): from the
// row's source — the operand's value; the cell the call reads under it (an element, a key: its KindLibPassed node);
// the call's own value when the row states no input (the library makes the value, or takes it from outside the
// program: the call value's own rows say which) — to each memory node the call defines on the cells the row writes
// (callbackDefs). A row whose part store derive across did not make (the base's type states no such cells: the row is
// LibDeep) has none: the call's gap stays.
func partStoreRows(out []row, f *fnInfo, i, v uint32) []row {
	x, b := f.x, f.b
	l := &x.Library
	lo, hi := cellbind.LibRows(x, i)
	for n := lo; n < hi; n++ {
		if l.Pass[n] == model.PassIndex && l.MemberPart(n) {
			// the index object the call puts at a member of the result: the member's definition at the call (the
			// variable its Read names)
			p, okp := f.passedNode(i, l.To[n], model.PassIndex, -1)
			m, okm := f.mem[memKey{model.MemDef, i, l.Read[n]}]
			if okp && okm && l.Read[n] != model.NoIndex {
				out = append(out, row{from: p, to: f.off[2] + m, fam: FamMemValue, kind: model.EdgeVCatalogueHop})
			}
			continue
		}
		if !model.PartStore(l.End[n], l.Flags[n]) || l.Pass[n] == model.PassAbsent || l.Pass[n] == model.PassSiteState {
			continue // (a setter's write: what its calls pass, the site-state payload rows into the call's definitions)
		}
		src := v
		if l.Pass[n] == model.PassIndex {
			p, ok := f.passedNode(i, l.To[n], model.PassIndex, -1)
			if !ok {
				continue // never: passedCells makes the node of every PassIndex row
			}
			src = p // the index object the call makes in the result's elements
		} else if l.From[n] != model.NoIndex {
			if len(passKinds[l.Pass[n]]) > 0 {
				p, ok := f.passedNode(i, l.From[n], l.Pass[n], passedRow(l, n))
				if !ok {
					continue // no passed-cell node: the row's read is not stated, its call's gap stays
				}
				src = p
			} else {
				a, ok := b.CallOperand(model.OpIx(i), l.From[n])
				if !ok || int(a) >= len(b.Ops.Kind) {
					continue // a spread or packed argument the row reads from a position on: rows.go names its sources
				}
				src = f.value(uint32(a))
			}
		}
		for _, m := range callbackDefs(f, i, n) {
			out = append(out, row{from: src, to: m, fam: FamMemValue, kind: model.EdgeVCatalogueHop})
		}
	}
	return out
}

// AuxUnstated marks a FamInvoke row from a library call node to a parameter of a callable the call invokes that no
// row of the call's rule states a source for (EndCallback with no EndCallbackParam row of that parameter): the
// parameter's value comes from the library, the rule does not say what (the old reader's "no row of the rule
// states what it is passed" gap).
const AuxUnstated = 1 << 17

// AuxAccumulated marks a FamInvoke row from a result slot of a callable a library call invokes to that callable's own
// parameter (AcrossLibrary LibAccumulated: a fold's accumulator): each invocation after the first receives what the
// previous one returned. Stepped within the callable, at the same call site: no push and no pop.
const AuxAccumulated = 1 << 18

// AuxComputed marks a FamInvoke row from an operand's value whose parameter is not the operand itself (passesOperand):
// computed from it (a query key put in the context object the library makes), or a member of it. The parameter's
// members are not the operand's, so a follow keeps no member path across the row.
const AuxComputed = 1 << 19

// passesOperand reports whether callback parameter row n passes its source as it is, so that a member of the parameter
// is that member of the source: a copy, of the operand whole or of the part of it the row's own node holds (an element,
// what it points at: passKinds).
func passesOperand(l *model.AcrossLibrary, n int) bool {
	return l.How[n] == model.HowCopy && (len(passKinds[l.Pass[n]]) > 0 || l.Pass[n] == model.PassValue && l.Flags[n]&model.LibFieldPath == 0)
}

// statesParam reports whether a row in [lo, hi) of l states what the function callback row cb invokes (the operand
// To, or the member of it the row names) receives in parameter pos.
func statesParam(l *model.AcrossLibrary, lo, hi, cb int, pos uint32) bool {
	for n := lo; n < hi; n++ {
		if l.End[n] == model.EndCallbackParam && l.To[n] == l.To[cb] && sameMember(l, n, cb) && l.Slot[n] == pos && l.Flags[n]&model.LibThis == 0 {
			return true
		}
	}
	return false
}

// sameMember reports whether library rows n and m invoke the function of one member of their operand, or both the
// operand's own (model.AcrossLibrary.Member).
func sameMember(l *model.AcrossLibrary, n, m int) bool {
	var a, b model.KeyHash
	if l.InvokesMember(n) {
		a = l.Member[n]
	}
	if l.InvokesMember(m) {
		b = l.Member[m]
	}
	return a == b
}

// invokedCallables visits each repository callable with facts operand slot of library call c of f can be: its
// closed origin set's function objects, the callable the op making each is (link's creation row).
func (gr *Graph) invokedCallables(f *fnInfo, c, slot uint32, visit func(g *fnInfo)) {
	gr.invokedMade(f, c, slot, func(g *fnInfo, _ uint32) { visit(g) })
}

// invokedMade is invokedCallables with, for each callable, the value of f making the function value the call is
// handed (the creation the callable's link row is taken as a value at). A member that is the result of a library call
// whose rule copies an argument into it (Box::new(f), Arc::new(f): a pointer naming the function value it was made
// from, which invoking it calls) stands for that argument's function values, as a call through the value reaches them.
// A member that is the result of a call of a coroutine (gr.isCoroutine: its call runs nothing of its body) stands for
// the coroutine's function, run where the coroutine is: made is model.NoIndex, as the call naming it is its caller
// (the call row), never a creation library code alone calls.
func (gr *Graph) invokedMade(f *fnInfo, c, slot uint32, visit func(g *fnInfo, made uint32)) {
	gr.invokedMadeFrom(f, c, slot, map[[2]uint32]bool{}, visit)
}

func (gr *Graph) invokedMadeFrom(f *fnInfo, c, slot uint32, seen map[[2]uint32]bool, visit func(g *fnInfo, made uint32)) {
	if seen[[2]uint32{c, slot}] {
		return
	}
	seen[[2]uint32{c, slot}] = true
	if set, ok := cellbind.OriginSet(f.x, c, slot); ok {
		gr.setCallables(f, set, seen, visit)
	}
	gr.constantFunctions(f, c, slot, visit)
}

// constantFunctions visits the function that operand slot of op c of f is, where it is read from a variable of a module that one operation
// writes, with a function made there: const Row = () => …, handed to a library as Row. Its making is in the function that writes the
// variable, so no set of f has it.
func (gr *Graph) constantFunctions(f *fnInfo, c, slot uint32, visit func(g *fnInfo, made uint32)) {
	v, held := f.b.CallOperand(model.OpIx(c), slot)
	if !held || int(v) >= len(f.b.Ops.Kind) || f.b.Ops.Kind[v] != model.OpGlobalRead {
		return
	}
	gr.Rev.Edges(f.value(uint32(v)), graphaccess.FamLink, func(k uint32) {
		d := gr.Rev.To[k]
		if gr.Rev.Kind[k] != model.EdgeVGlobalRead || gr.Kinds[d] != KindDecl {
			return
		}
		writes, by := 0, uint32(0)
		gr.Rev.Edges(d, graphaccess.FamLink, func(w uint32) {
			if kind := gr.Rev.Kind[w]; kind == model.EdgeVGlobalWrite || kind == model.EdgeVGlobalInit {
				writes, by = writes+1, gr.Rev.To[w]
			}
		})
		wf, wi, ok := gr.opOf(by)
		if writes != 1 || !ok || wf.absent || wf.b.Ops.Kind[wi] != model.OpGlobalWrite {
			return
		}
		made, held := wf.b.CallOperand(model.OpIx(wi), 1)
		if !held || int(made) >= len(wf.b.Ops.Kind) || wf.b.Ops.Kind[made] != model.OpClosure && wf.b.Ops.Kind[made] != model.OpFuncRef {
			return
		}
		n := wf.value(uint32(made))
		gr.Fwd.Edges(n, graphaccess.FamLink, func(k uint32) {
			if t := gr.Fwd.To[k]; gr.Fwd.Kind[k] == model.EdgeKStatic && gr.Fwd.Aux[k]&model.AuxCreation != 0 && gr.Fn(t) {
				visit(gr.fns[t], n)
			}
		})
	})
}

// invokedRow is invokedMade for library row n of f (a callback, method, parameter or result row): the callables the
// values a member row invokes are (model.AcrossLibrary.Invoked: the call's load of the member under its operand,
// options.queryFn), else those the operand the row invokes can be (To; a result row's From). A member row whose load
// is not stated invokes no callable the rows name.
func (gr *Graph) invokedRow(f *fnInfo, n int, visit func(g *fnInfo, made uint32)) {
	l := &f.x.Library
	if l.InvokesMember(n) {
		if set, ok := l.InvokedSet(n); ok {
			gr.setCallables(f, set, map[[2]uint32]bool{}, visit)
		}
		return
	}
	slot := l.To[n]
	if l.End[n] == model.EndCallbackResult {
		slot = l.From[n]
	}
	gr.invokedMade(f, uint32(l.Call[n]), slot, visit)
}

// invokedRowCallables is invokedRow without the making values.
func (gr *Graph) invokedRowCallables(f *fnInfo, n int, visit func(g *fnInfo)) {
	gr.invokedRow(f, n, func(g *fnInfo, _ uint32) { visit(g) })
}

// setCallables visits each repository callable with facts closed set set of f holds a function value of (invokedMade).
func (gr *Graph) setCallables(f *fnInfo, set model.SetID, seen map[[2]uint32]bool, visit func(g *fnInfo, made uint32)) {
	x := f.x
	if x.Sets.Reason[set] != model.ReasonInvalid {
		return
	}
	for _, m := range cellbind.Members(x, set) {
		if x.Objects.Kind[m] == model.ObjResult {
			op := uint32(x.Objects.Op[m])
			for _, from := range f.copied(op) {
				gr.invokedMadeFrom(f, op, from, seen, visit)
			}
			gr.coroutineCallees(f, op, func(t uint32) {
				if g := gr.fns[t]; g != nil && !g.absent {
					visit(g, model.NoIndex)
				}
			})
			continue
		}
		// a function, a closure, or a method value bound to its receiver (a.MarkStarted): its op's creation row names
		// the callable
		if k := x.Objects.Kind[m]; k != model.ObjFunction && k != model.ObjClosure && k != model.ObjBound {
			continue
		}
		made := f.value(uint32(x.Objects.Op[m]))
		gr.Fwd.Edges(made, graphaccess.FamLink, func(k uint32) {
			t := gr.Fwd.To[k]
			if gr.Fwd.Kind[k] != model.EdgeKStatic || gr.Fwd.Aux[k]&model.AuxCreation == 0 || !gr.Fn(t) {
				return
			}
			visit(gr.fns[t], made)
		})
	}
}

// copied gives, per call op of f, the arguments a library rule says the call's result is a copy of (a result row of How
// Copy passing the value): the result is that argument's value as the index reads it. It is made once on first use: a
// function with many library calls asks it for every value each of them may invoke, and a pass over all its rows each
// time grew with the square of the function.
func (f *fnInfo) copied(c uint32) []uint32 {
	f.copiedOnce.Do(func() { f.copiedArgs = copiedArguments(&f.x.Library) })
	return f.copiedArgs[c]
}

// copiedArguments are the copied arguments of every call that has one, in the order of the rows.
func copiedArguments(l *model.AcrossLibrary) map[uint32][]uint32 {
	var out map[uint32][]uint32
	for n := range l.Call {
		if l.End[n] == model.EndResult && l.To[n] == 0 && l.How[n] == model.HowCopy &&
			l.Pass[n] == model.PassValue && l.From[n] != model.NoIndex && l.Field[n] == (model.KeyHash{}) {
			if out == nil {
				out = map[uint32][]uint32{}
			}
			c := uint32(l.Call[n])
			out[c] = append(out[c], l.From[n])
		}
	}
	return out
}

// invokeJoin are the invoke rows of every repository callable with facts, built per build unit in parallel
// (capacity.Ordered): each a join of one function's stored rows (invokeRows).
func (gr *Graph) invokeJoin(ctx context.Context, lim *capacity.Limits, byUnit [][]uint32) ([]row, error) {
	units := make([]capacity.Unit, len(byUnit))
	for u := range units {
		units[u] = capacity.Unit{Name: fmt.Sprintf("memgraph invoke %d", u)}
	}
	var rows []row
	err := capacity.Ordered(ctx, lim, capacity.QuestionMemory, "memgraph-invoke", units, nil,
		func(_ context.Context, u int) ([]row, error) {
			var out []row
			for _, c := range byUnit[u] {
				if f := gr.fns[c]; f != nil && !f.absent {
					var err error
					if out, err = gr.invokeRows(f, out); err != nil {
						return nil, err
					}
				}
			}
			return out, nil
		},
		func(_ int, out []row) error {
			rows = append(rows, out...)
			return nil
		})
	return rows, err
}
