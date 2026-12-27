package memgraph

import (
	"cmp"
	"context"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/cellbind"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The below run's run summary (model.BelowRecord.Runs): a repository function that runs a function value it
// is handed after it returns (`func Go(f func()) { go f() }`, a pool's Submit, a helper wrapping errgroup.Go or
// setTimeout) makes its callers' calls behave as the library spawn or timer does: the function a call hands it is
// spawned or run later at that call. Bottom-up over the call layer, from each callable's stored origin rows (derive
// across), its library rows, its callees' summaries and the link's channel rows, never from source:
//   - a value is run where an origin row puts it in a call's callee slot: a spawn statement runs it on a new
//     goroutine (EventSpawn, Later), any other call before the callable returns (Now);
//   - handed to a library call whose rule states a callback on that operand, the library runs it when the rule says
//     (Now, Each and Maybe before the call returns; Later and Repeated after it, EventSpawn where the call spawns,
//     EventSchedule otherwise), from library code (outside);
//   - handed to repository callees, it runs as each callee runs the parameter it is bound to (their summaries);
//   - captured by a closure, it runs as the closure runs the capture, composed with how the function runs the
//     closure;
//   - sent on a channel whose declaration the link names, it runs as each receive of the channel runs what it
//     receives, later (EventSchedule): the receiver runs it on its own goroutine;
//   - stored into memory, returned, handed to a call with no facts, through an open dispatch or a function value
//     resolved across functions, or to a library rule that keeps it: its run is not decided (open, with why).
// The values are least fixed points over these steps (every set only grows), so recursion and helper chains end.
// A call reads the summaries of its callees (runs_held.go).

// runItem is one way a function value is run: when (WhenNow before the function returns, on its thread; WhenLater or
// WhenRepeated after it), the event of a run after it returns (EventSpawn on a new goroutine or thread, EventSchedule
// later on another), whether library code invokes it, or why the run is not decided (why set: the item is open).
type runItem struct {
	when    model.CallbackWhen
	event   model.EventKind
	outside bool
	why     model.Reason
}

// open reports whether the item is an undecided run.
func (r runItem) open() bool { return r.why != model.ReasonInvalid }

// compareRuns orders run items: decided ones first, then by when, event, outside.
func compareRuns(a, b runItem) int {
	return cmp.Or(cmp.Compare(a.why, b.why), cmp.Compare(a.when, b.when), cmp.Compare(a.event, b.event), boolCmp(a.outside, b.outside))
}

func boolCmp(a, b bool) int {
	switch {
	case a == b:
		return 0
	case a:
		return 1
	}
	return -1
}

// composeRun is how a value runs that inner runs, where outer is how inner's runner runs: run by code that runs
// before outer's function returns, it runs as inner says; else after it returns too (Repeated when either repeats,
// EventSpawn when either spawns), invoked by whoever inner says invokes it.
func composeRun(outer, inner runItem) runItem {
	switch {
	case outer.open():
		return outer
	case inner.open():
		return inner
	case outer.when == model.WhenNow:
		return inner
	}
	r := runItem{when: model.WhenLater, event: model.EventSchedule, outside: inner.outside}
	if outer.when == model.WhenRepeated || inner.when == model.WhenRepeated {
		r.when = model.WhenRepeated
	}
	if outer.event == model.EventSpawn || inner.event == model.EventSpawn {
		r.event = model.EventSpawn
	}
	return r
}

// runSet is a sorted set of run items holding at most one open item (the least reason).
type runSet []runItem

// add adds r; it reports whether the set changed.
func (s *runSet) add(r runItem) bool {
	if r.open() {
		for i, x := range *s {
			if !x.open() {
				continue
			}
			if r.why >= x.why {
				return false
			}
			(*s)[i] = r
			return true
		}
	}
	i, found := slices.BinarySearchFunc(*s, r, compareRuns)
	if found {
		return false
	}
	*s = slices.Insert(*s, i, r)
	return true
}

// runNode is one (callable, object) pair of the summary: how the callable runs the function value the object is.
type runNode struct {
	fn, obj uint32
}

// runDep is one read of a node's value: each item of node dep composed after each item of the prefix — a fixed
// item, or the items of node via where via is set.
type runDep struct {
	dep    runNode
	prefix runItem
	via    *runNode
}

// heldRunDep is a runDep by node ids; via noRunNode for the fixed prefix.
type heldRunDep struct {
	dep, via uint32
	prefix   runItem
}

const noRunNode = ^uint32(0)

// runUse is one read of a node: dep d of node, as its prefix's node (via) or as the node composed after the prefix.
type runUse struct {
	node, dep uint32
	via       bool
}

// runPass holds the summary's fixed point while it is computed.
type runPass struct {
	gr    *Graph
	ids   map[runNode]uint32
	nodes []runNode
	val   []runSet
	log   [][]runItem                   // per node the items its value gained, in the order it gained them
	own   [][]runItem                   // per node its items that read no other node
	deps  [][]heldRunDep                // per node what it reads
	users [][]runUse                    // per node the reads of it
	uses  map[uint32][][]int            // callable → per object its origin rows (closed sets only)
	recv  map[model.KeyHash][][2]uint32 // field key → the receives of a channel held in it (receivers)
	// recvOpen: some receive's channel is not known (an open origin set): it may receive any field's channel
	recvOpen bool
	queue    []uint32 // the nodes whose new items are not yet composed into the nodes reading them
	queued   []bool
	done     []int // per node how many items of its log were composed into the nodes reading it
	work     int64
}

// runSummary fills rec's Runs columns. It returns the callables that run on another goroutine because a call hands
// them, as function values, to a repository function whose repository code runs them after it returns (a spawn
// reaches them: model.BelowSpawned), and its steps.
func (gr *Graph) runSummary(ctx context.Context, rec *model.BelowRecord) (spawned map[uint32]bool, work int64, err error) {
	p := &runPass{gr: gr, ids: map[runNode]uint32{}, uses: map[uint32][][]int{}}
	n := len(gr.cl.Nodes.Unit)
	var params []runNode
	for c, f := range gr.fns {
		if f == nil || f.absent || f.x == nil {
			continue
		}
		for m, k := range f.x.Objects.Kind {
			if op := f.x.Objects.Op[m]; k == model.ObjParam && f.b.Ops.Kind[op] == model.OpParam &&
				model.ParamKind(f.b.Ops.Sub[op]) != model.ParamReceiver {
				params = append(params, runNode{uint32(c), uint32(m)})
			}
		}
	}
	// every node's own items and reads, the nodes it reads made in turn
	for _, r := range params {
		p.node(r)
	}
	for i := 0; i < len(p.nodes); i++ {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		own, deps := p.local(p.nodes[i])
		p.own[i] = own
		for _, d := range deps {
			h := heldRunDep{dep: p.node(d.dep), via: noRunNode, prefix: d.prefix}
			k := uint32(len(p.deps[i]))
			p.users[h.dep] = append(p.users[h.dep], runUse{node: uint32(i), dep: k})
			if d.via != nil {
				h.via = p.node(*d.via)
				p.users[h.via] = append(p.users[h.via], runUse{node: uint32(i), dep: k, via: true})
			}
			p.deps[i] = append(p.deps[i], h)
		}
	}
	// the least fixed point, semi-naive: each node's own items, then each item a node gains composed once with what
	// every read of it pairs it with (each read's other side as it stands then: an item that side gains later is
	// composed with this one when that side's new items are), so each item is composed once per read
	p.queued = make([]bool, len(p.nodes))
	p.done = make([]int, len(p.nodes))
	for i := range p.nodes {
		for _, it := range p.own[i] {
			p.add(uint32(i), it)
		}
	}
	for len(p.queue) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, 0, err
		}
		x := p.queue[0]
		p.queue = p.queue[1:]
		p.queued[x] = false
		p.spread(x)
	}
	if err := p.store(rec, params, n); err != nil {
		return nil, 0, err
	}
	// the function values the calls hand to helpers whose repository code runs them after they return: they run on
	// another goroutine (a spawn through a library is the library's, as wg.Go's callback is)
	spawned = map[uint32]bool{}
	for _, f := range gr.fns {
		if f == nil || f.absent || f.x == nil {
			continue
		}
		gr.helperRunsAt(f, rec, func(c uint32, row int) {
			if rec.RunWhen[row] == model.WhenInvalid || rec.RunOutside[row] != 0 {
				return
			}
			gr.invokedMade(f, c, rec.RunSlot[row], func(g *fnInfo, _ uint32) { spawned[gr.callableOf(g)] = true })
		})
	}
	return spawned, p.work, nil
}

