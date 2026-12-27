package memgraph

import (
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// The held sync run's objects and locks (model.SyncRecord, read with the closer, closer_held.go), numbered in the range
// 110–119 (famCount bounds them):
//   - FamEvent: an event's op → each object it acts on (a value making it, or a field or package variable declaration);
//     Aux the event's kind (model.EventKind), Compl Exact where the objects are all of the operand and each is one
//     object, Open otherwise with why (the follow's reason, or InstanceNotDecided for a field's declaration: which
//     instance is not told apart). An event with no object (a spawn statement) or whose objects are not known has no
//     row: the held attributes events and eventOpen say what it is and why.
//   - FamHeld: an access of shared state → the lock event taking each lock every path to it holds (in its function,
//     or in a caller holding it at a plain call, mapped by the receiver and argument binding); Aux the lock's anchor
//     (model.SyncAnchor), whether the access is of the anchor's object (model.SyncSame, the next nibble) and whether it
//     is a read lock (bit 8), Slot the anchor's position (a parameter's, NoIndex the receiver, an object's row).
//   - FamHeldEntry: a callable → the lock event taking each lock held at its entry (Aux and Slot as FamHeld's, its
//     same-object nibble zero).
//   - FamSpawnEntry: a spawn statement's call → the start of each callee's entry block (the goroutine's first step): the
//     call rows marked AuxSpawn, which the control-flow families do not step (a spawned call does not run in its
//     caller's flow). Happens-before (common.json sync-rules) steps it.
//   - FamCallbackEntry: a library call → the start of each repository callable's entry block the call invokes (a
//     function value it is handed: AcrossLibrary EndCallback, through the operand's origins; a method it calls on an
//     operand: link's KCallback row), Aux the invocation's timing (model.CallbackWhen: before the call returns, Now,
//     Each or Maybe; after, Later or Repeated; Unstated where the rule states none). Happens-before steps it whatever
//     the timing (the call starts before the invocation); the held-lock pass reads the timing (only an invocation
//     before the call returns runs while the caller holds its locks).
//   - FamCallbackExit: a Return exit block of a callable a library call invokes → where its return leads, Aux the
//     timing: invoked before the call returns, the call's continuation in the caller; invoked after it returns by a
//     call that spawns (an EventSpawn: errgroup.Group.Go, sync.WaitGroup.Go), each object of the spawn event, which the
//     library signals when the callback returns, as a done signal (a join on the object waits for it).
//   - FamCallbackCall: a creation (a value making a function value) → each library call handed the function value
//     that invokes it (AcrossLibrary EndCallback, through the operand's origins), Aux the invocation's timing as
//     FamCallbackEntry's: where the function the creation makes runs from when no repository code calls it. A row
//     exists only for an operand whose origin set is closed; it is Exact for an invocation before the call returns
//     (on the caller's thread, inside the call), Open (OutsideCode) for one after it or at a time the rule does not
//     state, which runs from library code.
const (
	FamEvent graphaccess.Family = 110 + iota
	FamHeld
	FamHeldEntry
	FamSpawnEntry
	FamCallbackEntry
	FamCallbackExit
)

// FamCallbackCall is the callback-call family (described above); its number follows FamRegistration's
// (registration.go, 116).
const FamCallbackCall graphaccess.Family = 117

// FamQueuedEntry is the queued-entry family: a point where a callback queued on the caller's event loop may run (a
// library call's EndCallback or EndMethod row flagged LibQueued: a timer, a promise reaction, an asyncio task) → the
// start of the invoked callable's entry block. The points are the call's queue points the sync record stores
// (model.SyncRecord's Queue and Point columns: the running task's suspensions a path from the call reaches, through
// the stored callers past the scheduling function's exits): the loop runs the callback no earlier than the next one,
// so what runs between the call and it happens before the callback. A suspension op's node stands for its point (what
// follows it runs after the callback may have), an exit block's node for its end. Aux the timing (Later or Repeated).
// Happens-before (common.json sync-rules) steps it; the call's own FamCallbackEntry row stays (the call starts before
// the callback). A generation whose sync record stores no queue points has no row.
const FamQueuedEntry graphaccess.Family = 118

func init() {
	Families = append(Families, FamEvent, FamHeld, FamHeldEntry, FamSpawnEntry, FamCallbackEntry, FamCallbackExit, FamCallbackCall,
		FamQueuedEntry)
	familyNames[FamQueuedEntry] = "queued-entry"
	familyDecls[FamQueuedEntry] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindValue}, {KindValue, KindBlock}, {KindBlock, KindValue},
		{KindBlock, KindBlock}}, AuxValues: enumVocab(model.CallbackWhenValues())(),
		AuxInAnswer: func(_ model.EdgeKind, aux uint32) string { return model.CallbackWhen(aux).String() }}
	familyNames[FamCallbackEntry] = "callback-entry"
	familyNames[FamCallbackExit] = "callback-exit"
	familyNames[FamCallbackCall] = "callback-call"
	whenAnswer := func(_ model.EdgeKind, aux uint32) string { return model.CallbackWhen(aux).String() }
	familyDecls[FamCallbackCall] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindValue}}, Compl: true,
		AuxValues: enumVocab(model.CallbackWhenValues())(), AuxInAnswer: whenAnswer}
	familyDecls[FamCallbackEntry] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindValue}, {KindValue, KindBlock}},
		AuxValues: enumVocab(model.CallbackWhenValues())(), AuxInAnswer: whenAnswer}
	familyDecls[FamCallbackExit] = famDecl{Fanout: PerSite, Pairs: []pair{{KindBlock, KindValue}, {KindBlock, KindBlock}, {KindBlock, KindDecl}}, Compl: true,
		AuxValues: enumVocab(model.CallbackWhenValues())(), AuxInAnswer: whenAnswer}
	familyNames[FamEvent] = "event"
	familyNames[FamHeld] = "held"
	familyNames[FamHeldEntry] = "held-entry"
	familyNames[FamSpawnEntry] = "spawn-entry"
	familyDecls[FamEvent] = famDecl{Fanout: ProgramWide, Pairs: []pair{{KindValue, KindValue}, {KindValue, KindDecl}}, Compl: true,
		AuxValues: enumVocab(model.EventKindValues())(), AuxInAnswer: func(_ model.EdgeKind, aux uint32) string { return model.EventKind(aux).String() }}
	held := famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindValue}, {KindCallable, KindValue}}, Slot: true, SlotInAnswer: true,
		SlotMeans:   "the lock's anchor position: a parameter's (NoIndex the receiver) or the function's object row",
		AuxData:     "the lock's anchor (model.SyncAnchor) in the low nibble, the access's same-object answer (model.SyncSame) in the next, bit 8 a read lock",
		AuxInAnswer: heldForm}
	familyDecls[FamHeld] = held
	familyDecls[FamHeldEntry] = held
	familyDecls[FamSpawnEntry] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindValue}, {KindValue, KindBlock}}}
	registerAttrs(
		&heldAttr{Name: "events", Carriers: kinds(KindValue), Vocab: enumVocab(model.EventKindValues()),
			Valid: func(v uint32) bool { return model.EventKind(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				f, i, ok := gr.opOf(n)
				if !ok || f.x == nil {
					return
				}
				for r, op := range f.x.Events.Op {
					if uint32(op) == i {
						visit(uint32(f.x.Events.Kind[r]))
					}
				}
				// a call handing a function value to a repository helper that runs it after it returns (runs_held.go)
				var seen []model.EventKind
				for _, r := range gr.runs.at[n] {
					if !slices.Contains(seen, r.event) {
						seen = append(seen, r.event)
						visit(uint32(r.event))
					}
				}
			}},
		// callbacksOpen: why the run of a function value the call hands to a repository function is not decided
		// (runs_held.go): the callbacks it lists may miss one
		&heldAttr{Name: "callbacksOpen", Carriers: kinds(KindValue), Vocab: enumVocab(model.ReasonValues()),
			Valid: func(v uint32) bool { return model.Reason(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if why, ok := gr.runs.open[n]; ok {
					visit(uint32(why))
				}
			}},
		// syncOpen: yes on every value, callable and file of a generation that stores no sync run (published before it,
		// or its run failed): its events, held locks and objects are not computed; absent where it stores one
		&heldAttr{Name: "syncOpen", Carriers: kinds(KindValue, KindCallable, KindFile), Vocab: yesNo, Valid: yesNoValid,
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if k := gr.Kinds[n]; gr.closer.rec == nil && (k == KindValue || k == KindCallable || k == KindFile) {
					visit(yesNoOf(true))
				}
			}},
		// eventOpen: per event of the op whose objects the record does not know, "<event kind> <reason>"
		&heldAttr{Name: "eventOpen", Carriers: kinds(KindValue), Keys: func(gr *Graph, n uint32, visit func(string)) {
			for _, x := range gr.closer.eventOpen[n] {
				visit(x)
			}
		}},
	)
}

