package memgraph

import (
	"cmp"
	"container/heap"
	"context"
	"fmt"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The sync run's objects and held locks (model.SyncRecord; the closer decisions are closer_run.go's, over the same
// closerOrigins: one follow of each value per run).
//
// An event row's object is its operand's roots (closerOrigins.chanOrigin: the values making it, the fields and package
// variables it is read from, their writers followed in turn). A held lock is named, in the function holding it, by
// what it is reached from (its anchor) and the field it is of: the function's facts (AcrossFacts.Origins, Objects,
// Sets) say which object the lock operand is — a package variable's storage (anchor global), what a parameter points
// to (anchor param), another object of the function (anchor object), or a field of one of those (its key). A lock
// operand that is not exactly one object, or a field of not exactly one object, is taken by no event: it is not
// held (dropping is the sound direction of a must answer).

// syncItem is one held lock in one function.
type syncItem struct {
	root   uint32 // the event's one root; NoIndex when its roots are not one node
	anchor model.SyncAnchor
	pos    uint32 // AnchorParam: the parameter's position (NoIndex the receiver); AnchorObject: the ObjectTable row
	key    model.KeyHash
	shared bool   // a read lock
	taken  uint32 // the lock event's op node taking it (the least of the paths' events)
}

func (x syncItem) same(y syncItem) bool {
	return x.anchor == y.anchor && x.pos == y.pos && x.key == y.key && x.shared == y.shared
}

func compareItems(x, y syncItem) int {
	return cmp.Or(cmp.Compare(x.anchor, y.anchor), cmp.Compare(x.pos, y.pos), slices.Compare(x.key[:], y.key[:]),
		cmp.Compare(boolInt(x.shared), boolInt(y.shared)), cmp.Compare(x.root, y.root))
}

// itemSet is a sorted set of held locks; nil is "not reached yet" (the top of the must lattice) only where a function
// says so, never in a stored row.
type itemSet []syncItem

func (s itemSet) has(x syncItem) bool {
	return slices.ContainsFunc(s, x.same)
}

// meet is the locks both s and t hold, each named by the least of its taking events.
func meet(s, t itemSet) itemSet {
	out := itemSet{}
	for _, x := range s {
		if i := slices.IndexFunc(t, x.same); i >= 0 {
			x.taken = min(x.taken, t[i].taken)
			out = append(out, x)
		}
	}
	return out
}

func (s itemSet) with(x syncItem) itemSet {
	if s.has(x) {
		return s
	}
	out := append(slices.Clone(s), x)
	slices.SortFunc(out, compareItems)
	return out
}

func (s itemSet) without(drop func(syncItem) bool) itemSet {
	out := itemSet{}
	for _, x := range s {
		if !drop(x) {
			out = append(out, x)
		}
	}
	return out
}

func (s itemSet) equal(t itemSet) bool {
	return slices.EqualFunc(s, t, func(x, y syncItem) bool { return x.same(y) && x.root == y.root && x.taken == y.taken })
}

// syncFn is one function's facts the held-lock pass reads, indexed once.
type syncFn struct {
	c       uint32
	f       *fnInfo
	origins map[[2]uint32]model.SetID // (op, operand) → the operand's origin set
	events  map[model.OpIx][]int      // op → its event rows
	roots   map[int][]uint32          // event row → its roots
	decided map[int]bool              // event row → its roots are all of it
	paramOf map[uint32]uint32         // OpParam op → its position (NoIndex the receiver)
	own     *ownership                // the run's owned-parameter relation (sync_owned.go)
}

// lockKinds are the events taking (true) or giving back (false) a lock, and whether it is a read lock.
var lockKinds = map[model.EventKind][2]bool{
	model.EventLockAcquire: {true, false}, model.EventLockRelease: {false, false},
	model.EventRLockAcquire: {true, true}, model.EventRLockRelease: {false, true},
}

// tryLockKinds are the events taking a lock only where the call returns true.
var tryLockKinds = map[model.EventKind]bool{model.EventLockTryAcquire: false, model.EventRLockTryAcquire: true}

// accessOps are the accesses of shared state a held row is stored at, with their base operand (NoIndex: none, a
// package variable).
var accessOps = map[model.OpKind]uint32{
	model.OpFieldRead: 0, model.OpFieldWrite: 0, model.OpElemRead: 0, model.OpElemWrite: 0, model.OpInvalidate: 0,
	model.OpGlobalRead: model.NoIndex, model.OpGlobalWrite: model.NoIndex,
}

// single is the one object set s of function facts x names, when it is closed and has exactly one member.
func single(x *model.AcrossFacts, s model.SetID) (uint32, bool) {
	t := &x.Sets
	if int(s) >= len(t.Root) || t.Reason[s] != model.ReasonInvalid || t.Root[s] == model.NoIndex {
		return 0, false
	}
	n := t.Root[s]
	if t.Left[n] != model.NoIndex {
		return 0, false
	}
	return t.Key[n], true
}

// members are set s's object rows; closed reports whether they are all of it.
func members(x *model.AcrossFacts, s model.SetID) (out []uint32, closed bool) {
	t := &x.Sets
	if int(s) >= len(t.Root) {
		return nil, false
	}
	var walk func(n uint32)
	walk = func(n uint32) {
		if n == model.NoIndex {
			return
		}
		if t.Left[n] == model.NoIndex {
			out = append(out, t.Key[n])
			return
		}
		walk(t.Left[n])
		walk(t.Right[n])
	}
	walk(t.Root[s])
	return out, t.Reason[s] == model.ReasonInvalid
}

// anchorOf is what object row ob of function sf is reached from, as a lock's anchor: a package variable's storage,
// what a parameter points to, or the function's object itself.
func (sf *syncFn) anchorOf(ob uint32) (anchor model.SyncAnchor, pos uint32) {
	o := &sf.f.x.Objects
	if o.Kind[ob] == model.ObjGlobal {
		return model.AnchorGlobal, model.NoIndex
	}
	if p, ok := sf.paramOf[uint32(o.Op[ob])]; ok && o.Kind[ob] == model.ObjParam {
		return model.AnchorParam, p
	}
	return model.AnchorObject, ob
}

// lockItem is the lock event row r of op i takes or gives back, when its operand is exactly one object (or a field of
// exactly one object).
func (sf *syncFn) lockItem(i model.OpIx, r int, shared bool) (syncItem, bool) {
	ev := &sf.f.x.Events
	if ev.Operand[r] == model.NoIndex || ev.Field[r] != model.NoStr {
		return syncItem{}, false
	}
	set, ok := sf.origins[[2]uint32{uint32(i), ev.Operand[r]}]
	if below, on := eventBelow(ev, r); on {
		set, ok = below, true // the lock the operand points at (a guard's)
	}
	if !ok {
		return syncItem{}, false
	}
	ob, ok := single(sf.f.x, set)
	if !ok {
		return syncItem{}, false
	}
	it := syncItem{root: model.NoIndex, shared: shared, taken: sf.f.value(uint32(i))}
	if rs := sf.roots[r]; len(rs) == 1 {
		it.root = rs[0]
	}
	o := &sf.f.x.Objects
	if o.Kind[ob] == model.ObjInterior || o.Kind[ob] == model.ObjRead {
		// a field of an object (held in place, or a pointer read from it): reached from that object by the field
		parent, ok := single(sf.f.x, o.Parent[ob])
		if !ok {
			return syncItem{}, false
		}
		it.anchor, it.pos = sf.anchorOf(parent)
		it.key = o.Key[ob]
		return it, true
	}
	it.anchor, it.pos = sf.anchorOf(ob)
	return it, true
}

// sameAs is whether access i (its base operand base; NoIndex for a package variable) is of held lock x's anchor.
func (sf *syncFn) sameAs(i model.OpIx, base uint32, x syncItem) model.SyncSame {
	if x.anchor == model.AnchorGlobal {
		return model.SameYes // one lock wherever it is held
	}
	if base == model.NoIndex {
		return model.SameNotDecided
	}
	set, ok := sf.origins[[2]uint32{uint32(i), base}]
	if !ok {
		return model.SameNotDecided
	}
	obs, closed := members(sf.f.x, set)
	if len(obs) == 0 {
		return model.SameNotDecided
	}
	hit, fresh := false, true
	for _, ob := range obs {
		a, p := sf.anchorOf(ob)
		if a == x.anchor && p == x.pos {
			hit = true
		}
		fresh = fresh && freshObject(sf.f.x.Objects.Kind[ob])
	}
	switch {
	case hit && len(obs) == 1 && closed:
		return model.SameYes
	case closed && sf.ownedSet(set, x.anchor, x.pos, i):
		return model.SameOwned // reached from the lock's owner through a member path (sync_owned.go)
	case !hit && closed && (fresh || x.anchor == model.AnchorObject && freshObject(sf.f.x.Objects.Kind[x.pos])):
		return model.SameNo // a fresh object of this function is no other object
	}
	return model.SameNotDecided
}

// freshObject reports whether objects of kind k are made in their function: no other function's object, no
// parameter's, may be one of them.
func freshObject(k model.ObjectKind) bool {
	return k == model.ObjAlloc || k == model.ObjStorage || k == model.ObjClosure
}

// syncFns indexes the functions with facts the held-lock pass reads.
func (gr *Graph) syncFns(evRoots map[[2]uint32][]uint32, evDecided map[[2]uint32]bool) map[uint32]*syncFn {
	out := map[uint32]*syncFn{}
	for c, f := range gr.fns {
		if f == nil || f.absent || f.x == nil || f.x.Head.Status != model.DeriveComplete {
			continue
		}
		sf := &syncFn{c: uint32(c), f: f, origins: map[[2]uint32]model.SetID{}, events: map[model.OpIx][]int{},
			roots: map[int][]uint32{}, decided: map[int]bool{}, paramOf: map[uint32]uint32{}}
		og := &f.x.Origins
		for r := range og.Op {
			sf.origins[[2]uint32{uint32(og.Op[r]), og.Operand[r]}] = og.Set[r]
		}
		for r, op := range f.x.Events.Op {
			sf.events[op] = append(sf.events[op], r)
			sf.roots[r] = evRoots[[2]uint32{uint32(c), uint32(r)}]
			sf.decided[r] = evDecided[[2]uint32{uint32(c), uint32(r)}]
		}
		for p, op := range f.params {
			sf.paramOf[op] = p
		}
		if f.recv != model.NoIndex {
			sf.paramOf[f.recv] = model.NoIndex
		}
		out[uint32(c)] = sf
	}
	return out
}

// callSite is one stored call of a function: its caller and op, and whether the callee runs at once on the caller's
// thread (a plain call, or a library's invocation before the call returns), so the locks held at the call are held at
// its entry. globals: the invocation is a library's (its parameters are bound by code the index does not see), so
// only a package variable's lock carries in.
type callSite struct {
	caller  uint32
	op      model.OpIx
	sync    bool
	globals bool
	cand    model.CandidateReach // the dispatch candidate decision of the row reaching the callee (CandidateInvalid: no dispatch)
}

// callbackWhens are, per (library call op, operand slot) of f, when the callee invokes the function in that operand
// (the stored timing of its EndCallback and EndMethod rows; several rows of one operand meet to the latest).
func callbackWhens(f *fnInfo) map[[2]uint32]model.CallbackWhen {
	l := &f.x.Library
	if len(l.When) != len(l.Call) {
		return nil // written before the timing was stored: no invocation is known to run before its call returns
	}
	var out map[[2]uint32]model.CallbackWhen
	for n := range l.Call {
		if l.End[n] != model.EndCallback && l.End[n] != model.EndMethod || l.InvokesMember(n) {
			continue // (a member's function is not the operand's value: memberRow's callables are callbackEntries')
		}
		if out == nil {
			out = map[[2]uint32]model.CallbackWhen{}
		}
		k := [2]uint32{uint32(l.Call[n]), l.To[n]}
		if w, ok := out[k]; !ok || (w.Before() && !l.When[n].Before()) {
			out[k] = l.When[n]
		}
	}
	return out
}

// heldPass is the held-lock pass's state: per function its entry locks, and per function the locks held at each
// access and call.
type heldPass struct {
	gr    *Graph
	fns   map[uint32]*syncFn
	sites map[uint32][]callSite
	entry map[uint32]itemSet                // the locks held at a function's entry (none: no entry row)
	at    map[uint32]map[model.OpIx]itemSet // per function, the locks held before each access and call
	meets map[uint32]*entryMeet             // per callee, its entry's meet over its calls (entryOf)
	// per caller, its calls of the callees in meets: (callee, the call's index in the callee's sites)
	callsOf map[uint32][][2]uint32
	// the pass's work: blocks flowed, and call sites' held locks mapped or read to meet a callee's entry
	flowVisits, entryReads int64
}

// entryMeet is a callee's entry locks as a meet kept over its calls: per call the locks held there as the callee
// names them (mapped), and per lock how many calls hold it and the taking events they name it by, so a call whose
// locks changed updates the meet alone.
type entryMeet struct {
	open  bool                       // the callee is entered other than by stored plain calls: it holds none
	held  []itemSet                  // per call (the callee's sites, in order), the locks held there; nil: none yet
	count map[lockKey]int            // per lock, the calls holding it
	taken map[lockKey]map[uint32]int // per lock, the taking events the calls name it by, with how many name each
}

// lockKey is what tells held locks apart (syncItem.same).
type lockKey struct {
	anchor model.SyncAnchor
	pos    uint32
	key    model.KeyHash
	shared bool
}

func (x syncItem) lockKey() lockKey {
	return lockKey{anchor: x.anchor, pos: x.pos, key: x.key, shared: x.shared}
}

// set replaces call i's held locks by s.
func (m *entryMeet) set(i int, s itemSet) {
	for _, x := range m.held[i] {
		k := x.lockKey()
		m.count[k]--
		if m.count[k] == 0 {
			delete(m.count, k)
		}
		m.taken[k][x.taken]--
		if m.taken[k][x.taken] == 0 {
			delete(m.taken[k], x.taken)
			if len(m.taken[k]) == 0 {
				delete(m.taken, k)
			}
		}
	}
	m.held[i] = s
	for _, x := range s {
		k := x.lockKey()
		m.count[k]++
		if m.taken[k] == nil {
			m.taken[k] = map[uint32]int{}
		}
		m.taken[k][x.taken]++
	}
}

// flow runs the must-hold pass over function sf's blocks from its entry locks: at each op, the locks every path from
// the entry holds before it. The pass is a worklist over the blocks reachable from the entry, in passes over their
// reverse postorder: a block runs again only when its entry locks changed, in the pass it changed in when it is later
// in the order and in the next pass otherwise (a block whose entry did not change gives its successors nothing new).
func (h *heldPass) flow(sf *syncFn) map[model.OpIx]itemSet {
	b := sf.f.b
	nb := len(b.Blocks.Exit)
	in := make([]itemSet, nb) // nil: no path reaches it yet
	if nb == 0 {
		return nil
	}
	in[0] = slices.Clone(h.entry[sf.c])
	if in[0] == nil {
		in[0] = itemSet{}
	}
	order := blockOrder(b)
	rank := make([]int, nb) // a block's place in order; -1 unreachable
	for i := range rank {
		rank[i] = -1
	}
	for k, blk := range order {
		rank[blk] = k
	}
	tryHeld := map[model.OpIx]syncItem{} // a try-lock call → the lock it holds where it returned true
	at := map[model.OpIx]itemSet{}
	var cur, later rankQueue // this pass's changed blocks and the next pass's, by rank
	queued := make([]bool, nb)
	cur.push(0)
	queued[0] = true
	for cur.Len() > 0 {
		for cur.Len() > 0 {
			pos := cur.pop()
			blk := order[pos]
			queued[blk] = false
			h.flowVisits++
			s := in[blk]
			sp := b.Blocks.Ops[blk]
			for i := sp.Off; i < sp.Off+sp.N; i++ {
				op := model.OpIx(i)
				if _, ok := accessOps[b.Ops.Kind[i]]; ok || b.Ops.Kind[i] == model.OpCall {
					at[op] = s
				}
				if sf.f.isDeferred(i) {
					continue // it runs at the exits: after every access of the body
				}
				for _, r := range sf.events[op] {
					k := sf.f.x.Events.Kind[r]
					if lk, ok := lockKinds[k]; ok {
						it, decided := sf.lockItem(op, r, lk[1])
						switch {
						case lk[0] && decided:
							s = s.with(it)
						case !lk[0] && decided:
							s = s.without(it.same)
						case !lk[0]:
							// a release whose lock is not exactly one object: every lock it may be is given back
							s = s.without(func(x syncItem) bool { return x.shared == lk[1] })
						}
					}
					if shared, ok := tryLockKinds[k]; ok {
						if it, decided := sf.lockItem(op, r, shared); decided {
							tryHeld[op] = it
						}
					}
				}
			}
			out := func(succ int, s itemSet) {
				if in[succ] == nil {
					in[succ] = slices.Clone(s)
				} else {
					m := meet(in[succ], s)
					if m.equal(in[succ]) {
						return
					}
					in[succ] = m
				}
				if queued[succ] {
					return
				}
				queued[succ] = true
				if rank[succ] > pos {
					cur.push(rank[succ])
				} else {
					later.push(rank[succ])
				}
			}
			ss := b.Blocks.Succs[blk]
			try, tried := tryLockAt(sf, model.BlockIx(blk), tryHeld)
			for j := ss.Off; j < ss.Off+ss.N; j++ {
				next := s
				if tried && b.Succs.Kind[j] == try.side {
					next = s.with(try.item)
				}
				out(int(b.Succs.To[j]), next)
			}
		}
		cur, later = later, cur
	}
	return at
}

// blockOrder is b's blocks reachable from its entry (block 0) in reverse postorder of its successor edges: every
// block before the blocks it reaches except along a back edge.
func blockOrder(b *model.Body) []int {
	nb := len(b.Blocks.Exit)
	seen := make([]bool, nb)
	var post []int
	type frame struct{ blk, j int }
	seen[0] = true
	stack := []frame{{0, 0}}
	for len(stack) > 0 {
		top := &stack[len(stack)-1]
		ss := b.Blocks.Succs[top.blk]
		if top.j < int(ss.N) {
			s := int(b.Succs.To[int(ss.Off)+top.j])
			top.j++
			if !seen[s] {
				seen[s] = true
				stack = append(stack, frame{s, 0})
			}
			continue
		}
		post = append(post, top.blk)
		stack = stack[:len(stack)-1]
	}
	slices.Reverse(post)
	return post
}

// rankQueue is a min-heap of block ranks.
type rankQueue []int

func (q rankQueue) Len() int           { return len(q) }
func (q rankQueue) Less(i, j int) bool { return q[i] < q[j] }
func (q rankQueue) Swap(i, j int)      { q[i], q[j] = q[j], q[i] }
func (q *rankQueue) Push(x any)        { *q = append(*q, x.(int)) }
func (q *rankQueue) Pop() any {
	old := *q
	x := old[len(old)-1]
	*q = old[:len(old)-1]
	return x
}
func (q *rankQueue) push(k int) { heap.Push(q, k) }
func (q *rankQueue) pop() int   { return heap.Pop(q).(int) }

// tryLock is the side of a branch on a try-lock call's result where the lock is held.
type tryLock struct {
	item syncItem
	side model.EdgeKind
}

// tryLockAt is the held side of block blk's branch when its condition tests a try-lock call's result: the true side
// of a truth test of it, the false side of its negation.
func tryLockAt(sf *syncFn, blk model.BlockIx, held map[model.OpIx]syncItem) (tryLock, bool) {
	pt := &sf.f.d.Preds
	if len(held) == 0 || sf.f.d == nil || int(blk) >= len(pt.Root) || pt.Root[blk] == model.NoIndex {
		return tryLock{}, false
	}
	r, side := pt.Root[blk], model.EdgeCTrue
	if pt.Kind[r] == model.PredNot {
		sp := pt.Children[r]
		if sp.N != 1 {
			return tryLock{}, false
		}
		r, side = pt.Child[sp.Off], model.EdgeCFalse
	}
	if pt.Kind[r] != model.PredTruth || pt.Subject[r] == model.NoIndex {
		return tryLock{}, false
	}
	it, ok := held[model.OpIx(pt.Subject[r])]
	return tryLock{item: it, side: side}, ok
}

// heldRun is the held-lock pass over the whole generation: each function's entry locks the meet of what its stored
// calls that run it in production hold (heldSites), mapped by the binding, to a fixpoint from none (a function no
// lock-holding call reaches holds none).
//
// What it holds is charged to own as it is made, beside the functions' index own was charged before (fnsBytes):
// after its meets are set up, and as the fixpoint grows the locks held (at most once per 1,024 functions flowed).
func (gr *Graph) heldRun(ctx context.Context, fns map[uint32]*syncFn, own *runCharge, vc *valueCalls) (*heldPass, error) {
	fnsBytes := own.charged
	all := gr.callersOfFns(vc)
	h := &heldPass{gr: gr, fns: fns, sites: heldSites(all), entry: map[uint32]itemSet{}, at: map[uint32]map[model.OpIx]itemSet{},
		meets: map[uint32]*entryMeet{}, callsOf: map[uint32][][2]uint32{}}
	allBytes := callSitesBytes(all) // held by ownedParams' reading, beside the pass's own sites
	charge := func(extra int64) error { return own.set(fnsBytes + allBytes + extra + h.bytes()) }
	defer func() {
		gr.prof.Count("held flow block visits", h.flowVisits)
		gr.prof.Count("held entry call reads", h.entryReads)
	}()
	gr.ownedParams(fns, all)
	for _, t := range mapsKeys(h.sites) {
		ss := h.sites[t]
		m := &entryMeet{held: make([]itemSet, len(ss)), count: map[lockKey]int{}, taken: map[lockKey]map[uint32]int{}}
		// an undecided candidate's call may or may not run it: its callers are not decided, nor what they hold; a caller
		// set is not closed where the reach record is Absent either (callerSetOpen: the record then states it lacks
		// the reach record, model.SyncHead.Lacks, and every answer reading its lock rows carries that)
		m.open = gr.callerSetOpen(t) ||
			slices.ContainsFunc(ss, func(s callSite) bool { return !s.sync || s.cand == model.CandidateUndecided })
		h.meets[t] = m
		if m.open {
			continue
		}
		for i, s := range ss {
			h.callsOf[s.caller] = append(h.callsOf[s.caller], [2]uint32{t, uint32(i)})
		}
	}
	if err := charge(0); err != nil {
		return nil, err
	}
	// per call site, the callees it is a site of (a library call is a site of the callbacks it runs before returning)
	calleesAt := map[[2]uint32][]uint32{}
	for _, t := range mapsKeys(h.sites) {
		for _, s := range h.sites[t] {
			k := [2]uint32{s.caller, uint32(s.op)}
			if n := len(calleesAt[k]); n == 0 || calleesAt[k][n-1] != t {
				calleesAt[k] = append(calleesAt[k], t)
			}
		}
	}
	var todo []uint32
	for c, sf := range fns {
		if len(sf.f.x.Events.Op) > 0 {
			todo = append(todo, c)
		}
	}
	slices.Sort(todo)
	queued := map[uint32]bool{}
	for _, c := range todo {
		queued[c] = true
	}
	calleesBytes := capacity.MapBytes(len(calleesAt), capacity.SlotOf[[2]uint32, []uint32]())
	for _, ts := range calleesAt {
		calleesBytes += 4 * int64(cap(ts))
	}
	flowed := 0
	for len(todo) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if flowed%1024 == 0 {
			if err := charge(calleesBytes); err != nil {
				return nil, err
			}
		}
		flowed++
		c := todo[0]
		todo, queued[c] = todo[1:], false
		sf := fns[c]
		at := h.flow(sf)
		h.at[c] = at
		// the locks held at its calls, as each callee names them, into the callees' meets
		for _, ti := range h.callsOf[c] {
			s := h.sites[ti[0]][ti[1]]
			held := h.mapped(s, ti[0])
			h.entryReads += int64(len(held)) + 1
			h.meets[ti[0]].set(int(ti[1]), held)
		}
		// the callees whose entry the calls here may change
		callees := map[uint32]bool{}
		for i := range sf.f.b.Ops.Kind {
			if len(at[model.OpIx(i)]) == 0 {
				continue
			}
			for _, t := range calleesAt[[2]uint32{c, uint32(i)}] {
				callees[t] = true
			}
		}
		for _, t := range mapsKeys(callees) {
			e := h.entryOf(t)
			if e.equal(h.entry[t]) {
				continue
			}
			h.entry[t] = e
			if _, ok := fns[t]; ok && !queued[t] {
				queued[t] = true
				todo = append(todo, t)
			}
		}
	}
	if err := charge(calleesBytes); err != nil {
		return nil, err
	}
	return h, nil
}