// store writes the stored rows of the summary: per callable, the decided runs after it returns of each parameter,
// and its undecided run where some call hands it a function value (functionPassed).
func (p *runPass) store(rec *model.BelowRecord, params []runNode, n int) error {
	gr := p.gr
	passed := gr.functionPassed(&p.work)
	byFn := make([][]runNode, n)
	for _, r := range params {
		byFn[r.fn] = append(byFn[r.fn], r)
	}
	type row struct {
		slot uint32
		item runItem
	}
	rec.Runs = make([]model.Span, n)
	for c := range n {
		off, err := u32(len(rec.RunSlot))
		if err != nil {
			return err
		}
		var rows []row
		for _, r := range byFn[c] {
			f := gr.fns[c]
			slot := cellbind.SlotExtra + uint32(f.b.Ops.B[f.x.Objects.Op[r.obj]])
			for _, it := range p.val[p.ids[r]] {
				switch {
				case it.open():
					if passed[[2]uint32{uint32(c), slot}] {
						rows = append(rows, row{slot, runItem{why: it.why}})
					}
				case it.when != model.WhenNow:
					rows = append(rows, row{slot, it})
				}
			}
		}
		slices.SortFunc(rows, func(a, b row) int { return cmp.Or(cmp.Compare(a.slot, b.slot), compareRuns(a.item, b.item)) })
		rows = slices.Compact(rows)
		for _, r := range rows {
			out := uint8(0)
			if r.item.outside {
				out = 1
			}
			rec.RunSlot = append(rec.RunSlot, r.slot)
			rec.RunWhen = append(rec.RunWhen, r.item.when)
			rec.RunEvent = append(rec.RunEvent, r.item.event)
			rec.RunOutside = append(rec.RunOutside, out)
			rec.RunWhy = append(rec.RunWhy, r.item.why)
		}
		rec.Runs[c] = model.Span{Off: off, N: uint32(len(rows))}
		p.work += int64(len(rows))
	}
	return nil
}