// heldForm names a held row's Aux: the anchor, the same-object answer (on an access's row) and the lock's kind.
func heldForm(_ model.EdgeKind, aux uint32) string {
	s := model.SyncAnchor(aux & 0xf).String()
	if same := model.SyncSame(aux >> 4 & 0xf); same != model.SameInvalid {
		s += " " + same.String()
	}
	if aux&(1<<8) != 0 {
		return s + " read"
	}
	return s + " write"
}

// syncRows appends the held sync record's object and lock rows and the spawn rows. A row naming a callable the load
// does not hold (a per-scope load) is not held; one naming an op its callable does not have fails the load (it was
// computed from other facts).
func (gr *Graph) syncRows(rows []row) ([]row, error) {
	gr.closer.eventOpen = map[uint32][]string{}
	rows = gr.spawnEntryRows(rows)
	r := gr.closer.rec
	if r == nil {
		return gr.callbackRows(rows, nil, nil), nil
	}
	queued, err := gr.queuePointRows(r)
	if err != nil {
		return nil, err
	}
	spawned := map[uint32][]row{} // per call value, its spawn events' object rows
	op := func(c uint32, i model.OpIx) (uint32, bool, error) {
		if int(c) >= len(gr.fns) {
			return 0, false, fmt.Errorf("%w: the sync record names call-layer node %d of %d", store.ErrCorrupt, c, len(gr.fns))
		}
		f := gr.fns[c]
		if f == nil {
			return 0, false, nil
		}
		if int(i) >= len(f.b.Ops.Kind) {
			return 0, false, fmt.Errorf("%w: the sync record names op %d of %s, which it does not have", store.ErrCorrupt, i, gr.NodeID(c))
		}
		return f.value(uint32(i)), true, nil
	}
	root := func(k uint32) (uint32, bool, error) {
		if r.RootFn[k] != model.NoIndex {
			return op(r.RootFn[k], r.RootOp[k])
		}
		d, ok := gr.Decls[DeclKey{Unit: r.RootUnit[k], Ext: r.RootExt[k], Path: r.Strings.At(r.RootPath[k]), Key: r.RootKey[k],
			Sub: r.RootSub[k], Plane: KindDecl}]
		return d, ok, nil // a declaration a per-scope load does not hold is not held
	}
	for e := range r.EvFn {
		c := r.EvFn[e]
		if !gr.Fn(c) {
			continue
		}
		f := gr.fns[c]
		if f.x == nil || int(r.EvRow[e]) >= len(f.x.Events.Op) {
			return nil, fmt.Errorf("%w: the sync record names event row %d of %s, which it does not have", store.ErrCorrupt, r.EvRow[e], gr.NodeID(c))
		}
		v := f.value(uint32(f.x.Events.Op[r.EvRow[e]]))
		kind := uint32(f.x.Events.Kind[r.EvRow[e]])
		if r.EvWhy[e] != model.ReasonInvalid {
			gr.closer.eventOpen[v] = append(gr.closer.eventOpen[v], model.EventKind(kind).String()+" "+r.EvWhy[e].String())
		}
		sp := r.EvRoots[e]
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			to, ok, err := root(k)
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			x := row{from: v, to: to, fam: FamEvent, aux: kind, compl: model.CompletenessExact}
			switch {
			case r.EvWhy[e] != model.ReasonInvalid:
				x.compl, x.reason = model.CompletenessOpen, r.EvWhy[e]
			case r.RootGrain[k] == model.GrainDeclaration:
				x.compl, x.reason = model.CompletenessOpen, model.ReasonInstanceNotDecided
			}
			rows = append(rows, x)
			if model.EventKind(kind) == model.EventSpawn {
				spawned[v] = append(spawned[v], x)
			}
		}
	}
	items := func(from uint32, sp model.Span, fam graphaccess.Family) ([]row, error) {
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			to, ok, err := op(r.ItemTakenFn[k], r.ItemTakenOp[k])
			if err != nil {
				return nil, err
			}
			if !ok {
				continue
			}
			aux := uint32(r.ItemAnchor[k]) | uint32(r.ItemSame[k])<<4 | uint32(r.ItemShared[k])<<8
			rows = append(rows, row{from: from, to: to, fam: fam, aux: aux, slot: r.ItemPos[k]})
		}
		return rows, nil
	}
	for h := range r.HeldFn {
		v, ok, e := op(r.HeldFn[h], r.HeldOp[h])
		if e != nil {
			return nil, e
		}
		if ok {
			if rows, err = items(v, r.HeldItems[h], FamHeld); err != nil {
				return nil, err
			}
		}
	}
	for h, c := range r.EntryFn {
		if !gr.Fn(c) {
			continue
		}
		if rows, err = items(c, r.EntryItems[h], FamHeldEntry); err != nil {
			return nil, err
		}
	}
	return gr.callbackRows(rows, spawned, queued), nil
}

