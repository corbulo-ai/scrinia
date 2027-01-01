package memgraph

import (
	"fmt"
	"slices"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamCellCaller is the memory follow's step from a function's entry to its callers (the memory-cells design, case 3:
// a read at a function's start): from an entry memory node, for a fact carrying a cell of that function (a cell
// read's own, or a caller's in turn), to each caller's state of the cell at each call, through the argument the
// call passes the parameter whose object the cell is of. FamCellSegment is the caller's cell's step from a call on
// its other-code chain into the writes before that call. Both are made by the question when it reaches the node
// (never stored, never made at load); Aux is the caller's cell the follow carries on (the argument's objects at the
// call, under the caller's variable identity), a FamCellCaller's Slot the call (the step pops through its site).
//
// A caller's state of the cell at a call is followed in segments, each the writes between two other code ops: the
// call's set lists, per variable written since the other code before it, the variable's node at the call
// (cellbind.CallPair). From the call the follow takes
//   - the nodes the call's set lists of the caller's variables holding the cell (callerVars), each a segment: the
//     follow goes back along the variable's chain, the object predicate deciding each write, and ends (exclusive) at
//     a node another call's set lists where that call runs on every path from it — the follow reaches it through the
//     call (segmentEnds);
//   - the other-code node before the call, or, where a write the call's set lists replaces the cell, only the other
//     code that ran after that write (cellbind.CodeAfter), a segment too: there each call is
//     decided as a read's (memcall.go, belowcall.go), its segment is taken (FamCellSegment), and the follow goes on
//     past it unless the call or its segment replaces the cell. Past the call that first hands the objects to other
//     code (ExposureNone before it) the cell is hidden: no call before it can reach the objects, none is decided.
//
// At a caller's cell's entry the question decides the cell's state there by its objects' kinds (callerEntry): a
// parameter's object by the callers in turn, a call's result by its callees (memcall.go resultCells); any other
// object is Open, its reason the break's (the caller names the cell by no variable that states what it held when
// read or captured), but an object the caller makes and never exposes (ObjPrivate), whose creation states what its
// cells hold: its own variables' chains hold every write of it. A parameter object's value is the entry's input
// (FamEntryInput, made for the cell): the entry_input and no_caller ends read it.
//
// FamReadEntry is the value of a read → an entry memory node: made by the question for a cell whose objects are what
// that read gave (a read object, model.ObjRead: what a pointer-like read of a cell gives that the function did not
// write). The cell's state at the entry is the state of what the read's value refers to, at the cell's member path in
// it: the follow goes on from the read's value at that path (memmember.go), so a slice read through a parameter's
// field is followed to its callers' writes of that field, and on to the elements they stored. Never stored.
const (
	FamCellCaller  graphaccess.Family = 84
	FamCellSegment graphaccess.Family = 85
	FamReadEntry   graphaccess.Family = 127
)

func init() {
	Families = append(Families, FamCellCaller, FamCellSegment, FamReadEntry)
	familyNames[FamCellCaller] = "cell-caller"
	familyNames[FamCellSegment] = "cell-segment"
	familyNames[FamReadEntry] = "read-entry"
	familyDecls[FamCellCaller] = famDecl{Fanout: ProgramWide, Pairs: []pair{{KindMemory, KindMemory}}, Slot: true, SlotMeans: "the call site",
		AuxData: "the caller's cell the follow carries", Binds: true}
	familyDecls[FamCellSegment] = famDecl{Fanout: ProgramWide, Pairs: []pair{{KindMemory, KindMemory}}, AuxData: "the caller's cell the follow carries"}
	familyDecls[FamReadEntry] = famDecl{Fanout: ProgramWide, Pairs: []pair{{KindValue, KindMemory}}, Slot: true, SlotMeans: "the read's value",
		AuxData: "the member path the follow carries on the read's value"}
}

// CellEntryCheck is a break rule's test of the entry decision a fact has at an entry memory node (entryAt).
type CellEntryCheck uint8

// Cell entry checks.
const (
	CellEntryAny    CellEntryCheck = iota // no test
	CellEntryOpen                         // a caller's cell at its owner's entry whose decision is Open (its reason)
	CellEntryParams                       // a fact whose decision at its owner's entry holds a parameter's object
	CellEntryOwn                          // a fact carrying no caller's cell whose own decision there is Open (its reason)
)

// cellEntryCheckOf is the check a break's "cellEntry" names.
func cellEntryCheckOf(name string) (CellEntryCheck, error) {
	switch name {
	case "":
		return CellEntryAny, nil
	case "open":
		return CellEntryOpen, nil
	case "params":
		return CellEntryParams, nil
	case "own":
		return CellEntryOwn, nil
	}
	return 0, fmt.Errorf("cellEntry %q is not open, params or own", name)
}

// callerEntry is what the question decides at the entry for one cell (or one read): the edges to the callers' states
// (out, in the question's made FamCellCaller table), the parameter values' entry inputs (in, made FamEntryInput
// edges), the package variable writes (writes, made FamCellWrites edges), whether the cell holds a parameter's
// object, whether the read holds what an object it makes held when made (made: the zero_value end at the read), and
// Open with the first reason (ReasonInvalid: decided).
type callerEntry struct {
	out, in, writes []uint32
	payload         []uint32 // made FamPayload edges (in r.ce.in): the data payload rows deliver into the cell
	reads           []uint32 // made FamReadEntry edges (in r.ce.in): the reads whose values refer to the cell's objects
	params, made    bool
	library         bool // the read holds what a library call put in an object it made (madeByLibrary: the library_result end)
	reason          model.Reason
	unruled         openWrites // the writes that may have set the cell before the read, where reads go on from the entry
}

// open records why the decision is Open (the first reason stays).
func (d *callerEntry) open(why model.Reason) {
	if d.reason == model.ReasonInvalid {
		d.reason = why
	}
}

// callerEntries are a question's entry decisions, one per cell (at) or per read carried on the other-code chain
// (raw), and their made edges.
type callerEntries struct {
	out, in Adj
	at      map[uint32]*callerEntry
	raw     map[uint32]*callerEntry
	seg     map[[2]uint32][]uint32     // (other-code node, cell) → its FamCellSegment edges
	listed  map[uint32]map[uint32]bool // callable → the memory nodes (local) some call's set lists
}

// eachCaller takes fact f's made FamCellCaller (read out), FamEntryInput (read in) and FamCellSegment (read out)
// edges for a rule of that family.
func (r *run) eachCaller(dir Adjacency, f fact, fam graphaccess.Family, take func(a *Adj, k uint32)) {
	switch {
	case fam == FamCellSegment && dir == Out:
		if ks := r.segmentAt(f.node, f.read); len(ks) > 0 {
			for _, k := range ks {
				take(&r.ce.out, k)
			}
		}
		return
	case fam == FamCellCaller && dir == Out, fam == FamCellWrites && dir == Out, fam == FamEntryInput && dir == In,
		fam == FamPayload && dir == In, fam == FamReadEntry && dir == In:
	default:
		return
	}
	d, edges := r.entryAt(f.node, f.read)
	if d == nil || !edges && fam != FamEntryInput && fam != FamPayload {
		return
	}
	a, ks := &r.ce.out, d.out
	switch fam {
	case FamEntryInput:
		a, ks = &r.ce.in, d.in
	case FamPayload:
		a, ks = &r.ce.in, d.payload
	case FamReadEntry:
		a, ks = &r.ce.in, d.reads
	case FamCellWrites:
		ks = d.writes
	}
	for _, k := range ks {
		take(a, k)
	}
}

// entryAt is the entry decision of the fact carrying read at node n, and whether the decision's edges to the
// callers' states and the package variable's writes are the fact's: nil unless n is an entry memory node of a
// function with facts, the cell (or read) is of that function, and the cell is no callee's.
//   - A caller's cell is decided on its own variable's chain and on the other-code chain (edges: true).
//   - A cell read's own cell is decided wherever its follow reaches the entry; its edges are taken on its own
//     variable's chain only (a chain of a whole variable that may hold it says nothing of the cell's own state).
//   - A read carried on the other-code chain takes its cells' decisions together (readEntry), the entry inputs alone.
//   - A fact carrying no read is not decided (notBuilt).
func (r *run) entryAt(n, read uint32) (*callerEntry, bool) {
	gr := r.gr
	if gr.Kinds[n] != KindMemory || !gr.Fn(gr.Owner[n]) || gr.fns[gr.Owner[n]].absent {
		return nil, false
	}
	owner := gr.Owner[n]
	f := gr.fns[owner]
	mk := f.keys[n-f.off[2]]
	if mk.kind != model.MemEntry {
		return nil, false
	}
	r.callerTables()
	c, ok := gr.cellAt(read)
	switch {
	case !ok && (read == noRead || gr.Owner[read] != owner):
		return notBuilt, false
	case !ok:
		return r.readEntry(f, read), false
	case c.role == cellEntered || c.owner != owner:
		return nil, false
	}
	own := cellbind.VarOf(f.x, mk.part) == c.v
	if c.role == cellCaller && !own && !gr.otherCode(n) {
		return covered, false // a whole variable's chain: the cell's own chains decide its state at the entry
	}
	edges := own && (c.role != cellOwn || slices.Contains(r.objFn(owner).own[c.read], c.v))
	c.at, c.hidden = 0, false // one decision per cell, whichever chain reached the entry
	id := gr.cellOf(c)
	if d, ok := r.ce.at[id]; ok {
		return d, edges || c.role == cellCaller
	}
	d := r.callerEntry(f, c)
	r.ce.at[id] = d
	return d, edges || c.role == cellCaller
}

// callerTables makes the question's tables of entry decisions and segments on its first need.
func (r *run) callerTables() {
	if r.ce == nil {
		r.ce = &callerEntries{at: map[uint32]*callerEntry{}, raw: map[uint32]*callerEntry{}, seg: map[[2]uint32][]uint32{},
			listed: map[uint32]map[uint32]bool{}}
	}
}

// paramCallers adds to d the edges of parameter op p of f for cell c: to each caller's state at each call (bindSite),
// and the parameter value's entry input; a call that binds nothing makes the decision Open with its reason.
func (r *run) paramCallers(f *fnInfo, c cellKey, p uint32, d *callerEntry) {
	gr := r.gr
	slot := paramSlot(f.b, p)
	bound := false
	if gr.unbound[c.owner] {
		d.open(model.ReasonNotBuilt) // a call binds no row for it: a method expression's, or one resolved per question
	}
	known := map[uint32]bool{}
	gr.callerSites(c.owner, func(cs callerSite) {
		known[cs.site] = true
		at, ok := callerSlot(slot, cs.back)
		if !ok {
			if cs.viaSet {
				d.open(model.ReasonOutsideCode) // an argument the library passes a candidate: libraryCallers states those of a method its row names
			}
			return
		}
		if why := r.bindSite(cs.site, at, c, cs.viaSet, d); why != model.ReasonInvalid {
			d.open(why)
			return
		}
		bound = true
	})
	gr.fieldCallSites(c.owner, func(site uint32) {
		if known[site] {
			return
		}
		// which object's field the call reads is not known: its state is one the cell may have, never all of them
		d.open(model.ReasonNoPointsTo)
		if r.bindSite(site, slot, c, true, d) == model.ReasonInvalid {
			bound = true
		}
	})
	if r.libraryCallers(f, c, p, d) {
		bound = true
	}
	// a known, closed caller set with no call: no caller passes the parameter a value, a categoric no (the
	// no_caller end, read from the entry input's AuxEntryNoCaller), not a state left unbuilt
	noCaller := !bound && gr.callersClosed(f)
	aux := uint32(0)
	if noCaller {
		aux = AuxEntryNoCaller
	}
	pv := f.value(p)
	a := &r.ce.in
	d.in = append(d.in, uint32(len(a.To)))
	a.To, a.Fam, a.Kind = append(a.To, pv), append(a.Fam, FamEntryInput), append(a.Kind, model.EdgeKStatic)
	a.Compl, a.Reason, a.Flag = append(a.Compl, model.CompletenessClosedSet), append(a.Reason, gr.cl.Nodes.Reason[c.owner]), append(a.Flag, 0)
	a.Slot, a.Aux = append(a.Slot, pv), append(a.Aux, aux)
}

// callerSites visits the call values (OpCall: a function value taken, as for a library call to invoke, is no call of
// it) that call repository callable g, each once with whether g is reached there through a dispatch node or a
// function value not known exactly (bindCallees decides each).
//
// They are found once per callable and held graph (callerSitesMemo): a callable's callers are asked for each of its
// parameters' cells by every question's entry decisions (paramCallers), and through a dispatch node each candidate's
// sites are every call of the node, each one's callees enumerated to see whether it binds the candidate. On a large project's
// below, one channel value's origins spent 90 minutes finding the same callables' callers anew for each cell.
func (gr *Graph) callerSites(g uint32, visit func(cs callerSite)) {
	for _, s := range gr.callers.of(gr, g).sites {
		visit(s)
	}
}

// callerSitesMemo holds each callable's caller sites (computeCallerSites) for the held graph's adjacency: cleared
// whenever a join replaces families of it (forgetCallerSites). Safe for concurrent questions: a callable's sites are
// computed outside the lock, the same by every computation.
type callerSitesMemo struct {
	mu    sync.Mutex
	at    map[uint32]*callersOf
	sites map[uint32]*siteBinds
	// aux holds each callable's dispatched rows' aux bits by the node they bind (dispatchAux)
	aux   map[uint32][]dispatchAuxAt
	bytes int64 // what at and sites hold (life_charge.go), returned when they are dropped
}

// callersOf are a callable's caller sites, in the order callerSites visits them, and the rows finding them read.
type callersOf struct {
	sites []callerSite
	reads int64
}

func (m *callerSitesMemo) of(gr *Graph, g uint32) *callersOf {
	m.mu.Lock()
	cs, ok := m.at[g]
	m.mu.Unlock()
	if ok {
		return cs
	}
	cs = &callersOf{}
	cs.reads = gr.computeCallerSites(g, func(s callerSite) { cs.sites = append(cs.sites, s) })
	gr.prof.Count("callables' caller sites found", 1) // the running unit's record: each callable's once
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.at == nil {
		m.at = map[uint32]*callersOf{}
	}
	if held, ok := m.at[g]; ok {
		return held
	}
	m.at[g] = cs
	n := callersOfEntryBytes(cs)
	m.bytes += n
	gr.lifeGrew(n)
	return cs
}

// forgetCallerSites drops the held callers: the adjacency they were read from changed.
func (gr *Graph) forgetCallerSites() {
	gr.callers.mu.Lock()
	defer gr.callers.mu.Unlock()
	gr.callers.at, gr.callers.sites, gr.callers.aux = nil, nil, nil
	gr.lifeGrew(-gr.callers.bytes) // returned at the next charge
	gr.callers.bytes = 0
}

// computeCallerSites finds callable g's caller sites (callerSites) from the callers relation (callsInto): each call
// value of a call kind or call-layer row, and the calls each function value made of g is called at (its caller's
// function-value rows: valueCallees); each site binds g or not by its own code (bindCallees).
func (gr *Graph) computeCallerSites(g uint32, visit func(cs callerSite)) (reads int64) {
	sites := map[uint32]bool{}
	var order []uint32
	add := func(s uint32) {
		if int(s) < len(gr.Kinds) && gr.Kinds[s] == KindValue && (gr.Op[s] == model.OpCall || gr.iteratesFunction(s)) && !sites[s] {
			sites[s] = true
			order = append(order, s)
		}
	}
	gr.callsInto(g, func(in callIn) {
		v := in.site
		if in.layer || callKinds[in.kind] {
			add(v)
		}
		if in.layer || gr.Kinds[v] != KindValue || gr.Op[v] != model.OpFuncRef || !gr.Fn(gr.Owner[v]) {
			return
		}
		// a function value made here: the calls its caller's function-value rows name (valueCallees)
		f := gr.fns[gr.Owner[v]]
		for r, made := range f.x.FuncValues.Made {
			if uint32(made) == gr.Local(v) {
				add(f.value(uint32(f.x.FuncValues.Call[r])))
			}
		}
	})
	for _, s := range order {
		b := gr.callers.binds(gr, s)
		reads += 1 + b.callees
		for _, c := range b.of[g] {
			visit(callerSite{site: s, viaSet: c.viaSet, back: c.back})
		}
	}
	return reads
}

// siteBinds are the callables call site s binds (bindCallees), by the callable owning each callee: how each is called
// there, in bindCallees' order; callees counts them. Held once
// per site (callerSitesMemo.binds): through a dispatch node every candidate's callers are the node's calls, and each
// call's callees were enumerated again for each candidate.
type siteBinds struct {
	of      map[uint32][]callee
	callees int64
}

func (m *callerSitesMemo) binds(gr *Graph, s uint32) *siteBinds {
	m.mu.Lock()
	b, ok := m.sites[s]
	m.mu.Unlock()
	if ok {
		return b
	}
	b = &siteBinds{of: map[uint32][]callee{}}
	gr.bindCallees(s, func(c callee) {
		b.callees++
		o := gr.callableOf(c.f)
		b.of[o] = append(b.of[o], c)
	})
	gr.prof.Count("calls' callee lists made", 1) // each call's once
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.sites == nil {
		m.sites = map[uint32]*siteBinds{}
	}
	if held, ok := m.sites[s]; ok {
		return held
	}
	m.sites[s] = b
	n := siteBindsEntryBytes(b)
	m.bytes += n
	gr.lifeGrew(n)
	return b
}

// bindSite adds to d the edges from callee cell c, of the parameter at slot, to the caller's state at call value site
// (see FamCellCaller); the reason the site binds nothing (ReasonInvalid: bound): a caller without facts, the call's
// gap, an argument set not closed, a caller with no node at the call.
func (r *run) bindSite(site, slot uint32, c cellKey, viaSet bool, d *callerEntry) model.Reason {
	f := r.gr.fns[r.gr.Owner[site]]
	if f == nil || f.absent {
		return model.ReasonNotBuilt
	}
	if why, ok := gapReason(f.x, r.gr.Local(site)); ok {
		return why
	}
	return r.bindOperand(f, site, slot, c, viaSet, d)
}

// bindOperand is bindSite at a call of f whose operand at slot is known to be what the callee's parameter receives,
// whatever else of the call is not (a gap of its own).
func (r *run) bindOperand(f *fnInfo, site, slot uint32, c cellKey, viaSet bool, d *callerEntry) model.Reason {
	gr, x := r.gr, f.x
	call := gr.Local(site)
	var sets []model.SetID
	hidden := false
	if set, ok := cellbind.OriginSet(x, call, slot); ok {
		sets = append(sets, set)
		if row, ok := cellbind.OriginRow(x, call, slot); ok && x.Origins.Before[row] == model.ExposureNone {
			hidden = true // handed to no other code before the call: no call before it can reach the objects
		}
	} else if slot == cellbind.SlotB {
		// a call through a method value made here passes the receiver the value bound (methodValueReceivers)
		if !gr.methodValueReceivers(f, call, c.owner, func(set model.SetID) { sets = append(sets, set) }) {
			return model.ReasonNotBuilt
		}
	}
	via := uint32(0)
	if slot == cellbind.SlotB && gr.onCycle(f, call) && gr.dispatchesTo(site, c.owner) {
		// the receiver whose type chose c's callable (see cellKey.via). Only a call on a cycle of its function's
		// control edges is met again on the cell's chain (callCells reads via there alone): a call met once binds
		// nothing by it, and a cell named by its site would be one cell per call, each following the caller's
		// other-code chain alone (n calls of one callee in a straight line, n² facts)
		via = c.owner + 1
	}
	return r.bindSets(f, site, sets, hidden, c, viaSet, via, d)
}

// bindSets adds to d the edges from callee cell c to caller f's state, at call value site, of the cell over the
// objects of each of sets (hidden: handed to no other code before the call); the reason it binds nothing, as
// bindSite's: no set, a set not closed.
func (r *run) bindSets(f *fnInfo, site uint32, sets []model.SetID, hidden bool, c cellKey, viaSet bool, via uint32, d *callerEntry) model.Reason {
	gr, x := r.gr, f.x
	call := gr.Local(site)
	if len(sets) == 0 {
		return model.ReasonNotBuilt
	}
	compl := model.CompletenessExact
	if viaSet {
		compl = model.CompletenessClosedSet
	}
	for _, set := range sets {
		if why := x.Sets.Reason[set]; why != model.ReasonInvalid {
			return why
		}
	}
	for _, set := range sets {
		// the caller's objects hold the followed value where the callee's did: the cell's member path is carried
		cell := cellKey{owner: gr.Owner[site], set: set, v: c.v, role: cellCaller, read: c.read, hidden: hidden, path: c.path}
		if via != 0 {
			cell.via, cell.viaSite = via, site+1
		}
		for _, v := range pointeeVars(x, set, c.v) {
			cell.v = v
			if why := r.bindCell(f, site, call, cell, compl, d); why != model.ReasonInvalid {
				return why
			}
		}
	}
	return model.ReasonInvalid
}

// pointeeVars are the variables that may hold, in the function of facts x, what a pointer to an object of set points at,
// v being its variable in the function the pointer is handed to. What a pointer to a field points at is the field's cell:
// the function that has the object writes it on the field's own variable, and a function given the pointer on v.
func pointeeVars(x *model.AcrossFacts, set model.SetID, v cellbind.Var) []cellbind.Var {
	out := []cellbind.Var{v}
	if v.Kind != model.PartitionDeref {
		return out
	}
	for _, m := range cellbind.Members(x, set) {
		if x.Objects.Kind[m] != model.ObjInterior || x.Objects.KeyKind[m] != model.PartitionField {
			continue
		}
		for _, flavor := range []model.PartitionFlavor{v.Flavor, model.FlavorCell} { // a type parameter's pointee is a whole, the field may be none
			if at := (cellbind.Var{Kind: model.PartitionField, Key: x.Objects.Key[m], Flavor: flavor}); !slices.Contains(out, at) {
				out = append(out, at)
			}
		}
	}
	return out
}

// callerEdge adds to d the FamCellCaller edge to memory node node of the caller, its follow carrying cell carried, at
// value site.
func (r *run) callerEdge(d *callerEntry, site, node uint32, carried cellKey, compl model.Completeness) {
	a := &r.ce.out
	d.out = append(d.out, uint32(len(a.To)))
	a.To, a.Fam, a.Kind = append(a.To, node), append(a.Fam, FamCellCaller), append(a.Kind, model.EdgeKStatic)
	a.Compl, a.Reason, a.Flag = append(a.Compl, compl), append(a.Reason, model.ReasonInvalid), append(a.Flag, 0)
	a.Slot, a.Aux = append(a.Slot, site), append(a.Aux, r.gr.cellOf(carried))
}

// bindCell adds to d the edges from a callee's cell to caller f's state of cell (the caller's objects the call binds
// it to) at call value site (op call): the segments the call's set lists, and the other-code node before the call
// unless a write it lists replaces the cell; the reason it binds nothing (ReasonInvalid: bound).
func (r *run) bindCell(f *fnInfo, site, call uint32, cell cellKey, compl model.Completeness, d *callerEntry) model.Reason {
	x := f.x
	add := func(node uint32, carried cellKey) { r.callerEdge(d, site, node, carried, compl) }
	segs, replaced := r.segmentOf(f, call, cell)
	for _, sg := range segs {
		add(sg.node, sg.cell)
	}
	oc := cellbind.OtherCodeVar(x)
	if replaced || oc == model.NoIndex {
		if len(segs) == 0 {
			return model.ReasonNotBuilt
		}
		return model.ReasonInvalid
	}
	from := cellbind.EntryNode
	if pr, ok := cellbind.PrevRow(x, call, oc); ok {
		from = cellbind.Node{Kind: x.Prev.Kind[pr], Ref: x.Prev.Ref[pr]}
	}
	at, ok := f.mem[memKey{from.Kind, from.Ref, oc}]
	if !ok {
		return model.ReasonNotBuilt
	}
	add(f.off[2]+at, cell)
	return model.ReasonInvalid
}

// libraryCallers adds to d the edges of parameter op p of f for cell c at each library call invoking f (a callable
// value it is handed, EndCallback: the call's FamInvoke rows into the parameter; a method of an operand, EndMethod:
// its EdgeKCallback link rows), and reports whether one bound. Per row of the call's rule passing the parameter
// (EndCallbackParam), the caller's state at the call of what the row passes is bound: the objects of the operand
// itself (PassValue), or those the call's load of a part of it gives (AcrossLibrary.Held: an element, a key, what it
// points at, a part of a member). A value from outside the program (PassExternal: a request) is the parameter's
// entry input, which states it and what lies below it. Each other row opens the decision, as a call binding nothing
// does:
//   - a value the library makes or names no input of (no source operand), and a parameter no row of the call states:
//     OutsideCode, the cells below it are the library's;
//   - a call-site state's position (its payload rows give the parameter's values, no caller's cell what lies below
//     them), a fold's accumulator (the callable's own earlier result), a rest parameter's element, a value computed
//     from the source (HowDerived: not its objects), a part whose load the call does not state: NotBuilt;
//   - an invocation that is not once before the call returns (Each, Later, Repeated: an earlier invocation, or code
//     run after the call, may write the cell before this one reads it) is bound and opened NotBuilt: the state at the
//     call is one source of the cell, not every one.
func (r *run) libraryCallers(f *fnInfo, c cellKey, p uint32, d *callerEntry) (bound bool) {
	gr := r.gr
	var sites []uint32
	add := func(s uint32) {
		if gr.Kinds[s] == KindValue && !slices.Contains(sites, s) {
			sites = append(sites, s)
		}
	}
	gr.Rev.Edges(f.value(p), FamInvoke, func(k uint32) { add(gr.Rev.Slot[k]) })
	gr.Rev.Edges(c.owner, graphaccess.FamLink, func(k uint32) {
		if gr.Rev.Kind[k] == model.EdgeKCallback {
			add(gr.Rev.To[k])
		}
	})
	for _, site := range sites {
		h := gr.fns[gr.Owner[site]]
		if h == nil || h.absent {
			d.open(model.ReasonNotBuilt)
			continue
		}
		if r.libraryCaller(h, site, f, c, p, d) {
			bound = true
		}
	}
	return bound
}

// libraryCaller is libraryCallers at one library call value site of h: whether a row bound.
func (r *run) libraryCaller(h *fnInfo, site uint32, f *fnInfo, c cellKey, p uint32, d *callerEntry) (bound bool) {
	invokes := false
	stated := false
	r.gr.libraryPasses(h, site, func(g *fnInfo) { invokes = invokes || g == f }, func(lp libraryPass) {
		if lp.g != f || lp.param != p {
			return
		}
		stated = true
		var why model.Reason
		switch {
		case lp.external:
			return // a value from outside the program, of the row's Source: the entry input states it and all below it
		case lp.why != model.ReasonInvalid:
			why = lp.why
		case lp.held:
			why = r.bindSets(h, site, []model.SetID{lp.set}, false, c, true, 0, d)
		default:
			// the row states the operand the parameter receives: a gap of the call (what else its code does is not
			// stated) leaves the decision open beside the caller bound, never without it
			if gap, ok := gapReason(h.x, r.gr.Local(site)); ok {
				d.open(gap)
			}
			why = r.bindOperand(h, site, lp.slot, c, true, d)
		}
		if why != model.ReasonInvalid {
			d.open(why)
			return
		}
		bound = true
		if !lp.now {
			d.open(model.ReasonNotBuilt) // invoked repeatedly or after the call returns: the state at the call is one source
		}
	})
	if invokes && !stated {
		d.open(model.ReasonOutsideCode) // the call's rule states nothing it passes the parameter
	}
	return bound
}

// libraryPass is one row of a library call passing a value to a parameter of a repository callable the call invokes
// (an EndCallbackParam row of an invocation whose callables include g): g, its parameter op, and the objects the
// parameter receives — the operand at slot itself (PassValue, a copy of it whole), or those the call's load of a
// part of it gives (held: AcrossLibrary.Held, set) — or why the row binds none (why: a rest parameter's element, a
// fold's accumulator, a call-site state's position, a value computed from the source or one the library makes, a
// part whose load the call does not state). external: a value from outside the program (PassExternal), the
// parameter's entry input. now: the invocation is once, before the call returns.
type libraryPass struct {
	g             *fnInfo
	param, slot   uint32
	set           model.SetID
	held          bool
	external, now bool
	why           model.Reason
}

// libraryPasses visits each callable library call value site of h invokes (invoked) and each row passing a value to
// a parameter of one (pass): the one reading of a library call's invocations, which both the backward follow at a
// callee's entry (libraryCaller) and the forward follow into the callees (libraryEntered) take.
func (gr *Graph) libraryPasses(h *fnInfo, site uint32, invoked func(g *fnInfo), pass func(libraryPass)) {
	x := h.x
	l := &x.Library
	call := gr.Local(site)
	lo, hi := cellbind.LibRows(x, call)
	// the invocations (operand slot, and the member of it whose function is invoked: model.AcrossLibrary.Member)
	// and their callables (invokedRow: a member row's are its member's loaded values)
	type invocation struct {
		slot   uint32
		member model.KeyHash
	}
	at := func(n int) invocation {
		v := invocation{slot: l.To[n]}
		if l.InvokesMember(n) {
			v.member = l.Member[n]
		}
		return v
	}
	callables := map[invocation][]*fnInfo{}
	add := func(n int, g *fnInfo) {
		if g == nil || g.absent || slices.Contains(callables[at(n)], g) {
			return
		}
		callables[at(n)] = append(callables[at(n)], g)
		invoked(g)
	}
	for n := lo; n < hi; n++ {
		switch l.End[n] {
		case model.EndCallback:
			gr.invokedRowCallables(h, n, func(g *fnInfo) { add(n, g) })
		case model.EndMethod:
			gr.Fwd.Edges(site, graphaccess.FamLink, func(k uint32) {
				if t := gr.Fwd.To[k]; gr.Fwd.Kind[k] == model.EdgeKCallback && gr.Fwd.Aux[k] == l.To[n] && gr.Fn(t) {
					add(n, gr.fns[t])
				}
			})
		case model.LibraryEndInvalid, model.EndResult, model.EndMemory, model.EndCallbackParam, model.EndCallbackResult, model.EndIndex, model.EndRead:
		}
	}
	for n := lo; n < hi; n++ {
		if l.End[n] != model.EndCallbackParam {
			continue
		}
		for _, g := range callables[at(n)] {
			lp := libraryPass{g: g, slot: l.From[n], now: n < len(l.When) && (l.When[n] == model.WhenNow || l.When[n] == model.WhenMaybe)}
			elem := uint32(0)
			if l.Flags[n]&model.LibThis != 0 {
				lp.param = g.recv
			} else {
				q, e, ok := g.paramFor(l.Slot[n])
				if !ok {
					continue
				}
				lp.param, elem = q, e
			}
			if lp.param == model.NoIndex {
				continue
			}
			switch {
			case elem != 0, l.Flags[n]&model.LibAccumulated != 0, model.SitePass(l.Pass[n]):
				lp.why = model.ReasonNotBuilt
			case l.From[n] == model.NoIndex && l.Pass[n] == model.PassExternal:
				lp.external = true
			case l.From[n] == model.NoIndex:
				lp.why = model.ReasonOutsideCode
			case l.How[n] != model.HowCopy:
				lp.why = model.ReasonNotBuilt // a value computed from the source: not its objects
			case l.Pass[n] == model.PassValue && l.Flags[n]&model.LibFieldPath == 0:
			default:
				lp.why = model.ReasonNotBuilt // no load of the part the row passes is stated
				if set, ok := heldSet(l, n); ok {
					lp.why, lp.held, lp.set = model.ReasonInvalid, true, set
				}
			}
			pass(lp)
		}
	}
}

// heldSet is library row n's Held set (model.AcrossLibrary.Held): the objects the call's load of what the row
// passes gives; false where the row states none (or a generation stored none).
func heldSet(l *model.AcrossLibrary, n int) (model.SetID, bool) {
	if n >= len(l.Held) || l.Held[n] == model.SetID(model.NoIndex) {
		return 0, false
	}
	return l.Held[n], true
}

// methodValueReceivers visits the origin set of each receiver a call op c of f with no receiver operand of its own (a
// call or a range over a function: spec 5 row 25) passes callable g through a method value made in f: per value
// derive across's function-value rows say the callee value can be (FuncValues), a method value whose creation row
// names g, or a dispatch node with g among its candidates, the receiver row of the reference that made it (operand
// 1 of the OpFuncRef: the object the bound method runs on, spec 1 row 32). It is false when such a value has no
// receiver row (the call binds what is not stated).
func (gr *Graph) methodValueReceivers(f *fnInfo, c, g uint32, visit func(set model.SetID)) bool {
	x, o := f.x, &f.b.Ops
	lo, hi := cellbind.FuncValueRows(x, c)
	for r := lo; r < hi; r++ {
		m := uint32(x.FuncValues.Made[r])
		if o.Kind[m] != model.OpFuncRef || model.FuncRefForm(o.Sub[m]) != model.FuncRefMethodValue {
			continue
		}
		binds := false
		gr.Fwd.Edges(f.value(m), graphaccess.FamLink, func(e uint32) {
			t := gr.Fwd.To[e]
			if !callKinds[gr.Fwd.Kind[e]] || callFlags(gr.Fwd.Kind[e], gr.Fwd.Aux[e])&model.AuxCreation == 0 || gr.Kinds[t] != KindCallable {
				return
			}
			if t == g {
				binds = true
				return
			}
			if !gr.Fn(t) {
				gr.callRows(&gr.Fwd, t, gr.codeAt(f.value(c)), func(k uint32) { binds = binds || gr.Fwd.To[k] == g })
			}
		})
		if !binds {
			continue
		}
		set, ok := cellbind.OriginSet(x, m, cellbind.SlotB)
		if !ok {
			return false
		}
		visit(set)
	}
	return true
}

// paramSlot is the operand slot a call passes OpParam op p's parameter in.
func paramSlot(b *model.Body, p uint32) uint32 {
	if model.ParamKind(b.Ops.Sub[p]) == model.ParamReceiver {
		return cellbind.SlotB
	}
	return uint32(cellbind.SlotExtra + int(b.Ops.B[p]))
}

// onCycle reports whether op c of f lies in a block on a cycle of f's control edges (Body.Succs): a block of a
// strongly connected component of more than one block, or one that succeeds itself. Computed once per function for
// all its ops and kept on f for the graph's life (charged: life_charge.go).
func (gr *Graph) onCycle(f *fnInfo, c uint32) bool {
	f.cyclicOnce.Do(func() {
		f.cyclic = cyclicOps(f.b)
		gr.lifeGrew(sliceHeadBytes + int64(cap(f.cyclic)))
	})
	return int(c) < len(f.cyclic) && f.cyclic[c]
}

// cyclicOps is per op of b whether its block lies on a cycle of b's control edges (onCycle).
func cyclicOps(b *model.Body) []bool {
	bl := &b.Blocks
	succ := func(v uint32, visit func(w uint32)) {
		sp := bl.Succs[v]
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			visit(uint32(b.Succs.To[i]))
		}
	}
	cs := sccsOf(len(bl.Ops), succ)
	out := make([]bool, len(b.Ops.Kind))
	for blk, sp := range bl.Ops {
		on := len(cs.members[cs.comp[blk]]) > 1
		succ(uint32(blk), func(w uint32) { on = on || w == uint32(blk) })
		if !on {
			continue
		}
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			out[i] = true
		}
	}
	return out
}

// boundAt is the callable + 1 call value site binds for cell c alone (0: every callee it binds): the callee c
// climbed from, when c was bound at site's receiver of a dispatch to it (cellKey.via).
func (c cellKey) boundAt(site uint32) uint32 {
	if c.via != 0 && c.viaSite == site+1 {
		return c.via
	}
	return 0
}

// dispatchesTo reports whether call value site calls callable t through a dispatch node (a method of an interface or
// a class the site's receiver chooses by its type: link's call rows to a callable without a body, whose candidates
// t is one of), never through a function value.
func (gr *Graph) dispatchesTo(site, t uint32) bool {
	found := false
	gr.Fwd.Edges(site, graphaccess.FamLink, func(k uint32) {
		d := gr.Fwd.To[k]
		if found || !callKinds[gr.Fwd.Kind[k]] || gr.Kinds[d] != KindCallable || gr.Fn(d) {
			return
		}
		gr.callRows(&gr.Fwd, d, gr.codeAt(site), func(r uint32) { found = found || gr.Fwd.To[r] == t })
	})
	return found
}