// node is the id of pair r, made on first use.
func (p *runPass) node(r runNode) uint32 {
	if id, ok := p.ids[r]; ok {
		return id
	}
	id := uint32(len(p.nodes))
	p.ids[r] = id
	p.nodes = append(p.nodes, r)
	p.val = append(p.val, nil)
	p.log = append(p.log, nil)
	p.own = append(p.own, nil)
	p.deps = append(p.deps, nil)
	p.users = append(p.users, nil)
	return id
}

// add adds item r to node x's value; a new item is logged and x queued to compose it into the nodes reading x.
func (p *runPass) add(x uint32, r runItem) {
	p.work++
	if !p.val[x].add(r) {
		return
	}
	p.log[x] = append(p.log[x], r)
	if !p.queued[x] {
		p.queued[x] = true
		p.queue = append(p.queue, x)
	}
}

// spread composes the items node x gained since it last spread into each node reading it: as a read's prefix (via),
// each new item before every item its dependency has logged; as its dependency, every prefix (the fixed one, or each
// item the via node has logged) before each new item. A side's log is read as it stands: an item it gains later is
// composed with x's when that side spreads. A replaced open item stays logged: what it composes to is an open item
// no less than the one composing its replacement gives, which add drops (a set keeps the least open reason).
func (p *runPass) spread(x uint32) {
	lg := p.log[x]
	fresh := lg[p.done[x]:len(lg):len(lg)]
	p.done[x] = len(lg)
	for _, u := range p.users[x] {
		p.work++
		d := p.deps[u.node][u.dep]
		if u.via {
			inner := p.log[d.dep]
			inner = inner[:len(inner):len(inner)]
			for _, pre := range fresh {
				for _, in := range inner {
					p.add(u.node, composeRun(pre, in))
				}
			}
			continue
		}
		prefixes := []runItem{d.prefix}
		if d.via != noRunNode {
			prefixes = p.log[d.via]
			prefixes = prefixes[:len(prefixes):len(prefixes)]
		}
		for _, pre := range prefixes {
			for _, in := range fresh {
				p.add(u.node, composeRun(pre, in))
			}
		}
	}
}