// rootGrain is the grain of object root x: a field's declaration is every instance's (GrainDeclaration); a made
// object and a package variable are one (GrainInstance).
func (gr *Graph) rootGrain(x uint32) model.SyncGrain {
	if id := gr.NodeID(x); id != "" && id[0] == 'f' {
		return model.GrainDeclaration
	}
	return model.GrainInstance
}

// heldSites are the call sites the held pass's meet rests on (callersOfFns'), per callee: each but a dispatch call's
// site of a test-only candidate (CandidateTestOnly), which runs it only in the test binary, never in production. A
// callee only such sites call has no meet: it holds nothing at entry.
func heldSites(all map[uint32][]callSite) map[uint32][]callSite {
	out := make(map[uint32][]callSite, len(all))
	for t, ss := range all {
		var kept []callSite
		for _, s := range ss {
			if s.cand != model.CandidateTestOnly {
				kept = append(kept, s)
			}
		}
		if len(kept) > 0 {
			out[t] = kept
		}
	}
	return out
}

// mapsKeys are m's keys, ascending.
func mapsKeys[V any](m map[uint32]V) []uint32 {
	out := make([]uint32, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// entryOf is the locks callee t holds at its entry: none where it may be entered other than by a stored plain call
// (its caller set is not closed, or a call of it is a spawn, a deferred call, a function value, a library's callback
// or a dispatch call running it as an undecided candidate); else the meet over its calls of the locks held at the call, mapped into t (kept by the calls' flows in
// t's entryMeet): the first call's locks every call holds, each named by the least of its taking events.
func (h *heldPass) entryOf(t uint32) itemSet {
	m := h.meets[t]
	if m == nil || m.open {
		return itemSet{}
	}
	out := itemSet{}
	for _, x := range m.held[0] {
		h.entryReads++
		k := x.lockKey()
		if m.count[k] != len(m.held) {
			continue
		}
		x.taken = slices.Min(slices.Collect(maps.Keys(m.taken[k])))
		out = append(out, x)
	}
	return out
}

// mapped are the locks held at call site s, as callee t names them: a package variable's lock as it is, a lock of the
// object a parameter of t receives (the receiver, an argument) as that parameter's; any other is not held in t.
func (h *heldPass) mapped(s callSite, t uint32) itemSet {
	held := h.at[s.caller][s.op]
	sf, tf := h.fns[s.caller], h.gr.fns[t]
	out := itemSet{}
	if sf == nil || tf == nil {
		return out
	}
	for _, x := range held {
		if x.anchor == model.AnchorGlobal {
			out = out.with(x)
			continue
		}
		if s.globals {
			continue
		}
		model.ValueOperands(sf.f.b, int(s.op), func(_ model.OpIx, slot uint32) {
			if slot != 1 && slot < 3 {
				return
			}
			set, ok := sf.origins[[2]uint32{uint32(s.op), slot}]
			if !ok {
				return
			}
			ob, ok := single(sf.f.x, set)
			if !ok {
				return
			}
			if a, p := sf.anchorOf(ob); a != x.anchor || p != x.pos {
				return
			}
			pos := model.NoIndex // the receiver
			if slot >= 3 {
				pos = slot - 3
			}
			if pos == model.NoIndex && tf.recv == model.NoIndex {
				return
			}
			if _, ok := tf.params[pos]; pos != model.NoIndex && !ok {
				return
			}
			out = out.with(syncItem{root: x.root, anchor: model.AnchorParam, pos: pos, key: x.key, shared: x.shared, taken: x.taken})
		})
	}
	return out
}

// eventObjects writes every event row's objects into rec (its Ev and Root columns), in callable then row order, each
// operand followed by closerOrigins (the closer's follow: one per value per run), and returns them by (callable, row).
// The values the rows follow are computed ahead (closerOrigins.prefetchFollows): a first pass over the
// rows names them (eventRow, collecting), the second reads them in row order, so the record is the one row order
// alone makes.
func (gr *Graph) eventObjects(ctx context.Context, r *closerOrigins, rec *model.SyncRecord, rootRow map[uint32]uint32) (roots map[[2]uint32][]uint32, decided map[[2]uint32]bool, err error) {
	type eventFn struct {
		c int
		f *fnInfo
	}
	var fns []eventFn
	for c, f := range gr.fns {
		if f == nil || f.absent || f.x == nil || f.x.Head.Status != model.DeriveComplete {
			continue
		}
		fns = append(fns, eventFn{c: c, f: f})
	}
	// pass 1: the values every row follows
	endOperands := gr.phase("event operands")
	r.collecting = &[]uint32{}
	defer func() { r.collecting = nil }()
	for i := range fns {
		e := &fns[i]
		for row := range e.f.x.Events.Op {
			if err := ctx.Err(); err != nil {
				r.collecting = nil
				return nil, nil, err
			}
			if _, _, err := gr.eventRow(r, e.f, row); err != nil {
				r.collecting = nil
				return nil, nil, err
			}
		}
	}
	starts := *r.collecting
	r.collecting = nil
	endOperands()
	endOrigins := gr.phase("event origins")
	err = r.prefetchFollows(starts)
	endOrigins()
	if err != nil {
		return nil, nil, err
	}
	// pass 2: the rows' objects, in callable then row order
	defer gr.phase("event rows")()
	roots, decided = map[[2]uint32][]uint32{}, map[[2]uint32]bool{}
	strs := model.NewInterner(&rec.Strings)
	for i := range fns {
		e := &fns[i]
		c := e.c
		for row := range e.f.x.Events.Op {
			if err := ctx.Err(); err != nil {
				return nil, nil, err
			}
			rs, why, err := gr.eventRow(r, e.f, row)
			if err != nil {
				return nil, nil, err
			}
			off := uint32(len(rec.RootFn))
			for _, x := range rs {
				if err := gr.putRoot(rec, x, strs); err != nil {
					return nil, nil, err
				}
				g := gr.rootGrain(x)
				if _, seen := rootRow[x]; !seen {
					rootRow[x] = uint32(len(rec.RootFn))
				}
				rec.RootGrain = append(rec.RootGrain, g)
			}
			rec.EvFn, rec.EvRow = append(rec.EvFn, uint32(c)), append(rec.EvRow, uint32(row))
			rec.EvRoots, rec.EvWhy = append(rec.EvRoots, model.Span{Off: off, N: uint32(len(rs))}), append(rec.EvWhy, why)
			key := [2]uint32{uint32(c), uint32(row)}
			roots[key], decided[key] = rs, why == model.ReasonInvalid && len(rs) > 0
		}
	}
	return roots, decided, nil
}

// eventRow is the objects of event row row of f, and why they are not all of it (eventObjects).
func (gr *Graph) eventRow(r *closerOrigins, f *fnInfo, row int) (rs []uint32, why model.Reason, err error) {
	ev := &f.x.Events
	op := ev.Op[row]
	why = model.ReasonInvalid
	below, isBelow := eventBelow(ev, row)
	switch v, ok := f.b.CallOperand(op, ev.Operand[row]); {
	case ev.Operand[row] == model.NoIndex:
		// no object: a spawn statement, or an endpoint the call does not pass
	case ev.Operand[row] == model.EventResult:
		rs = []uint32{f.value(uint32(op))} // the object the call makes: the call is its root
	case isBelow:
		// what the operand points at (a guard's lock): the objects the function's facts say the call's read of the
		// pointee gives
		if rs, why, err = gr.objectRoots(r, f, below); err != nil {
			return nil, model.ReasonInvalid, err
		}
	case !ok || uint32(v) >= uint32(len(f.b.Ops.Kind)):
		why = model.ReasonNotBuilt
	case ev.Field[row] != model.NoStr:
		why = model.ReasonNotBuilt // a member of the operand: its objects are not followed
	case f.b.Ops.Kind[v] == model.OpAddrGlobal || f.b.Ops.Kind[v] == model.OpAddrField:
		// the address of a package variable or of a field: the declaration is the object (a field's: every instance's)
		d, ok := gr.declOfOp(f.value(uint32(v)))
		if !ok && f.b.Ops.Kind[v] == model.OpAddrField {
			// a field's address taken for a call on it has no row of its own: the call's part row names the field
			// (link's AuxPartCall row)
			d, ok = gr.partCallDecl(f.value(uint32(op)))
		}
		if ok {
			rs = []uint32{d}
		} else {
			why = model.ReasonNotBuilt
		}
	case f.b.Ops.Kind[v] == model.OpAddrLocal:
		// the address of a local's storage: the storage the function's facts name, one object
		if x, ok := localStorage(f, op, ev.Operand[row]); ok {
			rs = []uint32{x}
		} else {
			why = model.ReasonNoPointsTo
		}
	default:
		co, err := r.chanOrigin(f.value(uint32(v)), true)
		if err != nil {
			return nil, model.ReasonInvalid, err
		}
		rs = mapsKeys(co.roots)
		switch {
		case co.open:
			why = co.why
		case len(rs) == 0:
			why = model.ReasonNotBuilt
		}
	}
	return rs, why, nil
}

// eventBelow is the objects of event row r of ev when the event is on what its operand points at
// (model.AcrossEvents.Below); false for an event on the operand itself, and for every row of a generation written
// before the column.
func eventBelow(ev *model.AcrossEvents, r int) (model.SetID, bool) {
	if r >= len(ev.Below) || ev.Below[r] == model.SetID(model.NoIndex) {
		return 0, false
	}
	return ev.Below[r], true
}

// objectRoots are the roots of the objects origin set s of function f names, as an event's object: a package
// variable's storage and a field's or element's object are the declaration their naming op's link rows name (every
// instance's, for a field); an object made in f is the op making it; an object handed to f (what a parameter or a
// call's result points to) is what the value of the op naming it is followed back to (r: the run's one follow of each
// value). why says why they are not all of it: the set is open, an object's declaration is not one, or a follow is
// open.
func (gr *Graph) objectRoots(r *closerOrigins, f *fnInfo, s model.SetID) (rs []uint32, why model.Reason, err error) {
	obs, closed := members(f.x, s)
	if !closed {
		why = f.x.Sets.Reason[s]
	}
	o := &f.x.Objects
	for _, ob := range obs {
		op := o.Op[ob]
		v := f.value(uint32(op))
		switch o.Kind[ob] {
		case model.ObjGlobal, model.ObjInterior, model.ObjRead:
			d, ok := gr.declOfOp(v)
			if !ok {
				d, ok = gr.partCallDecl(v)
			}
			if !ok {
				why = model.ReasonNotBuilt
				continue
			}
			rs = append(rs, d)
		case model.ObjAlloc, model.ObjStorage, model.ObjClosure:
			rs = append(rs, v)
		case model.ObjParam, model.ObjResult, model.ObjBound, model.ObjCapture, model.ObjFunction, model.ObjUnbound:
			co, err := r.chanOrigin(v, true)
			if err != nil {
				return nil, model.ReasonInvalid, err
			}
			rs = append(rs, mapsKeys(co.roots)...)
			if co.open && why == model.ReasonInvalid {
				why = co.why
			}
		case model.ObjInvalid:
			return nil, model.ReasonInvalid, fmt.Errorf("memgraph: a function stores object row %d of no kind", ob)
		}
	}
	if len(rs) == 0 && why == model.ReasonInvalid {
		why = model.ReasonNotBuilt
	}
	slices.Sort(rs)
	return slices.Compact(rs), why, nil
}

// declOfOp is the declaration op node v's link rows name, when they name exactly one.
func (gr *Graph) declOfOp(v uint32) (uint32, bool) {
	found, n := uint32(0), 0
	gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
		if d := gr.Fwd.To[k]; gr.Kinds[d] == KindDecl && d != found {
			found, n = d, n+1
		}
	})
	return found, n == 1
}

