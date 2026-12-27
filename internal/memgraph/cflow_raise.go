package memgraph

import (
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Where a callable's stored rows send a callee's raise at one of its calls, and which callables a raise leaves
// through their exit block (cflow.go, FamCflowRet's raise rows). Each is read from one callable's own stored rows:
// its derived CExit, CPanic, CCleanup and CRecover rows, its regions' catchers, its call rows.

// raiseRoutes are callable f's stored rows that decide where a callee's raise at a call goes.
type raiseRoutes struct {
	f       *fnInfo
	opBlock []uint32 // per op, the block holding it (NoIndex: none)
	// cutOp: per block cut at a call, the call (its EdgeCExit row's op); raiseTo: per block whose raise the callable
	// catches, the catcher's start
	cutOp, raiseTo map[uint32]uint32
	// unwinds: the derived rows state that a raise leaving this callable runs nothing of it (no deferred call is
	// registered, none recovers): a callee's raise at a call outside every protected region leaves this callable too
	unwinds bool
}

func newRaiseRoutes(f *fnInfo, opBlock []uint32) *raiseRoutes {
	rr := &raiseRoutes{f: f, opBlock: opBlock, cutOp: map[uint32]uint32{}, raiseTo: map[uint32]uint32{},
		unwinds: f.d.Head.Status == model.DeriveComplete}
	if !rr.unwinds {
		return rr
	}
	nb := uint32(len(f.b.Blocks.Exit))
	e := &f.d.Edges
	for i, k := range e.Kind {
		switch {
		case k == model.EdgeCExit && e.From[i] < nb:
			rr.cutOp[e.From[i]] = e.To[i]
		case k == model.EdgeCPanic && e.From[i] < nb && e.To[i] != model.NoIndex && e.To[i] < nb:
			rr.raiseTo[e.From[i]] = f.blockStart(model.BlockIx(e.To[i]))
		case k == model.EdgeCCleanup, k == model.EdgeCRecover:
			rr.unwinds = false
		}
	}
	return rr
}

// at is where the callable's stored rows send a callee's raise at call op i (an op in a block): the FamCflowRet
// row's Aux and the node it ends at, and whether the call stands in a protected region its block is not cut in.
func (rr *raiseRoutes) at(i uint32) (step, raised uint32, protected bool) {
	f, blk := rr.f, rr.opBlock[i]
	step, raised = cflowRetUnrouted, f.value(i)
	catcher, cut := rr.raiseTo[blk]
	cut = cut && rr.cutOp[blk] == i
	h := derive.CatcherOf(f.b, int(blk))
	switch {
	case cut:
		step, raised = cflowRetRaise, catcher
	case h >= 0 && (h >= len(f.b.Blocks.Exit) || f.d.Head.Status != model.DeriveComplete):
		// no catcher block, or the catcher's own raise rows are absent: no route
	case h >= 0 && classTested(f.b, model.BlockIx(h)):
		step = cflowRetClassTest
	case h >= 0:
		step, raised = cflowRetRaise, f.blockStart(model.BlockIx(h))
	case rr.unwinds:
		step, raised = cflowRetThrough, f.block(model.NoBlock)
	}
	return step, raised, h >= 0 && !cut
}

// raisesOut are callable f's blocks whose raise leaves it: those its derived CPanic rows send to no block.
func (f *fnInfo) raisesOut() []model.BlockIx {
	if f.d.Head.Status != model.DeriveComplete {
		return nil
	}
	var out []model.BlockIx
	e := &f.d.Edges
	for i, k := range e.Kind {
		if k == model.EdgeCPanic && e.To[i] == model.NoIndex && e.From[i] < uint32(len(f.b.Blocks.Exit)) {
			out = append(out, model.BlockIx(e.From[i]))
		}
	}
	return out
}

// opBlocksOf is, per op of body b, the block holding it (NoIndex: none, or a block span naming no op of the body).
func opBlocksOf(b *model.Body) []uint32 {
	nops := uint32(len(b.Ops.Kind))
	out := make([]uint32, nops)
	for i := range out {
		out[i] = model.NoIndex
	}
	for blk, sp := range b.Blocks.Ops {
		for i := sp.Off; i < sp.Off+sp.N && i < nops; i++ {
			out[i] = uint32(blk)
		}
	}
	return out
}

// The bits of Graph.raiseMemo: a callable's raiseGets and raiseArrives, each once read.
const (
	raiseGetsRead uint32 = 1 << iota
	raiseGetsYes
	raiseArrivesRead
	raiseArrivesYes
)

// raiseGets reports whether callable t's calls hold a raise row (cflow.go): a raise can leave t through its exit
// block as far as t's own stored rows say. It has a raising block that leaves it, or a call that lets a callee's
// raise through (outside every protected region, in a callable that runs nothing on a raise): a call into a callee
// control flow enters, or a call through a function value. The second over-states: the callee may never raise, and
// nothing below it either; knowing that is a property of everything t reaches, which no stored row states and the
// load does not gather.
func (gr *Graph) raiseGets(t uint32) bool {
	return gr.raiseFact(t, raiseGetsRead, raiseGetsYes, func(f *fnInfo) bool {
		return len(f.raisesOut()) > 0 || gr.raiseThrough(f, func(uint32) bool { return true })
	})
}

// raiseArrives reports whether a row may be written into callable t's exit block: from a raising block of its own,
// from the exit block of a callee at a call that lets its raise through (a callee holding raise rows: raiseGets), or
// at a call through a function value that lets a raise through. A path reaches t's exit block only where it holds.
func (gr *Graph) raiseArrives(t uint32) bool {
	return gr.raiseFact(t, raiseArrivesRead, raiseArrivesYes, func(f *fnInfo) bool {
		return len(f.raisesOut()) > 0 || gr.raiseThrough(f, gr.raiseGets)
	})
}

// raiseFact is one of callable t's two facts above, read once per load (the memo is the load's; two readers of an
// unread fact both read it, to the same value).
func (gr *Graph) raiseFact(t, read, yes uint32, decide func(f *fnInfo) bool) bool {
	if int(t) >= len(gr.fns) || gr.fns[t] == nil {
		return false
	}
	var memo *atomic.Uint32
	if int(t) < len(gr.raiseMemo) {
		memo = &gr.raiseMemo[t]
		if v := memo.Load(); v&read != 0 {
			return v&yes != 0
		}
	}
	bits := read
	if decide(gr.fns[t]) {
		bits |= yes
	}
	if memo != nil {
		memo.Or(bits)
	}
	return bits&yes != 0
}

// raiseThrough reports whether callable f has a call that lets a raise through into its exit block from a callee
// the raise rows are written for (cflowRowsOf's enter) and that holds.
func (gr *Graph) raiseThrough(f *fnInfo, holds func(t uint32) bool) bool {
	if f.d.Head.Status != model.DeriveComplete {
		return false
	}
	rr := newRaiseRoutes(f, opBlocksOf(f.b))
	if !rr.unwinds {
		return false
	}
	var whens map[[2]uint32]model.CallbackWhen
	if f.x != nil {
		whens = callbackWhens(f)
	}
	runElsewhere := gr.coroutinesRunElsewhere(f)
	found := false
	// a call through a function value from outside f: the callees the reach record closes are entered by rows built
	// once the record is held (cflow_value.go), which can be after these facts are read: it counts as letting a
	// raise through, whatever it calls. Read from the stored facts: the node flag is set after the flow rows.
	f.outsideValueCalls(func(i uint32) {
		if int(i) < len(rr.opBlock) && rr.opBlock[i] != model.NoIndex && f.b.Ops.Kind[i] == model.OpCall && !f.isDeferred(i) {
			step, _, _ := rr.at(i)
			found = found || step == cflowRetThrough
		}
	})
	through := func(i uint32) func(t uint32, kind model.EdgeKind, k uint32) {
		return func(t uint32, kind model.EdgeKind, k uint32) {
			tf := gr.fns[t]
			found = found || tf != nil && len(tf.b.Blocks.Exit) > 0 && tf.d.Head.Status == model.DeriveComplete &&
				gr.returnsHere(i, kind, k, whens) && holds(t)
		}
	}
	for i := uint32(0); i < uint32(len(f.b.Ops.Kind)) && !found; i++ {
		if rr.opBlock[i] == model.NoIndex {
			continue
		}
		if step, _, _ := rr.at(i); step != cflowRetThrough {
			continue
		}
		visit := through(i)
		gr.enteredAt(f, i, runElsewhere[i], func(t uint32, kind model.EdgeKind, k uint32, _ model.Completeness, _ model.Reason, _ uint8) {
			visit(t, kind, k)
		})
	}
	return found
}
