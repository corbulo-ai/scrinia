package memgraph

import (
	"context"
	"fmt"
	"slices"
	"strings"

	irun "github.com/corbulo-ai/scrinia/internal/run"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// SyncCode is the version of the code computing the closer run (the reader's code, as NetworkCode): it names the
// stored closer record (store.GenSyncName).
func SyncCode() [32]byte { return reachCode }

// Joined reports whether the graph holds the generation's reach record as a reader's load does: no publication
// load waits for its JoinReach.
func (gr *Graph) Joined() bool { return gr.join == nil }

// SyncRun is the generation's sync run (model.SyncRecord), made once when the generation is published, over the held
// generation joined with its reach record: the value-flow record flow decides the closer of every send
// (closerDecisions; without one every closer is open for the record's reason), one follow of each value per run (closerOrigins)
// the objects of every event row; the held-lock pass (heldRun) reads those objects.
// Over the same stored callers, the queue points of every call queueing a callback on its event loop (queueRecord).
func (gr *Graph) SyncRun(ctx context.Context, flow *model.ValueFlowRecord) (_ *model.SyncRecord, err error) {
	if gr.reach == nil && gr.reachAbsent == model.ReasonInvalid {
		// an Absent reach record (its run failed alone at publication) is read as such: every caller set Open for its
		// reason (callerSetOpen, callerReason); a graph holding neither has not joined the record
		return nil, fmt.Errorf("memgraph: the sync run needs the generation's reach record, which the held graph has not joined")
	}
	q, err := Query("chan-origins")
	if err != nil {
		return nil, err
	}
	// the run's relations read one share of sub-query tabulations (prefetch, RelationConfig.Share): the callee
	// query is tabulated once for every wave and partition, as main's one share for the run did
	r := &closerOrigins{gr: gr, ctx: ctx, q: q, values: map[uint32]*valueOrigin{}, writes: map[uint32]*declWrites{},
		share: gr.share()}
	defer func() { // a failed run returns the share's charge too
		if r.share != nil {
			err = cmpErr(err, gr.dropShare(r.share))
		}
	}()
	// the run's phases: the closer decisions (read from the value-flow record: flowChanUses), the send
	// rows, the event rows (eventObjects: operands, origins, rows), the held-lock pass and the queue points
	// what the run holds of its own (run_charge.go: its portions, the values it followed, its decisions, its rows by
	// root, its record), charged to the unit after each phase making it and returned when it returns
	// The share's charge, once it is dropped, is kept for the held-lock pass and the record (chargePool), and the
	// rest returned as the run returns.
	pool := gr.newChargePool()
	defer func() { err = cmpErr(err, pool.close()) }()
	mine := pool.charge()
	defer func() { err = cmpErr(err, mine.release()) }()
	endPortions := gr.phase("portions")
	own, err := gr.syncPortions(ctx)
	endPortions()
	if err == nil {
		err = mine.set(heapBytes(own))
	}
	if err != nil {
		return nil, err
	}
	endCloser := gr.phase("closer decisions")
	ds, err := gr.closerDecisions(flow, own)
	endCloser()
	if err == nil {
		err = mine.set(heapBytes(own) + heapBytes(r.values) + heapBytes(r.writes) + heapBytes(ds))
	}
	if err != nil {
		return nil, err
	}
	endSends := gr.phase("send rows")
	rec := &model.SyncRecord{}
	for c, f := range gr.fns {
		if f == nil || f.absent {
			continue
		}
		for _, i := range own.sends[uint32(c)] { // its sends, from its unit's portion (sync_portions.go)
			d := ds[f.value(i)]
			closed := uint8(0)
			if d.closed {
				closed = 1
			}
			rec.SendFn, rec.SendOp = append(rec.SendFn, uint32(c)), append(rec.SendOp, model.OpIx(i))
			rec.Closed, rec.Why = append(rec.Closed, closed), append(rec.Why, d.why)
		}
	}
	endSends()
	rootRow := map[uint32]uint32{}
	evRoots, evDecided, err := gr.eventObjects(ctx, r, rec, rootRow)
	if err == nil {
		err = mine.set(heapBytes(own) + heapBytes(r.values) + heapBytes(r.writes) + heapBytes(ds) + heapBytes(rootRow) +
			heapBytes(evRoots) + heapBytes(evDecided))
	}
	// the origins are all asked: the share's tabulations are dropped before the held-lock pass and the queue points
	// run, their charge kept for the pass's tables (pool), and let go: the run's deferred return no longer holds them,
	// so the pass runs beside the share's charge, not beside its tabulations (they were held to the run's end before)
	pool.dropShare(r.share)
	r.share = nil
	if err != nil {
		return nil, err
	}
	endHeld := gr.phase("held locks")
	// the held-lock pass's tables are the run's own (sync_charge.go), charged to the unit as they are made and
	// returned once the pass is recorded
	held := pool.charge()
	defer func() { err = cmpErr(err, held.release()) }()
	fns := gr.syncFns(evRoots, evDecided)
	if err := held.set(syncFnsBytes(fns)); err != nil {
		return nil, err
	}
	// who calls each function value, from the value-flow record (flowCallsOf, charged as read and returned once the
	// pass is recorded); without a record a function value made is called where the index does not see (not sync)
	vc, err := gr.callsOfValues(flow)
	if err != nil {
		endHeld()
		return nil, err
	}
	h, err := gr.heldRun(ctx, fns, held, vc)
	if err == nil {
		h.record(rec, rootRow)
	}
	err = cmpErr(err, vc.drop(gr))
	endHeld()
	if err != nil {
		return nil, err
	}
	// the pass recorded, only its call sites are read on (the queue points): the rest of its tables and the functions'
	// index are garbage, their charge returned to the pool
	sites := h.sites
	if err := held.set(callSitesBytes(sites)); err != nil {
		return nil, err
	}
	endQueue := gr.phase("queue points")
	err = gr.queueRecord(ctx, rec, sites)
	endQueue()
	if err != nil {
		return nil, err
	}
	// and once the queue points are read, the sites' charge too: what the pool keeps then is returned to the unit, so
	// the record is charged beside what the run still holds, not beside the share's and the pass's garbage
	if err := held.release(); err != nil {
		return nil, err
	}
	if err := pool.close(); err != nil {
		return nil, err
	}
	// the run's steps (the growth matrix's sync row, the IN-1 work check): the portions made and the questions
	_, _, asked := gr.prof.Slowest()
	gr.prof.Count("steps", own.work+asked)
	if err := syncHead(rec); err != nil {
		return nil, err
	}
	// the record made whole, charged with what the run holds until it returns (its unit stores it at once)
	if err := mine.set(mine.charged + heapBytes(rec)); err != nil {
		return nil, err
	}
	return rec, nil
}

// madeByEvent is the call making the object library result node x is (x, or the call whose result 0 x extracts)
// when an event of the call acts on the object it makes (a Begin's transaction: model.EventResult); NoIndex
// otherwise.
func (gr *Graph) madeByEvent(x uint32) uint32 {
	call := x
	if c := gr.resultCall(x); c != model.NoIndex {
		call = c
	}
	f, i, ok := gr.opOf(call)
	if !ok || f.b.Ops.Kind[i] != model.OpCall || f.x == nil {
		return model.NoIndex
	}
	ev := &f.x.Events
	for r, op := range ev.Op {
		if uint32(op) == i && ev.Operand[r] == model.EventResult {
			return call
		}
	}
	return model.NoIndex
}

// closerOpenEnds are the origins' ends that name a channel made outside the code the index has facts of: who closes
// it is not known. Every other end names no channel made elsewhere: a nil channel (a zero value: a send on it blocks,
// it never panics), a parameter no caller passes (a send on it runs in no known run), or a value the follow reaches
// past the channel made (a buffer size's literal).
var closerOpenEnds = map[string]bool{"library_result": true, "external_source": true, "entry_input": true,
	"global_outside": true, "absent_argument": true, "configuration": true}

// closerEntryBreak is the origins' break at the state a cell holds at its function's entry (its callers' objects).
const closerEntryBreak = "state_at_call"

// closerChanOps are the ops whose channel the closer decisions read (a send, a close).
var closerChanOps = map[model.OpKind]bool{model.OpChanSend: true, model.OpChanClose: true}

// chanOrigin is what one channel or event operand may be: its roots (the channels made — creation nodes — and, for an
// event's follow, the fields and package variables it is read from, each a node), whether they are all of it (open:
// some origin is made by code the index has no facts of, or a break stops the follow; why then says why), whether it
// is read from a field's per-declaration place (perDecl: every object's channel, which one not told apart), and, for a
// make outside code may hold (flowChanUses' outside), why it reached that code (esc).
type chanOrigin struct {
	roots   map[uint32]bool
	open    bool
	why     model.Reason
	perDecl bool
	esc     model.Reason
}

// shares reports whether o and p name a root in common.
func (o *chanOrigin) shares(p *chanOrigin) bool {
	for r := range o.roots {
		if p.roots[r] {
			return true
		}
	}
	return false
}

// closerDecisions are the closers of the held generation's channel sends, keyed by the send's node, read
// from the value-flow record flow (flowChanUses: per send and close the makes its channel may be, closed or Open; per
// make whether code outside the repository may hold it), test code included:
//   - a send whose makes one close's makes share is Closed: a close of a channel it may send on is reachable; unless
//     the send reads its channel from a field's per-declaration place (perDecl: every object's channel): whether the
//     close reaches the instance it sends on is not known (Why InstanceNotDecided, which keeps SendOnClosed);
//   - else a send whose channel is open, or one of whose makes code outside the repository may hold, has its closer
//     not known (Why: the send's reason, or the make's escape reason);
//   - else no close of its channel exists: SendOnClosed is no panic of it.
//
// Without a value-flow record (an Absent one: its unit failed alone; then the reach record is Absent for that reason
// too, the sync record's Lacks) every send's closer is not known, for the record's reason.
func (gr *Graph) closerDecisions(flow *model.ValueFlowRecord, own *syncOwn) (map[uint32]closerSend, error) {
	if flow == nil || flow.Head.Absent != model.ReasonInvalid {
		why := model.ReasonNotBuilt
		if flow != nil {
			why = flow.Head.Absent
		}
		out := map[uint32]closerSend{}
		for c, sends := range own.sends {
			for _, i := range sends {
				out[gr.fns[c].value(i)] = closerSend{why: why}
			}
		}
		return out, nil
	}
	uses, outside, err := gr.flowChanUses(flow, "sync", closerChanOps, func(c uint32, _ *fnInfo) []uint32 { return own.chans[c] })
	if err != nil {
		return nil, err
	}
	var sends []chanUse
	var closes []*chanOrigin
	for _, u := range uses {
		if u.kind == model.OpChanClose {
			closes = append(closes, u.o)
		} else {
			sends = append(sends, u)
		}
	}
	out := make(map[uint32]closerSend, len(sends))
	for _, s := range sends {
		d := closerSend{}
		for _, c := range closes {
			if c.shares(s.o) {
				d.closed = true
				break
			}
		}
		switch {
		case !d.closed:
			d.why = closerWhy(s.o, outside)
		case s.o.perDecl:
			// the send's channel is read from a field's per-declaration place: which instance's is not told apart,
			// nor whether the close reaches that one (FamEvent's rows of a field's declaration likewise)
			d.closed, d.why = false, model.ReasonInstanceNotDecided
		}
		out[s.node] = d
	}
	return out, nil
}

// chanCandidates are the ops of f flowChanUses reads for ops kinds: each op of a kind in ops, in op order. It reads f
// alone.
func chanCandidates(f *fnInfo, ops map[model.OpKind]bool) []uint32 {
	var out []uint32
	for i, k := range f.b.Ops.Kind {
		if ops[k] {
			out = append(out, uint32(i))
		}
	}
	return out
}

// chanUse is one channel op followed back to its origins: the op's value node, its kind and the channel's origins.
type chanUse struct {
	node uint32
	kind model.OpKind
	o    *chanOrigin
}

// closerWhy is why the closer of a send whose makes s no close's share is not known: its own channel open (its
// reason); code outside the repository holding one of its makes (the make's escape reason). A close of an open channel
// closes no make the record does not name there (one reaching what the run does not follow escapes). ReasonInvalid: no
// close of its channel exists.
func closerWhy(s *chanOrigin, outside []*chanOrigin) model.Reason {
	if s.open {
		return s.why
	}
	for _, x := range outside {
		if x.shares(s) {
			return x.esc
		}
	}
	return model.ReasonInvalid
}

// closerOrigins resolves channel values to their roots for one closer run, each value's follow and each
// declaration's writers read once (the run's values share them: two sends of one field read its writers once).
type closerOrigins struct {
	gr  *Graph
	ctx context.Context
	q   *Desc
	// share holds the sub-query tabulations of every question the run asks (SubShare): a narrowing's callee query is
	// tabulated once for the whole run, read by the persist run's values asked one at a time (originOf) and by every
	// partition of the below and sync runs' relations (prefetch, RelationConfig.Share). A share per partition remade
	// it in each (a large project's sync event origins 11m22s against 5m55s with one share for the run).
	share  *SubShare
	values map[uint32]*valueOrigin
	writes map[uint32]*declWrites
	// collecting, when set, takes the value each chanOrigin starts from, and chanOrigin follows nothing (an empty
	// origin): the pass naming the values a run follows, before they are computed ahead (prefetchFollows)
	collecting *[]uint32
	// waves and settled count the waves of values computed ahead (prefetch) and the values they settled, which the
	// unit's progress states with the facts the relation tabulated
	waves, settled int
}

// valueOrigin is one value's own origins (queries/chan-origins.json): the channels made and the declarations read,
// whether a break or an end made outside the code with facts opens it, and why.
type valueOrigin struct {
	roots, decls []uint32
	open         bool
	why          model.Reason
	// made are the library calls whose fresh objects an end or a break is (freshRoots); madeOpen and madeWhy are open
	// and why with those ends and breaks counted as those objects
	made     []uint32
	madeOpen bool
	madeWhy  model.Reason
}

// declWrites are the values a declaration's writers store, and whether a write the index does not follow (an address
// taken, a part changed in place) may store any channel there.
type declWrites struct {
	values []uint32
	open   bool
}

// chanOrigin is value n's roots: the value's own origins, then, for
// every field and package variable they read, the origins of every value its writers store there (the channel the
// field holds is one of those), transitively, each declaration once. An object a writer makes in place in the
// declaration's storage (FlagHeldInPlace: a class value constructed into a variable) is the declaration itself. made
// counts an object a library call makes fresh as made at the call (an event's object: a queue, a channel's halves),
// unless a declaration's writer stores it (the declaration names it, as one made in place); without made (the closer:
// who closes such a channel is the library's too) the follow is open there.
func (r *closerOrigins) chanOrigin(n uint32, made bool) (*chanOrigin, error) {
	co := &chanOrigin{roots: map[uint32]bool{}}
	if r.collecting != nil {
		*r.collecting = append(*r.collecting, n)
		return co, nil
	}
	todo, followed := []uint32{n}, map[uint32]bool{}
	stored := map[uint32]bool{} // the values a declaration's writers store there
	for len(todo) > 0 {
		v := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		vo, err := r.value(v)
		if err != nil {
			return nil, err
		}
		for _, x := range vo.roots {
			if x == v && stored[v] && r.gr.Flags[x]&FlagHeldInPlace != 0 {
				// an object made in place in the declaration's storage (a C++ class value's construction): the
				// declaration is that object, no second one
				continue
			}
			co.roots[x] = true
		}
		switch {
		case made:
			for _, x := range vo.made {
				if !stored[v] { // a fresh object a declaration's writer stores is named by the declaration
					co.roots[x] = true
				}
			}
			if vo.madeOpen {
				co.openWith(vo.madeWhy)
			}
		case vo.open:
			co.openWith(vo.why)
		}
		for _, d := range vo.decls {
			if followed[d] {
				continue
			}
			followed[d] = true
			w := r.declWrites(d)
			if w.open {
				co.openWith(model.ReasonNoPointsTo)
			}
			for _, x := range w.values {
				stored[x] = true
			}
			todo = append(todo, w.values...)
		}
	}
	return co, nil
}

// declWrites are declaration d's writers' stored values, read once.
func (r *closerOrigins) declWrites(d uint32) *declWrites {
	if w, ok := r.writes[d]; ok {
		return w
	}
	gr := r.gr
	w := &declWrites{}
	gr.Rev.Edges(d, graphaccess.FamLink, func(k uint32) {
		if !declWriteKinds[gr.Rev.Kind[k]] {
			return
		}
		if s, ok := gr.storedOperand(gr.Rev.To[k]); ok && gr.Rev.Aux[k]&(model.AuxAddress|model.AuxPart) == 0 {
			w.values = append(w.values, s)
			return
		}
		// the declaration's address taken, or a part of it changed in place: whoever holds the address may store
		// any channel there
		w.open = true
	})
	r.writes[d] = w
	return w
}

// declWriteKinds are the link rows of a write of a field or a package variable (the writer → the declaration).
var declWriteKinds = map[model.EdgeKind]bool{model.EdgeVFieldWrite: true, model.EdgeVGlobalWrite: true, model.EdgeVGlobalInit: true}

// openWith marks o open for why, keeping the first reason.
func (o *chanOrigin) openWith(why model.Reason) {
	if !o.open {
		o.open, o.why = true, why
	}
}

// value is value v's own origins, followed once: the channels made (allocation) and the declarations read become its
// roots, an end made outside the code the index has facts of (OutsideCode) or a break opens it. Where that end or
// break is an object a library call made fresh (freshRoots: a queue, a channel's shared halves), the call is also a
// made root, for a follow that counts objects the library makes (chanOrigin's made).
func (r *closerOrigins) value(v uint32) (*valueOrigin, error) {
	if vo, ok := r.values[v]; ok {
		return vo, nil
	}
	vo, err := r.originOf(r.ctx, v)
	if err != nil {
		return nil, err
	}
	r.values[v] = vo
	return vo, nil
}

// prefetchFollows computes ahead every value a follow (chanOrigin) from starts reads, wave by wave: the values, then
// the values their declarations' writers store (prefetch), so the follows that run after read them all known.
func (r *closerOrigins) prefetchFollows(starts []uint32) error {
	wave := starts
	for len(wave) > 0 {
		if err := r.prefetch(wave); err != nil {
			return err
		}
		var next []uint32
		for _, v := range wave {
			for _, d := range r.values[v].decls {
				for _, x := range r.declWrites(d).values {
					if _, ok := r.values[x]; !ok {
						next = append(next, x)
					}
				}
			}
		}
		wave = next
	}
	return nil
}

// prefetch computes the origins of values vs not yet known into r.values as one relation (Graph.Relation over
// chan-origins, test code included): a callee entered from many values is expanded once for all of them, each value's
// answer the one it has asked alone (the relation's ORACLE), whatever the values asked with it and their order. The
// relation's partitions are charged to the unit and released as their rows are read; its rows spill to the run's
// scratch over its budget (UseRelations), and its sub-query tabulations are the run's share (r.share), made once
// for every wave. The follow that reads the values (the sync run's event objects) runs after, in its own order.
//
// Before, the values were asked one at a time over one share of sub-query tabulations that lived for the whole run
// (the large project's below 4m44s, sync 2m20s at a 16 GiB claim; a large project's sync 7m57s): a share whose facts a
// later question could not subsume, and which no partition released.
func (r *closerOrigins) prefetch(vs []uint32) error {
	var todo []uint32
	seen := make(map[uint32]bool, len(vs))
	for _, v := range vs {
		if _, ok := r.values[v]; !ok && !seen[v] {
			seen[v] = true
			todo = append(todo, v)
		}
	}
	if len(todo) == 0 {
		return nil
	}
	gr := r.gr
	if gr.relations.lim == nil || gr.relations.scratch == "" {
		return fmt.Errorf("memgraph: the channel origins of %d values need the run's relation limits and scratch (UseRelations)", len(todo))
	}
	r.waves++
	rr, err := gr.Relation(r.ctx, r.q, todo, gr.relations.lim, RelationConfig{Code: WithTestCode, Scratch: gr.relations.scratch,
		Share: r.share})
	if err != nil {
		return fmt.Errorf("memgraph: the channel origins of %d values: %w", len(todo), err)
	}
	prog := gr.progress(r.ctx, "chan origins", len(todo))
	var rows []RelationRow
	settle := func() error {
		if len(rows) == 0 {
			return nil
		}
		v := rows[0].Start
		if err := prog.Item(func() (string, error) {
			return fmt.Sprintf("wave %d, %d values settled in all, %d facts tabulated: %s", r.waves, r.settled,
				rr.Expanded+rr.SubFacts, gr.NodeID(v)), nil
		}); err != nil {
			return err
		}
		r.values[v] = r.originFrom(rows, gr.rowDecls(rows))
		r.settled++
		rows = rows[:0]
		return nil
	}
	err = rr.Each(func(rw RelationRow) error {
		if len(rows) > 0 && rows[0].Start != rw.Start {
			if err := settle(); err != nil {
				return err
			}
		}
		rows = append(rows, rw)
		return nil
	})
	if err == nil {
		err = settle()
	}
	if err := cmpErr(err, rr.Close()); err != nil {
		return err
	}
	for _, v := range todo {
		if _, ok := r.values[v]; !ok {
			// a value whose answer has no row: no channel made, no declaration read, no break
			r.values[v] = r.originFrom(nil, nil)
		}
	}
	gr.prof.Count("chan origin waves", 1)
	gr.prof.Count("chan origin values", int64(len(todo)))
	gr.prof.Count("chan origin facts tabulated", rr.Expanded+rr.SubFacts)
	gr.prof.Count("chan origin values asked alone", rr.Alone)
	gr.prof.Count("chan origin relation partitions", rr.Partitions)
	gr.prof.Count("chan origin relation spilled bytes", rr.SpillBytes)
	if rr.Charged > 0 {
		// what the relation's partition held at the most, and the live heap beside it (run.TabulationCharge)
		gr.prof.TabulationsCharged(irun.TabulationCharge{Charged: rr.Charged, HeapPeak: rr.HeapPeak})
	}
	return nil
}

// originOf is value v's own origins (value): one question over the held graph, reading r's graph, its query and its
// share of sub-query tabulations (the persist run's values, asked as it meets them; the below and sync runs compute
// theirs ahead as a relation, prefetch).
func (r *closerOrigins) originOf(ctx context.Context, v uint32) (*valueOrigin, error) {
	gr := r.gr
	res, err := gr.runRec(ctx, r.q, []uint32{v}, WithTestCode, nil, 0, r.share) // profiled as every question's
	if err != nil {
		return nil, fmt.Errorf("memgraph: the closer run's origins of %s: %w", gr.NodeID(v), err)
	}
	var decls []uint32
	for _, x := range res.Nodes {
		if gr.Kinds[x] == KindDecl {
			decls = append(decls, x)
		}
	}
	slices.Sort(decls)
	return r.originFrom(resultRows(v, res), slices.Compact(decls)), nil
}

// rowDecls are the declarations a value's relation rows reach: the nodes of its ends and breaks that are declarations
// (chan-origins stops at a declaration, an end or a break there), in node order.
func (gr *Graph) rowDecls(rows []RelationRow) []uint32 {
	var out []uint32
	for _, rw := range rows {
		if !rw.Frontier && gr.Kinds[rw.Node] == KindDecl {
			out = append(out, rw.Node)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// originFrom is a value's own origins from its answer's rows (compareRows order: ends, breaks, frontier facts) and the
// declarations it reaches, in node order: the roots, and why it is open, read in that order whichever way the answer
// was computed.
func (r *closerOrigins) originFrom(rows []RelationRow, decls []uint32) *valueOrigin {
	gr := r.gr
	vo := &valueOrigin{decls: decls}
	open := func(why model.Reason, made bool) {
		if !vo.open {
			vo.open, vo.why = true, why
		}
		if !made && !vo.madeOpen {
			vo.madeOpen, vo.madeWhy = true, why
		}
	}
	vo.roots = append(vo.roots, vo.decls...)
	frontier := false
	for _, rw := range rows {
		switch {
		case rw.Frontier:
			frontier = true
		case !rw.Break:
			x := rw.Node
			for _, name := range strings.Split(rw.Text, "; ") {
				switch end := endName(name); {
				case end == "allocation" || end == "function":
					// an object made here, or a function value (a closure made here, a function named): the event's
					// object is that value (objectRoots: ObjClosure); an object a library call makes and an event acts
					// on: the call is its root
					root := x
					if c := gr.madeByEvent(x); end == "allocation" && c != model.NoIndex {
						root = c
					}
					vo.roots = append(vo.roots, root)
				case closerOpenEnds[end]:
					made, ok := gr.freshRoots(x)
					ok = ok && end == "library_result"
					if ok {
						vo.made = append(vo.made, made...)
					}
					open(model.ReasonOutsideCode, ok)
				}
			}
		default:
			// a break at a declaration (its object not known, no writer) or at the state a cell holds at its
			// function's entry, read through a declaration, is no gap here: the declaration is the root of every
			// object's channel, and its writers are followed (chanOrigin)
			if gr.Kinds[rw.Node] == KindDecl || len(vo.decls) > 0 && rw.Text == closerEntryBreak && rw.Reason == model.ReasonNotBuilt {
				continue
			}
			why := rw.Reason
			if why == model.ReasonInvalid {
				why = model.ReasonNotBuilt
			}
			made, ok := gr.freshRoots(rw.Node)
			if ok {
				vo.made = append(vo.made, made...)
			}
			open(why, ok)
		}
	}
	if frontier {
		open(model.ReasonNotBuilt, false)
	}
	if len(vo.roots) == 0 && !vo.open {
		// no channel made and no declaration read, and no break says why: the channel is not known
		open(model.ReasonNotBuilt, false)
	}
	if len(vo.roots)+len(vo.made) == 0 && !vo.madeOpen {
		vo.madeOpen, vo.madeWhy = true, model.ReasonNotBuilt
	}
	return vo
}

// freshRoots are the library calls whose fresh objects value node n is, as its function's facts say (the origin set
// of an operand that is n, or of n's own value): a call's result its rule says is fresh (ObjFresh: a queue a
// constructor makes), or the interior object of one under a declared cell (a channel's two halves, which its rule
// says are one shared object: catalog.Result.Shared), rooted at the call. ok false when n is no op of a function
// with facts, no such row names it, or some object it may be is no such object.
func (gr *Graph) freshRoots(n uint32) ([]uint32, bool) {
	f, i, ok := gr.opOf(n)
	if !ok || f.x == nil {
		return nil, false
	}
	o := &f.x.Objects
	if f.b.Ops.Kind[i] == model.OpCall {
		// the call itself: the object it gives is fresh when its facts say so (a library constructor's result held
		// in a local, Python's ch = queue.Queue(1)); no origin row names the call's own value
		for ob := range o.Kind {
			if o.Kind[ob] == model.ObjResult && uint32(o.Op[ob]) == i {
				if o.Flags[ob]&model.ObjFresh == 0 {
					return nil, false
				}
				return []uint32{n}, true
			}
		}
	}
	set, found := model.SetID(0), false
	og := &f.x.Origins
	for r := range og.Op {
		if uint32(og.Op[r]) == i && og.Operand[r] == model.OperandSelf {
			set, found = og.Set[r], true
			break
		}
		if v, ok := f.b.CallOperand(og.Op[r], og.Operand[r]); ok && uint32(v) == i && og.Operand[r] != model.OperandSelf {
			set, found = og.Set[r], true
			break
		}
	}
	if !found {
		return nil, false
	}
	call := func(ob uint32) (uint32, bool) {
		if o.Kind[ob] != model.ObjResult || o.Flags[ob]&model.ObjFresh == 0 {
			return 0, false
		}
		c := uint32(o.Op[ob])
		if f.b.Ops.Kind[c] == model.OpExtract {
			c = uint32(f.b.Ops.A[c])
		}
		return f.value(c), true
	}
	obs, closed := members(f.x, set)
	if !closed || len(obs) == 0 {
		return nil, false
	}
	var out []uint32
	for _, ob := range obs {
		if c, ok := call(ob); ok {
			out = append(out, c)
			continue
		}
		if o.Kind[ob] != model.ObjInterior || o.KeyKind[ob] != model.PartitionField {
			return nil, false
		}
		parents, closed := members(f.x, o.Parent[ob])
		if !closed || len(parents) == 0 {
			return nil, false
		}
		for _, p := range parents {
			c, ok := call(p)
			if !ok {
				return nil, false
			}
			out = append(out, c)
		}
	}
	return out, true
}

// storedOperand is the value write node w stores (its operand of role RoleStored).
func (gr *Graph) storedOperand(w uint32) (uint32, bool) {
	found, ok := uint32(0), false
	gr.Rev.Edges(w, graphaccess.FamOperand, func(k uint32) {
		if model.OperandRole(gr.Rev.Aux[k]) == model.RoleStored && !ok {
			found, ok = gr.Rev.To[k], true
		}
	})
	return found, ok
}

// endName is the end name of an answer's end text ("name: detail").
func endName(s string) string {
	for i := range len(s) {
		if s[i] == ':' {
			return s[:i]
		}
	}
	return s
}

// chanType reports whether type row t of b is a channel type.
func chanType(b *model.Body, t model.TypeIx) bool {
	return int(t) < len(b.Types.Kind) && b.Types.Kind[t] == model.TypeChan
}