// partCallDecl is the field call node v changes in place, when its link rows name exactly one (a write row marked
// AuxPartCall: a call on the field's implicit address).
func (gr *Graph) partCallDecl(v uint32) (uint32, bool) {
	found, n := uint32(0), 0
	gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
		if d := gr.Fwd.To[k]; gr.Kinds[d] == KindDecl && gr.Fwd.Aux[k]&model.AuxPartCall != 0 && d != found {
			found, n = d, n+1
		}
	})
	return found, n == 1
}

// localStorage is the value naming the storage operand slot of op i of f is the address of: the declaring op of the
// one object the function's facts say the operand is (ObjStorage).
func localStorage(f *fnInfo, i model.OpIx, slot uint32) (uint32, bool) {
	og := &f.x.Origins
	for r := range og.Op {
		if og.Op[r] != i || og.Operand[r] != slot {
			continue
		}
		ob, ok := single(f.x, og.Set[r])
		if !ok || f.x.Objects.Kind[ob] != model.ObjStorage {
			return 0, false
		}
		return f.value(uint32(f.x.Objects.Op[ob])), true
	}
	return 0, false
}

// putRoot appends root node x's row (but its grain) to rec: the op making it, or the declaration's link key.
func (gr *Graph) putRoot(rec *model.SyncRecord, x uint32, strs *model.Interner) error {
	if gr.Kinds[x] == KindValue {
		c := gr.Owner[x]
		if c == model.NoIndex || !gr.Fn(c) {
			return fmt.Errorf("memgraph: the sync run's root %s is a value of no callable with facts", gr.NodeID(x))
		}
		rec.RootFn, rec.RootOp = append(rec.RootFn, c), append(rec.RootOp, model.OpIx(x-gr.fns[c].off[0]))
		rec.RootUnit, rec.RootExt, rec.RootPath = append(rec.RootUnit, 0), append(rec.RootExt, 0), append(rec.RootPath, model.NoStr)
		rec.RootKey, rec.RootSub = append(rec.RootKey, model.KeyHash{}), append(rec.RootSub, 0)
		return nil
	}
	d, ok := gr.Decl(x)
	if !ok || gr.Kinds[x] != KindDecl {
		return fmt.Errorf("memgraph: the sync run's root %s is no value and no declaration", gr.NodeID(x))
	}
	rec.RootFn, rec.RootOp = append(rec.RootFn, model.NoIndex), append(rec.RootOp, 0)
	rec.RootUnit, rec.RootExt, rec.RootPath = append(rec.RootUnit, d.Unit), append(rec.RootExt, d.Ext), append(rec.RootPath, strs.Intern(d.Path))
	rec.RootKey, rec.RootSub = append(rec.RootKey, d.Key), append(rec.RootSub, d.Sub)
	return nil
}

