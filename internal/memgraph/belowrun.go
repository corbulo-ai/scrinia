package memgraph

import (
	"cmp"
	"context"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// BelowCode is the version of the code that computes the below run: this package's, as the reach run's (ReachCode).
// It names the stored record (store.GenBelowName).
func BelowCode() [32]byte { return reachCode }

// syncLabels are the catalogue labels of a call that orders another goroutine's earlier writes before what follows.
var syncLabels = map[model.LabelKind]bool{model.LabelLockAcquire: true, model.LabelJoin: true, model.LabelAcquire: true,
	model.LabelAtomic: true}

// keyReadKinds are the link rows naming a read's key node (the node → the read); keyWriteKinds the rows naming a
// writer of it (the writer → the node).
var (
	keyReadKinds  = map[model.EdgeKind]bool{model.EdgeVFieldRead: true, model.EdgeVGlobalRead: true, model.EdgeVElemLoad: true, model.EdgeVChanRecv: true}
	keyWriteKinds = map[model.EdgeKind]bool{model.EdgeVFieldWrite: true, model.EdgeVGlobalWrite: true, model.EdgeVGlobalInit: true,
		model.EdgeVElemStore: true, model.EdgeVChanSend: true}
)

// BelowRun is the generation's below run (model.BelowRecord), made once when the generation is published, over the
// held generation: plain set unions over the call layer's call rows that are no spawn (a spawned callee runs beside
// its caller, not below it), bottom-up over its strongly connected components (nodes that reach each other share one
// set):
//   - per node the keys a write at or below it writes: a callable's own writes' keys (link's writer rows, never a
//     part write by a call, AuxPartCall), and its callees';
//   - why what runs at or below it is not known (a callable without facts, an op with no rule or opaque, a store
//     through no known pointer, a call through a function value resolved across functions, an open dispatch node, a
//     unit whose aggregate portion is absent), carried to every caller: a node keeps the least reason at or below it,
//     by the reasons' fixed order, never by the order nodes are numbered in;
//   - whether something at or below it synchronises, writes library memory, and whether a spawn reaches it;
//   - for the forward memory follow (belowrun_forward.go): the read-below keys, and per parameter, receiver and
//     capture whether an object handed in through it escapes to code with no facts;
//   - per op type filters cover, whether they stop every raise at or below it (belowrun_typed.go);
//   - per callable the run summary: how it runs the function values handed in through its parameters after it
//     returns (belowrun_runs.go), whose repository-run values a spawn reaches.
//
// A call through a function value resolved across functions runs what its callee set holds: the generation's
// value-flow record flow states those sets (belowrun_values.go), and this record carries them to every later reader of
// a call's callees. An Absent value-flow record (its unit failed alone) fails the run with its reason.
//
// It reads no publication record but the value-flow record. work is its steps: the facts and rows it visited.
func (gr *Graph) BelowRun(ctx context.Context, flow *model.ValueFlowRecord) (rec *model.BelowRecord, work int64, err error) {
	n := len(gr.cl.Nodes.Unit)
	nodes, err := u32(n)
	if err != nil {
		return nil, 0, err
	}
	runs := &model.BelowRecord{}
	// the run's phases: the run summary, the value calls read from the value-flow record, the below pass, and
	// the channel aliases (their channel operands, origins and follow)
	endPortions := gr.phase("portions")
	own, err := gr.belowPortions(ctx)
	endPortions()
	if err != nil {
		return nil, 0, err
	}
	endSummary := gr.phase("run summary")
	helperSpawned, runWork, err := gr.runSummary(ctx, runs)
	endSummary()
	if err != nil {
		return nil, 0, err
	}
	gr.prof.Count("run summary steps", runWork) // its own row of the growth matrix
	endCalls := gr.phase("value calls")
	vc, err := gr.flowValueCalls(flow)
	endCalls()
	if err != nil {
		return nil, 0, err
	}
	rec, vw, err := gr.belowRecord(ctx, nodes, runs, vc, helperSpawned, own)
	if err != nil {
		return nil, 0, err
	}
	endAliases := gr.phase("chan aliases")
	ch, err := gr.chanAliases(ctx, rec, flow)
	endAliases()
	if err != nil {
		return nil, 0, err
	}
	return rec, own.work + vw + runWork + ch, nil
}

// belowRecord makes the below record but its channel alias decision, with the callee sets vc of the calls through a
// function value held, in one below pass; it returns the record and the pass's steps. The graph holds nothing of the
// record when it returns.
func (gr *Graph) belowRecord(ctx context.Context, nodes uint32, runs *model.BelowRecord, vc calleeSets, helperSpawned map[uint32]bool,
	own *belowOwn) (_ *model.BelowRecord, work int64, err error) {
	defer func() {
		gr.dropBelow()
		err = cmpErr(err, gr.HoldForward(nil))
	}()
	defer gr.phase("below pass")()
	n := len(gr.cl.Nodes.Unit)
	rec := &model.BelowRecord{Head: model.BelowHead{Nodes: nodes}, Unknown: make([]model.Reason, n), Flags: make([]uint8, n),
		Set: make([]uint32, n), Runs: runs.Runs, RunSlot: runs.RunSlot, RunWhen: runs.RunWhen, RunEvent: runs.RunEvent,
		RunOutside: runs.RunOutside, RunWhy: runs.RunWhy}
	vc.columns(gr, rec)
	gr.holdValueCalls(rec)
	w, err := gr.belowPass(ctx, rec, helperSpawned, own)
	return rec, w, err
}

// cmpErr is err, or other when err is nil.
func cmpErr(err, other error) error {
	if err != nil {
		return err
	}
	return other
}

// belowPass fills rec's columns but the run summary's, the channel alias decision's and the resolved calls through a
// function value (whose callee sets the graph holds: holdValueCalls); it returns its steps.
func (gr *Graph) belowPass(ctx context.Context, rec *model.BelowRecord, helperSpawned map[uint32]bool, own *belowOwn) (work int64, err error) {
	n := len(gr.cl.Nodes.Unit)
	bp := &belowPass{gr: gr, unknown: map[uint32]model.Reason{}, syncs: map[uint32]bool{}, spawned: map[uint32]bool{},
		libWrite: map[uint32]bool{}, shared: map[uint32]bool{}, own: own.writes}
	bp.local(helperSpawned, own)
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	bp.propagate()
	s := gr.condensation()
	if err := ctx.Err(); err != nil {
		return 0, err
	}
	libBelow := make([]bool, len(s.members))
	// Tarjan completes a component only after every component it reaches: a component writes library memory below it
	// when one of its nodes or a component it calls does
	for c, members := range s.members {
		for _, v := range members {
			libBelow[c] = libBelow[c] || bp.libWrite[v]
		}
		for _, d := range s.succs[c] {
			libBelow[c] = libBelow[c] || libBelow[d]
		}
		work += int64(len(members) + len(s.succs[c]))
	}
	for x := 0; x < n; x++ {
		c := s.comp[x]
		rec.Set[x] = c
		if r, ok := bp.unknown[uint32(x)]; ok {
			rec.Unknown[x] = r
		}
		if bp.syncs[uint32(x)] {
			rec.Flags[x] |= model.BelowSyncs
		}
		if bp.spawned[uint32(x)] {
			rec.Flags[x] |= model.BelowSpawned
		}
		if libBelow[c] {
			rec.Flags[x] |= model.BelowLibWrite
		}
		if bp.shared[uint32(x)] {
			rec.Flags[x] |= model.BelowWritesShared
		}
	}
	for g := range bp.libWrite {
		if bp.spawned[g] {
			rec.Head.LibSpawned = 1
		}
	}
	work += gr.typedCovers(s, rec)
	endKeys := gr.phase("key sets")
	kw, release, err := gr.writtenKeys(s, bp, rec)
	endKeys()
	if err != nil {
		return 0, err
	}
	defer func() { err = cmpErr(err, release()) }()
	endForward := gr.phase("forward below")
	fw, err := gr.forwardBelow(ctx, rec, s, own)
	endForward()
	if err != nil {
		return 0, err
	}
	endDefUse := gr.phase("def-use edges")
	du, err := gr.defUseEdges(ctx, rec)
	endDefUse()
	if err != nil {
		return 0, err
	}
	gr.prof.Count("def-use edge steps", du)
	work += du
	endEscapes := gr.phase("escape summary")
	esc, err := gr.escapeSummary(ctx, rec)
	endEscapes()
	if err != nil {
		return 0, err
	}
	return work + bp.work + kw + fw + esc, nil
}

// belowPass holds the per-node facts of the below run while it lasts.
type belowPass struct {
	gr       *Graph
	unknown  map[uint32]model.Reason // node → why what runs at or below it is not known
	syncs    map[uint32]bool         // node → something at or below it synchronises
	spawned  map[uint32]bool         // callables a spawn reaches
	libWrite map[uint32]bool         // callable → it writes library memory
	shared   map[uint32]bool         // node → a write of a shared variable runs at or below it (model.BelowWritesShared)
	own      map[uint32][]uint32     // callable → the key nodes its own writes write, ascending
	work     int64
}

// local reads each callable's own facts from its unit's portion (own): what in it is not known, whether it
// synchronises, whether it writes library memory or a shared variable; and the callables a spawn reaches, from the
// spawn rows and from helper (the function values calls hand to repository functions that run them on another
// goroutine: runSummary).
func (bp *belowPass) local(helper map[uint32]bool, own *belowOwn) {
	gr := bp.gr
	for c, f := range gr.fns {
		if f == nil {
			continue
		}
		g := uint32(c)
		if f.absent {
			bp.mark(g, gr.cl.Nodes.Reason[g])
			continue
		}
		for _, i := range own.whyOps[g] {
			bp.work++
			bp.mark(g, gr.Why[f.value(i)])
		}
		if own.store[g] {
			bp.mark(g, model.ReasonNoPointsTo)
		}
		for _, i := range own.indirect[g] {
			bp.work++
			if !gr.valueResolved(f.value(i)) {
				// a call through a function value resolved across functions whose callee set is not closed
				// (belowrun_values.go): no call-layer row names its callees, so what runs below it is not known
				bp.mark(g, model.ReasonOpenDispatch)
			}
		}
		if own.recv[g] {
			bp.syncs[g] = true
		}
		if own.libWrite[g] {
			bp.libWrite[g] = true
		}
		bp.shared[g] = own.shared[g]
	}
	for x := range gr.cl.Nodes.Unit {
		if gr.openDispatch(uint32(x)) {
			bp.mark(uint32(x), model.ReasonOpenDispatch)
		}
	}
	for x, u := range gr.cl.Nodes.Unit {
		if why, absent := gr.aggWhy[u]; absent && gr.Fn(uint32(x)) {
			// the unit's aggregate portion is absent: whether its callables synchronise is not known
			bp.mark(uint32(x), cmp.Or(why, model.ReasonNotBuilt))
		}
	}
	for u, p := range gr.aggs {
		if p == nil {
			continue // absent: its callables are marked above
		}
		for i, k := range p.Effects.Kind {
			if !syncLabels[k] {
				continue
			}
			for s := p.Effects.Off[i]; s < p.Effects.Off[i+1]; s++ {
				v, held := gr.opNode(uint32(u), p.EffectSites.Callable[s], p.EffectSites.Op[s])
				if c, ok := gr.callableAt[[2]uint32{uint32(u), p.EffectSites.Callable[s]}]; ok && (!held || gr.synchronises(v, k)) {
					bp.syncs[c] = true // a callable this load does not hold is no node of the run
				}
			}
		}
	}
	// the callables a spawn reaches: the targets of every spawn row and everything below them. The below run reads
	// every dispatch candidate: it runs before the reach run decides them, and its sets are what a call may reach
	// in any binary (a question narrows them by its own candidates: callRows)
	var queue []uint32
	for x := range gr.cl.Nodes.Unit {
		if helper[uint32(x)] && !bp.spawned[uint32(x)] {
			bp.spawned[uint32(x)] = true
			queue = append(queue, uint32(x))
		}
		gr.callRows(&gr.Fwd, uint32(x), WithTestCode, func(e uint32) {
			if t := gr.Fwd.To[e]; gr.Fwd.Aux[e]&model.AuxSpawn != 0 && !bp.spawned[t] {
				bp.spawned[t] = true
				queue = append(queue, t)
			}
		})
	}
	for len(queue) > 0 {
		x := queue[0]
		queue = queue[1:]
		gr.belowSuccs(x, true, func(t uint32) {
			if !bp.spawned[t] {
				bp.spawned[t] = true
				queue = append(queue, t)
			}
		})
	}
}

// freshDefs are the ops whose write of memory writes no cell an earlier object holds: a parameter's spill and a
// local's definition (the callable's own new storage), a creation (the object it makes), and a call (what its callees
// write is their own flag's, carried up).
var freshDefs = map[model.OpKind]bool{model.OpParam: true, model.OpDefine: true, model.OpConstructObject: true,
	model.OpConstructCollection: true, model.OpChanMake: true, model.OpClosure: true, model.OpCall: true, model.OpOpaqueCall: true}

// writesShared reports whether callable f writes a variable several objects share (model.BelowWritesShared): a write
// memory node of a variable no one object owns, other code's excepted, at an op that is no fresh definition.
func writesShared(f *fnInfo) bool {
	x := f.x
	for _, k := range f.keys {
		if k.kind != model.MemDef || x.Partitions.Kind[k.part] == model.PartitionOtherCode || x.Partitions.Owner[k.part] != model.NoIndex {
			continue
		}
		if int(k.ref) >= len(f.b.Ops.Kind) || !freshDefs[f.b.Ops.Kind[k.ref]] {
			return true
		}
	}
	return false
}

// mark records why what runs at call-layer node x is not known: the least of its reasons stays (the reasons' fixed
// order, never the order they are found in).
func (bp *belowPass) mark(x uint32, why model.Reason) {
	if r, ok := bp.unknown[x]; !ok || why < r {
		bp.unknown[x] = why
	}
}

// propagate carries the unknown and synchronising marks to every caller, over call rows that are no spawn and the
// resolved calls through a function value (belowPreds). A node's reason is the least of its own and those of the
// nodes below it (unknownUp).
func (bp *belowPass) propagate() {
	gr := bp.gr
	bp.unknownUp()
	up := func(marked func(uint32) bool, set func(to, from uint32)) {
		var queue []uint32
		for x := range gr.cl.Nodes.Unit {
			if marked(uint32(x)) {
				queue = append(queue, uint32(x))
			}
		}
		for len(queue) > 0 {
			x := queue[0]
			queue = queue[1:]
			gr.belowPreds(x, func(t uint32) {
				bp.work++
				if !marked(t) {
					set(t, x)
					queue = append(queue, t)
				}
			})
		}
	}
	up(func(x uint32) bool { return bp.syncs[x] }, func(t, _ uint32) { bp.syncs[t] = true })
	up(func(x uint32) bool { return bp.shared[x] }, func(t, _ uint32) { bp.shared[t] = true })
}

// unknownUp carries each node's own reason to its callers: a node's reason is the least reason (by the reasons' fixed
// order) a node at or below it was marked with, whatever order the nodes are numbered in. The marked nodes are taken
// least reason first, each one's callers followed in full before the next reason's: a node is reached first from
// its least reason, and once.
func (bp *belowPass) unknownUp() {
	gr := bp.gr
	own := make([]uint32, 0, len(bp.unknown))
	for x := range bp.unknown {
		own = append(own, x)
	}
	slices.SortFunc(own, func(a, b uint32) int { return cmp.Or(cmp.Compare(bp.unknown[a], bp.unknown[b]), cmp.Compare(a, b)) })
	reason := make(map[uint32]model.Reason, len(bp.unknown))
	var queue []uint32
	for _, s := range own {
		if _, ok := reason[s]; ok {
			continue
		}
		why := bp.unknown[s]
		reason[s] = why
		queue = append(queue[:0], s)
		for len(queue) > 0 {
			x := queue[0]
			queue = queue[1:]
			gr.belowPreds(x, func(t uint32) {
				bp.work++
				if _, ok := reason[t]; !ok {
					reason[t] = why
					queue = append(queue, t)
				}
			})
		}
	}
	bp.unknown = reason
}

// writtenKeys writes rec's written-below key sets over condensation s (Set, Sets, Members, Below, BelowComp, Keys): per
// component the declaration nodes its nodes' own writes write, named by their node ids, and the components it calls.
// The runs are charged to the unit until release; it returns its steps.
func (gr *Graph) writtenKeys(s *callSCCs, bp *belowPass, rec *model.BelowRecord) (work int64, release func() error, err error) {
	own, work := compOwn(s, func(v uint32) []uint32 { return bp.own[v] })
	var members int64
	for _, ks := range own {
		members += int64(len(ks))
	}
	if release, err = gr.chargeKeys(int64(len(own)), members); err != nil {
		return 0, nil, err
	}
	row, w, err := keyRowsOf([][][]uint32{own}, func(k uint32) (string, error) {
		id := gr.NodeID(k)
		if id == "?" {
			return "", fmt.Errorf("memgraph: the below run's key node %d has no id", k)
		}
		return id, nil
	}, &rec.Keys)
	work += w
	if err == nil {
		w, err = putOwn(own, row, &rec.Sets, &rec.Members)
		work += w
	}
	if err == nil {
		w, err = putBelow(s, &rec.Below, &rec.BelowComp)
		work += w
	}
	if err != nil {
		return 0, nil, cmpErr(err, release())
	}
	return work, release, nil
}
