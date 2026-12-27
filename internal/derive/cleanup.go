package derive

import (
	"cmp"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// deferredOp reports whether op i of b is a deferred call: a call op of mode CallDefer.
func deferredOp(b *model.Body, i uint32) bool {
	return b.Ops.Kind[i] == model.OpCall && model.CallMode(b.Ops.Sub[i]) == model.CallDefer
}

// cleanupSteps are body b's cleanup steps and the nodes where they are open (model.CleanupSteps, model.CleanupOpen),
// from its derived control rows e: per exit block whose CCleanup rows are all Exact and which holds a Cleanup op, the
// op → its deferred calls in the rows' order → what follows the op.
func cleanupSteps(b *model.Body, e *model.BodyEdges, w *work) (model.CleanupSteps, model.CleanupOpen) {
	nops := uint32(len(b.Ops.Kind))
	end := func(blk uint32) uint32 { return nops + blk }
	// after is what runs after op i of block blk: the next op of the block that is no deferred call, or its end
	after := func(blk, i uint32) uint32 {
		sp := b.Blocks.Ops[blk]
		for j := i + 1; j < sp.Off+sp.N; j++ {
			w.Add(1)
			if !deferredOp(b, j) {
				return j
			}
		}
		return end(blk)
	}
	type cleanupRow struct{ order, op uint32 }
	rows := map[uint32][]cleanupRow{}
	open := map[uint32]bool{}
	for i, k := range e.Kind {
		w.Add(1)
		if k != model.EdgeCCleanup || e.From[i] == model.NoIndex {
			continue
		}
		if e.Prov[i].Compl != model.CompletenessExact {
			open[end(e.From[i])] = true
			continue
		}
		rows[e.From[i]] = append(rows[e.From[i]], cleanupRow{e.Aux[i], e.To[i]})
	}
	next := map[uint32][]uint32{}
	add := func(from, to uint32) {
		if !slices.Contains(next[from], to) {
			next[from] = append(next[from], to)
		}
	}
	for _, blk := range slices.Sorted(maps.Keys(rows)) {
		rs := rows[blk]
		slices.SortFunc(rs, func(a, b cleanupRow) int { return cmp.Compare(a.order, b.order) })
		sp := b.Blocks.Ops[blk]
		c := model.NoIndex
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			w.Add(1)
			if b.Ops.Kind[i] == model.OpCleanup {
				c = i
				break
			}
		}
		if c == model.NoIndex {
			open[end(blk)] = true
			continue
		}
		at := c
		for _, r := range rs {
			add(at, r.op)
			at = r.op
		}
		add(at, after(blk, c))
	}
	// a deferred call's cleanup successors: one node for every exit it ends the cleanup of, so the path cannot tell
	// the exits apart; exits whose ends leave alike (each a block of one exit kind, a return or a raise no region
	// catches) are one way out
	for at, tos := range next {
		if len(tos) >= 2 && at < nops && deferredOp(b, at) && !alikeEnds(b, e, tos, w) {
			open[at] = true
		}
	}
	var s model.CleanupSteps
	for _, from := range slices.Sorted(maps.Keys(next)) {
		for _, to := range next[from] {
			s.From, s.To = append(s.From, from), append(s.To, to)
		}
	}
	return s, model.CleanupOpen{Node: slices.Sorted(maps.Keys(open))}
}

// alikeEnds reports whether nodes tos (cleanupSteps' numbering) are all ends of exit blocks of one kind, each a return
// or a raise leaving the body (no CPanic row of e sends it to a catcher).
func alikeEnds(b *model.Body, e *model.BodyEdges, tos []uint32, w *work) bool {
	nops, nb := uint32(len(b.Ops.Kind)), uint32(len(b.Blocks.Exit))
	kind := model.ExitInvalid
	for _, t := range tos {
		if t < nops || t-nops >= nb {
			return false // an op follows the Cleanup op: what the path does next differs per exit
		}
		blk := t - nops
		x := b.Blocks.Exit[blk]
		if (x != model.ExitReturn && x != model.ExitPanic) || (kind != model.ExitInvalid && x != kind) {
			return false
		}
		kind = x
		if x != model.ExitPanic {
			continue
		}
		for i, k := range e.Kind {
			w.Add(1)
			if k == model.EdgeCPanic && e.From[i] == blk && e.To[i] != model.NoIndex {
				return false // the raise goes to a catcher of the body
			}
		}
	}
	return true
}

// beforeDefer are the ops of body b that cannot run after each deferred call registers (model.DeferBefore): per
// deferred call in a block, the earlier ops of its block unless the block reaches itself, and the ops of every block
// its block does not reach by one or more Body.Succs steps.
func beforeDefer(b *model.Body, opBlock []int, w *work) model.DeferBefore {
	var t model.DeferBefore
	nb := len(b.Blocks.Exit)
	inBlock := make([]bool, len(b.Ops.Kind))
	for _, sp := range b.Blocks.Ops {
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			inBlock[i] = true
		}
	}
	for d := range b.Ops.Kind {
		if !inBlock[d] || !deferredOp(b, uint32(d)) {
			continue
		}
		own := opBlock[d]
		reach := make([]bool, nb)
		queue := []int{own}
		for len(queue) > 0 {
			x := queue[0]
			queue = queue[1:]
			sp := b.Blocks.Succs[x]
			for i := sp.Off; i < sp.Off+sp.N; i++ {
				w.Add(1)
				if to := int(b.Succs.To[i]); to < nb && !reach[to] {
					reach[to] = true
					queue = append(queue, to)
				}
			}
		}
		for i := range b.Ops.Kind {
			w.Add(1)
			if !inBlock[i] || reach[opBlock[i]] || (opBlock[i] == own && i > d) {
				continue
			}
			t.Defer, t.Op = append(t.Defer, model.OpIx(d)), append(t.Op, model.OpIx(i))
		}
	}
	return t
}
