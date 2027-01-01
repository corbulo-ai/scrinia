package memgraph

import (
	"cmp"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"maps"
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// What runs below a call, for the query-time call decisions ("a call that may have changed
// it"): at a call on a cell read's other-code chain the question decides (call, the read's key) from the call layer
// and link's writer rows, never from a per-read row:
//   - Open, with the reason, when what runs below is not known: a call with an across gap row and no library rows,
//     an open dispatch node, an opaque op, a callable without facts; a library memory write below the
//     call (it carries no key: whether it writes the read's cell is not decided, ReasonNoPointsTo); no declaration
//     row naming the read's key and a synchronising call, or repository code below that writes a variable several
//     objects share or library memory (model.BelowWritesShared, BelowLibWrite: ReasonNoPointsTo);
//   - written below, when a writer of the read's key (a field's, package variable's, collection's or channel's
//     write; never a write into an object its own callable creates, freshWrite) runs below the call on the call
//     layer (static rows, dispatch candidates and local function-value callees; never through a spawn), or in a callable a spawn
//     reaches when anything below can synchronise (a catalogued lock, join, acquire or atomic call) — a writer the
//     read's own steps deliver through the call (route (a), stepped) is not one;
//   - otherwise the call does not write the read's cell.
// The writers are the break's far side, named and never stepped. What runs below a call is the generation's below
// run (model.BelowRecord, held in below_held.go): the decision reads the record of the call's targets in one hop, and
// names the writers by descending only into callees whose key set holds the read's key (ownersFrom).

// callDecision is what one call decides for one read's key (spec 8 §1.2): Open with reason (ReasonInvalid: known),
// and the writers of the key that run below it by a route the read's own steps do not deliver.
type callDecision struct {
	site    uint32
	key     uint32 // the read's first key node (noRead: none), the break's identity beside the call
	reason  model.Reason
	writers []uint32
	unnamed bool // the op is no call, and no row names the code it runs for its operands
}

func (d callDecision) breaks() bool { return d.reason != model.ReasonInvalid || len(d.writers) > 0 }

// decideCallWith completes call decision d (its site an op's call) for a read of declaration keys keys: delivered
// are the write values the read's own steps into the call deliver, libBound whether a library rule binds the read
// through it, made whether the call may make the read's object.
func (gr *Graph) decideCallWith(d callDecision, keys []uint32, delivered map[uint32]bool, libBound, made bool) callDecision {
	site := d.site
	if len(keys) > 0 {
		d.key = keys[0]
	}
	d.reason = gr.belowAt(site)
	synced := gr.syncAt[site] || gr.anyTarget(site, func(t uint32) bool { return gr.belowFlag(t, model.BelowSyncs) })
	if d.reason == model.ReasonInvalid && len(keys) == 0 && (synced || gr.anyTarget(site, gr.sharedWriteBelow)) {
		d.reason = model.ReasonNoPointsTo // code below writes shared memory and no declaration row names the read's key
	}
	libSpawned := gr.below.rec != nil && gr.below.rec.Head.LibSpawned != 0
	if d.reason == model.ReasonInvalid && len(keys) > 0 && (gr.writesMemory(site) && !libBound ||
		gr.anyTarget(site, func(t uint32) bool { return gr.belowFlag(t, model.BelowLibWrite) }) || synced && libSpawned) {
		d.reason = model.ReasonNoPointsTo // a library memory write below carries no key (spec 8 §2.1a, S4 correction E)
	}
	if len(keys) == 1 {
		// one key: the decision's writers are the key's writers below the call, shared by every decision at the call
		// that delivers none of them
		ws := gr.writersBelow(site, keys[0], synced).of(made)
		if !anyIn(ws, delivered) {
			if len(ws) > 0 {
				d.writers = ws[:len(ws):len(ws)] // read only: an append copies
			}
			return d
		}
	}
	seen := map[uint32]bool{}
	for _, k := range keys {
		for _, w := range gr.writersBelow(site, k, synced).of(made) {
			if !seen[w] && !delivered[w] {
				seen[w] = true
				d.writers = append(d.writers, w)
			}
		}
	}
	sort.Slice(d.writers, func(a, b int) bool {
		if oa, ob := gr.Owner[d.writers[a]], gr.Owner[d.writers[b]]; oa != ob {
			return oa < ob
		}
		return d.writers[a] < d.writers[b]
	})
	return d
}

// anyIn reports whether a node of ws is in set.
func anyIn(ws []uint32, set map[uint32]bool) bool {
	if len(set) == 0 {
		return false
	}
	for _, w := range ws {
		if set[w] {
			return true
		}
	}
	return false
}

// keyWritersBelow are the writers of one key that run below one call (callDecision.writers before a read's own
// deliveries are taken out), in (owner, writer) order, each once: all of them, and those that are no fresh write
// (freshWrite), the writers of a call that cannot make the read's object.
type keyWritersBelow struct {
	all, kept []uint32
}

// of are the writers a decision takes: all when the call may make the read's object, else kept.
func (kw *keyWritersBelow) of(made bool) []uint32 {
	if made {
		return kw.all
	}
	return kw.kept
}

// writersBelow are key node k's writers below call value site (synced: something below it can synchronise, so a
// writer in a callable a spawn reaches runs too), held per (site, key) while the record is held: they read only the
// record, the closed function-value calls and link's writer rows. A decision is made per (memory node, read) and
// every read of the key at the call shares them: made per decision, a popular field's writers below a call high in
// the call graph were listed again for each read reaching it (the below run's callee queries on Kubernetes held 5 GB
// of such lists and spent 28% of their time making them).
func (gr *Graph) writersBelow(site, k uint32, synced bool) *keyWritersBelow {
	c := gr.below.writers
	if c == nil {
		return gr.writersBelowOnce(site, k, synced)
	}
	key := uint64(site)<<32 | uint64(k)
	if kw, ok := c.Load(key); ok {
		return kw.(*keyWritersBelow)
	}
	made := gr.writersBelowOnce(site, k, synced)
	kw, loaded := c.LoadOrStore(key, made)
	if !loaded { // held while the record is: a lifetime cache (life_charge.go), returned when the record is dropped
		gr.below.memoGrew(gr, keyWritersEntryBytes+keyWritersBelowBytes+4*int64(cap(made.all)+cap(made.kept)))
	}
	return kw.(*keyWritersBelow)
}

// keyWritersBelowBytes is a keyWritersBelow's record, without its lists.
var keyWritersBelowBytes = capacity.SizeOf[keyWritersBelow]()

// writersBelowOnce is writersBelow's answer, computed.
func (gr *Graph) writersBelowOnce(site, k uint32, synced bool) *keyWritersBelow {
	gr.prof.Count("call decisions' writer lists made", 1)
	below := gr.writersOwnersBelow(site, k)
	kw := &keyWritersBelow{}
	// a writer runs below the call before it is asked whether it writes only fresh objects: a key's writers are
	// every write of it in the repository, and freshWrite reads the writer's origin set, so asking it of writers
	// that do not run below made each call on a trajectory cost the key's whole writer population (jq
	// src/compile.c:454: 60% of an origins answer's time)
	take := func(w uint32) {
		if n := len(kw.all); n > 0 && kw.all[n-1] == w {
			return // a writer's second row into the key (rows are in (owner, writer) order)
		}
		kw.all = append(kw.all, w)
		if !gr.freshWrite(w) {
			kw.kept = append(kw.kept, w)
		}
	}
	rows := gr.keyWriterRows(k)
	switch {
	case synced:
		// a writer in a callable a spawn reaches runs too: every row is asked
		for _, kw := range rows {
			if below[kw.owner] || gr.belowFlag(kw.owner, model.BelowSpawned) {
				take(kw.w)
			}
		}
	case len(below) < len(rows):
		// the callables below are fewer than the key's writers: each one's rows, found by its owner, in owner order
		owners := slices.Sorted(maps.Keys(below))
		for _, g := range owners {
			i, _ := slices.BinarySearchFunc(rows, g, func(kw keyWriter, g uint32) int { return cmp.Compare(kw.owner, g) })
			for ; i < len(rows) && rows[i].owner == g; i++ {
				take(rows[i].w)
			}
		}
	default:
		for _, kw := range rows {
			if below[kw.owner] {
				take(kw.w)
			}
		}
	}
	return kw
}

// keyWriter is one writer row of a key node (link's write rows into it: keyWriteKinds, never a call's part row): the
// writer and its owner. A key's rows are sorted by owner then writer, so a call decision takes the rows of the
// callables below the call by their owner, not every writer of the key (a popular field's writers, scanned per
// call decided, were 39% of a sync run's time).
type keyWriter struct {
	owner, w uint32
}

// keyWriterRows are key node k's writer rows (keyWriter), made once per load: the link rows they come from are the
// load's and never change.
func (gr *Graph) keyWriterRows(k uint32) []keyWriter {
	if rows, ok := gr.keyWriters.Load(k); ok {
		return rows.([]keyWriter)
	}
	var rows []keyWriter
	gr.Rev.Edges(k, graphaccess.FamLink, func(e uint32) {
		if keyWriteKinds[gr.Rev.Kind[e]] && gr.Rev.Aux[e]&model.AuxPartCall == 0 {
			rows = append(rows, keyWriter{owner: gr.Owner[gr.Rev.To[e]], w: gr.Rev.To[e]})
		}
	})
	slices.SortFunc(rows, func(a, b keyWriter) int { return cmp.Or(cmp.Compare(a.owner, b.owner), cmp.Compare(a.w, b.w)) })
	got, loaded := gr.keyWriters.LoadOrStore(k, rows)
	if !loaded {
		gr.lifeGrew(keyWritersBytes(rows)) // held for the graph's life: charged to its holder (life_charge.go)
	}
	return got.([]keyWriter)
}

// resultDelivered adds to delivered the write values the question's steps from cell read read's entry into the call
// at other-code node n deliver: what its callees left in the objects of the read's cells the call's result names
// (memcall.go resultCells).
func (r *run) resultDelivered(n, read uint32, delivered map[uint32]bool) {
	gr := r.gr
	if read == noRead || gr.Kinds[read] != KindValue || gr.Owner[read] != gr.Owner[n] {
		return
	}
	f, site := gr.fns[gr.Owner[n]], gr.writeValue(n)
	for _, rc := range r.objFn(gr.Owner[n]).reads[read] {
		c := cellKey{owner: gr.Owner[n], set: rc.set, v: cellbind.VarOf(f.x, rc.part), read: read}
		r.resultCells(f, c, func(to, s, _ uint32) {
			if s == site {
				gr.deliveredWrites(to, delivered)
			}
		}, func(cellKey, uint32, uint32, model.Reason) {})
	}
}

// callSite starts the decision of other-code node n: done when n is at no call (NotBuilt), at an opaque op (its reason) or
// at an op that is no call where no row names the code it runs (open) or the question's own steps go into it (a function
// ranged over). One whose code link names is decided as a call of it.
func (gr *Graph) callSite(n uint32) (callDecision, bool) {
	site := gr.writeValue(n)
	d := callDecision{site: site, key: noRead}
	if site == n || gr.Kinds[site] != KindValue {
		d.reason = model.ReasonNotBuilt // an other-code node at no op: what it stands for is not known
		return d, true
	}
	if k := gr.Op[site]; k == model.OpOpaqueValue && !gr.codeValue(site) {
		return d, true // one value of an expression whose calls are ops of their own: it runs none itself
	} else if k == model.OpOpaqueCall || k == model.OpOpaqueStmt || k == model.OpOpaqueValue {
		d.reason = model.ReasonNotBuilt
		if gr.Why[site] != model.ReasonInvalid {
			d.reason = gr.Why[site]
		}
		return d, true
	}
	if f, i, ok := gr.opOf(site); gr.Op[site] != model.OpCall {
		switch {
		case !ok || runsUnstated(f.b, i) || gr.implicitUnknown(site):
			d.reason, d.unnamed = model.ReasonOpenDispatch, true
			return d, true
		case f.b.Ops.IteratesFunction(int(i)):
			return d, true // the question's own steps go into the function ranged over and back out of it
		}
	}
	return d, false
}

// codeValue reports whether not-modelled value site stands for code (codeNotModelled), which may run anything.
func (gr *Graph) codeValue(site uint32) bool {
	f, i, ok := gr.opOf(site)
	if !ok {
		return true
	}
	r, o := uint32(f.b.Ops.A[i]), &f.b.Opaques
	return r >= uint32(len(o.Kind)) || codeNotModelled[o.Kind[r]]
}

// implicitUnknown reports whether the callable the language runs for op value site is not known: its row leads to the
// opaque sink (link: an operand of no named type may run any).
func (gr *Graph) implicitUnknown(site uint32) bool {
	if gr.Flags[site]&FlagImplicitCall == 0 {
		return false
	}
	unknown := false
	gr.Fwd.Edges(site, graphaccess.FamLink, func(e uint32) {
		if callKinds[gr.Fwd.Kind[e]] && gr.Fwd.Aux[e]&model.AuxImplicit != 0 {
			dk, ok := gr.Decl(gr.Fwd.To[e])
			unknown = unknown || ok && dk.Ext == model.LinkUnitOpaque
		}
	})
	return unknown
}

// runsUnstated reports whether op i of b, at an other-code node, runs code no row names: whoever resumes a generator runs
// between its yield and the next op, and an op of ownCodeKinds is at such a node only when it may run code of an
// operand's own (derive across, uses.go). Link names that code for a marked member access or iteration step alone
// (statedKinds: no row there says that none runs), and for a function ranged over.
func runsUnstated(b *model.Body, i uint32) bool {
	o := &b.Ops
	switch k := o.Kind[i]; {
	case k == model.OpYield:
		return true
	case (k == model.OpOperator || k == model.OpConvert) && o.Prov[i].Why == model.ReasonUncheckedType:
		return false // its operands are primitives by their declared types (a language that does not check them)
	case k == model.OpAwait:
		return o.Flags[i]&model.OpOverloadable != 0
	case statedKinds[k] && o.Flags[i]&model.OpOverloadable != 0, o.IteratesFunction(int(i)),
		k == model.OpIterNext && model.IterSource(o.Sub[i]) == model.IterChannel:
		return false
	default:
		return ownCodeKinds[k]
	}
}

// statedKinds are the op kinds link writes the implicit call rows of, where the op is marked (link's implicit).
var statedKinds = map[model.OpKind]bool{model.OpFieldRead: true, model.OpFieldWrite: true, model.OpIterNext: true}

// ownCodeKinds are the op kinds that may run code of an operand's own: an accessor or index method, an operator method, a
// conversion, an iterator, a key's text, hash or comparison.
var ownCodeKinds = map[model.OpKind]bool{model.OpFieldRead: true, model.OpFieldWrite: true, model.OpElemRead: true,
	model.OpElemWrite: true, model.OpSlice: true, model.OpInvalidate: true, model.OpOperator: true, model.OpConvert: true,
	model.OpIterNext: true, model.OpConstructCollection: true, model.OpChanMake: true, model.OpAddrElem: true}

// decideCallFor decides other-code node n for the read or cell a fact carries: a caller's cell (memcaller.go) by
// its read's keys, the writes the question's own steps into the call deliver (memcall.go), and its own set.
func (r *run) decideCallFor(n, read uint32) callDecision {
	k := [2]uint32{n, read}
	if d, ok := r.decided[k]; ok {
		return d
	}
	d := r.decideCallOnce(n, read)
	if r.decided == nil {
		r.decided = map[[2]uint32]callDecision{}
	}
	r.decided[k] = d
	return d
}

// decideCallOnce is decideCallFor's decision, made once per (n, read) in a question.
func (r *run) decideCallOnce(n, read uint32) callDecision {
	gr := r.gr
	c, ok := gr.cellAt(read)
	if ok && c.role == cellEntered {
		return callDecision{site: gr.writeValue(n), key: noRead} // a callee's cell: the decision is the caller's, at its call
	}
	own := read // the read whose own cells are asked about: read itself, or the one whose cell read is
	if ok && c.role == cellOwn {
		own, ok = c.read, false
	}
	at := own
	if ok {
		at = c.read
	}
	if d, copied := gr.copyWrite(n, at); copied {
		return d
	}
	if ok && c.hidden || !ok && r.contained(own) && !r.creates(own, gr.writeValue(n)) {
		// no other code before it can reach the objects; or the read's objects are a call's fresh result its function
		// never handed on (memcontained.go): no call but the one making them reaches them
		return callDecision{site: gr.writeValue(n), key: noRead}
	}
	delivered := map[uint32]bool{} // the write values the question's own steps into the call deliver (memcall.go)
	if a, ks := r.cellCallEdges(fact{node: n, read: read}); a != nil {
		for _, k := range ks {
			gr.deliveredWrites(a.To[k], delivered)
		}
	}
	libBound := false // the question's own step at the call reaches a library write of the cell (memlib.go)
	if a, ks := r.libCellEdges(fact{node: n, read: read}); a != nil {
		for _, k := range ks {
			delivered[a.To[k]] = true
			libBound = true
		}
	}
	if !ok {
		r.resultDelivered(n, own, delivered)
	}
	d, done := gr.callSite(n)
	if done {
		if d.unnamed && !r.codeHas(n, own, c, ok) {
			d.reason = model.ReasonInvalid // whatever it runs, that code cannot have the object
		}
		return d
	}
	if !ok {
		return gr.decideCallWith(d, gr.keyNodes(own), delivered, libBound, gr.mayMake(own, d.site))
	}
	return gr.decideCallWith(d, gr.keyNodes(c.read), delivered, libBound, gr.setMayMake(c.owner, c.set, d.site))
}

// codeHas reports whether the code the op at other-code node n runs for its operands may have an object of the cell c, or,
// carried false, of the cells of read own (an operand
// is or holds one, or other code may have one there: elsewhere); a cell whose objects are not stated may be any object's.
func (r *run) codeHas(n, own uint32, c cellKey, carried bool) bool {
	gr := r.gr
	at := func(owner uint32, set model.SetID, v cellbind.Var) bool {
		f := gr.fns[owner]
		if owner != gr.Owner[n] || f.x.Sets.Reason[set] != model.ReasonInvalid {
			return true
		}
		left := cellbind.Members(f.x, set)
		op := gr.Local(gr.writeValue(n))
		return len(left) == 0 || r.handed(f, op, cellbind.Cell{Var: v, Set: set}, left) ||
			slices.ContainsFunc(left, func(m uint32) bool { return r.elsewhere(f, m, op) })
	}
	if carried {
		return at(c.owner, c.set, c.v)
	}
	if own == noRead || gr.Kinds[own] != KindValue || gr.Owner[own] != gr.Owner[n] {
		return true
	}
	reads := r.objFn(gr.Owner[own]).reads[own]
	for _, rc := range reads {
		if at(gr.Owner[own], rc.set, cellbind.VarOf(gr.fns[gr.Owner[own]].x, rc.part)) {
			return true
		}
	}
	return len(reads) == 0
}

// copyWrite is the decision at other-code node n of a copy of another object's members (OpCopyMembers), which names no
// member it writes: it may write what read reads, unless it leaves out the member read names. false: n is at another op.
func (gr *Graph) copyWrite(n, read uint32) (callDecision, bool) {
	site := gr.writeValue(n)
	f, i, ok := gr.opOf(site)
	if !ok || f.b.Ops.Kind[i] != model.OpCopyMembers {
		return callDecision{}, false
	}
	d := callDecision{site: site, key: noRead, reason: model.ReasonNoPointsTo}
	if read == noRead {
		return d, true
	}
	if name, ok := gr.memberName(read); ok && name != "" && gr.copyExcludes(site, name) {
		d.reason = model.ReasonInvalid
	}
	return d, true
}

// callCandidates are the far side of call decision d at node n: the writers, grouped by writing function (sorted
// by owner), and for an Open decision the call's targets.
func (gr *Graph) callCandidates(n uint32, d callDecision) []ResEdge {
	out := make([]ResEdge, 0, len(d.writers))
	for _, w := range d.writers {
		out = append(out, ResEdge{From: n, To: w, Via: viaWrittenBelow, Candidate: true})
	}
	if d.reason != model.ReasonInvalid {
		gr.callTargets(d.site, func(t uint32) {
			out = append(out, ResEdge{From: n, To: t, Via: "call target", Candidate: true})
		})
	}
	return out
}

// sharedWriteBelow reports whether repository code at or below call-layer node t may write a cell no declaration key
// names: it writes a variable several objects share or library memory (model.BelowWritesShared, BelowLibWrite). A
// node the held record does not cover is taken to write.
func (gr *Graph) sharedWriteBelow(t uint32) bool {
	if !gr.layerCode(t) {
		return false
	}
	r := gr.below.rec
	return r == nil || int(t) >= len(r.Flags) || r.Flags[t]&(model.BelowWritesShared|model.BelowLibWrite) != 0
}

// viaWrittenBelow is the far-side edge kind from a call to a write of the read's key below it.
const viaWrittenBelow = "written below the call"

// writesMemory reports whether call value site has a library rule row writing memory through an operand.
func (gr *Graph) writesMemory(site uint32) bool {
	found := false
	gr.Fwd.Edges(site, graphaccess.FamLibrary, func(k uint32) {
		found = found || model.LibraryEnd(gr.Fwd.Aux[k]>>24) == model.EndMemory
	})
	return found
}

// noRule reports whether op i of f is a call with an across gap row and no library rows that state what it does: no
// facts of its callee's code and no catalogue rule of it (a library call whose rule states its hops has rows, and
// writes only what they state). Rows at a call whose callee rests on a declared type the run time does not check (an
// UncheckedType gap) are its declared callee's candidates: the callee may be another, which may write anything, so
// they state nothing it does not do.
func (gr *Graph) noRule(f *fnInfo, i uint32) bool {
	if v := f.value(i); gr.Flags[v]&FlagGap == 0 {
		return gr.unnamedCallee(f, v)
	}
	for r, op := range f.x.Gaps.Op {
		if uint32(op) == i && f.x.Gaps.Reason[r] == model.ReasonUncheckedType {
			return true
		}
	}
	lo, hi := cellbind.LibRows(f.x, i)
	return lo == hi
}

// unnamedCallee reports whether call value v of f is a call through a value whose callees no row names: its fallback
// row is all there is of it (Rust's for_each on a value of no established type), and no question resolves it across
// functions (FlagIndirect).
func (gr *Graph) unnamedCallee(f *fnInfo, v uint32) bool {
	if gr.Op[v] != model.OpCall || gr.Flags[v]&FlagIndirect != 0 || !gr.hasFallback(v) {
		return false
	}
	lo, hi := cellbind.LibRows(f.x, gr.Local(v))
	return lo == hi && !gr.anyTarget(v, func(uint32) bool { return true })
}

// freshWrite reports whether write value w writes only objects its own callable creates (its base's origin set is
// closed and every member an allocation there): an object made while the call runs is none of the read's objects
// unless the call returned it (mayMake) — a read whose object is read from state after the call keeps its
// declaration row (R3), where such a write is a candidate.
func (gr *Graph) freshWrite(w uint32) bool {
	if gr.Kinds[w] != KindValue || int(gr.Owner[w]) >= len(gr.fns) {
		return false // no callable's value (a package variable's initialiser is a declaration's)
	}
	f := gr.fns[gr.Owner[w]]
	if f == nil || f.absent || gr.Kinds[w] != KindValue {
		return false
	}
	set, ok := cellbind.WriteSet(f.b, f.x, gr.Local(w))
	if !ok || f.x.Sets.Reason[set] != model.ReasonInvalid {
		return false
	}
	ms := cellbind.Members(f.x, set)
	for _, m := range ms {
		if f.x.Objects.Kind[m] != model.ObjAlloc {
			return false
		}
	}
	return len(ms) > 0
}

// mayMake reports whether the call at value site may have made read value r's object: the read's base set is not
// known (not closed, or no row), or a member is a result of that call. Only where it cannot is a write into an
// object a callee below creates no writer of the read's object (freshWrite).
func (gr *Graph) mayMake(r, site uint32) bool {
	f := gr.fns[gr.Owner[r]]
	if f == nil || f.absent || gr.Owner[site] != gr.Owner[r] {
		return true
	}
	at, slot := gr.readBase(f, r)
	set, ok := cellbind.OriginSet(f.x, at, slot)
	if gr.Kinds[r] == KindLibPassed {
		set, ok = passedSet(f.x, at, f.passed[r-f.off[8]])
	}
	if !ok || f.x.Sets.Reason[set] != model.ReasonInvalid {
		return true
	}
	return gr.setMayMake(gr.Owner[r], set, site)
}

// setMayMake reports whether call value site may make an object of set, a closed set of callable owner's: one of
// its objects is the call's result.
func (gr *Graph) setMayMake(owner uint32, set model.SetID, site uint32) bool {
	f := gr.fns[owner]
	if f == nil || f.absent || gr.Owner[site] != owner {
		return true
	}
	for _, m := range cellbind.Members(f.x, set) {
		if f.x.Objects.Kind[m] == model.ObjResult && cellbind.ResultCall(f.b, f.x.Objects.Op[m]) == gr.Local(site) {
			return true
		}
	}
	return false
}

// deliveredWrites adds to out the write values a made step's far node n delivers: n's own write, and every write
// the callee's chain reaches back from n as origins steps it — through a merge's inputs (a conditional write meets
// the state it may leave at the exit join) and past a write that does not replace the cell (a Prev row not Strong).
func (gr *Graph) deliveredWrites(n uint32, out map[uint32]bool) {
	seen := map[uint32]bool{}
	stack := []uint32{n}
	for len(stack) > 0 {
		m := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if seen[m] {
			continue
		}
		seen[m] = true
		out[gr.writeValue(m)] = true
		if gr.Kinds[m] != KindMemory {
			continue
		}
		switch mk, _, _, _ := gr.MemNode(m); mk {
		case model.MemMerge:
			gr.Fwd.Edges(m, graphaccess.FamMemMerge, func(e uint32) { stack = append(stack, gr.Fwd.To[e]) })
		case model.MemDef:
			gr.Fwd.Edges(m, graphaccess.FamPrev, func(e uint32) {
				if gr.Fwd.Flag[e] == 0 {
					stack = append(stack, gr.Fwd.To[e])
				}
			})
		case model.MemEntry, model.MemInvalid: // the callee's entry: nothing of its own before it
		}
	}
}

// writeValue is the value of the write op memory node n is defined at (n itself when it is no MemDef).
func (gr *Graph) writeValue(n uint32) uint32 {
	if gr.Kinds[n] != KindMemory {
		return n
	}
	if mk, ref, _, _ := gr.MemNode(n); mk == model.MemDef {
		return gr.fns[gr.Owner[n]].value(ref)
	}
	return n
}

// keyNodes are the key nodes link's rows name for read value v (a field's, package variable's, collection's or
// channel's), sorted.
func (gr *Graph) keyNodes(v uint32) []uint32 {
	var out []uint32
	gr.Rev.Edges(v, graphaccess.FamLink, func(e uint32) {
		if keyReadKinds[gr.Rev.Kind[e]] {
			out = append(out, gr.Rev.To[e])
		}
	})
	sort.Slice(out, func(a, b int) bool { return out[a] < out[b] })
	return out
}