// usesOf are the origin rows of callable c whose closed set holds object m.
func (p *runPass) usesOf(c, m uint32) []int {
	us, ok := p.uses[c]
	if !ok {
		x := p.gr.fns[c].x
		us = make([][]int, len(x.Objects.Kind))
		for r, s := range x.Origins.Set {
			if x.Sets.Reason[s] != model.ReasonInvalid {
				continue
			}
			for _, o := range cellbind.Members(x, s) {
				us[o] = append(us[o], r)
			}
		}
		p.uses[c] = us
	}
	return us[m]
}

// openRun is an undecided run for why.
func openRun(why model.Reason) runItem { return runItem{why: why} }

// nowRun is a run before the function returns, on its thread, by repository code.
var nowRun = runItem{when: model.WhenNow}

// local is node r's own items and the nodes it reads: each use of the object in its callable (see above).
func (p *runPass) local(r runNode) (own []runItem, deps []runDep) {
	gr := p.gr
	f := gr.fns[r.fn]
	x, b := f.x, f.b
	o := &x.Origins
	for _, row := range p.usesOf(r.fn, r.obj) {
		p.work++
		op, slot := uint32(o.Op[row]), o.Operand[row]
		if slot == model.OperandSelf {
			continue
		}
		kind := b.Ops.Kind[op]
		switch {
		case kind == model.OpCall && slot == 0:
			if model.CallMode(b.Ops.Sub[op]) == model.CallSpawn {
				own = append(own, runItem{when: model.WhenLater, event: model.EventSpawn})
			} else {
				own = append(own, nowRun)
			}
		case kind == model.OpCall && slot != 2:
			o2, d2 := p.handed(f, op, slot)
			own, deps = append(own, o2...), append(deps, d2...)
		case kind == model.OpClosure && slot >= cellbind.SlotExtra:
			d, ok := p.captured(f, op, slot-cellbind.SlotExtra)
			switch {
			case !ok:
				own = append(own, openRun(model.ReasonNoPointsTo))
			case d != nil:
				deps = append(deps, *d)
			}
		case kind == model.OpChanSend && slot == 1:
			o2, d2 := p.sent(f, op)
			own, deps = append(own, o2...), append(deps, d2...)
		case kind == model.OpOpaqueCall:
			own = append(own, openRun(cmp.Or(gr.Why[f.value(op)], model.ReasonOutsideCode))) // code not modelled
		case slot == 0 && placeBase(kind):
			// an access of the object itself: a captured variable's cell read gives what it holds, which runs as the
			// read value runs
			if x.Objects.Kind[r.obj] != model.ObjCapture {
				continue
			}
			for _, m := range p.readObjects(f, op) {
				deps = append(deps, runDep{dep: runNode{r.fn, m}, prefix: nowRun})
			}
		default:
			own = append(own, openRun(model.ReasonNoPointsTo)) // stored, sent or handed on where no step follows it
		}
	}
	for _, s := range x.Returns.Set {
		if x.Sets.Reason[s] == model.ReasonInvalid && slices.Contains(cellbind.Members(x, s), r.obj) {
			own = append(own, openRun(model.ReasonNoPointsTo)) // returned: who runs it is the callers'
		}
	}
	return own, deps
}