// record writes the pass's held locks into rec: per function in node order its entry row, then per access in op order
// its held row, each lock an item row (its root a row of rootRow, its taking event an op).
func (h *heldPass) record(rec *model.SyncRecord, rootRow map[uint32]uint32) {
	items := func(s itemSet, sf *syncFn, op model.OpIx, base uint32, access bool) model.Span {
		off := uint32(len(rec.ItemRoot))
		for _, x := range s {
			same := model.SameInvalid
			if access {
				same = sf.sameAs(op, base, x)
			}
			shared := uint8(0)
			if x.shared {
				shared = 1
			}
			root := model.NoIndex
			if x.root != model.NoIndex {
				root = rootRow[x.root]
			}
			rec.ItemRoot, rec.ItemAnchor, rec.ItemPos = append(rec.ItemRoot, root), append(rec.ItemAnchor, x.anchor), append(rec.ItemPos, x.pos)
			rec.ItemKey, rec.ItemSame, rec.ItemShared = append(rec.ItemKey, x.key), append(rec.ItemSame, same), append(rec.ItemShared, shared)
			tc := h.gr.Owner[x.taken]
			rec.ItemTakenFn, rec.ItemTakenOp = append(rec.ItemTakenFn, tc), append(rec.ItemTakenOp, model.OpIx(x.taken-h.gr.fns[tc].off[0]))
		}
		return model.Span{Off: off, N: uint32(len(s))}
	}
	cs := make([]uint32, 0, len(h.fns))
	for c := range h.fns {
		cs = append(cs, c)
	}
	slices.Sort(cs)
	for _, c := range cs {
		sf := h.fns[c]
		if e := h.entry[c]; len(e) > 0 {
			rec.EntryFn, rec.EntryItems = append(rec.EntryFn, c), append(rec.EntryItems, items(e, sf, 0, model.NoIndex, false))
		}
		at := h.at[c]
		for i, k := range sf.f.b.Ops.Kind {
			base, ok := accessOps[k]
			if !ok || len(at[model.OpIx(i)]) == 0 {
				continue
			}
			rec.HeldFn, rec.HeldOp = append(rec.HeldFn, c), append(rec.HeldOp, model.OpIx(i))
			rec.HeldItems = append(rec.HeldItems, items(at[model.OpIx(i)], sf, model.OpIx(i), base, true))
		}
	}
}

// syncHead states rec's sizes in its head.
func syncHead(rec *model.SyncRecord) error {
	for _, c := range []struct {
		n   int
		dst *uint32
	}{{len(rec.SendFn), &rec.Head.Sends}, {len(rec.EvFn), &rec.Head.Events}, {len(rec.RootFn), &rec.Head.Roots},
		{len(rec.HeldFn), &rec.Head.Held}, {len(rec.EntryFn), &rec.Head.Entries}, {len(rec.ItemRoot), &rec.Head.Items},
		{len(rec.QueueFn), &rec.Head.Queues}, {len(rec.PointFn), &rec.Head.Points}} {
		n, err := u32(c.n)
		if err != nil {
			return err
		}
		*c.dst = n
	}
	return nil
}
