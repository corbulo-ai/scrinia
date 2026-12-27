package derive

import "github.com/corbulo-ai/scrinia/internal/model"

// recoverCovers are the ops of body b a panic at which one of its deferred calls or the handler of a protected region
// around it may stop (model.RecoverCovers): per op, the strongest cover among the handlers of the regions protecting
// its block (tryCovers) and the reachable deferred calls registered on every path before it — the call's block
// dominates the op's, or both are in one block with the op after the call. A reachable direct call of a callee that
// catches the panics raised inside it (catches: catch_unwind) covers a raise at the call itself: one in the function
// value it runs, which reaches the reader's walk at that call. Covered is stronger than Typed, Typed than Partial,
// Partial than Unknown (a known fact before an unknown one). A Typed row lists the classes its filters stop.
func recoverCovers(b *model.Body, g *graph, dom *model.BlockTree, opBlock []int, sib siblings, df deferred,
	always map[model.KeyHash]bool, catches Catches, w *work) model.RecoverCovers {
	var out model.RecoverCovers
	best := map[int]cover{}
	if covers := tryCovers(b, g, dom, w); len(covers) > 0 {
		for j := range b.Ops.Kind {
			w.Add(1)
			if k, ok := covers[opBlock[j]]; ok && g.rpoNum[opBlock[j]] >= 0 {
				best[j] = k
			}
		}
	}
	if len(catches) > 0 {
		for j := range b.Ops.Kind {
			w.Add(1)
			if c, ok := StaticCallee(b, j); ok && catches[c] && g.rpoNum[opBlock[j]] >= 0 {
				best[j] = cover{kind: model.RecoverCoverCovered}
			}
		}
	}
	for _, d := range df.ops {
		k := deferCover(b, df, sib, always, d)
		if k == model.RecoverCoverInvalid {
			continue
		}
		db := opBlock[d]
		for j := range b.Ops.Kind {
			w.Add(1)
			ob := opBlock[j]
			if g.rpoNum[ob] < 0 || (ob == db && j <= d) || (ob != db && !dominates(dom, db, ob)) {
				continue
			}
			if cur, ok := best[j]; !ok || coverRank[k] > coverRank[cur.kind] {
				best[j] = cover{kind: k}
			}
		}
	}
	for j := range b.Ops.Kind {
		k, ok := best[j]
		if !ok {
			continue
		}
		out.Op, out.Kind = append(out.Op, model.OpIx(j)), append(out.Kind, k.kind)
		out.Filters = append(out.Filters, model.Span{Off: uint32(len(out.FilterTypes)), N: uint32(len(k.filters))})
		out.FilterTypes = append(out.FilterTypes, k.filters...)
	}
	return out
}

// cover is what the handlers or deferred calls over a block or op do to a raise there: its kind and, for a Typed
// cover, the classes its filters stop (the types their tests assert).
type cover struct {
	kind    model.RecoverCoverKind
	filters []model.TypeIx
}

// tryCovers is, per block a protected region holds, what the handlers around it do to a raise there (a
// raise of any language goes to the catcher of the innermost RegionTry protecting it, then out through its Parent):
// walking out from the innermost region, a finaliser passes the raise on and so does a region the language adds
// (RegionImplicit: an async body's handler rejects its promise, it does not resume); the first handler that resumes
// on every path covers the block (Covered); a type filter that stops the classes it tests and raises any other
// again is Typed, and the walk goes on out with the raises it passes (the filters of every such handler before a
// covering one stop a raise: Typed with all of them); one that may raise again otherwise (a throw of its own) is
// Partial and the walk goes on out. A raise through a call in the handler is not read, as a deferred callee's is
// not (recoversAlways).
func tryCovers(b *model.Body, g *graph, dom *model.BlockTree, w *work) map[int]cover {
	if len(b.Regions.Kind) == 0 {
		return nil
	}
	handler := map[model.RegionIx]cover{}
	out := map[int]cover{}
	for v := 0; v < g.n; v++ {
		if v >= len(b.Blocks.Try) {
			break
		}
		var k cover
		for r := b.Blocks.Try[v]; r != model.NoRegion; r = b.Regions.Parent[r] {
			w.Add(1)
			if b.Regions.Handler[r] == model.NoBlock || b.Regions.Flags[r]&model.RegionImplicit != 0 {
				continue
			}
			c, ok := handler[r]
			if !ok {
				c = handlerCover(b, g, dom, r, w)
				handler[r] = c
			}
			if c.kind == model.RecoverCoverTyped {
				k.filters = append(k.filters, c.filters...)
			}
			if coverRank[c.kind] > coverRank[k.kind] {
				k.kind = c.kind
			}
			if k.kind == model.RecoverCoverCovered {
				break
			}
		}
		if k.kind != model.RecoverCoverTyped {
			k.filters = nil
		}
		if k.kind != model.RecoverCoverInvalid {
			out[v] = k
		}
	}
	return out
}

// handlerCover is what the handler of RegionTry r does to the raise it catches: Covered when no raise leaves it (no
// block of the handler ends in a raise, nor in a call that never returns by raising); Typed when it is a type filter
// (typedHandler) with the classes it stops; Partial otherwise. The handler's blocks are those its first block
// dominates and reaches before the statement's continuation (After).
func handlerCover(b *model.Body, g *graph, dom *model.BlockTree, r model.RegionIx, w *work) cover {
	h, after := int(b.Regions.Handler[r]), int(b.Regions.After[r])
	if b.Regions.After[r] == model.NoBlock {
		after = -1
	}
	if raisesFrom(b, g, dom, h, []int{h}, after, w) {
		if filters, ok := typedHandler(b, g, dom, h, after, w); ok {
			return cover{kind: model.RecoverCoverTyped, filters: filters}
		}
		return cover{kind: model.RecoverCoverPartial}
	}
	return cover{kind: model.RecoverCoverCovered}
}

