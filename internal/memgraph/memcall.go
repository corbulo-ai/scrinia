package memgraph

import (
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamCellCall is the memory follow's step into a callee (the memory-cells design, case 2: writes inside a called
// function): from a cell read's other-code node at a call, to the callee's state at its exit of each cell the call
// may change through what it is handed — an argument or the receiver whose objects hold the cell, a closure callee's
// capture of it — and from a cell read's entry node, to the state each callee left in the objects a call's result
// names. The edges are made by the question when it reaches the node (never stored, never made at load); Slot is the
// call (the step pushes through its site), Aux the cell the callee's follow carries: the callee's objects the cell
// is bound to, under the variable identity the callee's chain has (cellbind.VarOf), marked entered. In the callee
// the object predicate decides each write against those objects; its entry node is no answer of the callee's (the
// caller's own chain holds what the cell was before the call).
const FamCellCall graphaccess.Family = 69

func init() {
	Families = append(Families, FamCellCall)
	familyNames[FamCellCall] = "cell-call"
	familyDecls[FamCellCall] = famDecl{Fanout: PerSite, Pairs: []pair{{KindMemory, KindMemory}}, Slot: true, SlotMeans: "the call site",
		AuxData: "the cell the callee's follow carries", Binds: true}
}

// eachCellCall takes fact f's FamCellCall edges, and its FamLibCell edges (memlib.go), for a rule of that family read
// out (the question makes them).
func (r *run) eachCellCall(dir Adjacency, f fact, fam graphaccess.Family, take func(a *Adj, k uint32)) {
	r.eachLibCell(dir, f, fam, take)
	if fam == FamUnset && dir == Out {
		if ca, _ := r.cellCallEdges(f); ca != nil {
			for _, k := range r.cc.unset[[2]uint32{f.node, f.read}] {
				take(ca, k)
			}
		}
		return
	}
	if fam != FamCellCall || dir != Out {
		return
	}
	if ca, ks := r.cellCallEdges(f); ca != nil {
		for _, k := range ks {
			take(ca, k)
		}
	}
}

// cellCallEdges are fact f's FamCellCall edges (in the question's made table), each Aux the cell its target carries.
func (r *run) cellCallEdges(f fact) (made *Adj, keys []uint32) {
	gr, n := r.gr, f.node
	if gr.Kinds[n] != KindMemory || f.read == noRead || !gr.Fn(gr.Owner[n]) || gr.fns[gr.Owner[n]].absent {
		return nil, nil
	}
	cc := r.cellCallTable()
	key := [2]uint32{n, f.read}
	if ks, ok := cc.at[key]; ok {
		r.replay(cc.brk[key])
		return &cc.adj, ks
	}
	owner := gr.Owner[n]
	fn := gr.fns[owner]
	mk := fn.keys[n-fn.off[2]]
	var ks []uint32
	add := func(to, site, cell uint32) {
		ks = append(ks, cc.add(to, FamCellCall, site, cell, model.CompletenessClosedSet))
	}
	var brks []ResBreak
	unset := r.unsetEdges(key, &brks)
	undecided := func(why model.Reason, site uint32) {
		brks = append(brks, openBreak(why, n, site))
	}
	c, isCell := gr.cellAt(f.read)
	switch {
	case gr.otherCode(n) && mk.kind == model.MemDef && !isCell:
		// a cell read's other-code chain at a call: what the callee does to each cell the read reads
		o := r.objFn(owner)
		for _, mc := range r.cellsAtCall(fn, o, f.read) {
			r.callCells(fn, o, mk.ref, mc, 0, undecided, add)
		}
	case gr.otherCode(n) && mk.kind == model.MemDef && c.role == cellOwn && c.owner == owner:
		// the same for a member of what a whole read gives
		for _, mc := range r.cellsAtCall(fn, r.objFn(owner), f.read) {
			r.callCells(fn, r.objFn(owner), mk.ref, mc, 0, undecided, add)
		}
	case gr.otherCode(n) && mk.kind == model.MemDef && isCell && c.role == cellCaller && c.owner == owner && c.at == 0 && gr.madeAt(fn, c.set, mk.ref):
		// a caller's cell whose objects the call made: what its callees left in them (the follow stops here)
		if !c.hidden {
			r.callCells(fn, r.objFn(owner), mk.ref, gr.memberCell(fn, c), c.boundAt(fn.value(mk.ref)), undecided, add)
		}
		r.resultCells(fn, c, add, unset)
	case gr.otherCode(n) && mk.kind == model.MemDef && c.role == cellCaller && c.owner == owner && !c.hidden:
		// a caller's cell on its other-code chain at a call before the one it was reached at (memcaller.go)
		r.callCells(fn, r.objFn(owner), mk.ref, gr.memberCell(fn, c), c.boundAt(fn.value(mk.ref)), undecided, add)
	case mk.kind == model.MemEntry && isCell && c.role != cellEntered && c.owner == owner:
		// a cell's chain at the entry: what each callee left in the objects a call's result names
		r.resultCells(fn, c, add, unset)
	case mk.kind == model.MemEntry && isCell && c.left && c.owner == owner:
		// the objects a callee returns, nothing it writes reached: what their creations in it left, and what the
		// callees whose results it returns did
		r.unsetLeft(fn, c, cellbind.Members(fn.x, c.set), fn.value(0), unset)
		r.resultCells(fn, c, add, unset)
	case mk.kind == model.MemEntry && !isCell && gr.Kinds[f.read] == KindValue && gr.Owner[f.read] == owner:
		// a cell read's own variable at the entry: what each callee left in the objects a call's result names, as
		// for a caller's cell (the read's objects at the entry are the call's result, never written here before it)
		o := r.objFn(owner)
		v := cellbind.VarOf(fn.x, mk.part)
		if slices.Contains(o.own[f.read], v) {
			own := r.backPath(gr.enteredPath(f.read, ""))
			for _, rc := range o.reads[f.read] {
				if cellbind.VarOf(fn.x, rc.part) == v {
					r.resultCells(fn, cellKey{owner: owner, set: rc.set, v: v, read: f.read, path: own}, add, unset)
				}
			}
		}
	}
	cc.at[key], cc.brk[key] = ks, brks
	r.replay(brks)
	return &cc.adj, ks
}

// cellCalls are a question's made memory-follow edges at a call: its FamCellCall edges (at) and its FamLibCell edges
// (lib, memlib.go), each made once per (node, carried cell), and the breaks made with the FamCellCall edges (brk),
// recorded each time the edges are taken.
type cellCalls struct {
	adj Adj
	at  map[[2]uint32][]uint32
	lib map[[2]uint32][]uint32
	// unset are its FamUnset edges (memunset.go), made with the FamCellCall edges
	unset map[[2]uint32][]uint32
	brk   map[[2]uint32][]ResBreak
}

// cellCallTable is the question's table of made call edges.
func (r *run) cellCallTable() *cellCalls {
	if r.cc == nil {
		r.cc = &cellCalls{at: map[[2]uint32][]uint32{}, lib: map[[2]uint32][]uint32{}, unset: map[[2]uint32][]uint32{}, brk: map[[2]uint32][]ResBreak{}}
	}
	return r.cc
}

// add adds an edge to node to of family fam, Slot site, Aux aux, and returns its index.
func (cc *cellCalls) add(to uint32, fam graphaccess.Family, site, aux uint32, compl model.Completeness) uint32 {
	k := uint32(len(cc.adj.To))
	a := &cc.adj
	a.To, a.Fam, a.Kind = append(a.To, to), append(a.Fam, fam), append(a.Kind, model.EdgeKStatic)
	a.Compl, a.Reason, a.Flag = append(a.Compl, compl), append(a.Reason, model.ReasonInvalid), append(a.Flag, 0)
	a.Slot, a.Aux = append(a.Slot, site), append(a.Aux, aux)
	return k
}

// callCells adds the edges of call op c of f for cell: per repository callee and per operand whose objects hold the
// cell (cellbind.Index.Relate), and per closure the callee value is that shares it through a capture.
// only, when not 0, is the one callable + 1 the call binds (cellKey.boundAt): the cell's objects are the receiver
// whose type chose it there. undecided takes each operand set whose binding is undecided (Relate open, openBreak).
func (r *run) callCells(f *fnInfo, o *objFn, c uint32, cell callCell, only uint32, undecided func(why model.Reason, site uint32),
	add func(to, site, cell uint32)) {
	x, b := f.x, f.b
	if b.Ops.Kind[c] != model.OpCall && !b.Ops.IteratesFunction(int(c)) || hasGap(x, c) {
		return
	}
	site := f.value(c)
	_, ownRecv := cellbind.OriginSet(x, c, cellbind.SlotB)
	type bound struct {
		slot int
		bs   []cellbind.Binding
		// below: where the operand's objects, held inside the cell's, hold the followed value ("" not known)
		below string
	}
	var holds []bound
	or := &x.Origins
	for k := sort.Search(len(or.Op), func(i int) bool { return uint32(or.Op[i]) >= c }); k < len(or.Op) && uint32(or.Op[k]) == c; k++ {
		s := int(or.Operand[k])
		if s < cellbind.SlotB || s == 2 {
			continue // the callee operand, operand C: no parameter
		}
		bs, open := o.ix.Relate(or.Set[k], cell.Cell)
		if open {
			bs = append(bs, cellbind.Binding{Kind: cellbind.BindSame}) // an undecided operand may be the cell's object
			undecided(o.ix.RelateOpen(or.Set[k], cell.Cell), site)
		}
		if len(bs) > 0 {
			below, _ := r.gr.belowPath(f, or.Set[k], cellKey{set: cell.Set, path: cell.path})
			if below != pathApart { // else the operand is inside another member of the cell than the followed value
				holds = append(holds, bound{s, bs, below})
			}
		}
	}
	caps := o.ix.Captures(c, cell.Cell)
	// a call with no receiver operand of its own through a method value made here: per callee, the receivers the
	// values that call it bound (methodValueReceivers)
	receivers := func(to callee) []cellbind.Binding {
		if ownRecv || to.back != noSlot {
			return nil
		}
		var out []cellbind.Binding
		all := r.gr.methodValueReceivers(f, c, r.gr.callableOf(to.f), func(set model.SetID) {
			bs, open := o.ix.Relate(set, cell.Cell)
			if open {
				bs = append(bs, cellbind.Binding{Kind: cellbind.BindSame})
				undecided(o.ix.RelateOpen(set, cell.Cell), site)
			}
			out = append(out, bs...)
		})
		if !all {
			out = append(out, cellbind.Binding{Kind: cellbind.BindSame}) // a receiver not stated may be the cell's object
		}
		return out
	}
	if len(holds) == 0 && len(caps) == 0 && ownRecv {
		return
	}
	r.gr.bindCallees(site, func(to callee) {
		g := to.f
		if only != 0 && r.gr.callableOf(g) != only-1 {
			return // another type's method: the receiver's type chose the one the cell climbed from
		}
		if bs := receivers(to); len(bs) > 0 {
			if pm, ok := cellbind.BoundParam(g.b, g.x, cellbind.SlotB); ok {
				for _, bn := range bs {
					r.boundCells(f, g, pm, cell, bn, "", site, add)
				}
			}
		}
		for _, h := range holds {
			if pm, ok := to.param(h.slot); ok {
				for _, bn := range h.bs {
					r.boundCells(f, g, pm, cell, bn, h.below, site, add)
				}
			}
		}
		for _, cp := range caps {
			if !r.gr.closureOf(f, cp.Create, g) {
				continue // the visited callee is not the closure this capture makes
			}
			if cp.Open != model.ReasonInvalid {
				undecided(cp.Open, site)
			}
			if pm, ok := r.gr.captureObject(f, g, cp); ok {
				r.boundCells(f, g, pm, cell, cp.Bind, "", site, add)
			}
		}
	})
}

// boundCells adds the edges into callee g entered at object pm, bound to caller f's cell (of identity v) the way bn
// says, each at the place its member path gives there: the callee's cells at its exit over the objects that hold the
// cell, and its writes of a part of it (cellbind.PartWrites: each write a candidate wherever it is, its own object the
// cell its follow carries). BindSame: v over pm, its part writes by v's key, and what each object inside pm by that
// key points at; BindExact: what pm points at; BindBelow: every write below pm; BindAbove: the writes on the way down
// (cellbind.AboveWrites), each at the members from what it writes down to the cell (abovePath), and v over the objects
// reached.
// below is where pm holds the followed value when the operand's objects are inside the cell's ("" not known).
func (r *run) boundCells(f, g *fnInfo, pm uint32, cell callCell, bn cellbind.Binding, below string, site uint32, add func(to, site, cell uint32)) {
	y, v, read := g.x, cell.Var, cell.read
	inside := "" // where the followed value is in what the cell's own member points at
	if v.Kind != model.PartitionDeref {
		_, inside, _ = pathHead(cell.path)
	}
	exits := exitSets(y)
	if r.gr.iteratesFunction(site) {
		exits = append(exits, otherCodeSets(y)...)
	}
	step := cellbind.KeyStep{Kind: v.Kind, Key: v.Key}
	writeAt := func(w, p uint32, path string) {
		ws, ok := cellbind.WriteSet(g.b, y, w)
		at, held := g.mem[memKey{model.MemDef, w, p}]
		if ok && held {
			m := g.off[2] + at
			add(m, site, r.gr.cellOf(cellKey{owner: r.gr.Owner[m], set: ws, v: cellbind.VarOf(y, p), role: cellEntered, read: read, path: path}))
		}
	}
	write := func(w, p uint32) { writeAt(w, p, "") }
	// parts are the writes of a part of the cell of identity v over object m, the followed value at path in m: one of
	// another member is none of it, one of its member is met at the path (backWritten)
	parts := func(m uint32, first *cellbind.KeyStep, whole bool, v cellbind.Var, path string) {
		set, ok := cellbind.SingleSet(y, m)
		if !ok || path == "" {
			cellbind.PartWrites(g.b, y, []uint32{m}, first, whole, write)
			return
		}
		at := r.gr.cellOf(cellKey{owner: r.gr.callableOf(g), set: set, v: v, role: cellEntered, read: read, path: path})
		cellbind.PartWrites(g.b, y, []uint32{m}, first, whole, func(w, p uint32) {
			n, held := g.mem[memKey{model.MemDef, w, p}]
			if !held {
				return
			}
			if take, _ := r.backWritten(at, g.off[2]+n); take {
				add(g.off[2]+n, site, at)
			}
		})
	}
	exit := func(m uint32, v cellbind.Var, path string) {
		if set, ok := cellbind.SingleSet(y, m); ok {
			c := cellKey{owner: r.gr.callableOf(g), set: set, v: v, role: cellEntered, read: read, path: path}
			for _, pairs := range exits {
				r.exitCells(g, c, pairs, site, add)
			}
		}
	}
	pointee := func(m uint32, path string) {
		d := cellbind.DerefVar(g.b, y, m)
		parts(m, nil, false, d, path)
		exit(m, d, path) // none: its whole writes alone
	}
	switch bn.Kind {
	case cellbind.BindSame:
		parts(pm, &step, false, v, cell.path)
		if acc, _ := r.gr.accessOf(r.gr.readOf(read)); v.Kind == model.PartitionDeref && acc == accessWhole {
			// a read of the whole object: every write of a part of it (a field of it, at any depth) changes what the
			// read reads, whether or not the caller's own part writes gave the read a row of the part variable (a
			// field read reads its root's whole variable for whole writes alone: flavorMeets)
			parts(pm, nil, false, v, cell.path)
		}
		exit(pm, v, cell.path)
		for _, in := range cellbind.InteriorsOf(y, pm, step) {
			pointee(in, inside)
		}
	case cellbind.BindExact:
		pointee(pm, inside)
	case cellbind.BindBelow:
		parts(pm, nil, true, cellbind.DerefVar(g.b, y, pm), below)
	case cellbind.BindAbove:
		keys, one := bn.Above.Steps()
		down := func(w, p uint32) {
			key := cellbind.KeyStep{Kind: y.Partitions.Kind[p], Key: y.Partitions.Key[p]}
			at := slices.Index(keys, key)
			if !one || at < 0 || slices.Contains(keys[at+1:], key) || cell.path == "" {
				writeAt(w, p, "") // no one place on the way down, or none known below it
				return
			}
			path, _ := r.gr.abovePath(f, cell.Set, keys[at:], cell.path)
			writeAt(w, p, path)
		}
		for _, m := range cellbind.AboveWrites(g.b, y, pm, bn.Above, down) {
			parts(m, &step, false, v, cell.path)
			exit(m, v, cell.path)
		}
	}
}

// exitCells adds the edges to callee g's nodes at an exit (pairs) of the cell of identity v over set: its variables
// of v's key in each flavour that holds what v's reads read (flavorMeets; cellbind.CellVars' choice of the shared or
// a private variable per object) and its whole variables of what a pointer points at (a whole write of the
// objects holds the cell as its part: cellbind.WholeWrites), each shared or private to one of the set's objects and
// written in g (a variable whose exit node is the entry holds nothing g wrote).
// It gives the objects of set no such variable is of: nothing g wrote is in their cell at the exit.
func (r *run) exitCells(g *fnInfo, c cellKey, pairs map[uint32]cellbind.Node, site uint32, add func(to, site, cell uint32)) (unwritten []uint32) {
	y, set, v := g.x, c.set, c.v
	members := cellbind.Members(y, set)
	unwritten = slices.Clone(members)
	for q := range y.Partitions.Kind {
		k := y.Partitions.Kind[q]
		key := k == v.Kind && y.Partitions.Key[q] == v.Key && flavorMeets(v.Flavor, y.Partitions.Flavor[q])
		whole := k == model.PartitionDeref && y.Partitions.Flavor[q] == model.FlavorWhole
		own := y.Partitions.Owner[q] == model.NoIndex || slices.Contains(members, y.Partitions.Owner[q])
		nd, ok := pairs[uint32(q)]
		if !key && !whole || !own || !ok || nd.Kind == model.MemEntry {
			continue
		}
		if to, ok := g.mem[memKey{nd.Kind, nd.Ref, uint32(q)}]; ok {
			m := g.off[2] + to
			c.v = cellbind.VarOf(y, uint32(q))
			add(m, site, r.gr.cellOf(c))
			unwritten = slices.DeleteFunc(unwritten, func(o uint32) bool { return y.Partitions.Owner[q] == model.NoIndex || y.Partitions.Owner[q] == o })
		}
	}
	return unwritten
}

// libraryCells adds the edges to the other-code node of each library call of callee g whose rule writes the callee's
// cell c, inside what g returns, through an operand (`row.Scan(&i.ID, &i.Status); return &i`): no variable of g's exit
// names that write, and each is a candidate wherever it is, as a part write is. What a library call writes through a
// parameter of g's is not followed: the caller's follow has its gap at the call (belowcall.go).
func (r *run) libraryCells(g *fnInfo, c cellKey, site uint32, add func(to, site, cell uint32)) {
	oc := cellbind.OtherCodeVar(g.x)
	if oc == model.NoIndex || c.v.Kind == model.PartitionInvalid {
		return
	}
	l := &g.x.Library
	last := model.NoIndex
	for n, end := range l.End {
		call := uint32(l.Call[n])
		if end != model.EndMemory || call == last {
			continue
		}
		last = call
		at, ok := g.mem[memKey{model.MemDef, call, oc}]
		if !ok {
			continue
		}
		writes := false
		r.gr.libraryWrites(g, r.objFn(c.owner), call, r.gr.memberCell(g, c), func(uint32, uint32, model.Completeness) { writes = true })
		if writes {
			add(g.off[2]+at, site, r.gr.cellOf(c))
		}
	}
}

// flavorMeets reports whether a callee's variable of flavour callee holds writes a caller's read of a variable of
// flavour read reads under one key. Each function splits a key's variable by its own accesses (model.PartitionFlavor),
// so the two sides' flavours differ: a callee's unsplit cell holds every write under the key; a caller's whole
// variable is read by a part read, which no part write of another part changes (a write of p.y is no write of t.x),
// so it meets the callee's whole writes alone; a caller's part variable is read by a whole read, which every part
// write changes; a caller's unsplit cell is read whole.
func flavorMeets(read, callee model.PartitionFlavor) bool {
	switch read {
	case model.FlavorWhole:
		return callee == model.FlavorWhole || callee == model.FlavorCell
	case model.FlavorPart:
		return callee == model.FlavorPart || callee == model.FlavorCell
	case model.FlavorCell, model.FlavorInvalid:
	}
	return true
}

// resultCells adds the edges from an entry node for cell c (a read's own or a caller's): per object of its set a call's result names,
// what each repository callee left in the objects its return of that result slot names; unset takes each creation of
// one the callee wrote nothing into (memunset.go).
func (r *run) resultCells(f *fnInfo, c cellKey, add func(to, site, cell uint32), unset unsetTaker) {
	x, b := f.x, f.b
	for _, m := range resultsHolding(x, c.set) {
		op := x.Objects.Op[m]
		call := cellbind.ResultCall(b, op)
		if hasGap(x, call) {
			continue
		}
		rslot := uint32(0)
		if b.Ops.Kind[op] == model.OpExtract {
			rslot = uint32(b.Ops.B[op])
		}
		site := f.value(call)
		r.gr.bindCallees(site, func(to callee) {
			if !to.givesResult() {
				return
			}
			g := to.f
			y := g.x
			for k, rs := range y.Returns.Slot {
				if rs != rslot || y.Sets.Reason[y.Returns.Set[k]] != model.ReasonInvalid {
					continue
				}
				left := cellKey{owner: r.gr.callableOf(g), v: c.v, role: cellEntered, read: c.read, left: true}
				own := false
				if slices.Contains(cellbind.Members(x, c.set), m) {
					left.path = c.path // the cell is the result's own; else it is held inside it
					own = true
				} else if held, ok := cellbind.SingleSet(x, m); ok && c.path != "" {
					left.path, _, _ = r.pathWithin(f, held, c) // under the members from the result down to the cell's objects
				}
				before := y.Returns.Before[k]
				left.hidden = own && before != model.ExposureHere && r.gr.exposureKnown(before) && (!c.left || c.hidden)
				at := cellbind.ExitPairsAt(y, y.Returns.Block[k])
				for _, set := range eachObject(y, y.Returns.Set[k]) {
					left.set = set
					r.leftCells(g, left, at, site, add, unset)
				}
			}
		})
	}
}

// eachObject is closed set s of y as one set per object, where each has a stored one: a write to one of two objects
// replaces that one's cell. Else s itself.
func eachObject(y *model.AcrossFacts, s model.SetID) []model.SetID {
	ms := cellbind.Members(y, s)
	if len(ms) < 2 {
		return []model.SetID{s}
	}
	out := make([]model.SetID, 0, len(ms))
	for _, m := range ms {
		one, ok := cellbind.SingleSet(y, m)
		if !ok {
			return []model.SetID{s}
		}
		out = append(out, one)
	}
	return out
}

// leftCells adds the edges to the state at an exit of g (its pairs) of cell left, over objects g returns there. A
// member of an object read whole (x := *f()) is written by a part of the object: each such write is a candidate
// wherever it is, one of another member passed over by the path (backWritten); whether one ran on every way to the
// exit, or the member is as the object's creation left it, the member's own variable says.
func (r *run) leftCells(g *fnInfo, left cellKey, at map[uint32]cellbind.Node, site uint32, add func(to, site, cell uint32), unset unsetTaker) {
	y := g.x
	state := func(c cellKey) {
		if none := r.exitCells(g, c, at, site, add); c.left {
			r.unsetLeft(g, c, none, site, unset)
		}
	}
	if left.v.Kind != model.PartitionDeref || left.path == "" {
		state(left)
		r.libraryCells(g, left, site, add)
		return
	}
	var members []cellKey
	id := r.gr.cellOf(left)
	cellbind.PartWrites(g.b, y, cellbind.Members(y, left.set), nil, false, func(w, p uint32) {
		n, held := g.mem[memKey{model.MemDef, w, p}]
		if !held {
			return
		}
		add(g.off[2]+n, site, id)
		take, rest := r.backWritten(id, g.off[2]+n)
		if !take {
			return
		}
		if y.Partitions.Kind[p] == model.PartitionDeref {
			left.hidden = false // no variable of the member's own
			return
		}
		member := left
		member.v, member.path = cellbind.VarOf(y, p), rest
		if !slices.Contains(members, member) {
			members = append(members, member)
		}
	})
	if len(members) > 0 && left.hidden {
		for _, c := range members {
			state(c)
		}
		left.left, left.hidden = false, false // the member's variable states what the creation left
	}
	state(left)
	r.libraryCells(g, left, site, add)
}

// resultsHolding are the call result objects closed set s names: its members of that kind, and the results that hold
// an interior member in place (by its parents, climbed once each): a field of an aggregate a call's result holds in
// place is a cell of that result, whose callee's exit state the cell's key or a whole write of the result states.
func resultsHolding(x *model.AcrossFacts, s model.SetID) []uint32 {
	var out []uint32
	seen := map[uint32]bool{}
	var visit func(m uint32)
	visit = func(m uint32) {
		if seen[m] {
			return
		}
		seen[m] = true
		switch x.Objects.Kind[m] {
		case model.ObjResult:
			out = append(out, m)
		case model.ObjInterior:
			if p := x.Objects.Parent[m]; p != model.SetID(model.NoIndex) && x.Sets.Reason[p] == model.ReasonInvalid {
				for _, pm := range cellbind.Members(x, p) {
					visit(pm)
				}
			}
		case model.ObjInvalid, model.ObjAlloc, model.ObjBound, model.ObjCapture, model.ObjClosure, model.ObjFunction,
			model.ObjGlobal, model.ObjParam, model.ObjRead, model.ObjStorage, model.ObjUnbound:
			// no call's result, and nothing held in place in one
		}
	}
	for _, m := range cellbind.Members(x, s) {
		visit(m)
	}
	return out
}

// exitSets are callee y's states at its normal exits: each return exit block's set (an exit join's merge has no
// stored inputs: its inputs are these, AcrossExits), else the join's.
func exitSets(y *model.AcrossFacts) []map[uint32]cellbind.Node {
	var out []map[uint32]cellbind.Node
	for n, b := range y.Exits.Block {
		if b != model.NoBlock {
			out = append(out, cellbind.SetPairs(y, y.Exits.Set[n]))
		}
	}
	if len(out) == 0 {
		out = append(out, cellbind.ExitPairs(y))
	}
	return out
}

// otherCodeSets are the pairs of every other-code op's call set of callee y: an iterator a range over a function
// calls (spec 5 row 25) hands control to the loop body at each call of its yield function, not only at its exits, so
// what the body reads after the iteration op is what the iterator holds at a yield call too. Which calls are yield
// calls is the callee value's (a call through the yield parameter, or through what it was handed on to), and the
// state at one is each variable's last write before it, which the call set of the first other-code op after that
// write lists: the pairs of every other-code op hold every such write.
func otherCodeSets(y *model.AcrossFacts) []map[uint32]cellbind.Node {
	out := make([]map[uint32]cellbind.Node, 0, len(y.Calls.Set))
	for _, s := range y.Calls.Set {
		out = append(out, cellbind.SetPairs(y, s))
	}
	return out
}

// hasGap reports whether op c has an across gap row (no facts of a callee's code).
func hasGap(x *model.AcrossFacts, c uint32) bool {
	for _, op := range x.Gaps.Op {
		if uint32(op) == c {
			return true
		}
	}
	return false
}

// gapReason is op c's across gap row's reason, if it has one.
func gapReason(x *model.AcrossFacts, c uint32) (model.Reason, bool) {
	for i, op := range x.Gaps.Op {
		if uint32(op) == c {
			return x.Gaps.Reason[i], true
		}
	}
	return model.ReasonInvalid, false
}

// madeAt reports whether call op call made every object of set s (madeByCall).
func (gr *Graph) madeAt(f *fnInfo, s model.SetID, call uint32) bool {
	c, ok := gr.madeByCall(f, s)
	return ok && c == call
}

// openBreak is the break of an operand (an argument, a receiver or a closure's capture) at the call of node to whose
// binding to the cell is undecided (cellbind.Index.Relate open: its set, the cell's set or an ancestry on either side
// is Open; why is cellbind.Index.RelateOpen): the follow takes the may-binding beside the bindings found, and the
// answer is open there: one break at the call, with the Open set's reason and the step from each
// memory node the follow met it from as a candidate; never a stop.
func openBreak(why model.Reason, from, to uint32) ResBreak {
	detail := "an operand's object set at the call is Open: it may hold the cell by a way no stored row lists; the bindings found are followed"
	if why == model.ReasonInvalid {
		why, detail = model.ReasonInternalFailure, "the operand's binding to the cell is undecided and no Open set is found: an index defect"
	}
	return ResBreak{At: to, Kind: "cell", Reason: why, Detail: detail,
		Candidates: []ResEdge{{From: from, To: to, Via: "an Open set may hold the cell", Candidate: true}}, Far: to}
}

// replay records breaks made once with edges the question keeps, each time the edges are taken.
func (r *run) replay(brks []ResBreak) {
	for _, b := range brks {
		r.brkKey("", b)
	}
}
