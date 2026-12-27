package memgraph

import (
	"cmp"
	"context"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The sync run's queue points (model.SyncRecord's Queue and Point columns): where a callback a library call queues on
// the caller's event loop may run. The loop gets control back no earlier than the running task's next suspension, so
// the points of a queueing call are the suspension ops a path of control from it reaches — in its function and, at the
// function's exits, on through each stored caller's continuation after the call — and the exits where the path goes
// no further. Read at load as the queued-entry rows (sync_held.go).

// queuePoint is one point: a suspension op of a callable, or one of its exit blocks (op NoOp).
type queuePoint struct {
	fn   uint32
	op   model.OpIx
	exit model.BlockIx
}

func compareQueuePoints(x, y queuePoint) int {
	return cmp.Or(cmp.Compare(x.fn, y.fn), cmp.Compare(x.op, y.op), cmp.Compare(x.exit, y.exit))
}

// pointsAfter is what a path of f's control flow from op c (after it) reaches before it leaves f: each suspension op
// (model.Suspends: an await, a yield) and each exit block (a return, a raise), through the rest of c's block and its
// successors, and past a suspension (the loop may not run a queued callback there yet).
func (f *fnInfo) pointsAfter(c uint32) (ops []model.OpIx, exits []model.BlockIx) {
	b := &f.b.Blocks
	seen := map[uint32]bool{}
	visitFrom := func(blk, from uint32) []model.BlockIx {
		sp := b.Ops[blk]
		for i := from; i < sp.Off+sp.N; i++ {
			if model.Suspends(f.b, int(i)) {
				ops = append(ops, model.OpIx(i))
			}
		}
		if ex := b.Exit[blk]; ex == model.ExitReturn || ex == model.ExitPanic {
			exits = append(exits, model.BlockIx(blk))
		}
		ss := b.Succs[blk]
		return f.b.Succs.To[ss.Off : ss.Off+ss.N]
	}
	start := model.NoBlock
	for blk, sp := range b.Ops {
		if c >= sp.Off && c < sp.Off+sp.N {
			start = model.BlockIx(blk)
		}
	}
	if start == model.NoBlock {
		return nil, nil
	}
	work := slices.Clone(visitFrom(uint32(start), c+1)) // the stored successor column is read only
	for len(work) > 0 {
		blk := uint32(work[len(work)-1])
		work = work[:len(work)-1]
		if seen[blk] || blk >= uint32(len(b.Ops)) {
			continue
		}
		seen[blk] = true
		work = append(work, visitFrom(blk, b.Ops[blk].Off)...)
	}
	slices.Sort(ops)
	slices.Sort(exits)
	return slices.Compact(ops), slices.Compact(exits)
}

// queueRun computes the queue points of every queueing library call (queueCalls) over the stored callers sites
// (callersOfFns) and records them into rec.
type queueRun struct {
	gr    *Graph
	sites map[uint32][]callSite
	// per callable whose exits a queueing call's path reaches: the points past them (its exits where the path stops,
	// and its callers' continuations' points)
	exitPts map[uint32][]queuePoint
}

// queueCalls are, per callable with facts, its library call ops that queue an invocation of a repository callable on
// the caller's event loop, after the call returns (callbackEntries: queued, timing after the return), ascending.
func (gr *Graph) queueCalls() map[uint32][]uint32 {
	out := map[uint32][]uint32{}
	for c, f := range gr.fns {
		if f == nil || f.absent || f.x == nil {
			continue
		}
		gr.callbackEntries(f, func(op uint32, g *fnInfo, when model.CallbackWhen, _ uint32, queued bool) {
			if queued && !when.Before() && len(g.b.Blocks.Exit) > 0 {
				out[uint32(c)] = append(out[uint32(c)], op)
			}
		})
	}
	for c := range out {
		slices.Sort(out[c])
		out[c] = slices.Compact(out[c])
	}
	return out
}

// stops reports whether a path leaving callable c through an exit goes no further on stored rows: c may be entered
// other than by a stored call returning into its caller's flow (its caller set is open, it has no stored call, or one
// of its calls runs it on another thread of control, later, or as a function value handed elsewhere) — there the
// event loop or code no stored row names takes control back.
func (q *queueRun) stops(c uint32) bool {
	ss := q.sites[c]
	if len(ss) == 0 || q.gr.callerSetOpen(c) {
		return true
	}
	return slices.ContainsFunc(ss, func(s callSite) bool { return !s.sync })
}