// raisesFrom reports whether a block of handler h reachable from starts before after (each dominated by h) ends in
// a raise or in a call that never returns by raising.
func raisesFrom(b *model.Body, g *graph, dom *model.BlockTree, h int, starts []int, after int, w *work) bool {
	seen := map[int]bool{}
	stack := append([]int(nil), starts...)
	for _, s := range starts {
		seen[s] = true
	}
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		w.Add(1)
		if b.Blocks.Exit[v] == model.ExitPanic {
			return true
		}
		if x, ok := g.cut[v]; ok && raisesOut(x.kind) {
			return true
		}
		for _, t := range g.succ[v] {
			if t == after || seen[t] || !dominates(dom, h, t) {
				continue
			}
			seen[t] = true
			stack = append(stack, t)
		}
	}
	return false
}

// typedHandler reports whether handler block h is a type filter, and the classes it stops: its first op catches the
// raised value; every block it reaches before one of its type tests of that value holds (the false side of each
// test) holds only the catch and those tests and ends in a test, a jump, or a raise of the caught value itself (no
// handler matched: the value goes on); and no block reached from the true side of a test before after raises (the
// handler a test selects resumes). The classes are the types the tests assert, in block order. A handler testing
// nothing, or one doing anything else before a test holds (a context manager's exit deciding whether to raise
// again), is no type filter.
func typedHandler(b *model.Body, g *graph, dom *model.BlockTree, h, after int, w *work) ([]model.TypeIx, bool) {
	o := &b.Ops
	sp := b.Blocks.Ops[h]
	if sp.N == 0 || o.Kind[sp.Off] != model.OpCatch {
		return nil, false
	}
	caught := model.Operand(sp.Off)
	test := func(v model.Operand) bool {
		return int(v) < len(o.Kind) && o.Kind[v] == model.OpTypeAssert && model.AssertForm(o.Sub[v]) == model.AssertTest && o.A[v] == caught
	}
	var filters []model.TypeIx
	var matched []int
	seen := map[int]bool{h: true}
	stack := []int{h}
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		w.Add(1)
		if _, cut := g.cut[v]; cut {
			return nil, false
		}
		ops := b.Blocks.Ops[v]
		for i := ops.Off; i < ops.Off+ops.N; i++ {
			if model.Operand(i) != caught && !test(model.Operand(i)) {
				return nil, false
			}
		}
		args := b.Blocks.Args[v]
		switch b.Blocks.Exit[v] {
		case model.ExitBranch:
			if args.N != 1 || len(g.succ[v]) != 2 || !test(b.Operands[args.Off]) {
				return nil, false
			}
			filters = append(filters, model.TypeIx(o.B[b.Operands[args.Off]]))
			matched = append(matched, g.succ[v][0])
			if f := g.succ[v][1]; !seen[f] {
				seen[f] = true
				stack = append(stack, f)
			}
		case model.ExitJump:
			if len(g.succ[v]) != 1 || g.succ[v][0] == after || !dominates(dom, h, g.succ[v][0]) {
				return nil, false
			}
			if t := g.succ[v][0]; !seen[t] {
				seen[t] = true
				stack = append(stack, t)
			}
		case model.ExitPanic:
			if args.N != 1 || b.Operands[args.Off] != caught {
				return nil, false
			}
		case model.ExitInvalid, model.ExitReturn, model.ExitSelect, model.ExitNoReturn:
			return nil, false
		}
	}
	if len(filters) == 0 || raisesFrom(b, g, dom, h, matched, after, w) {
		return nil, false
	}
	return filters, true
}

// coverRank orders the cover kinds, strongest last: a type filter stops some raises for certain, which a handler or
// deferred callee that may raise again does not say.
var coverRank = map[model.RecoverCoverKind]int{model.RecoverCoverUnknown: 1, model.RecoverCoverPartial: 2, model.RecoverCoverTyped: 3,
	model.RecoverCoverCovered: 4}

// deferCover is what deferred call op d does to a panic unwinding through it, read as recovering reads its callee
// (a closure of the group, a named callee the never-returns view knows, anything else unknown): Covered when its
// callee stops every panic, Partial when it calls recover but not on every path or panics itself, Unknown when the
// callee is not known, Invalid (no cover) when it is known not to call recover.
func deferCover(b *model.Body, df deferred, sib siblings, always map[model.KeyHash]bool, d int) model.RecoverCoverKind {
	if ord, isClosure := df.ords[d]; isClosure {
		switch {
		case sib.always[ord]:
			return model.RecoverCoverCovered
		case sib.recovers[ord]:
			return model.RecoverCoverPartial
		}
		return model.RecoverCoverInvalid
	}
	if k, named := deferredStatic(b, d); named {
		if r, known := df.recover[k]; known {
			switch {
			case r && always[k]:
				return model.RecoverCoverCovered
			case r:
				return model.RecoverCoverPartial
			}
			return model.RecoverCoverInvalid
		}
	}
	return model.RecoverCoverUnknown
}
