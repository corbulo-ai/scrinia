package memgraph

import (
	"maps"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Crossing a call going forward (the memory-cells design, "the forward narrowing"): the written cell follows the
// backward follow's made families read the other way, each made by the question when its fact reaches the node:
//   - "cell-segment" read in: from a node of a variable holding the cell to the other-code node of each op whose set
//     lists it (the op's state of the variable is that node): the state after the op, on the other-code chain;
//   - "cell-caller" read in (a push): from the state before a call — a node its set lists, or the other-code node
//     before it — into each repository callee entered through what the call hands it (an operand or capture whose
//     objects may hold the cell, cellbind.Index.Relate), to the callee's entry nodes of the cell's variables and its
//     other-code entry, carrying the callee's objects;
//   - "cell-call" read in (a pop): from a callee's node at its exit state, to each caller's other-code node of the
//     call (the state after it), carrying the caller's objects the callee's are: a parameter's object the call's
//     argument set, a returned object the call's result;
//   - "library-cell" read in: from the value a library call's memory row writes (AcrossLibrary EndMemory) to the
//     call's other-code node, carrying the row and the objects it writes through.
//
// On the other-code chain the written cell is narrowed by the writes each op's set lists ("memory before" read in:
// a write that wholly replaces one exact carried object of the cell's variable removes it), and a read hopping onto
// it takes the cell when the read's own variable is the cell's, the read's base set may name a carried object, and
// its own variable was not replaced since that node (objFn.stop).

// forwardEdges are a question's made forward steps across calls, each made once per (node, carried id, family).
type forwardEdges struct {
	adj    Adj
	at     map[forwardKey][]uint32
	breaks map[[2]uint32][]forwardBreak   // (node, carried id) → where the written cell cannot be followed, in order
	listed map[uint32]map[memKey][]uint32 // callable → a variable's node → the other-code ops whose set lists it
	gated  map[[2]uint32]*gatedSteps      // (node, carried id) → its calls' made steps (memforward_gate.go)
	keptBy map[[2]uint32]keeping          // (callable, object) → where other code comes to keep it (keptOps)
	before map[[2]uint32][]bool           // (callable, block) → the blocks that may have run before it (blocksBefore)
	kept   map[[2]uint32]heldWhy          // (callee, object) → whether it keeps a library-written object (calleeKept)
	defs   map[uint32]map[uint32][]uint32 // callable → per op its memory definition nodes (defsOf)
	held   map[[2]uint32]bool             // (callable, object) → a local's storage only library code keeping none of it is handed (keptHere)
	later  map[uint32]*chainLater         // callable → where on its other-code chain a written cell is spent (spentAt)
	work   int64                          // the steps taken building later's chains
	// the stored rows no fact changes, read once per run (memforward_lookup.go), and the rows read making them
	exits   map[[2]uint32]*exitNodes           // (callable, variable) → the variable's node at each exit
	returns map[uint32]map[model.BlockIx][]int // callable → its return rows by exit block
	lookups int64
	bySite  map[forwardSite][]uint32 // a fact's steps of a family by call site, made with at (eachForwardAt)
	// the reads elsewhere of objects package variables hold (memglobal_held.go): per callable its
	// objects and their stops, and per package variable the ways of its readers
	objects map[uint32]*heldObjects
	stops   map[uint32]map[uint32][]heldStop
	ways    map[uint32]*variableWays
	states  map[uint32]stateWrite               // per write's value, what it writes of the storage instance (memglobal_state.go)
	given   map[given][]uint32                  // (node, carried id) → the library calls given an object holding the cell (givenToLibrary)
	handed  map[uint32]map[uint32][]holdingSlot // callable → per object, the call operands holding it at some depth (handedAt)
	private map[given]bool                      // the facts whose private writes the calls are found of (givenPrivate)
	single  map[[2]uint32]setLess               // callable and object → the set that names it (oneObject)
	// per callable, how its objects are held, and per object the result slots it is returned in (memheld.go)
	holds    *holdTable
	alike    map[uint32]map[uint32][]uint32
	alikeOut map[alikeKey]alikeHeld
	holdings map[uint32]*holdings
	returned map[uint32]map[uint32]map[uint32]bool
	copies   map[[2]uint32][]int // per callable and object, the member copies another reference to the object may be the source of
	// made is the heap the entries of these tables hold past their map slots, added as each is made: a charge reads it
	// without visiting them (forwardBytes, tab_charge.go). at's and bySite's lists are counted by the steps they index,
	// and holds counts its own
	made int64
}

// forwardBreak is where a written cell cannot be followed from a node: the reason and what is not known. A break at
// a function's exit about its callers (callersAfter) concerns only follows that start in the function (breakConcerns):
// callers names the callers it is about (exitCallers: the caller set; else the call site + 1).
type forwardBreak struct {
	reason  model.Reason
	detail  string
	callers uint32 // 0: any follow
	at      uint32 // the node the break is at: the fact's own (0), or the call a callee not entered is (memforward_gate.go)
}

// exitCallers is a forwardBreak's callers for a break about a function's caller set.
const exitCallers = ^uint32(0)

// forwardKey keys one fact's made forward edges of one family.
type forwardKey struct {
	node, read uint32
	fam        graphaccess.Family
	// everyCaller: a hand-back to the callers of a fact under no call (FamCellCall): each has it
	everyCaller bool
}

// forwardKeyOf is the key of fact f's edges of family fam.
func forwardKeyOf(f fact, fam graphaccess.Family) forwardKey {
	return forwardKey{f.node, f.read, fam, fam == FamCellCall && f.entry == rootEntry}
}

// forwardMade reports whether a is the question's table of made forward steps.
func (r *run) forwardMade(a *Adj) bool { return r.fw != nil && a == &r.fw.adj }

// eachForward takes fact f's made forward steps across calls for a rule of family fam read in.
func (r *run) eachForward(dir Adjacency, f fact, fam graphaccess.Family, take func(a *Adj, k uint32)) {
	if dir != In || fam != FamCellSegment && fam != FamCellCaller && fam != FamCellCall && fam != FamLibCell {
		return
	}
	for _, k := range r.forwardSteps(f, fam) {
		take(&r.fw.adj, k)
	}
}

// forwardSteps are fact f's made forward steps of family fam (their rows of the made table), made on the first ask
// (eachForward's families and direction only).
func (r *run) forwardSteps(f fact, fam graphaccess.Family) []uint32 {
	gr := r.gr
	atVariable := r.atVariable(f.read, f.node)
	if !atVariable && (!gr.Fn(gr.Owner[f.node]) || gr.fns[gr.Owner[f.node]].absent) {
		return nil
	}
	r.forwardTables()
	key := forwardKeyOf(f, fam)
	ks, ok := r.fw.at[key]
	if s := r.fw.gated[[2]uint32{f.node, f.read}]; ok && s != nil && (fam == FamCellSegment || fam == FamCellCaller) {
		r.replay(s.brk) // the steps through the calls are taken again: so are their breaks
	}
	if !ok {
		add := func(to, site, cell uint32) {
			a := &r.fw.adj
			ks = append(ks, uint32(len(a.To)))
			a.To, a.Fam, a.Kind = append(a.To, to), append(a.Fam, fam), append(a.Kind, model.EdgeKStatic)
			a.Compl, a.Reason, a.Flag = append(a.Compl, model.CompletenessClosedSet), append(a.Reason, model.ReasonInvalid), append(a.Flag, 0)
			a.Slot, a.Aux = append(a.Slot, site), append(a.Aux, cell)
		}
		switch fam {
		case FamLibCell:
			r.libraryWritten(f.node, f.read, add)
		case FamCellSegment:
			if wc, _, ok := r.written(f.read, f.node); ok && !gr.otherCode(f.node) {
				fn := gr.fns[wc.owner]
				oc := cellbind.OtherCodeVar(fn.x)
				for _, op := range r.listedBy(fn)[fn.keys[f.node-fn.off[2]]] {
					if at, ok := fn.mem[memKey{model.MemDef, op, oc}]; ok {
						add(fn.off[2]+at, 0, f.read)
					}
				}
			}
			for _, s := range r.gated(f.node, f.read).back {
				add(s.to, s.site, s.cell) // a callee the cell skips: what it hands back after the call (memforward_gate.go)
			}
			if wc, left, ok := r.written(f.read, f.node); ok {
				r.membersCopied(gr.fns[wc.owner], f.node, f.read, wc, left)
			}
			r.heldInto(f.node, f.read, add)
			r.libraryCarried(f.node, f.read, add) // what a library call copies of the cell into other objects (memlib.go)
		case FamCellCaller:
			for _, s := range r.gated(f.node, f.read).push {
				add(s.to, s.site, s.cell)
			}
			r.heldEnters(f.node, f.read, add)
		case FamCellCall:
			r.callersAfter(f.node, f.read, func(to, site, cell uint32) {
				if key.everyCaller {
					cell = gr.toEveryCaller(cell, site)
				}
				add(to, site, cell)
			})
		case FamCellWrites:
			if atVariable {
				r.variableReads(f.node, f.read, add)
			} else {
				r.heldReads(f.node, f.read, add)
				r.heldStored(f.node, f.read, add)
				r.stateReads(f.node, f.read, add)
			}
		}
		r.fw.at[key] = ks
		for _, k := range ks { // by call site, for eachForwardAt
			at := forwardSite{key, r.fw.adj.Slot[k]}
			r.fw.bySite[at] = append(r.fw.bySite[at], k)
		}
	}
	return ks
}

// crossing reports whether the fact carrying id at memory node n carries a written cell across code that is not the
// write's own: other code (the call's write), a function the cell was carried into or out of (away), or the package
// variable holding the object (atVariable). Such a node
// is no part of the answer (no end, no break of its own, no dead end): what reads the cell there is.
func (r *run) crossing(id, n uint32) bool {
	wc, _, ok := r.written(id, n)
	return ok && (r.gr.otherCode(n) || wc.away) || r.atVariable(id, n)
}

// forwardBreaks records fact f's break where its written cell cannot be followed (state_at_call): the first one
// recorded that concerns f. A fact under a push entry was pushed from a known call: a break about the function's
// callers is no break of it, one about a call site is when that site pushed it.
func (r *run) forwardBreaks(f fact) {
	if r.fw == nil {
		return
	}
	var b forwardBreak
	ok := false
	for _, x := range r.fw.breaks[[2]uint32{f.node, f.read}] {
		if breakConcerns(f.entry, x.callers) {
			b, ok = x, true
			break
		}
	}
	if !ok {
		return
	}
	if r.subTabulation() {
		r.log.broke(f.id, b.reason, "state_at_call")
		return
	}
	at := f.node
	if b.at != 0 {
		at = b.at
	}
	r.brkKey("", ResBreak{At: at, Kind: "state_at_call", Reason: b.reason, Detail: b.detail, Far: at, NoneStored: true})
}

// listedBy is, for f, each variable's node the set of an other-code op lists, with the ops listing it.
func (r *run) listedBy(f *fnInfo) map[memKey][]uint32 {
	owner := r.gr.callableOf(f)
	if l, ok := r.fw.listed[owner]; ok {
		return l
	}
	x := f.x
	l := map[memKey][]uint32{}
	for n, op := range x.Calls.Op {
		cellbind.ForPairs(x, x.Calls.Set[n], func(k uint32) {
			mk := memKey{x.CallPairs.Kind[k], x.CallPairs.Ref[k], x.CallPairs.Partition[k]}
			l[mk] = append(l[mk], uint32(op))
		})
	}
	r.fw.listed[owner] = l
	r.fw.made += listsHeld(l)
	return l
}

// opsAfter are the other-code ops of f whose state before them memory node n of f is: an op whose set lists n, or,
// n on the other-code chain, the op of each node whose Prev row is n.
func (r *run) opsAfter(f *fnInfo, n uint32) []uint32 {
	gr := r.gr
	if !gr.otherCode(n) {
		return r.listedBy(f)[f.keys[n-f.off[2]]]
	}
	var ops []uint32
	gr.eachEdge(gr.adj(In), n, graphaccess.FamPrev, func(a *Adj, k uint32) {
		if m := a.To[k]; gr.Owner[m] == gr.Owner[n] && gr.otherCode(m) {
			if mk := f.keys[m-f.off[2]]; mk.kind == model.MemDef {
				ops = append(ops, mk.ref)
			}
		}
	})
	return ops
}

// atYield reports whether memory node n of iterator f is its state at one of its yield calls (opsAfter): the loop
// body runs there and reads what n holds (yield.go).
func (r *run) atYield(f *fnInfo, n uint32) bool {
	for _, c := range r.opsAfter(f, n) {
		if r.gr.yieldCalls[f.value(c)] {
			return true
		}
	}
	return false
}

// detailRunsCode is the detail of a written cell's break at an op that runs code of an operand's own.
const detailRunsCode = "the written cell is handed to code an operation runs, which is not followed"

// runsUnfollowed is why op c of f, no call, may run code that reads a cell of variable v which the follow does not enter:
// code no row names (runsUnstated), or a callable link names for the op (an accessor, an iterator) that reads the cell at or
// below it, or whose reads are not known; ReasonInvalid when it runs none that does.
func (gr *Graph) runsUnfollowed(f *fnInfo, c uint32, v cellbind.Var) model.Reason {
	site := f.value(c)
	if !gr.otherCodeOp(f, c) {
		return model.ReasonInvalid
	}
	if runsUnstated(f.b, c) || gr.implicitUnknown(site) {
		return model.ReasonOpenDispatch
	}
	why := model.ReasonInvalid
	gr.callTargetsOf(site, func(t uint32) {
		if holds, known := gr.readBelow(t, v); !known || holds {
			why = model.ReasonNotBuilt
		}
	})
	return why
}

// otherCodeOp reports whether other code may run at op c of f: derive across defines the other-code variable there. An
// Order row only places a write among other code, and a generation written before those rows says nothing of any op.
func (gr *Graph) otherCodeOp(f *fnInfo, c uint32) bool {
	oc, p := cellbind.OtherCodeVar(f.x), &f.x.Prev
	if oc == model.NoIndex || len(p.Order) == 0 {
		return false
	}
	lo, hi := cellbind.SortedRun(len(p.Def), func(i int) uint32 { return uint32(p.Def[i]) }, c)
	for r := lo; r < hi; r++ {
		if p.Partition[r] == oc && p.Order[r] == 0 {
			return true
		}
	}
	return false
}

// readElsewhere reports whether code op c of f runs may read a cell of the objects left by a route c does not hand it
// (elsewhere). A package variable's cell is left out: every read of it, at any depth, is a read row of its declaration.
func (r *run) readElsewhere(f *fnInfo, c uint32, left []uint32) bool {
	return slices.ContainsFunc(left, func(m uint32) bool { return !r.gr.globalRooted(f, m) && r.elsewhere(f, m, c) })
}

// elsewhere reports whether other code may reach object m of f by a route of its own when op c runs: m came from outside,
// or f handed it to code that keeps it (keptBefore). An object made here and only handed to callees that do not keep it (the callee escape summary),
// or a local's storage only library code keeping nothing of it is handed (keptHere), is reached by a later op's code only
// through what that op hands it.
func (r *run) elsewhere(f *fnInfo, m, c uint32) bool {
	r.forwardTables() // keptHere's
	owner := r.gr.callableOf(f)
	out, _ := r.objFn(owner).ix.ObjOutside(m)
	return out && !r.keptHere(f, owner, m) && (cellbind.Foreign(f.x, m) || r.keptBefore(f, m, c))
}

// handed reports whether an operand of op c of f may be an object of left, or hold cell.
func (r *run) handed(f *fnInfo, c uint32, cell cellbind.Cell, left []uint32) bool {
	o, or := r.objFn(r.gr.callableOf(f)), &f.x.Origins
	lo, hi := cellbind.OriginRows(f.x, c)
	for k := lo; k < hi; k++ {
		if or.Operand[k] == model.OperandSelf {
			continue
		}
		bs, open := o.ix.Relate(or.Set[k], cell)
		if open || holdsBelow(bs) || len(bs) > 0 && o.ix.MeetAny(left, or.Set[k]) != cellbind.MeetNone {
			return true
		}
	}
	return false
}

// namesClass reports whether operand v of b is a class of the program, named where its value is wanted: the class, no object made of it
// nor anything that was given.
func namesClass(b *model.Body, v model.Operand) bool {
	if v == model.NoOperand || int(v) >= len(b.Ops.Kind) || b.Ops.Kind[v] != model.OpOpaqueValue {
		return false
	}
	q := b.Ops.A[v]
	if int(q) >= len(b.Opaques.Sym) {
		return false
	}
	s := b.Opaques.Sym[q]
	return s != model.NoSym && int(s) < len(b.Syms.Kind) && b.Syms.Kind[s] == model.SymType
}

// calleesEntered adds the pushes from memory node n, for the written cell id carries, into the callees of each call
// whose state before it n is: a call whose set lists n, or, n on the other-code chain, the call of each node whose
// Prev row is n. A callee whose read-below set lacks the cell's key is not entered (enterCallee): back are then the
// steps to what it hands back after the call. An op that is no call and may run code reading the cell is a break
// (runsUnfollowed). brk takes the break of each operand whose binding or object is undecided.
func (r *run) calleesEntered(n, id uint32, add, back func(to, site, cell uint32), brk func(ResBreak)) {
	gr := r.gr
	wc, left, ok := r.written(id, n)
	if !ok || len(left) == 0 {
		return
	}
	f := gr.fns[wc.owner]
	o := r.objFn(wc.owner)
	cell := cellbind.Cell{Var: wc.v, Set: wc.set}
	for _, c := range r.opsAfter(f, n) {
		site := f.value(c)
		if k := f.b.Ops.Kind[c]; k != model.OpCall && k != model.OpOpaqueCall && !f.b.Ops.IteratesFunction(int(c)) {
			if why := gr.runsUnfollowed(f, c, wc.v); why != model.ReasonInvalid && (r.handed(f, c, cell, left) || r.readElsewhere(f, c, left)) {
				r.forwardBreak(n, id, why, detailRunsCode)
			}
			continue
		}
		type bound struct {
			slot int
			bs   []cellbind.Binding
			is   bool // stored rows prove that the operand holds the cell (handsCell): else it only may, a break
		}
		var holds []bound
		binds := func(set model.SetID) (bs []cellbind.Binding, is bool) {
			bs, open := o.ix.Relate(set, cell)
			if open {
				brk(openBreak(o.ix.RelateOpen(set, cell), n, site))
				return append(bs, cellbind.Binding{Kind: cellbind.BindSame}), false // an undecided operand may be the cell's object
			}
			if holdsBelow(bs) {
				return bs, true
			}
			meet := o.ix.MeetAny(left, set)
			if !aliasStep(meet, o.ix.OpenReason(set), n, site, brk) {
				return nil, false // the operand names only objects a write since replaced, or none it is proven to be
			}
			return bs, meet == cellbind.MeetProven && handsCell(f.x, bs, set)
		}
		relate := func(s int, set model.SetID) {
			if v, ok := f.b.CallOperand(model.OpIx(c), uint32(s)); ok && namesClass(f.b, v) {
				return // what a class holds are variables of their own, each read by its name
			}
			if bs, is := binds(set); len(bs) > 0 {
				holds = append(holds, bound{s, bs, is})
			}
		}
		or := &f.x.Origins
		for k := sort.Search(len(or.Op), func(i int) bool { return uint32(or.Op[i]) >= c }); k < len(or.Op) && uint32(or.Op[k]) == c; k++ {
			if s := int(or.Operand[k]); s >= cellbind.SlotB && s != 2 { // the callee operand, operand C: no parameter
				relate(s, or.Set[k])
			}
		}
		if _, own := cellbind.OriginSet(f.x, c, cellbind.SlotB); !own {
			// a call through a method value made here: the receivers the values bound, whichever callee each calls
			// (bindCallees binds each callee's receiver parameter from them)
			all := true
			gr.bindCallees(site, func(to callee) {
				all = (to.back != noSlot || gr.methodValueReceivers(f, c, gr.callableOf(to.f), func(set model.SetID) { relate(cellbind.SlotB, set) })) && all
			})
			if !all {
				holds = append(holds, bound{cellbind.SlotB, []cellbind.Binding{{Kind: cellbind.BindSame}}, false})
			}
		}
		caps := o.ix.Captures(c, cell)
		if len(holds) == 0 && len(caps) == 0 {
			r.givenToLibrary(f, c, wc.v, left, r.holding(f, c, left), nil, given{n, id})
			if gr.yieldCalls[site] {
				continue // the loop body runs here, reading the cell in the ranging function: callersAfter's pop
			}
			if why := r.unboundRead(f, site, left, wc); why != model.ReasonInvalid {
				r.forwardBreak(n, id, why, detailUnbound)
			}
			continue
		}
		if why, gap := gapReason(f.x, c); gap || f.b.Ops.Kind[c] == model.OpOpaqueCall {
			if !gap {
				why = model.ReasonOutsideCode
			}
			r.forwardBreak(n, id, why, detailNoFacts)
			continue
		}
		returned := false // a callee the cell is carried into can hand it back to this call
		gr.bindCallees(site, func(to callee) {
			g := to.f
			for _, h := range holds {
				if pm, ok := to.param(h.slot); ok {
					r.libCalleeKept(n, id, wc, g, pm)
					for _, bn := range h.bs {
						returned = r.enterCallee(f, c, n, id, g, pm, wc, bn, add, back) || returned
					}
				}
			}
			for _, cp := range caps {
				if !gr.closureOf(f, cp.Create, g) {
					continue
				}
				if cp.Open != model.ReasonInvalid {
					brk(openBreak(cp.Open, n, site))
				}
				if pm, ok := gr.captureObject(f, g, cp); ok {
					r.libCalleeKept(n, id, wc, g, pm)
					returned = r.enterCallee(f, c, n, id, g, pm, wc, cp.Bind, add, back) || returned
				}
			}
		})
		// a library call invoking a repository callable with what an operand holds (libraryPasses, the backward
		// follow's libraryCaller read forward): the callable's parameter receives the operand's objects, or those the
		// call's load of a part of it gives, as an argument's
		followed := map[uint32]bool{} // the operands a function the call invokes is entered with
		gr.libraryPasses(f, site, func(*fnInfo) {}, func(lp libraryPass) {
			if lp.why != model.ReasonInvalid || lp.external {
				return
			}
			set := lp.set
			if !lp.held {
				s, ok := cellbind.OriginSet(f.x, c, lp.slot)
				if !ok {
					return
				}
				set = s
			}
			pm, ok := cellbind.ParamObject(lp.g.x, lp.param)
			if !ok {
				return
			}
			bs, _ := binds(set)
			for _, bn := range bs {
				followed[lp.slot] = true
				r.libCalleeKept(n, id, wc, lp.g, pm)
				returned = r.enterCallee(f, c, n, id, lp.g, pm, wc, bn, add, back) || returned
			}
		})
		if len(holds) > 0 {
			slots := make([]holdingSlot, 0, len(holds))
			for _, h := range holds {
				if h.is { // an operand that only may hold the cell has its break (binds): no place the value is said to go
					slots = append(slots, holdingSlot{op: c, slot: uint32(h.slot)})
				}
			}
			r.givenToLibrary(f, c, wc.v, left, slots, followed, given{n, id})
		}
		if oc := cellbind.OtherCodeVar(f.x); returned && oc != model.NoIndex {
			if _, ok := f.mem[memKey{model.MemDef, c, oc}]; ok {
				continue
			}
		}
		if returned {
			// what a callee hands back lands on the other-code node after the call (callersAfter, a push's own site)
			r.forwardBreak(n, id, model.ReasonNotBuilt, "the written cell is left to a caller with no other-code node at the call")
		}
	}
}

// detailUnbound is the detail of a written cell's break at a call none of whose operands holds the cell, which may
// read it all the same: other code may reach the cell's objects (they came from outside, or were handed on: an
// address kept in what the call is handed, a package variable), and a read of its key runs below the call.
const detailUnbound = "a call may read the cell by a route its operands do not reach"

// unboundRead is why a call at site, none of whose operands or captures holds the written cell wc of objects left,
// may still read it (the forward mirror of the backward follow's call decision, belowcall.go): some object of the
// cell is one other code may reach (foreign or exposed: cellbind.Index.ObjOutside; never a package variable's, whose
// every read is a read row of its declaration the follow takes) and what runs below the call is
// not known (its reason), or reads the cell's key over any call below it, bound or not (ReadAny, ReasonNoPointsTo: no
// stored fact binds the reading object to the cell's); ReasonInvalid when no object can be reached that way, or
// nothing below reads the key.
func (r *run) unboundRead(f *fnInfo, site uint32, left []uint32, wc cellKey) model.Reason {
	gr := r.gr
	if wc.lib != 0 {
		return model.ReasonInvalid // a library row's cell: a library call reads it through an operand its rule names
	}
	if !r.readElsewhere(f, gr.Local(site), left) {
		return model.ReasonInvalid // objects other code never reaches: only a call handed them reads them
	}
	if wc.refs {
		// objects made here, each reached again through its allocation's value (MemberInside): every reference to
		// them is followed wherever it goes, and the code that reads them through one is reached there (open where a
		// reference goes to code not known)
		return model.ReasonInvalid
	}
	if why := gr.belowAt(site); why != model.ReasonInvalid {
		return why
	}
	if gr.anyTarget(site, func(t uint32) bool { holds, known := gr.readAnyBelow(t, wc.v); return !known || holds }) {
		return model.ReasonNoPointsTo
	}
	return model.ReasonInvalid
}

// keptHere reports whether object m of callable owner (f) is a local's storage that, though exposed, is exposed only
// by its address handed to library code under a complete rule that keeps nothing of it and moves what it holds only
// where the follow goes (keptByLibrary: a C++ object's constructor and members run on it): no code but what the call's
// operands reach reads it (objectsKept with no callee the follow enters, whose escape a written cell's follow alone
// checks). Decided once per question per (owner, object).
func (r *run) keptHere(f *fnInfo, owner, m uint32) bool {
	if f.x.Objects.Kind[m] != model.ObjStorage {
		return false
	}
	k := [2]uint32{owner, m}
	kept, ok := r.fw.held[k]
	if !ok {
		gr := r.gr
		kept = objectsKept(f.b, f.x, []uint32{m}, model.NoIndex, heldLayer{
			heldValue: func(op uint32) bool { return gr.Flags[f.value(op)]&FlagHeldInPlace != 0 },
			library:   func(c uint32) bool { return gr.libraryOnly(f, c) },
		}) == heldYes
		r.fw.held[k] = kept
	}
	return kept
}

// heldCell reports whether fact f carries, on a node of its own function, a written cell (no library row's) whose
// every object left is one only the follow's own steps read: other code never reaches it (not foreign or exposed,
// or a local's storage exposed only to library code keeping nothing of it, keptHere), and the function hands it to no
// caller (no parameter's object, no object a return may hold). A call handed it is entered by the follow
// (calleesEntered), a read of it here is a read step, and no caller sees it after the exit (callersAfter): a write
// no read of this function sees is then read nowhere else either.
func (r *run) heldCell(f fact) bool {
	if r.gr.isHeldCell(f.read) {
		return true // where it goes is decided by its own steps (memheld.go)
	}
	wc, left, ok := r.written(f.read, f.node)
	if !ok || wc.spent || wc.away || wc.lib != 0 || len(left) == 0 {
		return false
	}
	r.forwardTables()
	g := r.gr.fns[wc.owner]
	x := g.x
	if mk := g.keys[f.node-g.off[2]]; mk.kind == model.MemDef && slices.ContainsFunc(left, func(m uint32) bool { return r.gr.globalRooted(g, m) }) {
		if w, ok := r.stateWriteAt(g, f.node); ok {
			return w.why == model.ReasonInvalid
		}
		return (wc.v.Kind == model.PartitionField || besideMember(wc.v)) && r.readsKnown(g, left) // a member of a package variable's object: read elsewhere at the stop
	}
	o := r.objFn(wc.owner)
	for _, m := range left {
		if x.Objects.Kind[m] == model.ObjParam || r.gr.globalRooted(g, m) {
			return false
		}
		if out, _ := o.ix.ObjOutside(m); out && !r.keptHere(g, wc.owner, m) {
			return false
		}
		for _, s := range x.Returns.Set {
			if x.Sets.Reason[s] != model.ReasonInvalid || o.ix.MeetAny([]uint32{m}, s) != cellbind.MeetNone {
				return false
			}
		}
	}
	return true
}

// keptBefore reports whether object m, made by f, may be reached by other code when op c runs, whatever c hands it: an op
// that may have run by then handed m on to code that keeps it (keptOps).
func (r *run) keptBefore(f *fnInfo, m, c uint32) bool {
	ops := r.keptAt(f, m)
	if ops.any || len(ops.at) == 0 {
		return ops.any
	}
	blk, ok := blockOf(f.b, c)
	if !ok {
		return true
	}
	at := [2]uint32{r.gr.callableOf(f), uint32(blk)}
	before, ok := r.fw.before[at]
	if !ok {
		before = blocksBefore(f.b, blk)
		r.fw.before[at] = before
		r.fw.made += sliceHeld(before)
	}
	return slices.ContainsFunc(ops.at, func(op uint32) bool {
		from, ok := blockOf(f.b, op)
		return !ok || before[from] || from == blk && op < c
	})
}

// everKept reports whether some op of f hands object m, which f makes, on to code that may keep it.
func (r *run) everKept(f *fnInfo, m uint32) bool {
	ops := r.keptAt(f, m)
	return ops.any || len(ops.at) > 0
}

// keptAt is keptOps, decided once per question per object.
func (r *run) keptAt(f *fnInfo, m uint32) keeping {
	r.forwardTables()
	k := [2]uint32{r.gr.callableOf(f), m}
	ops, ok := r.fw.keptBy[k]
	if !ok {
		ops = r.gr.keptOps(f, m)
		r.fw.keptBy[k] = ops
		r.fw.made += sliceHeld(ops.at)
	}
	return ops
}

// keeping is where other code comes to keep an object: at the ops at; any: at any op (no summary says).
type keeping struct {
	at  []uint32
	any bool
}

// keptOps are the ops of f that hand object m, which f makes, on to code that may keep it: a row of f hands it, or an
// object related to it, on where the summary does not follow (stored, captured, sent, handed to code with no facts, to a
// library, through a dispatch or to a spawn: objectsKept, the escape summary's identity rule), or a callee it is handed to
// keeps the parameter object it is bound to (the stored callee escape summary, BelowRecord.Kept). Without a below record
// any op may.
func (gr *Graph) keptOps(f *fnInfo, m uint32) keeping {
	rec := gr.below.rec
	if rec == nil {
		return keeping{any: true}
	}
	var out keeping
	cl := gr.heldLayerOf(f)
	cl.identity, cl.ownReturn = true, true
	cl.leaves = func(op uint32) { out.at = append(out.at, op) }
	objectsKept(f.b, f.x, []uint32{m}, model.NoIndex, cl)
	// the object's value stored into state (a field, an element, a package variable, a pointer's target, a channel):
	// the identity rule takes the value of an aggregate held in place as a copy, but a language whose aggregates are
	// references (a Python list) hands the object itself on there, so a store of it keeps it
	og := &f.x.Origins
	related := relatedObjects(f.x, []uint32{m})
	for r := range og.Op {
		c := uint32(og.Op[r])
		k := f.b.Ops.Kind[c]
		base := og.Operand[r] == 0
		// an op that is no call and may run code of its base's own (an accessor) hands the base to it
		runs := base && k != model.OpCall && k != model.OpOpaqueCall && gr.otherCodeOp(f, c)
		if og.Operand[r] == model.OperandSelf || !runs && (base || !storeOps[k]) {
			continue
		}
		if slices.ContainsFunc(cellbind.Members(f.x, og.Set[r]), func(o uint32) bool { return related[o] }) {
			out.at = append(out.at, c)
		}
	}
	gr.handedTo(f, m, cl, func(op, c, pm uint32) {
		if int(c) >= len(rec.Kept) {
			out.at = append(out.at, op)
			return
		}
		sp := rec.Kept[c]
		if _, kept := slices.BinarySearch(rec.KeptObj[sp.Off:sp.Off+sp.N], pm); kept {
			out.at = append(out.at, op)
		}
	})
	slices.Sort(out.at)
	out.at = slices.Compact(out.at)
	return out
}

// predecessors are, per block of b, the blocks its control edges, and the raises of protected blocks into their handlers
// and cleanups, lead to it from.
func predecessors(b *model.Body) [][]int {
	n := len(b.Blocks.Exit)
	pred := make([][]int, n)
	for v := range n {
		sp := b.Blocks.Succs[v]
		for _, t := range b.Succs.To[sp.Off : sp.Off+sp.N] {
			pred[t] = append(pred[t], v)
		}
		if v >= len(b.Blocks.Try) {
			continue
		}
		for t := b.Blocks.Try[v]; t != model.NoRegion; t = b.Regions.Parent[t] {
			for _, h := range [2]model.BlockIx{b.Regions.Handler[t], b.Regions.Finally[t]} {
				if h != model.NoBlock {
					pred[h] = append(pred[h], v)
				}
			}
		}
	}
	return pred
}

// blocksBefore are the blocks of b that may have run when block blk does, blk itself only by a cycle: those its control
// edges, and the raises of protected blocks into their handlers and cleanups, lead to it from. A block nothing leads to
// but the entry (one a recovered panic resumes in) may follow any.
func blocksBefore(b *model.Body, blk int) []bool {
	pred := predecessors(b)
	n := len(pred)
	before := make([]bool, n)
	for stack := []int{blk}; len(stack) > 0; {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if v != 0 && len(pred[v]) == 0 {
			for u := range before {
				before[u] = true
			}
			return before
		}
		for _, p := range pred[v] {
			if !before[p] {
				before[p] = true
				stack = append(stack, p)
			}
		}
	}
	return before
}

// storeOps are the ops storing a value into state (their operands but the base: keptOps).
var storeOps = map[model.OpKind]bool{model.OpFieldWrite: true, model.OpElemWrite: true, model.OpGlobalWrite: true,
	model.OpStore: true, model.OpChanSend: true}

// libCalleeKept breaks the follow of library-written cell wc (carried id, at node n) where it enters callee g at
// object pm and g may hand pm on where the follow does not go (calleeKept): what the library wrote may then be read
// where no step reaches. Decided once per question per (callee, object).
func (r *run) libCalleeKept(n, id uint32, wc cellKey, g *fnInfo, pm uint32) {
	if wc.lib == 0 {
		return
	}
	k := [2]uint32{r.gr.callableOf(g), pm}
	why, ok := r.fw.kept[k]
	if !ok {
		why = r.gr.calleeKept(g, pm)
		r.fw.kept[k] = why
	}
	if why != heldYes {
		r.forwardBreak(n, id, model.ReasonNoPointsTo, detailHandedOn)
	}
}

// detailHandedOn is the detail of a library-written cell's break at a callee that hands the written object on.
const detailHandedOn = "the written object is handed on in a callee (stored, returned, passed to a call the follow does not enter, or read where no base is known): its reads there are not followed"

// allAllocs reports whether objs, at least one, are all allocations made here.
func allAllocs(x *model.AcrossFacts, objs []uint32) bool {
	for _, m := range objs {
		if x.Objects.Kind[m] != model.ObjAlloc {
			return false
		}
	}
	return len(objs) > 0
}

// handsCell reports whether an operand of objects set, bound by bs, hands on the cell: it is the cell's object, or an
// address inside it. What was read out of the cell is stored inside it too (ObjRead), and is the value and no holder of
// it: the read is a step of its own.
func handsCell(x *model.AcrossFacts, bs []cellbind.Binding, set model.SetID) bool {
	return slices.ContainsFunc(bs, func(b cellbind.Binding) bool { return b.Kind == cellbind.BindSame }) ||
		slices.ContainsFunc(cellbind.Members(x, set), func(o uint32) bool { return x.Objects.Kind[o] != model.ObjRead })
}

// holdsBelow reports whether a binding holds the cell's object inside the operand's own objects (BindAbove).
func holdsBelow(bs []cellbind.Binding) bool {
	for _, b := range bs {
		if b.Kind == cellbind.BindAbove {
			return true
		}
	}
	return false
}

// entryCells adds the pushes into callee g entered at object pm bound to the caller's written cell wc the way bn
// says: the callee's objects of the cell (BindSame: pm; BindExact: what pm points at, under the variable of its whole
// writes; BindAbove: the objects inside pm by the binding's walks), each carried from g's entry nodes of the cell's
// variables and from its other-code entry. BindBelow (an operand pointing inside the cell) enters no cell of g's own.
func (r *run) entryCells(g *fnInfo, pm uint32, wc cellKey, bn cellbind.Binding, site uint32, add func(to, site, cell uint32)) {
	y := g.x
	v := wc.v
	objs := []uint32{pm}
	path := forget(wc.path) // the member path is the same objects': another binding names a cell inside or around them
	switch bn.Kind {
	case cellbind.BindSame:
		path = wc.path
	case cellbind.BindExact:
		if v = cellbind.DerefVar(g.b, y, pm); v == (cellbind.Var{}) {
			return
		}
	case cellbind.BindAbove:
		objs = cellbind.InteriorsBelow(y, pm, bn.Above)
		if steps, one := bn.Above.Steps(); one && len(steps) > 0 {
			path = wc.path // the one way down from pm leads to the caller's own object
		}
		if !r.entryAround(g, pm, wc, bn, site, add) && len(objs) == 0 && r.copiesWhole(g, pm) {
			r.lostInside = true // the caller names it (enterCallee)
		}
	case cellbind.BindBelow:
		return
	}
	oc := cellbind.OtherCodeVar(y)
	meets := func(q uint32) bool { return varMeets(cellbind.VarOf(y, q), v) }
	if wc.lib != 0 {
		// a library row's cell is no one variable: what the row writes may be any part of the objects but a declared
		// cell another of the call's rows writes (writesOtherCell), so it is carried on each of the callee's
		// variables, as a read hopping onto the caller's other-code chain takes it (otherCodeReads)
		meets = func(q uint32) bool {
			if noCell(wc.lib) {
				return true
			}
			row, lx := int(wc.lib-1), r.gr.fns[wc.libFn].x
			return !writesOtherCell(lx, uint32(lx.Library.Call[row]), row, cellbind.VarOf(y, q))
		}
	}
	for _, o := range objs {
		set, gone, ok := r.oneObject(g, o)
		if !ok {
			continue // no op of g's names it
		}
		var to []uint32
		for q := range y.Partitions.Kind {
			if own := y.Partitions.Owner[q]; uint32(q) != oc && meets(uint32(q)) && (own == model.NoIndex || own == o) {
				if at, ok := g.mem[memKey{model.MemEntry, cellbind.EntryNode.Ref, uint32(q)}]; ok {
					to = append(to, g.off[2]+at)
				}
			}
		}
		if at, ok := g.mem[memKey{model.MemEntry, cellbind.EntryNode.Ref, oc}]; ok && oc != model.NoIndex {
			to = append(to, g.off[2]+at)
		}
		if wc.lib == 0 {
			r.entrySiblings(g, o, v, path, func(at uint32, w cellbind.Var, p string) {
				add(g.off[2]+at, site, r.gr.cellOf(cellKey{owner: r.gr.callableOf(g), set: set, gone: gone, v: w, role: cellWritten, away: true, held: wc.held, path: p, refs: wc.refs}))
			})
		}
		for _, m := range to {
			add(m, site, r.gr.cellOf(cellKey{owner: r.gr.Owner[m], set: set, gone: gone, v: v, role: cellWritten, away: true, held: wc.held, lib: wc.lib, libFn: wc.libFn, path: path, refs: wc.refs}))
		}
	}
}

// entryAround adds the pushes of written cell wc, of an object inside the one callee g is handed as pm, where g reads the
// outer object as a whole or a struct of it that holds the cell: the cell is told from pm then, its path the members down
// to its object and on (abovePath). g may name no object inside pm for the cell to be carried on. It reports false where
// the members on the way are not known.
func (r *run) entryAround(g *fnInfo, pm uint32, wc cellKey, bn cellbind.Binding, site uint32, add func(to, site, cell uint32)) (told bool) {
	if wc.lib != 0 {
		return false
	}
	steps, one := bn.Above.Steps()
	if !one || len(steps) == 0 {
		return false
	}
	path, ok := r.gr.abovePath(r.gr.fns[wc.owner], wc.set, steps, wc.path)
	if !ok {
		return false
	}
	if wc.v.Flavor != model.FlavorPart {
		return true // the cells of the parts it is in go on
	}
	if wc.v.Kind == model.PartitionField { // a field's variable holds what is inside the field: pm's own field alone
		name, named := r.gr.fieldNamed(g, wc.v)
		head, rest, _ := pathHead(path)
		if !named || !headIs(head, name) || rest == "" {
			return true
		}
		path = rest
	}
	set, gone, ok := r.oneObject(g, pm)
	if !ok {
		return false
	}
	r.entrySiblings(g, pm, wc.v, path, func(at uint32, w cellbind.Var, p string) {
		add(g.off[2]+at, site, r.gr.cellOf(cellKey{owner: r.gr.callableOf(g), set: set, gone: gone, v: w, role: cellWritten, away: true, held: wc.held, path: p, refs: wc.refs}))
	})
	return true
}

// copiesWhole reports whether function g reads its object pm as a whole.
func (r *run) copiesWhole(g *fnInfo, pm uint32) bool {
	for i, k := range g.b.Ops.Kind {
		if k != model.OpLoad {
			continue
		}
		if s, ok := cellbind.OriginSet(g.x, uint32(i), 0); ok && g.x.Sets.Reason[s] == model.ReasonInvalid && slices.Contains(cellbind.Members(g.x, s), pm) {
			return true
		}
	}
	return false
}

// detailLostInside is the detail of a written cell's break at a call of a function that copies the object the cell is in.
const detailLostInside = "the value is inside an object the call reads as a whole, in a place no member names: a read of the copy is not followed"

// entrySiblings visits the entry nodes of callee g where reads of object o take a cell of variable v and path p although
// they are of another variable: of a read whose state is the function's entry the index stores the read's own variable
// alone (derive's record), not the others it uses.
//   - A part of a struct was written, and g reads the whole: the cell goes to the entry of the whole's variable, and a
//     read takes it unless g wrote the part before it (partAtEntry).
//   - The whole was written, and g reads the field the path starts at: the cell goes on as that field's, holding the rest
//     of the path. Not where g writes the whole itself: then which of the two a read sees is not decided here.
func (r *run) entrySiblings(g *fnInfo, o uint32, v cellbind.Var, p string, visit func(at uint32, w cellbind.Var, p string)) {
	y := g.x
	if v.Kind != model.PartitionDeref && v.Kind != model.PartitionField {
		return
	}
	entry := func(q int) (uint32, bool) {
		if of := y.Partitions.Owner[q]; of != model.NoIndex && of != o {
			return 0, false
		}
		at, ok := g.mem[memKey{model.MemEntry, cellbind.EntryNode.Ref, uint32(q)}]
		return at, ok
	}
	switch v.Flavor {
	case model.FlavorPart:
		for q := range y.Partitions.Kind {
			if w := cellbind.VarOf(y, uint32(q)); w.Kind == v.Kind && w.Key == v.Key && w.Flavor == model.FlavorWhole {
				if at, ok := entry(q); ok {
					visit(at, v, p)
				}
			}
		}
	case model.FlavorWhole:
		head, rest, ok := pathHead(p)
		if !ok || p == pathUnknown {
			return
		}
		for mk := range g.mem {
			if mk.kind == model.MemDef && cellbind.VarOf(y, mk.part) == v {
				return
			}
		}
		if rest == "" {
			rest = pathUnknown
		}
		for q := range y.Partitions.Kind {
			w := cellbind.VarOf(y, uint32(q))
			if w.Kind != model.PartitionField || w.Key == v.Key {
				continue
			}
			at, ok := entry(q)
			if !ok {
				continue
			}
			if name, named := r.gr.fieldNamed(g, w); named && headIs(head, name) {
				visit(at, w, rest)
			}
		}
	case model.FlavorInvalid, model.FlavorCell:
	}
}

// varMeets reports whether a read of variable identity read reads what a write of the written cell's identity
// cell writes: one key, and flavours that meet (flavorMeets: each function splits a key's variable by its own
// accesses).
func varMeets(read, cell cellbind.Var) bool {
	return read.Kind == cell.Kind && read.Key == cell.Key && flavorMeets(read.Flavor, cell.Flavor)
}

// callersAfter adds the pops from callee node n, for the written cell id carries, at the callee's state at a normal
// exit (n is its variable's node there) or, in an iterator, at a yield call (atYield: the loop body runs there), to
// each caller's other-code node of the call: the caller's objects the carried ones are there (a parameter's object:
// the argument's set at the call; a returned object: the call's result).
func (r *run) callersAfter(n, id uint32, add func(to, site, cell uint32)) {
	gr := r.gr
	out := r.leavingAt(n, id)
	if len(out) == 0 {
		return // a cell of objects the function makes and does not return: no caller sees it
	}
	wc := out[0].cell
	g := gr.fns[wc.owner]
	indirect, named := r.indirectCallers(wc.owner)
	switch {
	case gr.callerSetOpen(wc.owner):
		// the caller set as the reach run states it: one open only because its value is taken is closed once no
		// trajectory of a value of it breaks (its calls through the values are named: sitesCalling); with the reach
		// record Absent, not known for its reason (reachLost)
		why := model.ReasonOutsideCode
		if lost := gr.reachLost(); lost != model.ReasonInvalid {
			why = lost
		}
		r.exitBreak(n, id, why, "the written cell is left at the exit of a function whose callers are not all known", exitCallers)
	case gr.unbound[wc.owner] && !named:
		r.exitBreak(n, id, model.ReasonNotBuilt, "the written cell is left at the exit of a function a call binds no argument of", exitCallers)
	}
	bound := false
	defer func() {
		if !bound && (gr.callersClosed(g) || !gr.callerSetOpen(wc.owner) && len(gr.creations(wc.owner)) > 0) {
			// a known, closed caller set with no call: no caller is no proof of no reader (as at an entry, memcaller.go).
			// The reach run's is closed too where a library alone invokes a function given to it as a value (a callback
			// given to map): what the library does with what it returns is not followed. A function neither called nor
			// made a value has no such caller
			r.exitBreak(n, id, model.ReasonNotBuilt, "the written cell is left at the exit of a function no known call calls", exitCallers)
		}
	}()
	handBack := func(site uint32) {
		bound = true
		for _, l := range out {
			if why, detail := gr.handBack(g, l.cell, l.objs, l.slots, site, add); why != model.ReasonInvalid {
				r.exitBreak(n, id, why, detail, site+1)
			}
		}
	}
	direct := map[uint32]bool{}
	for _, cs := range r.sitesCalling(wc.owner) {
		if !direct[cs.site] {
			handBack(cs.site)
			direct[cs.site] = true
		}
	}
	for _, site := range indirect {
		if !direct[site] {
			handBack(site)
		}
	}
}

// leavingAt are the cells the callers of memory node n's function have of the cell id carries there: the written cell
// itself at a normal exit, of the objects returned or given; and it, or a held cell, by the objects that hold its own.
func (r *run) leavingAt(n, id uint32) (out []leaving) {
	if c, os, ok := r.heldAt(id, n); ok {
		g := r.gr.fns[c.owner]
		slots, given := map[uint32]bool{}, false
		entry := g.keys[n-g.off[2]].kind == model.MemEntry // the callers have what they gave
		for _, o := range os {
			maps.Copy(slots, r.returnedIn(g, o))
			given = given || !entry && g.x.Objects.Kind[o] == model.ObjParam
		}
		if len(slots) > 0 || given {
			out = append(out, leaving{c, os, slots})
		}
		return append(out, r.heldOn(g, n, id, c, os)...)
	}
	wc, left, ok := r.written(id, n)
	if !ok || len(left) == 0 {
		return nil
	}
	g := r.gr.fns[wc.owner]
	mk := g.keys[n-g.off[2]]
	if mk.kind == model.MemEntry {
		return nil // nothing of the callee's own wrote the cell: its callers' chains hold it
	}
	exit, slots := r.exitSlots(g, mk.part, cellbind.Node{Kind: mk.kind, Ref: mk.ref}, left)
	handed := len(slots) > 0
	for _, o := range left {
		handed = handed || g.x.Objects.Kind[o] == model.ObjParam
	}
	// an iterator's state at a yield call is what the loop body reads: the ranging caller's state after its range op
	// (the call of the iterator), as at an exit
	if (exit || r.atYield(g, n)) && handed {
		out = append(out, leaving{wc, left, slots})
	}
	// the variable one object's own, no exit lists it for an object not returned itself: then the last state of it in its block
	if exit || g.x.Partitions.Owner[mk.part] != model.NoIndex && !r.writtenAgain(g, n, model.NoIndex) {
		out = append(out, r.heldOn(g, n, id, wc, left)...)
	}
	return out
}

// indirectCallers are the indirect calls callable c's values reach as the callee (callersOf: the reach run's stored
// answer), a closure handed on and called elsewhere (a Go option: f(&o) over the options given), and whether they are
// every call that binds c no stored row: each of its values' trajectories closed, and none read as a method
// expression, whose calls pass the receiver as the first argument (none is returned then: the call's operands are
// not the parameters of the same positions).
func (r *run) indirectCallers(c uint32) (sites []uint32, all bool) {
	gr := r.gr
	for _, mv := range gr.creations(c) {
		if gr.Op[mv] != model.OpFuncRef {
			continue
		}
		if form := model.FuncRefForm(gr.fns[gr.Owner[mv]].b.Ops.Sub[gr.Local(mv)]); form == model.FuncRefMethodExpr || form == model.FuncRefUnbound {
			return nil, false
		}
	}
	return r.callersOf(c)
}