// handed is how call op c of f runs the value it is handed in operand slot: its library rule's callbacks, each
// repository callee's summary of the parameter the slot binds, or open where neither is known.
func (p *runPass) handed(f *fnInfo, c, slot uint32) (own []runItem, deps []runDep) {
	gr := p.gr
	x := f.x
	site := f.value(c)
	l := &x.Library
	lo, hi := cellbind.LibRows(x, c)
	named := false // a library row states what the library does with the operand
	for n := lo; n < hi; n++ {
		named = named || l.End[n] == model.EndCallback && l.To[n] == slot && !l.InvokesMember(n) || l.End[n] == model.EndMemory && l.From[n] == slot
	}
	if why, gap := gapReason(x, c); gap && !named {
		return []runItem{openRun(why)}, nil
	}
	if gr.Flags[site]&(FlagIndirect|FlagOpenDispatch) != 0 {
		return []runItem{openRun(model.ReasonOpenDispatch)}, nil
	}
	spawns := spawnsAt(x, c)
	for n := lo; n < hi; n++ {
		switch {
		case l.End[n] == model.EndCallback && l.To[n] == slot && !l.InvokesMember(n): // a member's function is not the value handed
			own = append(own, libraryRun(l, n, spawns))
		case l.End[n] == model.EndMemory && l.From[n] == slot:
			own = append(own, openRun(model.ReasonOutsideCode)) // the library keeps it: who runs it is not stated
		}
	}
	bound := false
	gr.bindCallees(site, func(to callee) {
		if to.back != noSlot && to.back != slot {
			return // a method of another operand, which the library passes nothing of this one the rows state
		}
		g := to.f
		pm, ok := to.param(int(slot))
		if !ok {
			own = append(own, openRun(model.ReasonNoPointsTo)) // a rest parameter or one no object names
			return
		}
		bound = true
		deps = append(deps, runDep{dep: runNode{gr.callableOf(g), pm}, prefix: nowRun})
	})
	if !bound && hi == lo && len(own) == 0 && gr.anyTarget(site, func(t uint32) bool { return !gr.Fn(t) || gr.fns[t].absent }) {
		own = append(own, openRun(gr.callOpenReason(site))) // a callee with no facts and no rule
	}
	return own, deps
}

// spawnsAt reports whether what library call c hands its callbacks runs on a new goroutine or thread: the call is a
// spawn event (errgroup.Go, WaitGroup.Go), or a spawn event of the function acts on an object the call's result is
// (Python's Thread(target=f) is started by its start()).
func spawnsAt(x *model.AcrossFacts, c uint32) bool {
	made := map[uint32]bool{} // the call's result objects
	for m, k := range x.Objects.Kind {
		if k == model.ObjResult && uint32(x.Objects.Op[m]) == c {
			made[uint32(m)] = true
		}
	}
	for r, op := range x.Events.Op {
		if x.Events.Kind[r] != model.EventSpawn {
			continue
		}
		if uint32(op) == c {
			return true
		}
		if s, ok := cellbind.OriginSet(x, uint32(op), x.Events.Operand[r]); ok && x.Sets.Reason[s] == model.ReasonInvalid {
			for _, m := range cellbind.Members(x, s) {
				if made[m] {
					return true
				}
			}
		}
	}
	return false
}

// libraryRun is the run library row n (an EndCallback row) states: before the call returns, or after it — on a new
// goroutine when the call spawns, else later —, invoked by library code; open where the rule states no time.
func libraryRun(l *model.AcrossLibrary, n int, spawns bool) runItem {
	w := model.WhenInvalid
	if n < len(l.When) {
		w = l.When[n]
	}
	switch {
	case w == model.WhenInvalid:
		return openRun(model.ReasonOutsideCode)
	case w.Before():
		return runItem{when: model.WhenNow, outside: true}
	}
	ev := model.EventSchedule
	if spawns {
		ev = model.EventSpawn
	}
	return runItem{when: w, event: ev, outside: true}
}