// queuePointRows are the sync record's queue points by queueing call value: the node of each point (a suspension
// op's value, an exit block's node). A point or call in a callable the load does not hold (a per-scope load) is not
// held; one naming an op or block its callable does not have fails the load.
func (gr *Graph) queuePointRows(r *model.SyncRecord) (map[uint32][]uint32, error) {
	out := map[uint32][]uint32{}
	for q, c := range r.QueueFn {
		if !gr.Fn(c) {
			continue
		}
		f := gr.fns[c]
		if int(r.QueueOp[q]) >= len(f.b.Ops.Kind) {
			return nil, fmt.Errorf("%w: the sync record queues at op %d of %s, which it does not have", store.ErrCorrupt, r.QueueOp[q], gr.NodeID(c))
		}
		v := f.value(uint32(r.QueueOp[q]))
		sp := r.QueuePoints[q]
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			pc := r.PointFn[k]
			if !gr.Fn(pc) {
				continue
			}
			pf := gr.fns[pc]
			switch {
			case r.PointOp[k] != model.NoOp && int(r.PointOp[k]) < len(pf.b.Ops.Kind):
				out[v] = append(out[v], pf.value(uint32(r.PointOp[k])))
			case r.PointOp[k] == model.NoOp && int(r.PointExit[k]) < len(pf.b.Blocks.Exit):
				out[v] = append(out[v], pf.block(r.PointExit[k]))
			default:
				return nil, fmt.Errorf("%w: the sync record names queue point %d of %s, which it does not have", store.ErrCorrupt, k, gr.NodeID(pc))
			}
		}
	}
	return out, nil
}