// exitPoints computes exitPts for every callable a path from a queueing call in one of fns may leave: its exits where
// it stops (stops), and the points after each stored call of it in its caller, on through the callers' own exits. The
// sets are the least fixpoint over the stored callers (recursion meets itself).
func (q *queueRun) exitPoints(ctx context.Context, fns []uint32) error {
	gr := q.gr
	type up struct {
		local  []queuePoint // the points its own exits and its callers' continuations reach in those callers
		toward []uint32     // the callers whose exits a continuation reaches
	}
	ups := map[uint32]*up{}
	todo := slices.Clone(fns)
	for len(todo) > 0 {
		c := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if _, ok := ups[c]; ok {
			continue
		}
		u := &up{}
		ups[c] = u
		if q.stops(c) {
			f := gr.fns[c]
			for blk, ex := range f.b.Blocks.Exit {
				if ex == model.ExitReturn || ex == model.ExitPanic {
					u.local = append(u.local, queuePoint{fn: c, op: model.NoOp, exit: model.BlockIx(blk)})
				}
			}
		}
		for _, s := range q.sites[c] {
			cf := gr.fns[s.caller]
			if !s.sync || cf == nil || cf.absent {
				continue
			}
			ops, exits := cf.pointsAfter(uint32(s.op))
			for _, o := range ops {
				u.local = append(u.local, queuePoint{fn: s.caller, op: o, exit: model.NoBlock})
			}
			if len(exits) > 0 {
				u.toward = append(u.toward, s.caller)
				todo = append(todo, s.caller)
			}
		}
	}
	keys := mapsKeys(ups)
	for _, c := range keys {
		u := ups[c]
		slices.SortFunc(u.local, compareQueuePoints)
		u.local = slices.CompactFunc(u.local, func(x, y queuePoint) bool { return compareQueuePoints(x, y) == 0 })
		slices.Sort(u.toward)
		u.toward = slices.Compact(u.toward)
		q.exitPts[c] = slices.Clone(u.local)
	}
	// a worklist over the callers: a callable whose points grew queues the callables whose continuations reach its
	// exits (those with it toward)
	from := map[uint32][]uint32{}
	for _, c := range keys {
		for _, t := range ups[c].toward {
			from[t] = append(from[t], c)
		}
	}
	todo = slices.Clone(keys)
	queued := map[uint32]bool{}
	for _, c := range keys {
		queued[c] = true
	}
	var merges int64
	defer func() { gr.prof.Count("queue exit point merges", merges) }()
	for len(todo) > 0 {
		if err := ctx.Err(); err != nil {
			return err
		}
		c := todo[0]
		todo, queued[c] = todo[1:], false
		have := q.exitPts[c]
		for _, t := range ups[c].toward {
			merges++
			have = mergePoints(have, q.exitPts[t])
		}
		if len(have) == len(q.exitPts[c]) {
			continue
		}
		q.exitPts[c] = have
		for _, d := range from[c] {
			if !queued[d] {
				queued[d] = true
				todo = append(todo, d)
			}
		}
	}
	return nil
}

// mergePoints is the sorted union of sorted point sets a and b.
func mergePoints(a, b []queuePoint) []queuePoint {
	if len(b) == 0 {
		return a
	}
	out := make([]queuePoint, 0, len(a)+len(b))
	out = append(append(out, a...), b...)
	slices.SortFunc(out, compareQueuePoints)
	return slices.CompactFunc(out, func(x, y queuePoint) bool { return compareQueuePoints(x, y) == 0 })
}

// queueRecord computes the queue points of every queueing library call and appends them to rec: per call, the
// suspension ops after it in its function and, where a path reaches the function's exits, the points past them.
func (gr *Graph) queueRecord(ctx context.Context, rec *model.SyncRecord, sites map[uint32][]callSite) error {
	calls := gr.queueCalls()
	q := &queueRun{gr: gr, sites: sites, exitPts: map[uint32][]queuePoint{}}
	fns := mapsKeys(calls)
	if err := q.exitPoints(ctx, fns); err != nil {
		return err
	}
	for _, c := range fns {
		f := gr.fns[c]
		for _, op := range calls[c] {
			ops, exits := f.pointsAfter(op)
			pts := make([]queuePoint, 0, len(ops))
			for _, o := range ops {
				pts = append(pts, queuePoint{fn: c, op: o, exit: model.NoBlock})
			}
			if len(exits) > 0 {
				pts = mergePoints(pts, q.exitPts[c])
			}
			if len(pts) == 0 {
				continue
			}
			off, err := u32(len(rec.PointFn))
			if err != nil {
				return err
			}
			n, err := u32(len(pts))
			if err != nil {
				return err
			}
			rec.QueueFn, rec.QueueOp = append(rec.QueueFn, c), append(rec.QueueOp, model.OpIx(op))
			rec.QueuePoints = append(rec.QueuePoints, model.Span{Off: off, N: n})
			for _, p := range pts {
				rec.PointFn, rec.PointOp, rec.PointExit = append(rec.PointFn, p.fn), append(rec.PointOp, p.op), append(rec.PointExit, p.exit)
			}
		}
	}
	return nil
}