// captured is the read of the closure creation op c of f capturing the value at capture position j: the closure's
// run of its capture object, after the function's run of the closure value c makes; nil where the closure names no
// object at the capture, false where the closure or its value is not known.
func (p *runPass) captured(f *fnInfo, c, j uint32) (*runDep, bool) {
	gr := p.gr
	x := f.x
	made := model.NoIndex
	for m, k := range x.Objects.Kind {
		if k == model.ObjClosure && uint32(x.Objects.Op[m]) == c {
			made = uint32(m)
		}
	}
	if made == model.NoIndex {
		return nil, false
	}
	var g *fnInfo
	gr.Fwd.Edges(f.value(c), graphaccess.FamLink, func(k uint32) {
		if t := gr.Fwd.To[k]; gr.Fwd.Kind[k] == model.EdgeKStatic && gr.Fwd.Aux[k]&model.AuxCreation != 0 && gr.Fn(t) && !gr.fns[t].absent {
			g = gr.fns[t]
		}
	})
	if g == nil || g.x == nil {
		return nil, false
	}
	for m, k := range g.x.Objects.Kind {
		op := g.x.Objects.Op[m]
		if k == model.ObjCapture && g.b.Ops.Kind[op] == model.OpCaptureIn && uint32(g.b.Ops.B[op]) == j {
			via := runNode{gr.Owner[f.block(model.NoBlock)], made}
			return &runDep{dep: runNode{gr.callableOf(g), uint32(m)}, via: &via}, true
		}
	}
	return nil, true // the closure names no object at the capture: it runs nothing through it
}

// sent is how the value a channel send op c of f sends is run: by each receive of a channel held in the same field
// (a receive or a range over the channel, in any callable: receivers), later, on the receiver's goroutine, as the
// receiver runs what it receives; open where the send's channel is not only channels held in fields (a channel made
// here, a parameter's: which code receives from it is not stated by a key) or no receive of the field is known.
func (p *runPass) sent(f *fnInfo, c uint32) (own []runItem, deps []runDep) {
	keys, ok := chanFieldKeys(f.x, c)
	if !ok {
		return []runItem{openRun(model.ReasonNoPointsTo)}, nil
	}
	recv := p.receivers()
	later := runItem{when: model.WhenLater, event: model.EventSchedule}
	found := false
	for _, k := range keys {
		for _, at := range recv[k] {
			found = true
			for _, m := range p.receivedObjects(p.gr.fns[at[0]], at[1]) {
				deps = append(deps, runDep{dep: runNode{at[0], m}, prefix: later})
			}
		}
	}
	if !found || p.recvOpen {
		// no receive of the field is known, or a receive whose channel is not known may take the value
		own = append(own, openRun(model.ReasonNoPointsTo))
	}
	return own, deps
}

// chanFieldKeys are the field keys of the channels channel op c of facts x acts on (its operand 0): each a channel
// read from a field (an ObjRead or ObjInterior of a field key); false when any is no such channel or the set is open.
func chanFieldKeys(x *model.AcrossFacts, c uint32) ([]model.KeyHash, bool) {
	s, ok := cellbind.OriginSet(x, c, 0)
	if !ok || x.Sets.Reason[s] != model.ReasonInvalid {
		return nil, false
	}
	ms := cellbind.Members(x, s)
	keys := make([]model.KeyHash, 0, len(ms))
	for _, m := range ms {
		if k := x.Objects.Kind[m]; k != model.ObjRead && k != model.ObjInterior || x.Objects.KeyKind[m] != model.PartitionField {
			return nil, false
		}
		keys = append(keys, x.Objects.Key[m])
	}
	return keys, len(keys) > 0
}