// spawnEntryRows appends a row from each spawned call (a call row marked AuxSpawn) to the start of its callee's entry
// block, through dispatch nodes to their candidates.
func (gr *Graph) spawnEntryRows(rows []row) []row {
	for _, f := range gr.fns {
		if f == nil {
			continue
		}
		for i, k := range f.b.Ops.Kind {
			if k != model.OpCall || model.CallMode(f.b.Ops.Sub[i]) != model.CallSpawn {
				continue
			}
			v := f.value(uint32(i))
			gr.callTargetsOf(v, func(t uint32) {
				if tf := gr.fns[t]; len(tf.b.Blocks.Exit) > 0 {
					rows = append(rows, row{from: v, to: tf.blockStart(0), fam: FamSpawnEntry})
				}
			})
		}
	}
	return rows
}

// callbackEntries calls visit with each repository callable library call op c of f invokes, with the invocation's
// timing and the value of f making the function value it is handed (model.NoIndex for a method): the function values
// its EndCallback rows name (through the operand's origins), the methods its KCallback link rows name for the operand
// an EndMethod row names, and the functions a callable it invokes returns for it to invoke later (a disposer row:
// disposers, made by a value of that callable). queued says the library queues the invocation on the caller's event
// loop (LibQueued); a disposer is never queued by its row.
func (gr *Graph) callbackEntries(f *fnInfo, visit func(c uint32, g *fnInfo, when model.CallbackWhen, made uint32, queued bool)) {
	l := &f.x.Library
	if len(l.When) != len(l.Call) {
		return // a generation written before the timing was stored: no invocation is stated
	}
	for n := range l.Call {
		c := uint32(l.Call[n])
		queued := l.Flags[n]&model.LibQueued != 0
		if l.End[n] == model.EndCallback {
			gr.invokedRow(f, n, func(g *fnInfo, made uint32) { visit(c, g, l.When[n], made, queued) })
		}
		if disposerRow(l, n) {
			gr.disposers(f, n, func(h *fnInfo, made uint32) { visit(c, h, disposerWhen(l, n), made, false) })
		}
		if l.End[n] == model.EndMethod {
			gr.Fwd.Edges(f.value(c), graphaccess.FamLink, func(k uint32) {
				if t := gr.Fwd.To[k]; gr.Fwd.Kind[k] == model.EdgeKCallback && gr.Fwd.Aux[k] == l.To[n] && gr.Fn(t) {
					visit(c, gr.fns[t], l.When[n], model.NoIndex, queued)
				}
			})
		}
	}
}

