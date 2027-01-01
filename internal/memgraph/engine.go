package memgraph

import (
	"context"
	"errors"
	"fmt"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	irun "github.com/corbulo-ai/scrinia/internal/run"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// Run executes question d from the start nodes: the one generic traversal. A fact is (entry, node, lane, read): read
// is the cell read whose other-code chain the fact is on (noRead elsewhere, Rule.Carry, spec 8 §1.2); the entry
// is the node a Push edge entered the current callable at and the lane it entered in (root: the start's context, or
// any caller). Every fact is expanded once; with d.MatchSites a Pop from a node under an entry leaves only through
// the sites that entered that entry, and one summary per entry (the Pop facts it reached) serves every later entry
// in the same lane through another site, each return in the lane its Pop left in (tabulation, IFDS style).
// a summary serves later entries of the same context — a callee entered in another lane is another
// entry, never one caller's returns leaked to another. No number bounds a run: it stops when no fact is left, the facts outside the question's scope its frontier.
func (gr *Graph) Run(ctx context.Context, d *Desc, starts []uint32) (*Result, error) {
	return gr.RunCode(ctx, d, starts, ProductionCode)
}

// RunCode is Run reading the code code names.
func (gr *Graph) RunCode(ctx context.Context, d *Desc, starts []uint32, code Code) (*Result, error) {
	return gr.runOn(ctx, d, starts, code, nil)
}

func (gr *Graph) runOn(ctx context.Context, d *Desc, starts []uint32, code Code, mk *mask) (*Result, error) {
	return gr.runRec(ctx, d, starts, code, mk, 0, nil)
}

func (gr *Graph) runRec(ctx context.Context, d *Desc, starts []uint32, code Code, mk *mask, record recording, share *SubShare) (*Result, error) {
	if code != ProductionCode && code != WithTestCode {
		return nil, fmt.Errorf("memgraph: unknown code choice %d", code)
	}
	if slices.Contains(d.StartKinds, KindGroup) {
		return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: %w; run it on a group answer", d.Name, query.ErrAnswerLocal))
	}
	res, err := gr.runOnce(ctx, d, starts, code, mk, record, share)
	if errors.Is(err, errKeptPending) { // the lane is the question's own after all
		own := *d
		own.KeptLane = 0
		return gr.runOnce(ctx, &own, starts, code, mk, record, share)
	}
	return res, err
}

// runOnce is runRec's run of the question.
func (gr *Graph) runOnce(ctx context.Context, d *Desc, starts []uint32, code Code, mk *mask, record recording, share *SubShare) (*Result, error) {
	return gr.observed(ctx, d, func(live *liveCounters) (*Result, error) {
		r := gr.newRun(d)
		r.live, r.mask, r.ctx, r.share = live, mk, ctx, share
		if d.routes() {
			r.fuse = &routesWork
		}
		r.res.TestCode = code == WithTestCode
		if len(starts) == 0 {
			// the start predicate is tested through the run: it reads the attributes decoded when tested and records
			// a break where the predicate is not decided
			// over an earlier answer the candidates are its nodes, in node order, not every node of the generation: an
			// on question costs what the answer holds
			tested := 0 // the nodes whose start predicate is tested: every node, or the keyed candidates
			// a find asked for its matches only records no break where its start predicate is undecided: it counts
			// the node left out (Desc.MatchesOnly)
			r.matching = d.MatchesOnly
			test := func(n uint32) {
				tested++
				undecided := r.undecided
				match := len(d.StartKinds) > 0 && in(d.StartKinds, gr.Kinds[n]) && mk.node(n) && r.holds(&d.StartWhen, n)
				if r.undecided > undecided {
					r.res.UndecidedLeftOut++
				}
				if match {
					if d.routes() && !r.res.TestCode && gr.testCode(n) {
						// the routes question picks its own starts: a registration in test code is no product route,
						// left out and counted unless the question asks for test code
						r.res.TestCodeLeftOut++
						return
					}
					starts = append(starts, n)
				}
			}
			if mk != nil {
				for _, n := range slices.Sorted(maps.Keys(mk.nodes)) {
					test(n)
					if r.err != nil {
						return nil, r.err
					}
				}
			} else if cands, keyed := gr.startCands(d); keyed {
				// a start predicate naming keys holds or breaks only at the nodes the key indexes name (start_keys.go)
				for _, n := range cands {
					test(n)
					if r.err != nil {
						return nil, r.err
					}
				}
			} else {
				for n := range gr.Kinds {
					test(uint32(n))
					if r.err != nil {
						return nil, r.err
					}
				}
			}
			r.matching = false
			gr.prof.Count("start nodes tested", int64(tested))
			if d.Ask == query.AskFind && mk == nil {
				// a find over the whole generation reads every unit: each absent one is a break (no node of it exists).
				// A find on an earlier answer reads only that answer, and carries its breaks (absent units included,
				// carryEarlier)
				only := gr.absentInScope(&d.StartWhen)
				if codeFind(d.StartKinds) {
					only = gr.codeOnly(only) // a data format's failed file holds no node of a code kind
				}
				if len(d.StartKinds) > 0 && kinds(d.StartKinds...)&^layoutKinds == 0 {
					only = wholeOnly(only) // a file is listed whatever of it was not understood
				}
				for _, b := range gr.absentBreaks(only) {
					r.brkKey(b.Detail, b)
				}
				// a find of files lists the unread files themselves; any other find narrowed to their place is missing
				// what was never read there
				if len(d.StartKinds) != 1 || d.StartKinds[0] != KindFile {
					for _, b := range gr.unreadBreaks(&d.StartWhen) {
						r.brkKey(b.Detail, b)
					}
				}
			}
		}
		// a publication run that failed alone left its record Absent: an answer reading a family built from it is
		// missing those rows (runFamilies); one reading none of them is not
		for _, b := range gr.runBreaks(d.reads) {
			r.brkKey(b.Detail, b)
		}
		if d.Ask != query.AskFind && crossesUnits(d) {
			// a body that failed to translate alone left its calls unknown: one fact, undecided at its file (no caller
			// set was opened for it, link.callsMarks); a question that crosses units over code may meet it
			for _, b := range gr.absentBreaks(failedBodies) {
				r.brkKey(b.Detail, b)
			}
		}
		r.gateBasic = !d.Content && gr.composite(starts)
		if record&recordFacts != 0 || recordsCohort(d, len(starts)) {
			r.fg = newFactGraph()
		}
		if record&recordRoutes != 0 || d.Claim != "" { // a claim names the path that decides it (Verdict.Way)
			r.routes = newRouteLog()
			r.routes.keepStops = record&recordRoutes != 0
			r.res.routes = r.routes
		}
		if d.KeptLane != 0 && mk == nil {
			lane, err := gr.takeLane(ctx, d, code, r.gateBasic)
			if err != nil {
				return nil, err
			}
			defer lane.leave()
			r.kept = &keptUse{of: lane, at: map[uint32][]uint32{}}
		}
		asked := gr.questionStart()
		for _, s := range starts {
			if int(s) >= len(gr.Kinds) {
				return nil, fmt.Errorf("memgraph: start node %d of %d", s, len(gr.Kinds))
			}
			r.res.Starts = append(r.res.Starts, s)
			r.carry = r.startObject(s)
			r.propagate(rootEntry, s, 0, noRead)
			if r.fg != nil {
				r.fg.starts = append(r.fg.starts, r.fg.ids[factKey{rootEntry, s, 0, noRead, r.carry}])
			}
			r.carry = noObj
		}
		res, err := r.loop(ctx)
		if err != nil { // cancelled or failed: there is no result to attach the recorded facts to
			return nil, err
		}
		if r.kept != nil {
			if err := r.takeKept(); err != nil {
				return nil, err
			}
		}
		r.endless()
		res = r.finish(res)
		gr.askedQuestion(asked, d.Name, starts, res.work) // the running unit's profile
		if r.fg != nil {
			r.fg.cur = noFact
			res.facts = r.fg
		}
		if d.routes() {
			gr.itemBreaks(r, res)
		}
		return res, nil
	})
}

// atStart reports whether fact f is a start's own fact (the fact the question propagates from a start, before any
// step): an end stated past (EndRule.Past) does not hold there. A sub-query's tabulation has no starts of the question.
func (r *run) atStart(f fact) bool {
	return !r.tabulating() && f.entry == rootEntry && f.lane == 0 && f.read == noRead && slices.Contains(r.res.Starts, f.node)
}

func (r *run) loop(ctx context.Context) (*Result, error) {
	r.ctx = ctx
	for len(r.queue) > 0 || r.retold() || r.takeLast() {
		if r.res.Expanded&1023 == 0 {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			if err := r.charge(); err != nil {
				return nil, err
			}
			if r.fuse != nil {
				if n := r.scanSteps() - r.last.from; n > r.fuse.Value {
					if r.tabulating() {
						return nil, &capacity.FuseError{Limit: r.fuse.ID, At: n, Max: r.fuse.Value}
					}
					r.stopped = true
					r.pastWork()
					break
				}
			}
		}
		f := r.queue[0]
		if r.pastNearest(f) {
			break
		}
		r.queue = r.queue[1:]
		r.res.Expanded++
		r.expanding, r.chained = f.node, false
		r.expand(f)
		r.mark()
		if r.err != nil {
			return nil, r.err
		}
		if r.stopsAt(f) || r.pastStarts() || r.broke() || r.arrivedAll() {
			r.stopped = true
			r.outside = append(r.outside, r.queue...) // not expanded: the answer's frontier (Desc.StopUnlessEnds, StopPastStarts, StopAtBreak, Sinks)
			r.queue = nil
		}
	}
	r.frontier(r.outside)
	r.res.Entries = len(r.inc)
	if err := r.charge(); err != nil {
		return nil, err
	}
	return r.res, nil
}

// routesWork is the work the routes question may take.
var routesWork = capacity.Limit{ID: capacity.RoutesWork, Value: capacity.Constant(capacity.RoutesWork)}

// detailPastWork is the detail of the break where a question ended at its work and not at its last fact.
const detailPastWork = "where the routers go was followed for as long as this question may take, and not to the end: a path in front of " +
	"a route, or a route of a router mounted elsewhere, may be missing"

// pastWork ends the question at the work it may take (fuse): what it found stands, and each start breaks there, so that no answer of it
// is complete. What was left to expand is no frontier: each of its facts would hold the calls it was entered by, all of them, to go on
// from, and going on would end here again.
func (r *run) pastWork() {
	if r.last.begun != nil {
		r.pastLast()
		return
	}
	for _, s := range r.res.Starts {
		r.brkKey("work", ResBreak{At: s, Kind: "absent", Reason: model.ReasonBudget, Detail: detailPastWork})
	}
	r.queue = nil
}

// meter is the charge of a share's sub-query tabulations as they grow (NewChargedSubShare): every tabulation run of the
// share asks it at its start, every 1,024 of its expansions and at its end, so the run they serve is charged what they
// hold while they grow, not after. heapPeak is the live heap at the most it was charged (the run's report reads both).
type meter struct {
	grow     func(n int64) error
	facts    func() int64      // the facts it charges for
	cost     func(int64) int64 // the bytes those facts hold (nil: capacity.TabulationCost, a sub-query tabulation's)
	extra    func() int64      // the bytes it holds beside its facts' cost (the sets its answers own); nil: none
	charged  int64
	heapPeak int64
}

// charge asks the run's meter (nil: none) for what its tabulations hold beyond what they were charged
// (the meter's cost of their facts).
func (r *run) charge() error {
	if err := r.gr.chargeLife(); err != nil { // the graph's lifetime caches the run grew (life_charge.go)
		return err
	}
	m := r.meter
	if m == nil {
		return nil
	}
	cost := m.cost
	if cost == nil {
		cost = capacity.TabulationCost
	}
	want := cost(m.facts())
	if m.extra != nil {
		want += m.extra()
	}
	if want <= m.charged {
		return nil
	}
	if err := m.grow(want - m.charged); err != nil {
		return err
	}
	m.charged = want
	m.heapPeak = max(m.heapPeak, irun.HeapLive())
	return nil
}

// finish is the result of a question's run, its loop done: the result with the run's work (run.work), counted once
// here. A sub-query's tabulation loops once per answer and reads no result's work: counting it in every loop summed
// every object index of the run per answer (79% of a below run, a mutex per index per answer).
func (r *run) finish(res *Result) *Result {
	res.work = r.work()
	res.storedTaken, res.byIdentity, res.refused = r.storedTaken, r.byIdentity, r.refused
	return res
}

// stopsAt reports whether the question stops after expanding fact f (Desc.StopUnlessEnds): f's node n is named with
// ends, none of the listed names, and no break stands at it (an end whose value is open does not decide that an
// origin is of another kind). The stop is exact only where no later fact can record a break at n, so n must be an
// end the rest of the answer cannot reopen:
//   - f started no cell read's chain at n (chained): the facts on a read's memory chain record breaks at the read
//     itself (a map read's chain breaks there with alias_unknown: the full answer is open where a stop at the
//     read's zero_value end read "none");
//   - f carries no cell read and n is no memory node: there the rules, ends and breaks depend on the fact's lane and
//     read (mem-merge, prev and mem-value are lane-bound, cellEntry and below breaks read the fact's cell), so
//     another fact at n may step or break where f did not. At any other node they are the node's alone, and every
//     fact at n records the breaks f did.
//
// Only the question's own run stops, never a sub-query's tabulation.
func (r *run) stopsAt(f fact) bool {
	if len(r.d.StopUnlessEnds) == 0 || r.tabulating() || r.chained || r.gr.readOf(f.read) != noRead || r.gr.Kinds[f.node] == KindMemory {
		return false
	}
	n := f.node
	names := r.res.Ends[n]
	if len(names) == 0 || slices.ContainsFunc(names, func(e string) bool { return slices.Contains(r.d.StopUnlessEnds, e) }) {
		return false
	}
	return !slices.ContainsFunc(r.res.Breaks, func(b ResBreak) bool { return b.At == n })
}

// pastStarts reports whether the question stops because a fact at a node other than a start was reached
// (Desc.StopPastStarts): a step left a start, which decides that its value goes somewhere. A fact queued or kept
// outside the question's scope counts alike: either is a node the value reached. Only the question's own run stops,
// never a sub-query's tabulation.
func (r *run) pastStarts() bool {
	if !r.d.StopPastStarts || r.tabulating() {
		return false
	}
	past := func(f fact) bool { return !slices.Contains(r.res.Starts, f.node) }
	return slices.ContainsFunc(r.queue, past) || slices.ContainsFunc(r.outside, past)
}

// arrivedAll reports whether the question stops because every sink is arrived at (Desc.Sinks, an exists question):
// nothing it asks is left to decide. Arrivals only accumulate, so the stopped answer's arrivals are the whole
// answer's. Only the question's own run stops, never a sub-query's tabulation.
func (r *run) arrivedAll() bool {
	return len(r.d.Sinks) > 0 && !r.tabulating() && r.arrived == len(r.d.sink)
}

// arrive records that the flow arrived at sink n (Desc.Sinks): a fact at n is expanded (n was entered, or is a
// start). The sink is named by the end "sink", the question's results.
func (r *run) arrive(n uint32) {
	if !r.d.sink[n] || slices.Contains(r.res.Ends[n], sinkEnd.Name) {
		return
	}
	r.arrived++
	r.end(n, &sinkEnd)
}

// sinkEnd names a sink the flow arrived at (Desc.Sinks).
var sinkEnd = EndRule{Name: "sink"}

// barred reports whether node n is a barrier of the question's flow (Desc.Barrier): it is not entered.
func (r *run) barred(n uint32) bool {
	return r.d.Barrier != nil && r.holds(r.d.Barrier, n)
}

// broke reports whether the question stops because a break was recorded (Desc.StopAtBreak): the answer is open.
// Only the question's own run stops, never a sub-query's tabulation.
func (r *run) broke() bool {
	return r.d.StopAtBreak && !r.tabulating() && len(r.res.Breaks) > 0
}

func (r *run) propagate(e entryKey, n uint32, lane uint8, read uint32) {
	r.reach(e, n, lane, read, true)
}

// step is propagate for a fact an edge reached: a node outside the question's scope is named in the answer but
// not expanded; its fact is the frontier a continuation resumes from (a stop by the question's own scope is
// no break: nothing is missing past it, the question chose not to go on).
func (r *run) step(e entryKey, n uint32, lane uint8, read uint32) {
	if m := r.memo; m != nil {
		defer m.resume(m.pause())
	}
	r.reach(e, n, lane, read, r.tabulating() || (r.inScope(n) && !r.halting && r.admits(n) && !r.barred(n)))
}

// reach records the fact (e, n, lane, read) once: queued to expand, or kept as an outside fact.
func (r *run) reach(e entryKey, n uint32, lane uint8, read uint32, expand bool) {
	if r.chainEnded(read, n) {
		if r.fg != nil {
			r.fg.closed[n] = true // the edge here is recorded, and is no way of its own: the replacing write's is
		}
		return // the read's own variable was replaced here: its other-code chain ends (exclusive)
	}
	if r.segmentEnds(read, r.expanding, n) {
		return // a caller's cell's segment ends at a node reached through a call after it (memcaller.go)
	}
	read = r.spentAt(read, n) // a written cell past every place its objects may be named: its function's one spent cell
	if r.relationTabulation() {
		r.log.rel.checkSubsumers(r, e, n, lane, read)
	}
	// a member path a shorter one, or a place not known, at the same place already follows (memmember.go)
	read = r.subsumed(e, n, lane, read)
	if read != noRead && r.gr.readOf(read) == r.expanding {
		r.chained = true // the read at the node expanded starts a memory chain: its breaks may land on that node
	}
	k := factKey{e, n, lane, read, r.carry}
	if r.intoKept(k) {
		return
	}
	if r.tabulating() {
		id, isNew := r.logFact(k)
		if r.relationTabulation() {
			r.log.rel.reached(id)
		}
		if isNew && (r.wholeTabulation() || r.relationTabulation()) && !r.passed(read, n) && !r.crossing(read, n) {
			// a whole question's tabulation: the breaks a run records where it reaches a node are its facts'
			src := r.log.src
			r.log.src = id
			r.classBreaks(n)
			r.log.src = src
		}
		return
	}
	var id uint32
	if r.fg != nil {
		id = r.fg.reach(k)
	}
	if r.routes != nil {
		r.routes.reached(r, k)
	}
	if r.seen[k] {
		return
	}
	r.seen[k] = true
	r.name(n)
	if !r.classed[n] && !r.passed(read, n) && !r.crossing(read, n) {
		r.classed[n] = true // a write the object predicate passes over is no part of the answer: no break of its own
		r.classBreaksOf(n)
	}
	f := fact{entry: e, node: n, lane: lane, read: read, id: id, obj: r.carry}
	if !expand {
		r.outside = append(r.outside, f)
		return
	}
	if r.routes != nil {
		r.routes.at = r.routes.last // an arrival is named at the fact reached
	}
	r.arrive(n)
	if r.routes != nil {
		r.routes.at = r.routes.cur
	}
	if r.keepLast(f) {
		return
	}
	r.queue = append(r.queue, f)
}

func (r *run) expand(f fact) {
	gr, d, n, e := r.gr, r.d, f.node, f.entry
	if r.tabulating() {
		r.log.src = f.id
	}
	if r.fg != nil {
		r.fg.cur = f.id
	}
	if l := r.routes; l != nil {
		l.cur, l.entry = l.ids[factKey{f.entry, f.node, f.lane, f.read, f.obj}], e
		l.at, l.edge = l.cur, query.NoRoute
	}
	if r.again(f) {
		return
	}
	scanned := r.res.Scanned
	defer func() { r.recorded(f, scanned) }()
	steps := 0
	r.factObj, r.factRead, r.factEntry, r.factNow = f.obj, f.read, f.entry, f
	defer func() { r.factObj, r.factRead, r.factEntry, r.factNow = noObj, noRead, rootEntry, fact{} }()
	passed := r.passed(f.read, n) // a write to another object: only the step past it is taken
	atVariable := r.atVariable(f.read, n)
	r.memo.begin(n)
	for i := range d.Rules {
		ru := &d.Rules[i]
		if passed && ru.Object != ObjectPast || atVariable && ru.Fam != FamCellWrites || !in(ru.InLanes, f.lane) || !ru.Context.holds(e) || !r.holdsAt(i, &ru.From, n) {
			continue
		}
		r.meetsUnparsed(ru, f)
		lane := f.lane
		if ru.SetsLane {
			lane = ru.Lane
		}
		if ru.Through != nil {
			r.expandThrough(ru, f, lane, &steps)
			continue
		}
		take := func(a *Adj, k uint32) {
			r.res.Scanned++
			m := a.To[k]
			if b, absent := gr.absentInto(m); absent && r.holdsEdgeTo(a, &ru.Edge, k, n) {
				// the rule's edge ends in a unit whose link facts are absent (an unresolved library unit): whether
				// or not the question takes the hop, what lies past it is not stored
				r.brkKey(b.Detail, b)
			}
			if ru.Object != ObjectNone && !r.objectHolds(ru.Object, f.read, n, a, k) {
				if ru.Object == ObjectNarrow && r.replacedAt(f.read, n, m) {
					steps++ // the follow ends at a write replacing the last object it carries: an ending, never a dead end
				}
				return
			}
			r.matchedPop = ru.Label == Pop && d.MatchSites && e != rootEntry
			held := r.holdsEdgeTo(a, &ru.Edge, k, n)
			refused := !held && r.openRefused // not known untaken: a step, broken (openRefusedBreak)
			r.matchedPop, r.openRefused = false, false
			if !held && !refused || !r.holds(&ru.To, m) || !in(d.NodeKinds, gr.Kinds[m]) || !r.mask.edge(n, m, a, k, r.against(a)) || !r.partHolds(ru.Fam, n, m) || !r.memberHolds(ru, f, n, m) || ru.Fam == FamStoreFlow && !r.columnHolds(f, n, a, k) {
				return
			}
			if !ru.Aside && (ru.Object != ObjectPast || !r.decides(f.read, n) || gr.markerDef(n)) {
				// a hop left out below is still a step: the question chose not to take it (no alone end). The step
				// past a write the object predicate decides is the chain's, not the write's: a write whose value no
				// edge gives stays a node no stored edge leaves. A marker's write (markerDef) states no value by
				// design: the step past it is its own
				steps++
			}
			if r.leftOut(n, m, ru.Via) || r.candidateLeftOut(n, m, a, k, ru.Via) {
				return
			}
			if refused {
				r.openRefusedBreak(n, m, a, k, ru.Via)
				return
			}
			r.candidateGap(n, m, a, k)
			if ru.Label == Pop && d.MatchSites && e != rootEntry {
				r.entryAsked()
				// a Pop under an entry enters its summary, and leaves only through the sites that entered it: the
				// same arrival a later entry's replay of the summary takes (pops)
				pa := popAt{node: n, lane: f.lane, read: f.read, obj: f.obj, state: r.routeState()}
				if pk := (popKey{e, pa}); !r.sumSeen[pk] {
					r.sumSeen[pk] = true
					r.summary[e] = append(r.summary[e], pa)
				}
				r.incomingAt(e, a.Slot[k], func(ent incoming) { r.popTo(ru, a, k, pa, m, lane, ent, nil) })
				return
			}
			if ru.Fam == graphaccess.FamMemMerge && r.gr.isHeldCell(f.read) {
				return // it moves by its own steps alone (memheld.go)
			}
			r.edgeAs(n, m, ru.Via, a, k, ru.Label == Pop && d.MatchSites, ru.Label) // a Pop here is from the start's context
			read, ok := r.arrival(ru, n, m, lane, f.read, r.arrivalEntry(e, n, m, ru.Label))
			if !ok {
				return
			}
			switch {
			case r.forwardMade(a), ru.Fam == FamCellCall, ru.Fam == FamCellCaller, ru.Fam == FamCellSegment, ru.Fam == FamReadEntry:
				// the callee's or caller's cell the step carries (memcall.go, memcaller.go); a read's value at the read
				// object's cell's member path (mementry.go readObjectEntry)
				read = a.Aux[k]
			case ru.Fam == graphaccess.FamPrev: // hidden before a caller's cell is first handed over; a written cell narrowed (memforward.go)
				read = r.narrowWritten(r.pastCall(n, read), m)
			}
			read = r.memberArrival(ru, f, n, m, read, r.edgeMember(ru, a, k)) // the member path a value node's fact carries (memmember.go)
			r.halting = len(d.Narrow.Vias) > 0 && !in(d.Narrow.Vias, ru.Via)
			if ru.Fam == FamCflowInline && ru.Label == Pop && d.MatchSites && e == rootEntry {
				r.inlineReturn(n, m, a.Slot[k], lane, read) // a body's return into the modifier running it (cflow_inline.go)
				r.halting = false
				return
			}
			r.carry = r.carried(ru, f, n, m, read) // the object the step keeps, or the box it makes (objects.go)
			if wc, ok := r.writtenOnto(ru, f.read, m); ok {
				r.follow(e, n, m, ru.Label, a.Slot[k], lane, wc) // a write's cell, carried forward (memforward.go)
			} else if cells := r.cellReadsOnto(n, m, r.ownCellPath(ru, f, n)); len(cells) > 0 {
				for _, c := range cells { // a cell read stepping onto its memory chain: one fact per cell it reads there
					r.follow(e, n, m, ru.Label, a.Slot[k], lane, c)
				}
			} else {
				r.follow(e, n, m, ru.Label, a.Slot[k], lane, read)
			}
			r.carry = noObj
			r.halting = false
		}
		if ru.Fam == graphaccess.FamPrev && ru.Adj == Out && r.eachDefUsePrev(f, take) {
			continue // the def-use edge in place of the stored Prev row (defuse.go)
		}
		a := gr.adj(ru.Adj)
		gr.eachEdge(a, n, ru.Fam, take)
		r.eachMade(ru.Adj, f, ru.Fam, take)
	}
	if passed {
		return
	}
	named := false
	if r.crossing(f.read, n) {
		// a written cell crossing other code names no end and raises no break of its own; the gate's breaks at the
		// call it crosses are its
		r.breaksAt(f, steps, named)
		return
	}
	for i := range d.Ends {
		er := &d.Ends[i]
		if !er.LibraryInput && (!er.Alone || steps == 0) && (!er.Whole || gr.wholeValue(f.read)) && (!er.UnlessBuilt || gr.memberMade(f.read, n) == madeNone) && (!er.MemberZero || gr.memberMade(f.read, n) == madeZero) && (!er.Reference || !pathNames(gr.memberPath(f.read), derefMember)) && in(er.InLanes, f.lane) && er.Context.holds(e) && r.holdsAt(len(d.Rules)+i, &er.When, n) {
			if at, ok := r.endNode(f, er); ok {
				if er.Past && r.atStart(f) {
					// at a start itself: not an end of the answer; the run's record keeps it, so a source whose own
					// walk reaches this start again in a step names it there (perSourceAnswer)
					if r.fg != nil {
						r.fg.endAtStart(at, er.Name)
					}
					continue
				}
				named = true
				if at != n && r.fg != nil {
					r.fg.closed[n] = true // the way that came here ends at the read
				}
				r.end(at, er)
			}
		}
	}
	r.breaksAt(f, steps, named)
}