// receivers are, per field key, the (callable, op) pairs receiving from a channel held in that field: channel
// receives and ranges over a channel, made once per pass.
func (p *runPass) receivers() map[model.KeyHash][][2]uint32 {
	if p.recv != nil {
		return p.recv
	}
	p.recv = map[model.KeyHash][][2]uint32{}
	for c, f := range p.gr.fns {
		if f == nil || f.absent || f.x == nil {
			continue
		}
		for i, k := range f.b.Ops.Kind {
			p.work++
			if k != model.OpChanRecv && (k != model.OpIterNext || model.IterSource(f.b.Ops.Sub[i]) != model.IterChannel) {
				continue
			}
			// every field a channel the receive may act on is held in (a channel no field holds receives no field's
			// sends; an open set may be any channel: its receive is listed under no key, and a send whose channel it
			// may be stays open below only if it finds no receive at all)
			x := f.x
			s, ok := cellbind.OriginSet(x, uint32(i), 0)
			if !ok || x.Sets.Reason[s] != model.ReasonInvalid {
				p.recvOpen = true
				continue
			}
			for _, m := range cellbind.Members(x, s) {
				if k := x.Objects.Kind[m]; (k == model.ObjRead || k == model.ObjInterior) && x.Objects.KeyKind[m] == model.PartitionField {
					p.recv[x.Objects.Key[m]] = append(p.recv[x.Objects.Key[m]], [2]uint32{uint32(c), uint32(i)})
				}
			}
		}
	}
	return p.recv
}

// receivedObjects are the objects the value a receive op i of f gives can be: its own origin row's, or, for a range
// step over a channel, its element's.
func (p *runPass) receivedObjects(f *fnInfo, i uint32) []uint32 {
	x, b := f.x, f.b
	var out []uint32
	self := func(op uint32) {
		if s, ok := cellbind.OriginSet(x, op, model.OperandSelf); ok && x.Sets.Reason[s] == model.ReasonInvalid {
			out = append(out, cellbind.Members(x, s)...)
		}
	}
	self(i)
	for op, k := range b.Ops.Kind {
		if (k == model.OpIterElem || k == model.OpExtract) && uint32(b.Ops.A[op]) == i {
			self(uint32(op))
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// readObjects are the objects the value access op i of f reads can be (its own origin row's).
func (p *runPass) readObjects(f *fnInfo, i uint32) []uint32 {
	x := f.x
	if s, ok := cellbind.OriginSet(x, i, model.OperandSelf); ok && x.Sets.Reason[s] == model.ReasonInvalid {
		return cellbind.Members(x, s)
	}
	return nil
}

// functionPassed are the (callable, operand slot) pairs some call binds an argument to that holds a function value
// (a function, a closure or a bound method: invokedMade's objects): the parameters whose undecided run is stored.
func (gr *Graph) functionPassed(work *int64) map[[2]uint32]bool {
	out := map[[2]uint32]bool{}
	for _, f := range gr.fns {
		if f == nil || f.absent || f.x == nil {
			continue
		}
		x := f.x
		for r, op := range x.Origins.Op {
			*work++
			slot := x.Origins.Operand[r]
			if f.b.Ops.Kind[op] != model.OpCall || slot < cellbind.SlotExtra || slot == model.OperandSelf {
				continue
			}
			fn := false
			gr.invokedMade(f, uint32(op), slot, func(*fnInfo, uint32) { fn = true })
			if !fn {
				continue
			}
			gr.callTargetsOf(f.value(uint32(op)), func(t uint32) { out[[2]uint32{t, slot}] = true })
		}
	}
	return out
}

// helperRunsAt visits each call op c of f with each run row rec states of a callee its call rows name (through
// dispatch nodes to their candidates: callTargetsOf) for an argument slot the call has.
func (gr *Graph) helperRunsAt(f *fnInfo, rec *model.BelowRecord, visit func(c uint32, row int)) {
	if len(rec.Runs) != len(gr.cl.Nodes.Unit) {
		return
	}
	for i, k := range f.b.Ops.Kind {
		if k != model.OpCall {
			continue
		}
		gr.callTargetsOf(f.value(uint32(i)), func(t uint32) {
			sp := rec.Runs[t]
			for row := sp.Off; row < sp.Off+sp.N; row++ {
				if _, ok := f.b.CallOperand(model.OpIx(i), rec.RunSlot[row]); ok {
					visit(uint32(i), int(row))
				}
			}
		})
	}
}
