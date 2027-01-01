package memgraph

import (
	"errors"
	"fmt"
	"slices"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The object predicate (docs: the memory-cells design, "the same object?" check): a question following a cell
// read's memory chain back carries the read on the chain's memory nodes, and tests each write it meets against the
// read's stored origins, as the follow takes the write's edges. The chain is a variable several objects share
// (Partitions.Owner NoIndex), never the other-code variable, one of the read's (cellRead.carries); the read's base
// set is closed. At write w of variable p, for a read of base set R:
//   - w is in the answer (its "memory written" edge is taken) when it replaces the read's cell (cellbind.Replaces:
//     Strong, through exactly R), its base set is not stored, or its set may name R's object (cellbind.Index.MayName);
//   - the follow goes on past w (its "memory before" edge) unless w replaces the read's cell.
//
// On any other memory node, and on a fact carrying no read, the stored chain decides: every write is in the answer
// and the follow stops at a Strong write (its Prev row's flag). Nothing is computed before a question asks: the
// read's set and the function's set index are made when a follow first meets the function, per question.

// ObjectCheck is how a memory rule's edge from a write's memory node is tested against the carried read.
type ObjectCheck uint8

// Object checks.
const (
	ObjectNone   ObjectCheck = iota // no test
	ObjectSource                    // "memory written": the write may set the read's cell
	ObjectPast                      // "memory before": the follow goes on past the write
	ObjectMeets                     // forward "memory read": the read may read the carried write's objects (memforward.go)
	ObjectNarrow                    // forward "memory before": the next node, less the objects it replaces (memforward.go)
	ObjectShared                    // forward "written to the declaration": a write whose objects other code may name (privateWrite)
)

// objectCheckOf is the check a rule's "object" names; it applies only to the family and adjacency the check reads.
func objectCheckOf(name string, fam graphaccess.Family, adj Adjacency) (ObjectCheck, error) {
	if c, ok, err := forwardCheckOf(name, fam, adj); ok {
		return c, err
	}
	switch name {
	case "":
		return ObjectNone, nil
	case "source": // a write's value: its stored source, the result or the raise of a function a library call invokes, or
		// what calls of a setter a library call makes pass (payload rows into the call's write)
		if fam != FamMemValue && fam != FamInvokeResult && fam != FamRaised && fam != FamPayload || adj != In {
			return 0, fmt.Errorf("object %q applies to mem-value, invoke-result, raised or payload read in", name)
		}
		return ObjectSource, nil
	case "past":
		if fam != graphaccess.FamPrev || adj != Out {
			return 0, fmt.Errorf("object %q applies to prev read out", name)
		}
		return ObjectPast, nil
	case "shared":
		if fam != graphaccess.FamLink || adj != Out {
			return 0, fmt.Errorf("object %q applies to link read out", name)
		}
		return ObjectShared, nil
	}
	return 0, fmt.Errorf("object %q is not source, past, meets, narrow or shared", name)
}

// privateWrite reports whether value node n is a field write whose base set is closed and holds only objects of its
// function that are never exposed (ObjPrivate): no other code reads or writes their cells, so every read of what it
// writes is a read on the function's own chains, which the memory follow takes. Its field declaration's readers by
// any object (decl-read, the cell break) are no readers of it.
func (gr *Graph) privateWrite(n uint32) bool {
	f, i, ok := gr.opOf(n)
	if !ok || f.b.Ops.Kind[i] != model.OpFieldWrite {
		return false
	}
	x := f.x
	ws, ok := cellbind.WriteSet(f.b, x, i)
	if !ok || x.Sets.Reason[ws] != model.ReasonInvalid {
		return false
	}
	ms := cellbind.Members(x, ws)
	for _, m := range ms {
		if x.Objects.Flags[m]&model.ObjPrivate == 0 {
			return false
		}
	}
	return len(ms) > 0
}

// errObject is the error of object check name on a rule of another family or adjacency.
func errObject(name, applies string) error {
	return fmt.Errorf("object %q applies to %s", name, applies)
}

// A cell is what a follow on a memory chain is about: the objects of one origin set of one function, under one
// variable identity (cellbind.Var: the key and flavour every function names the same way). A fact carries it as an
// id (cellBit set) of the graph's cell table. A cell is made in one of three roles: a cell read's own, when the read
// steps onto its own chains; a callee's, entered from a call (memcall.go: the callee's state at its exit, whose entry
// is the caller's own chain's and is no answer of the callee's); a caller's, at a call the follow reached from the
// callee's entry (memcaller.go: the caller's state of the objects it hands over, ended on its other-code chain where
// the cell was last replaced). A cell read's own node does not name its cell: a library load reading two operands
// (bytes.Equal's a and b) is one node reading two cells of one variable.
const cellBit = uint32(1) << 31

// cellRole is how a cell was made.
type cellRole uint8

// Cell roles.
const (
	cellOwn     cellRole = iota // a cell read's own
	cellEntered                 // a callee's, entered from a call
	cellCaller                  // a caller's at a call, reached from the callee's entry
	cellWritten                 // a write's, carried forward from its memory node (memforward.go)
	// cellMember is no cell of memory: a forward fact on a value node carrying the member path its value holds the
	// followed value at (memmember.go); only its path is set
	cellMember
	// cellVariable is a written cell at the package variable its object is reached through (memglobal_held.go): owner is
	// the variable's declaration, way the steps to the object; it names no function's set
	cellVariable
	// cellHeld is a written cell at the call whose result or argument holds its object (memheld.go): set is the holding
	// object's, way the members from it to the written one
	cellHeld
)

// cellKey is one cell of the table.
type cellKey struct {
	owner uint32 // the callable (call-layer node)
	set   model.SetID
	v     cellbind.Var
	role  cellRole
	// the cell read whose follow made the cell: the declaration keys of the cell are its (keyNodes); none (0) for a
	// written cell: which write it is is no part of it, so the cells of many writes are one, followed once
	read uint32
	// a caller's cell on one of its variables' chains: the node its segment starts at, node+1 (0: on the
	// other-code chain); hidden: on the other-code chain before its objects were first handed to other code
	at     uint32
	hidden bool // a held cell: every caller of the function has it (memheld_alike.go)
	// left: a callee's cell over the objects it returns: before their creation in it they had no state, so its entry is
	// what the creation left in them (memunset.go), never a caller's; hidden: handed to no other code by the return
	left bool
	// via, viaSite: a caller's cell bound at the receiver of a call value site that dispatches to the callee whose
	// cell it climbed from (memcaller.go bindSite): the callee + 1 and the site + 1 (0: none). The objects are the
	// receiver whose type chose that callee, so the site, met again on the cell's chain (a loop's earlier
	// iteration), binds that callee alone (memcall.go callCells). Set only at a site on a cycle of its function's
	// control edges (onCycle): elsewhere the site is never met again, and naming it would make one cell per call
	via, viaSite uint32
	gone         string // a written cell: the objects of set a later write replaced (memforward.go), 4 bytes each, ascending
	// a written cell a library call's memory row writes: the row (AcrossLibrary of libFn) + 1, or libNoCell for a row
	// writing its source's own value into no declared cell (which row it is then decides nothing); v is then none
	lib   uint32
	libFn uint32 // the callable whose library call's row lib is (the cell may be carried into its callees and callers)
	// spent: a written cell on owner's other-code chain past every place any of its objects may be named (memforward.go
	// spentAt), the one such cell of owner, keyed by owner alone: no set, no variable, no library row
	spent bool
	// away: a written cell carried into a callee or out to a caller (memforward_calls.go): no node of its function is
	// the write's own (crossing)
	away bool
	// held: a cell carried away that came in through a package variable (memglobal_held.go): the variable's readers have
	// it from the function that wrote it
	held bool
	// refs: a written element cell whose write's objects are allocations its function made, in a question that follows
	// every reference to them (MemberInside): wherever the cell is carried, code reading it through a reference the follow
	// takes is reached by that reference, so a call handed none of its objects is no route to it (unboundRead)
	refs bool
	// path: a written cell's, or a member fact's, member path (memmember.go): the members, outermost first, under
	// which the cell's objects (a member fact's value) hold the followed value; "" when it is the value itself or the
	// path is not known
	path string
	// way: a cell at a package variable: the members and pointer loads from the variable to the object (wayStep); a held
	// cell: the members from the object holding it (holdText)
	way string
}

// libNoCell is a written cell's lib for a library row writing no declared cell.
const libNoCell = ^uint32(0)

// libBodyCell is libNoCell for a row a summary of the library function's body states (bodySummarised): the
// body may leave the value somewhere below the operand.
const libBodyCell = libNoCell - 1

// noCell reports whether a written cell's lib names no row: the library row writes no declared cell.
func noCell(lib uint32) bool { return lib == libNoCell || lib == libBodyCell }

// mayKeep reports whether library-written cell wc, carried id at node n, is one a summary of the library function's body
// states, or may be (bodyMayKeep).
func (r *run) mayKeep(n, id uint32, wc cellKey) bool {
	if wc.lib == 0 || noCell(wc.lib) {
		return wc.lib == libBodyCell
	}
	return r.bodyMayKeep(n, id, wc.libFn, uint32(r.gr.fns[wc.libFn].x.Library.Call[wc.lib-1]))
}

// bodyMayKeep is bodySummarised of op of callable c, for the fact carrying id at node n. Where the generation's library
// summaries are absent, whether a row is a rule's or a summary's is not known: the fact has a break with the stored
// reason, and the row is taken as one that may keep the value, never as a rule's.
func (r *run) bodyMayKeep(n, id, c, op uint32) bool {
	body, err := r.gr.bodySummarised(r.ctx, c, op)
	var absent *absentSummaries
	if errors.As(err, &absent) {
		r.forwardBreak(n, id, absent.why, absent.Error()+": whether a library function keeps the value is not known")
		return true
	}
	if err != nil {
		r.fail(err)
	}
	return body
}

// cellTable interns the cells the held graph's questions carry: an id is stable for the graph's life, and a handle
// names the cell by its key (handleCell).
type cellTable struct {
	// mu is read-locked by the lookups, which concurrent questions make at every carried fact (one exclusive
	// lock was 9% of a sync run's CPU in contention), and locked to add a cell
	mu   sync.RWMutex
	ids  map[cellKey]uint32
	keys []cellKey
}

// cellOf is the id of cell k.
func (gr *Graph) cellOf(k cellKey) uint32 {
	t := &gr.cellTab
	t.mu.RLock()
	id, ok := t.ids[k]
	t.mu.RUnlock()
	if ok {
		return id
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if id, ok := t.ids[k]; ok {
		return id
	}
	if t.ids == nil {
		t.ids = map[cellKey]uint32{}
	}
	id = cellBit | uint32(len(t.keys))
	t.ids[k] = id
	was := cap(t.keys)
	t.keys = append(t.keys, k)
	// the table lives as long as the graph: charged to its holder (life_charge.go), its keys by their capacity
	gr.lifeGrew(cellEntryBytes(len(t.ids), k) + int64(cap(t.keys)-was)*cellKeyBytes)
	return id
}

// cellMade is the id of cell k if a question made it (false: none did).
func (gr *Graph) cellMade(k cellKey) (uint32, bool) {
	t := &gr.cellTab
	t.mu.RLock()
	defer t.mu.RUnlock()
	id, ok := t.ids[k]
	return id, ok
}

// cellAt is the cell of carried id (false: id is no cell).
func (gr *Graph) cellAt(id uint32) (cellKey, bool) {
	if id == noRead || id&cellBit == 0 {
		return cellKey{}, false
	}
	t := &gr.cellTab
	t.mu.RLock()
	defer t.mu.RUnlock()
	i := id &^ cellBit
	if int(i) >= len(t.keys) {
		return cellKey{}, false
	}
	return t.keys[i], true
}

// readOf is the read node carried id names: a cell's read, or the read itself.
func (gr *Graph) readOf(id uint32) uint32 {
	if c, ok := gr.cellAt(id); ok {
		if c.role == cellMember {
			return noRead
		}
		return c.read
	}
	return id
}

// chainEnded reports whether read's other-code chain ends at node n (exclusive): its own variable was replaced there.
func (r *run) chainEnded(read, n uint32) bool {
	gr := r.gr
	if c, ok := gr.cellAt(read); ok && c.role == cellOwn {
		read = c.read
	}
	if read == noRead || read&cellBit != 0 || !gr.otherCode(n) || gr.Owner[read] != gr.Owner[n] || !gr.Fn(gr.Owner[n]) ||
		gr.fns[gr.Owner[n]].absent {
		return false
	}
	s, ok := r.objFn(gr.Owner[n]).stop[read]
	return ok && s == n
}

// readCell is one cell a cell read reads on one of its variables.
type readCell struct {
	part uint32 // the variable (Partitions row)
	set  model.SetID
}

// objFn is what the object predicate reads of one function: its sets' index, and per cell read node the cells it
// reads on the variables the predicate decides, its own variables' identities, and where its other-code chain ends.
type objFn struct {
	ix    *cellbind.Index
	reads map[uint32][]readCell
	own   map[uint32][]cellbind.Var // per cell read node the identities of its own variables (a library call's loads: one each)
	// stop is, per cell read node, the other-code node at its own variable's last replacing write (exclusive): where
	// the read's other-code chain ends (spec 8 §1.2); a read without one runs to the entry
	stop map[uint32]uint32
	// untyped are, per read node whose row is Open for the type of the value it reads through alone (the result of a
	// function that states no return type), the cells the row still names: its objects are known
	untyped map[uint32][]untypedRead
}

// untypedRead is a cell read through a value of no known type, and whether a write in the function may have written
// it before the read.
type untypedRead struct {
	readCell
	written bool
}

// untypedReads are f's reads through values of no known type whose objects are known.
func untypedReads(f *fnInfo) map[uint32][]untypedRead {
	x := f.x
	oc := cellbind.OtherCodeVar(x)
	out := map[uint32][]untypedRead{}
	for rd, op := range x.Reads.Op {
		if x.Reads.Compl[rd] != model.CompletenessOpen || x.Reads.Reason[rd] != model.ReasonMissingType {
			continue
		}
		at, slot := cellbind.ReadBase(f.b, uint32(op))
		set, ok := cellbind.OriginSet(x, at, slot)
		if !ok || x.Sets.Reason[set] != model.ReasonInvalid {
			continue
		}
		sp := x.Reads.Hops[rd]
		for h := sp.Off; h < sp.Off+sp.N; h++ {
			if p := x.Hops.Partition[h]; carried(x, p, oc) {
				n := f.value(uint32(op))
				out[n] = append(out[n], untypedRead{readCell{p, set}, x.Hops.Kind[h] != model.MemEntry})
			}
		}
	}
	return out
}

// addressedGlobals are the objects of f that are a package variable whose object an op of f takes as a value (OpAddrGlobal).
func addressedGlobals(f *fnInfo) map[uint32]bool {
	var out map[uint32]bool
	taken := map[string]bool{}
	for i, k := range f.b.Ops.Kind {
		if k == model.OpAddrGlobal {
			s := model.SymIx(f.b.Ops.A[i])
			taken[symPkg(f.b, s)+"."+nameOfSym(f.b, s)] = true
		}
	}
	for m, k := range f.x.Objects.Kind {
		at := f.x.Objects.Op[m]
		if k != model.ObjGlobal || len(taken) == 0 || int(at) >= len(f.b.Ops.Kind) {
			continue
		}
		s := model.SymIx(f.b.Ops.A[at])
		if taken[symPkg(f.b, s)+"."+nameOfSym(f.b, s)] {
			if out == nil {
				out = map[uint32]bool{}
			}
			out[uint32(m)] = true
		}
	}
	return out
}

// objFn is owner's predicate facts, made on the question's first need.
func (r *run) objFn(owner uint32) *objFn {
	if o, ok := r.objs[owner]; ok {
		return o
	}
	if r.objs == nil {
		r.objs = map[uint32]*objFn{}
	}
	f := r.gr.fns[owner]
	o := &objFn{ix: cellbind.NewIndexSame(f.x, r.gr.returnedGlobals(f)), reads: map[uint32][]readCell{}, own: map[uint32][]cellbind.Var{}, stop: map[uint32]uint32{}, untyped: untypedReads(f)}
	if l, ok := r.gr.languageOf(owner); ok && r.gr.langProfiles[l].VariableAddress == model.VariableAddressNever {
		o.ix.ByName(addressedGlobals(f))
	}
	r.objSteps.Add(o.ix.Work())
	o.ix.Sink(&r.objSteps) // objWork reads the question's indexes' steps from one counter
	x := f.x
	oc := cellbind.OtherCodeVar(x)
	stops := map[uint32][]cellbind.Node{} // per cell read node, each of its cell reads' replacing point (zero: none)
	var order []uint32
	forCellReads(f, func(cr cellRead) {
		if v := cellbind.VarOf(x, cr.part); !slices.Contains(o.own[cr.read], v) {
			o.own[cr.read] = append(o.own[cr.read], v)
		}
		if oc != model.NoIndex {
			if _, ok := stops[cr.read]; !ok {
				order = append(order, cr.read)
			}
			stops[cr.read] = append(stops[cr.read], replacedAt(f.b, x, cr.part, oc, cr.own, cr.set))
		}
		for h := cr.sp.Off; h < cr.sp.Off+cr.sp.N; h++ {
			p := x.Hops.Partition[h]
			if !carried(x, p, oc) || !cr.carries(x, p) {
				continue
			}
			if c := (readCell{p, cr.set}); !slices.Contains(o.reads[cr.read], c) {
				o.reads[cr.read] = append(o.reads[cr.read], c)
			}
		}
	})
	for _, rd := range order {
		stop, ok := chainEnd(x, oc, stops[rd])
		if !ok {
			continue
		}
		if id, ok := f.mem[memKey{stop.Kind, stop.Ref, oc}]; ok { // a point with no node of its own (the entry) ends nothing
			o.stop[rd] = f.off[2] + id
		}
	}
	r.objHeld.Add(capacity.AllocBytes(capacity.SizeOf[objFn]()) + heapBytes(o.reads) + heapBytes(o.own) + heapBytes(o.stop) + heapBytes(o.untyped))
	o.ix.SinkBytes(&r.objHeld)
	r.objs[owner] = o
	return o
}

// objWork is the object predicate's work in the question: its questions of the functions' sets (cellbind.Index),
// and the forward follow's chains it built (spentAt).
func (r *run) objWork() int64 {
	var w int64
	if r.fw != nil {
		w = r.fw.work
	}
	return w + r.objSteps.Load()
}

// carried reports whether a cell is carried on variable p's chain: any variable but other code (on the other-code
// chain a fact carries its read, engine_pop.go arrival).
func carried(x *model.AcrossFacts, p, oc uint32) bool {
	return p != oc && x.Partitions.Kind[p] != model.PartitionOtherCode
}

// decided reports whether the predicate decides variable p's writes: a variable several objects share, not other
// code.
func decided(x *model.AcrossFacts, p, oc uint32) bool {
	return p != oc && x.Partitions.Kind[p] != model.PartitionOtherCode && x.Partitions.Owner[p] == model.NoIndex
}

// cellReadsOnto are the cells read node n reads on memory node m's variable when m's chain carries them (carried): a
// fact stepping from n onto m carries each, at member path path in their objects (memmember.go: backward, "" else).
// On the other-code chain a fact carries the read itself (none here), but the read's own cells when the followed
// value is at a member of what the read gives (a struct read whole, to be returned): what a call does to that member
// is decided by the path (memcallcell.go).
func (r *run) cellReadsOnto(n, m uint32, path string) []uint32 {
	gr := r.gr
	if gr.Kinds[m] != KindMemory || gr.Kinds[n] == KindMemory || gr.Owner[m] != gr.Owner[n] || !gr.Fn(gr.Owner[m]) || gr.fns[gr.Owner[m]].absent {
		return nil
	}
	f := gr.fns[gr.Owner[m]]
	o := r.objFn(gr.Owner[m])
	p := f.keys[m-f.off[2]].part
	var out []uint32
	if gr.otherCode(m) {
		if _, below := gr.readPath(n, path); path == "" || below == "" {
			return nil // the read's own value is followed: its node names its cells (libCellEdges, cellCallEdges)
		}
		for _, c := range o.reads[n] {
			if v := cellbind.VarOf(f.x, c.part); slices.Contains(o.own[n], v) {
				out = append(out, gr.cellOf(cellKey{owner: gr.Owner[m], set: c.set, v: v, read: n, path: path}))
			}
		}
		return out
	}
	for _, c := range o.reads[n] {
		if c.part == p {
			out = append(out, gr.cellOf(cellKey{owner: gr.Owner[m], set: c.set, v: cellbind.VarOf(f.x, p), read: n, path: path}))
		}
	}
	return out
}

// readSet is the set of carried cell read on memory node m when the object predicate decides m's writes for it
// (false: the stored chain decides): m is a node of the cell's own function, of a variable the predicate decides.
func (r *run) readSet(read, m uint32) (*objFn, model.SetID, bool) {
	gr := r.gr
	c, ok := gr.cellAt(read)
	if !ok || c.role == cellWritten || c.role == cellMember || gr.Kinds[m] != KindMemory || gr.Owner[m] != c.owner || !gr.Fn(c.owner) || gr.fns[c.owner].absent {
		return nil, 0, false // a written cell is the forward follow's (memforward.go)
	}
	f := gr.fns[c.owner]
	if !decided(f.x, f.keys[m-f.off[2]].part, cellbind.OtherCodeVar(f.x)) {
		return nil, 0, false
	}
	return r.objFn(c.owner), c.set, true
}

// keepsCell reports whether a fact carrying read keeps it on memory node m: read is a cell, m a node of the cell's
// own function on a chain that carries it (carried).
func (r *run) keepsCell(read, m uint32) bool {
	gr := r.gr
	c, ok := gr.cellAt(read)
	if !ok || c.role == cellMember || gr.Kinds[m] != KindMemory || gr.Owner[m] != c.owner || !gr.Fn(c.owner) || gr.fns[c.owner].absent {
		return false
	}
	f := gr.fns[c.owner]
	return carried(f.x, f.keys[m-f.off[2]].part, cellbind.OtherCodeVar(f.x))
}

// keepsElement reports whether a fact carrying read, the place in a declaration's elements a store at memory node n
// writes (FamElemsWrite), keeps it on m: an earlier write of the same variable, never the entry, whose state no path
// of the declaration's is bound to.
func (r *run) keepsElement(read, n, m uint32) bool {
	gr := r.gr
	c, ok := gr.cellAt(read)
	if !ok || c.role != cellMember || gr.Kinds[n] != KindMemory || gr.Kinds[m] != KindMemory || gr.Owner[m] != gr.Owner[n] ||
		!gr.Fn(gr.Owner[m]) || gr.fns[gr.Owner[m]].absent {
		return false
	}
	f := gr.fns[gr.Owner[m]]
	from, to := f.keys[n-f.off[2]], f.keys[m-f.off[2]]
	return to.kind != model.MemEntry && from.part == to.part
}

// objectHolds is check c of edge k (adjacency a) from write memory node n for a fact carrying read. At a library
// call's other-code node, what the call writes into the carried read's cells is the library step's (memlib.go: by
// object, from the rows' operands), never the node's own written values, which are every variable's candidate.
func (r *run) objectHolds(c ObjectCheck, read, n uint32, a *Adj, k uint32) bool {
	if c == ObjectMeets || c == ObjectNarrow {
		return r.forwardHolds(c, read, n, a, k)
	}
	if c == ObjectShared {
		return a.Kind[k] != model.EdgeVFieldWrite || !r.gr.privateWrite(n)
	}
	if c == ObjectSource && read != noRead && r.gr.libraryCallNode(n) {
		return false
	}
	if c == ObjectPast {
		if r.gr.atMaker(read, n) {
			return false // the call that makes the object: what is before it was done to others
		}
		if r.gr.settledAt(read, n) {
			return false
		}
		if past, ok := r.callerPast(read, n); ok {
			return past
		}
	}
	d, ok := r.decide(read, n)
	if !ok {
		return c != ObjectPast || a.Flag[k] == 0 // the stored chain: past a write only when it is not Strong
	}
	if c == ObjectPast {
		return !d.replaces
	}
	return d.source
}

// decides reports whether the predicate decides the write at memory node n for carried read.
func (r *run) decides(read, n uint32) bool {
	_, ok := r.decide(read, n)
	return ok
}

// passed reports whether the fact carrying read at memory node n is at a write the predicate passes over (a write
// to another object): the follow goes on past it, and the write is no part of the answer (no end, no break, no
// other step from it).
func (r *run) passed(read, n uint32) bool {
	if c, ok := r.gr.cellAt(read); ok && c.role == cellEntered && r.gr.Kinds[n] == KindMemory && r.gr.Owner[n] == c.owner {
		f := r.gr.fns[c.owner]
		if f.keys[n-f.off[2]].kind == model.MemEntry && !c.left {
			return true // a callee's entry: the caller's own chain holds the cell's state before the call
		}
	}
	if take, _ := r.backWritten(read, n); !take {
		return true // a write of another member of the read's objects (memmember.go)
	}
	d, ok := r.decide(read, n)
	return ok && !d.source
}

// writeDecision is the predicate's decision of one write for one read.
type writeDecision struct{ source, replaces bool }

// decide is the predicate's decision of the write at memory node n for carried read; false when the predicate does
// not decide n (no read carried, a node of a variable the read is not decided on, a merge or the entry).
func (r *run) decide(read, n uint32) (writeDecision, bool) {
	o, set, ok := r.readSet(read, n)
	if !ok {
		return writeDecision{}, false
	}
	f := r.gr.fns[r.gr.Owner[n]]
	mk := f.keys[n-f.off[2]]
	if mk.kind != model.MemDef {
		return writeDecision{}, false
	}
	w, p := mk.ref, mk.part
	d := writeDecision{replaces: cellbind.Replaces(f.b, f.x, w, p, set)}
	if _, ok := cellbind.PrevRow(f.x, w, p); !ok || d.replaces {
		d.source = true
		return d, true
	}
	ws, ok := cellbind.WriteSet(f.b, f.x, w)
	d.source = !ok || r.aliasMeets(o.ix.MeetOf(ws, set), o.ix.OpenReason(ws, set), r.gr.readOf(read), f.value(w))
	return d, true
}

// replacedAt is the other-code node at which variable p's last write before n replaced the cell on every path: the
// position of n when n is a write that replaces the read's cell (cellbind.Replaces: Strong and through the read's
// own set — a Strong write through another object of a shared variable does not, spec 8 §3.1); the zero Node (none)
// otherwise.
func replacedAt(b *model.Body, x *model.AcrossFacts, p, oc uint32, n cellbind.Node, read model.SetID) cellbind.Node {
	if n.Kind != model.MemDef || !cellbind.Replaces(b, x, n.Ref, p, read) {
		return cellbind.Node{}
	}
	return cellbind.OtherCodeBefore(x, n.Ref, oc)
}