// callbackRows appends a row from each library call to the start of each callable it invokes (FamCallbackEntry), and
// from each Return exit of such a callable to where its return leads (FamCallbackExit): the call's continuation for an
// invocation before the call returns; the objects of the call's spawn events (spawned, per call value) for one after.
// An invocation queued on the caller's event loop also starts at each of the call's stored queue points (queued, per
// call value: FamQueuedEntry).
func (gr *Graph) callbackRows(rows []row, spawned map[uint32][]row, queued map[uint32][]uint32) []row {
	gr.loopRun = map[uint32]bool{}
	for _, f := range gr.fns {
		if f == nil || f.absent || f.x == nil {
			continue
		}
		seen := map[[4]uint32]bool{}
		add := func(x row) {
			if k := [4]uint32{x.from, x.to, x.aux, uint32(x.fam)}; !seen[k] {
				seen[k] = true
				rows = append(rows, x)
			}
		}
		gr.callbackEntries(f, func(c uint32, g *fnInfo, when model.CallbackWhen, made uint32, onLoop bool) {
			v := f.value(c)
			if onLoop && !when.Before() && len(g.b.Blocks.Exit) > 0 {
				// queued on the caller's event loop: it may run at each of the call's queue points
				if fc := gr.Owner[g.block(0)]; fc != model.NoIndex {
					gr.loopRun[fc] = true
				}
				for _, s := range queued[v] {
					add(row{from: s, to: g.blockStart(0), fam: FamQueuedEntry, aux: uint32(when)})
				}
			}
			if made != model.NoIndex {
				x := row{from: made, to: v, fam: FamCallbackCall, aux: uint32(when), compl: model.CompletenessExact}
				if !when.Before() {
					x.compl, x.reason = model.CompletenessOpen, model.ReasonOutsideCode
				}
				add(x)
			}
			if len(g.b.Blocks.Exit) == 0 {
				return
			}
			add(row{from: v, to: g.blockStart(0), fam: FamCallbackEntry, aux: uint32(when)})
			for blk, ex := range g.b.Blocks.Exit {
				if ex != model.ExitReturn {
					continue
				}
				from := g.block(model.BlockIx(blk))
				if when.Before() {
					if cont, ok := f.continuation(c); ok {
						add(row{from: from, to: cont, fam: FamCallbackExit, aux: uint32(when), compl: model.CompletenessExact})
					}
					continue
				}
				for _, ob := range spawned[v] {
					add(row{from: from, to: ob.to, fam: FamCallbackExit, aux: uint32(when), compl: ob.compl, reason: ob.reason})
				}
			}
		})
	}
	return gr.helperCallbackRows(rows) // the calls handing a function value to a repository helper (runs_held.go)
}

// continuation is what runs after op i returns (nextFlow of its block); false for an op in no block.
func (f *fnInfo) continuation(i uint32) (uint32, bool) {
	for blk, sp := range f.b.Blocks.Ops {
		if i >= sp.Off && i < sp.Off+sp.N {
			return f.nextFlow(uint32(blk), i), true
		}
	}
	return 0, false
}
