package across

import (
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// record writes the memory SSA and the origins into x: the variables, the merges with their inputs, per read its
// rows (its own variable always, every other variable it uses whose node is not the entry; each definite or
// possible) and its completeness, per definition the node before it, both in op order; the def→use rows the reads
// close; the origin rows, the objects they name and their sets (origins); the narrowed calls.
func (a *fn) record(x *model.AcrossFacts, calls Calls) error {
	m := a.m
	for r, blk := range m.pl.Block {
		a.w.Add(1)
		x.MemMerges.Block = append(x.MemMerges.Block, model.BlockIx(blk))
		x.MemMerges.Partition = append(x.MemMerges.Partition, uint32(m.pl.Var[r]))
		x.MemMerges.In = append(x.MemMerges.In, model.Span{Off: uint32(len(x.MemIn.From)), N: uint32(len(m.pl.In[r]))})
		other := model.NoIndex // the other-code node at the block's start (A2): its use there
		if u, ok := m.blockOther[blk]; ok {
			other = m.reach[u]
		}
		ok, oref := m.node(other)
		x.MemMerges.Other, x.MemMerges.OtherRef = append(x.MemMerges.Other, ok), append(x.MemMerges.OtherRef, oref)
		for pi, v := range m.pl.In[r] {
			a.w.Add(1)
			k, ref := m.node(v)
			// a merge at a catcher or the recovered-return block: an input's block is the definition's, not a predecessor
			x.MemIn.From = append(x.MemIn.From, model.BlockIx(m.pl.InBlock(a.flow, r, pi)))
			x.MemIn.Kind, x.MemIn.Ref = append(x.MemIn.Kind, k), append(x.MemIn.Ref, ref)
		}
	}
	for i, ou := range m.ops {
		a.w.Add(1)
		r, reads := a.readOf(i)
		if !reads {
			continue
		}
		h := &x.Hops
		off := uint32(len(h.Use))
		loads := a.loadVars(i)
		for u := ou.off; u < ou.off+ou.nRead; u++ {
			a.w.Add(1)
			k, ref := m.node(m.reach[u])
			if u > ou.off && k == model.MemEntry && !loads[m.uses[u]] {
				continue
			}
			var def, given uint8
			if a.definiteAt(r, m.uses[u], m.reach[u]) {
				def = 1
			}
			if a.pt.rows[m.uses[u]] == otherCodeVar {
				given = a.givenAt(uint32(i), a.baseSet(r))
			}
			h.Use, h.Partition = append(h.Use, model.OpIx(i)), append(h.Partition, uint32(m.uses[u]))
			h.Kind, h.Ref, h.Definite = append(h.Kind, k), append(h.Ref, ref), append(h.Definite, def)
			h.Given = append(h.Given, given)
		}
		c, why := a.completeness(r)
		rd := &x.Reads
		rd.Op, rd.Compl, rd.Reason = append(rd.Op, model.OpIx(i)), append(rd.Compl, c), append(rd.Reason, why)
		rd.Hops = append(rd.Hops, model.Span{Off: off, N: uint32(len(h.Use)) - off})
	}
	a.closed(x)
	a.prev(x)
	if err := m.calls.record(x, m); err != nil {
		return err
	}
	x.Hops.ByNode = a.byNode(x.Hops.Kind, x.Hops.Ref, x.Hops.Partition)
	x.Prev.ByNode = a.byNode(x.Prev.Kind, x.Prev.Ref, x.Prev.Partition)
	if err := a.recordOrigins(x); err != nil {
		return err
	}
	a.resolve(x, calls)
	a.narrow(x, calls)
	x.Partitions = a.pt.table(func(p uint32) uint32 { return a.storedPrivate[p] })
	return nil
}

// prev writes the Prev rows in op order, whatever the order of the blocks: per op its definitions (each the node before it, Strong on a replacing
// write's own row); for a write of a whole or a part flavour, the other flavour's node of that key reaching it
// unless that is the entry (siblingUses); for a write, the other-code node reaching it unless that is the entry
// (its position among other code, A2; an other-code op that writes has it as its own other-code definition's row). The
// sibling and position rows are Order rows: the op defines no such variable. The call rows (A1) are the call sets
// (callsets.go).
func (a *fn) prev(x *model.AcrossFacts) {
	m := a.m
	p := &x.Prev
	row := func(op, v int, n uint32, strong, order uint8) {
		k, ref := m.node(n)
		p.Def, p.Partition = append(p.Def, model.OpIx(op)), append(p.Partition, uint32(v))
		p.Kind, p.Ref, p.Strong, p.Order = append(p.Kind, k), append(p.Ref, ref), append(p.Strong, strong), append(p.Order, order)
	}
	byOp := m.defsByOp(a.w)
	d := 0
	for i := range m.ops {
		a.w.Add(1)
		for ; d < len(byOp) && m.defs[byOp[d]].op == i; d++ {
			a.w.Add(1)
			def := m.defs[byOp[d]]
			var strong uint8
			if a.strong(def) {
				strong = 1
			}
			row(i, def.v, m.reach[def.use], strong, 0)
		}
		for _, u := range a.siblingUses(i) { // the op defines no such variable: an Order row
			a.w.Add(1)
			if m.reach[u] != model.NoIndex {
				row(i, m.uses[u], m.reach[u], 0, 1)
			}
		}
		if u := m.pos[i]; u >= 0 && !m.defines(i, m.uses[u]) && m.reach[u] != model.NoIndex {
			row(i, m.uses[u], m.reach[u], 0, 1)
		}
	}
}

// strong reports whether definition d is a write's row that replaces its cell: its base set is one object standing
// for one run-time object, and the row is the write's own variable by a key that is not element-like (the write-side
// half of definite), or a part the whole write covers (covered.go: every part of its cell, an element too).
func (a *fn) strong(d opDef) bool {
	if d.acc < 0 {
		return false
	}
	x := a.m.acc[d.op][d.acc]
	own := a.pt.rows[d.v] == a.own(x)
	if !x.write || x.maybe || !own && !d.cover || own && elementLike(x.key) || a.unknownBase(x) {
		return false
	}
	b := a.baseSet(x)
	if _, open := a.org.ss.isOpen(b); open || a.org.ss.len(b) != 1 {
		return false
	}
	return a.org.os.rows[a.org.ss.at(b)[0]].flags&model.ObjSingle != 0
}

// byNode is the memory rows (Kind, Ref, Partition) in that order, stable: the rows naming one node are a run.
func (a *fn) byNode(kind []model.MemNodeKind, ref, part []uint32) []uint32 {
	by := make([]uint32, len(kind))
	for n := range by {
		a.w.Add(1)
		by[n] = uint32(n)
	}
	sort.SliceStable(by, func(i, j int) bool {
		x, y := by[i], by[j]
		if kind[x] != kind[y] {
			return kind[x] < kind[y]
		}
		if ref[x] != ref[y] {
			return ref[x] < ref[y]
		}
		return part[x] < part[y]
	})
	return by
}

// originRow is one Origins row before its set is stored.
type originRow struct {
	op, slot uint32
	set      setID
}

// recordOrigins writes x.Origins, in (op, operand) order, one row per operand: the base of every access of a live op; a
// call's callee value, receiver and arguments that may hold a pointer (a packed argument too, model.PackedSlot); a channel op's channel; a closure's captured
// locals (their storage); the value a write stores (storedSlots); the own value of an op that is itself an object
// or names a state-read or interior object (OperandSelf, selfObject). Then
// x.Returns: per reachable return exit, in block order, per result slot whose value is tracked, the value's
// origins. Then the objects the rows' sets name and the parents of every stored interior or state-read object, each
// once in interned order with what its cells hold at entry (initOf) and those objects' parents and keys, the sets over their stored
// rows, and the origin rows' order by stored set.
func (a *fn) recordOrigins(x *model.AcrossFacts) error {
	o, ops := a.org, &a.b.Ops
	seen := map[[2]uint32]bool{}
	var rows []originRow
	add := func(op, slot uint32, s setID) {
		if k := [2]uint32{op, slot}; !seen[k] {
			seen[k] = true
			rows = append(rows, originRow{op: op, slot: slot, set: s})
		}
	}
	for i := range ops.Kind {
		a.w.Add(1)
		if a.live[i] {
			a.opRows(i, add)
		}
	}
	sort.Slice(rows, func(i, j int) bool {
		return rows[i].op < rows[j].op || rows[i].op == rows[j].op && rows[i].slot < rows[j].slot
	})
	keep := make([]bool, len(o.os.rows))
	visited := map[trieID]bool{}
	for _, r := range rows {
		a.w.Add(1)
		x.Origins.Op, x.Origins.Operand = append(x.Origins.Op, model.OpIx(r.op)), append(x.Origins.Operand, r.slot)
		x.Origins.Set = append(x.Origins.Set, r.set)
		x.Origins.Before = append(x.Origins.Before, a.beforeValue(r.op, r.set, a.rowValue(r.op, r.slot)))
		x.Origins.Copy = append(x.Origins.Copy, a.copyRow(r.op, r.slot))
		a.members(o.ss.root[r.set], visited, keep)
	}
	a.returnRows(func(blk int, slot uint32, v model.Operand, s setID) {
		rt := &x.Returns
		rt.Block, rt.Slot, rt.Set = append(rt.Block, model.BlockIx(blk)), append(rt.Slot, slot), append(rt.Set, s)
		rt.Before = append(rt.Before, a.beforeValue(a.exitSite(blk), s, v))
		a.members(o.ss.root[s], visited, keep)
	})
	for i, xs := range a.m.acc { // a declared cell's or an element's base below a load: its library row stores it (rowBase)
		a.w.Add(1)
		for _, x := range xs {
			a.w.Add(1)
			if a.live[i] && x.under > 0 && (x.form == formPart || x.form == formFlat) {
				a.members(o.ss.root[a.baseSet(x)], visited, keep)
			}
		}
	}
	held := make([]model.SetID, len(a.libRows))    // what a callback parameter row passes below its operand (rowHeld)
	invoked := make([]model.SetID, len(a.libRows)) // a member callback row's invoked values (memberInvoked)
	for n, r := range a.libRows {
		a.w.Add(1)
		if held[n] = a.rowHeld(r); held[n] != model.SetID(model.NoIndex) {
			a.members(o.ss.root[held[n]], visited, keep)
		}
		if invoked[n] = a.memberInvoked(r); invoked[n] != model.SetID(model.NoIndex) {
			a.members(o.ss.root[invoked[n]], visited, keep)
		}
	}
	belowKeys, belowSets := a.eventBelowSets() // the objects of an event on what an operand points at
	for _, s := range belowSets {
		a.w.Add(1)
		a.members(o.ss.root[s], visited, keep)
	}
	for grown := true; grown; { // an interior object's parents are stored with it, and theirs
		a.w.Add(1)
		grown = false
		for r, ob := range o.os.rows {
			a.w.Add(1)
			if keep[r] && (ob.kind == model.ObjInterior || ob.kind == model.ObjRead) && !visited[o.ss.root[ob.base]] {
				a.members(o.ss.root[ob.base], visited, keep)
				grown = true
			}
		}
	}
	a.markPrivate(keep)
	t, stored := o.os.table(keep)
	a.storedPrivate = make([]uint32, len(a.exp.priv))
	for k, p := range a.exp.priv {
		a.w.Add(1)
		r, ok := o.os.byOp[k]
		if !ok {
			return fmt.Errorf("%w: private object of op %d (%v) is no object of the recorded solve", store.ErrCorrupt, k.op, k.kind)
		}
		a.storedPrivate[p] = stored[r]
	}
	writes := a.literalWrites()
	for r, ob := range o.os.rows {
		a.w.Add(1)
		if stored[r] == model.NoIndex {
			continue
		}
		init, err := a.initOf(uint32(r), writes)
		if err != nil {
			return err
		}
		parent, by := model.SetID(model.NoIndex), key{}
		if ob.kind == model.ObjInterior || ob.kind == model.ObjRead {
			parent, by = ob.base, ob.key
		}
		t.Init, t.Parent = append(t.Init, init), append(t.Parent, parent)
		t.KeyKind, t.Key = append(t.KeyKind, by.kind), append(t.Key, by.of)
		key, why := a.objectType(ob)
		t.Type, t.TypeWhy = append(t.Type, key), append(t.TypeWhy, why)
	}
	x.Objects = t
	x.Library.Base = make([]model.SetID, len(a.libRows))
	x.Library.Held, x.Library.Invoked = held, invoked
	for n, r := range a.libRows {
		a.w.Add(1)
		x.Library.Base[n] = a.rowBase(r)
	}
	o.ss.store(x, stored, belowSets)
	a.belowSets = make(map[[2]uint32]model.SetID, len(belowKeys))
	for n, k := range belowKeys {
		a.w.Add(1)
		a.belowSets[k] = belowSets[n]
	}
	by := make([]uint32, len(rows))
	for n := range by {
		a.w.Add(1)
		by[n] = uint32(n)
	}
	set := x.Origins.Set
	sort.SliceStable(by, func(i, j int) bool { return set[by[i]] < set[by[j]] })
	x.Origins.BySet = by
	return nil
}

// returnRows visits, per reachable return exit in block order, per result slot whose value is tracked, the value's
// origins.
func (a *fn) returnRows(visit func(blk int, slot uint32, v model.Operand, s setID)) {
	for blk, e := range a.b.Blocks.Exit {
		a.w.Add(1)
		if e != model.ExitReturn || !a.exits[blk] {
			continue
		}
		sp := a.b.Blocks.Args[blk]
		for slot, v := range a.b.Operands[sp.Off : sp.Off+sp.N] {
			a.w.Add(1)
			if a.valid(v) && a.tracked(a.typeOf(v)) {
				visit(blk, uint32(slot), v, a.of(v))
			}
		}
	}
}

// opRows visits the origin rows of live op i (recordOrigins): the base of every access (at the op naming it), a
// call's callee value, receiver and arguments that may hold a pointer, a channel op's channel, an await's awaited
// value, a closure's captured locals, the values it stores and its own value when it is an object or names one read
// from state.
func (a *fn) opRows(i int, add func(op, slot uint32, s setID)) {
	o, ops := a.org, &a.b.Ops
	k := ops.Kind[i]
	op := uint32(i)
	for _, ac := range a.m.acc[i] {
		a.w.Add(1)
		// a base below a load is no operand's: its library row stores it; a base that is an op's own value (a
		// callback result stored below a result of its call: callbackStores) is that op's OperandSelf row
		self := ac.slot == model.OperandSelf && ac.base != model.NoOperand && uint32(ac.base) == ac.at
		if (ac.slot != model.NoIndex || self) && ac.under == 0 {
			add(ac.at, ac.slot, a.baseSet(ac))
		}
	}
	if a.tableOps[i] { // a table row's object and its listed value (ItemTableRow)
		add(op, 0, a.of(ops.A[i]))
		if a.valid(ops.C[i]) {
			add(op, 2, a.of(ops.C[i]))
		}
	}
	switch {
	case k == model.OpCall || k == model.OpOpaqueCall:
		if k == model.OpCall {
			add(op, 0, a.of(ops.A[i]))
		}
		if a.valid(ops.B[i]) {
			add(op, 1, a.of(ops.B[i]))
		}
		for n, e := range a.extra(i) {
			a.w.Add(1)
			if a.tracked(a.typeOf(e)) {
				add(op, 3+uint32(n), a.of(e))
			}
		}
		if k == model.OpCall {
			// the arguments the call packs for a variadic parameter, as the slots past its own (model.PackedSlot)
			n := uint32(len(a.extra(i)))
			for e, x := range a.b.PackedElems(model.OpIx(i)) {
				a.w.Add(1)
				if a.tracked(a.typeOf(x)) {
					add(op, model.PackedSlot(n, uint32(e)), a.of(x))
				}
			}
		}
	case k == model.OpChanSend || k == model.OpChanRecv || k == model.OpChanClose ||
		k == model.OpIterNext && model.IterSource(ops.Sub[i]) == model.IterChannel:
		add(op, 0, a.of(ops.A[i]))
	case k == model.OpIterNext && model.IterSource(ops.Sub[i]) == model.IterFunction:
		add(op, 0, a.of(ops.A[i])) // the ranged function: the callee value of the range (spec 5 row 25)
	case k == model.OpAwait && a.tracked(a.typeOf(ops.A[i])):
		add(op, 0, a.of(ops.A[i])) // the awaited computation: a coroutine, a task, a promise (memgraph's awaitedCallables)
	case k == model.OpClosure:
		for n, l := range a.extra(i) {
			a.w.Add(1)
			add(op, 3+uint32(n), a.capturedSet(i, n, model.LocalIx(l)))
		}
	case k == model.OpFuncRef && model.FuncRefForm(ops.Sub[i]) == model.FuncRefMethodValue && a.valid(ops.B[i]):
		// the receiver a method value binds: the object its bound method runs on (spec 1 row 32)
		add(op, 1, a.of(ops.B[i]))
	}
	for _, slot := range a.storedSlots(i) {
		a.w.Add(1)
		if v := a.operand(i, slot); a.tracked(a.typeOf(v)) {
			add(op, slot, a.of(v))
		}
	}
	a.runRows(i, add)
	if a.selfObject(i) {
		add(op, model.OperandSelf, o.val[i])
	}
}

// runRows visits the origin rows of the operands op i, no call, may run code of their own for, or hands to who resumes a
// generator: the objects that code has. The base of an access and a value it stores have a row already (opRows).
func (a *fn) runRows(i int, add func(op, slot uint32, s setID)) {
	k := a.b.Ops.Kind[i]
	if k == model.OpCall || k == model.OpOpaqueCall || k == model.OpAwait || a.b.Ops.IteratesFunction(i) ||
		k != model.OpYield && !a.runsCode(i) && !a.runsUnmarked(i) {
		return
	}
	model.ValueOperands(a.b, i, func(v model.OpIx, slot uint32) {
		a.w.Add(1)
		if a.tracked(a.typeOf(model.Operand(v))) {
			add(uint32(i), slot, a.of(model.Operand(v)))
		}
	})
}

// selfObject reports whether op i's own value is an object of its own op or reached by it: an aggregate read (its
// cell's object), a field's, element's, local's or package variable's address, an append, a fresh conversion, and a
// pointer-like read whose value names an object read from state or an interior object.
func (a *fn) selfObject(i int) bool {
	ops := &a.b.Ops
	if selfKinds[ops.Kind[i]] {
		return true
	}
	if ops.Kind[i] == model.OpConvert {
		return freshConversions[model.ConvertKind(ops.Sub[i])]
	}
	if ops.Kind[i] == model.OpConstructObject {
		return a.createsShared(i)
	}
	if packedSlice(ops, i) {
		return true // a variadic call's packed slice: the object its element writes write into
	}
	if ops.Kind[i] == model.OpFuncRef {
		return model.FuncRefForm(ops.Sub[i]) == model.FuncRefMethodValue // its bound method, carrying the receiver
	}
	x, reads := a.readOf(i)
	if !reads {
		return false
	}
	if a.inPlace(x.cell) {
		return true
	}
	s := a.org.val[i]
	if _, open := a.org.ss.isOpen(s); open || !a.pointerLike(x.cell) {
		return false
	}
	return a.namesState(a.org.ss.root[s])
}

// selfKinds are the op kinds whose own value is always an object of their op or reached by it.
var selfKinds = map[model.OpKind]bool{model.OpAddrField: true, model.OpAddrElem: true, model.OpAddrLocal: true,
	model.OpAddrGlobal: true, model.OpAppend: true}
