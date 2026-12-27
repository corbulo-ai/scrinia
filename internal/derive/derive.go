package derive

import (
	"slices"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Input is one body of a function group: the top-level callable and its closures.
type Input struct {
	Body     *model.Body
	Ord      uint32                 // closure ordinal (0 for the top-level callable)
	Name     string                 // a closure's declared name ("" when anonymous; the creating Closure op's symbol names it)
	Lines    uint32                 // source lines the callable spans
	Nesting  uint32                 // its nesting depth, as its file fragment states it (model.Callables.Nesting)
	NoReturn NoReturn               // callees that never return (shared by the group's bodies)
	Unknown  Unknown                // callees whose never-return status is unknown (shared by the group's bodies)
	Conds    Conds                  // the presence conditions of the callees in NoReturn that have one (shared)
	Recover  map[model.KeyHash]bool // per named callee the group defers whose status is known: it calls recover itself (shared)
	// RecoverAlways: per named callee among those Recover holds true for, whether it stops every panic when deferred
	// (recoversAlways; shared).
	RecoverAlways map[model.KeyHash]bool
	Catches       Catches             // library callees that stop the panics raised inside their call (shared): a call of one is covered
	Cond          []model.KeyHash     // the body's own presence condition, as conjuncts (a call cuts only where it implies the callee's)
	Sem           model.UnitSemantics // the value semantics of the body's language (its file header's)
}

// Group derives the facts of every body of a function group. When the group's work passes maxWork, every body
// gets an absent record naming the limit (all-or-nothing, never partial); limit is that capacity limit's id.
//
// A body whose work or op count does not fit its stored 32 bits fails the group (model.ErrTooLarge), never a
// clamped number; the MaxDeriveWork fuse keeps a group's work far below that.
func Group(in []Input, maxWork uint64, limit uint8) ([]*model.Derived, error) {
	w := &work{max: maxWork}
	sib := siblings{recovers: map[uint32]bool{}, always: map[uint32]bool{}}
	for _, x := range in {
		for _, k := range x.Body.Ops.Kind {
			if k == model.OpRecover {
				sib.recovers[x.Ord] = true
			}
		}
		sib.always[x.Ord] = recoversAlways(x.Body)
	}
	sib.caps = map[closureKey][]capture{}
	// Parents first: a closure's ordinal is larger than the ordinal of the body that creates it.
	order := make([]int, len(in))
	for i := range order {
		order[i] = i
	}
	sort.SliceStable(order, func(a, b int) bool { return in[order[a]].Ord < in[order[b]].Ord })
	out := make([]*model.Derived, len(in))
	for _, i := range order {
		d, err := one(in[i], sib, w)
		if err != nil {
			return nil, err
		}
		out[i] = d
		if w.Over() {
			for j := range out {
				out[j] = Absent(model.ReasonBudget, limit)
			}
			return out, nil
		}
	}
	return out, nil
}

// Absent is the record of a body whose facts are not derived: why, and which limit when a budget stopped it.
func Absent(r model.Reason, limit uint8) *model.Derived {
	return &model.Derived{Head: model.DerivedHead{Status: model.DeriveAbsent, Reason: r, Limit: limit}}
}

func one(x Input, sib siblings, w *work) (*model.Derived, error) {
	b := x.Body
	start := w.n
	ct, cut := cuts(b, x, w)
	g := newGraph(b, cut, w)
	d := &model.Derived{Cuts: ct}
	idom := idoms(g.n, g.rpo, func(v int) []int { return g.pred[v] }, w)
	d.Dom = tree(g.n, idom, 0, w)
	ipdom := g.postIdoms(w)
	d.PostDom = tree(g.n, ipdom, g.n, w)
	d.Guards = guards(b, g, idom, &d.Dom, w)
	from, to, k := controlDeps(g, ipdom, w)
	for i := range from {
		e := &d.Edges
		e.Kind, e.From, e.To = append(e.Kind, model.EdgeCControlDep), append(e.From, from[i]), append(e.To, to[i])
		e.Aux, e.Prov = append(e.Aux, k[i]), append(e.Prov, model.DerivedProv(model.BasisTyped, model.CompletenessExact))
		e.Reason = append(e.Reason, model.ReasonInvalid)
	}
	flow := Flow{Succ: g.flow, Pred: g.pred, Idom: idom, RPONum: g.rpoNum, Catchers: g.catchers}
	s := buildSSA(b, flow, cut, w)
	exactCaps := map[model.LocalIx]uint32{}
	if x.Ord != 0 {
		for i, k := range b.Ops.Kind {
			if k != model.OpCaptureIn || model.CaptureMode(b.Ops.Sub[i]) != model.CaptureByReference {
				continue
			}
			pos := int(b.Ops.B[i])
			if cs := sib.caps[closureKey{x.Ord, x.Name}]; pos < len(cs) && cs[pos].exact {
				l := model.LocalIx(b.Ops.A[i])
				exactCaps[l] = cs[pos].value
				d.Captures.Local = append(d.Captures.Local, l)
				d.Captures.Parent = append(d.Captures.Parent, cs[pos].value)
				d.Captures.Ord = append(d.Captures.Ord, cs[pos].ord)
			}
		}
	}
	opens := useReasons(b, g, exactCaps, w)
	opBlock := make([]int, len(b.Ops.Kind))
	for v, sp := range b.Blocks.Ops {
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			opBlock[i] = v
		}
	}
	p := &predBuilder{b: b, s: s, opens: opens, opBlock: opBlock, succ: g.succ, w: w, sem: x.Sem}
	p.t.Root = make([]uint32, g.n)
	for v := 0; v < g.n; v++ {
		p.t.Root[v] = model.NoIndex
		if _, cut := g.cut[v]; g.rpoNum[v] >= 0 && b.Blocks.Exit[v] == model.ExitBranch && !cut {
			sp := b.Blocks.Args[v]
			p.t.Root[v] = p.build(uint32(b.Operands[sp.Off]))
		}
	}
	p.mergeRoots(g)
	d.Preds = p.t
	d.Loops = loops(b, g, &d.Dom, s, p, w)
	d.InLoops = LoopsOf(flow, &d.Dom, d.Loops.Head, w)
	inLoop := make([]bool, g.n)
	for _, blk := range d.InLoops.Block {
		inLoop[blk] = true
	}
	d.Merges, d.In = s.merges, s.in
	for _, op := range sortedUses(s) {
		def := s.useDef[op]
		if def == model.NoIndex {
			continue
		}
		r, c := model.DefUseExact, model.CompletenessExact
		if o, ok := opens[op]; ok {
			r, c = o, model.CompletenessOpen
		}
		u := &d.DefUse
		u.From, u.To, u.Reason = append(u.From, def), append(u.To, op), append(u.Reason, r)
		u.Prov = append(u.Prov, derivedFrom(b, c, def, uint32(op)))
	}
	parentCaptures(b, g, s, x.Ord, opBlock, sib, exactCaps, w)
	df := deferredCalls(b, g, opBlock, x.Recover, w)
	d.Returns = p.returns(g)
	rb := recoveredBlock(b, df, sib)
	if rb != model.NoBlock {
		recoveredReturn(b, g, rb, d, w)
	}
	exitEdges(b, g, &d.Dom, opBlock, inLoop, sib, df, rb, &d.Edges)
	d.Cleanup, d.CleanupOpen = cleanupSteps(b, &d.Edges, w)
	d.BeforeDefer = beforeDefer(b, opBlock, w)
	d.Receiver = receiverOps(b, &d.DefUse, w)
	d.Exit = exitGuards(b, &d.Dom, &d.Guards, opBlock, w)
	d.Covers = recoverCovers(b, g, &d.Dom, opBlock, sib, df, x.RecoverAlways, x.Catches, w)
	d.Uses = uses(b, w)
	work, err := model.U32(w.n-start, "derive work units")
	if err != nil {
		return nil, err
	}
	ops, err := model.U32(len(b.Ops.Kind), "ops")
	if err != nil {
		return nil, err
	}
	d.Head = model.DerivedHead{Status: model.DeriveComplete, Work: work, Ops: ops, Cyclomatic: cyclomatic(b, g), Nesting: x.Nesting,
		Lines: x.Lines}
	for _, k := range b.Opaques.Kind {
		if k == model.OpaqueTruncated {
			d.Head.BodyOpen = 1
		}
	}
	return d, nil
}

func sortedUses(s *ssa) []model.OpIx {
	out := make([]model.OpIx, 0, len(s.useDef))
	for op := range s.useDef {
		out = append(out, op)
	}
	sortOps(out)
	return out
}

// cyclomatic is one plus the decisions of the reachable blocks: each block with k distinct successors adds k-1
// (a short-circuit operand is its own branch block, so && and || count, as in McCabe's count over conditions).
// It equals E-N+2 for a single-exit graph and does not shrink when exits do not join.
//
// A catch clause is a decision too (the code-metrics convention: 1 + if, loop, case, catch, ternary and the
// short-circuit operators): each reachable protected region with a handler that a statement writes adds one; a
// finaliser adds none, nor does the handler a language adds (RegionImplicit: an async callable's rejection).
func cyclomatic(b *model.Body, g *graph) uint32 {
	n := 1
	for _, v := range g.rpo {
		seen := map[int]bool{}
		for _, s := range g.succ[v] {
			seen[s] = true
		}
		n += max(len(seen)-1, 0)
	}
	for r, k := range b.Regions.Kind {
		if k == model.RegionTry && b.Regions.Handler[r] != model.NoBlock && b.Regions.Flags[r]&model.RegionImplicit == 0 &&
			g.rpoNum[b.Regions.Head[r]] >= 0 {
			n++
		}
	}
	return uint32(n)
}

// parentCaptures records, for every closure this body creates, which of its captures are exact (captureRows).
// own are this body's by-reference captures its own parent fixes (the closure side of d.Captures).
func parentCaptures(b *model.Body, g *graph, s *ssa, ord uint32, opBlock []int, sib siblings, own map[model.LocalIx]uint32, w *work) {
	captureRows(b, g.flow, g.rpoNum, s, ord, opBlock, func(l model.LocalIx) bool { _, ok := own[l]; return ok }, w,
		func(i int, row []capture) {
			sym := model.SymIx(b.Ops.A[i])
			name := ""
			if n := b.Syms.Name[sym]; n != model.NoStr {
				name = b.Strings.At(n)
			}
			sib.caps[closureKey{b.Syms.Ord[sym], name}] = row
		}, func(int) {})
}

// captureRows decides, for every Closure op of body b in a reachable block (flow succ, rpoNum), which of its
// captures are exact, and calls row with the op and its row: the variable is not address-taken, no closure writes
// it, this body defines it nowhere reachable after the Closure op, a definition reaches the op, and a variable that
// is this body's own by-reference capture is one its parent fixes (ownExact; otherwise the parent may write it
// while the closure runs, and the closure's read is the parent's variable, not one value). A Closure op it does not
// decide (an unreachable block; a member made with held variables, a method symbol: no closure of the group, its
// name and ordinal may be a closure's) is passed to skip.
func captureRows(b *model.Body, succ [][]int, rpoNum []int, s *ssa, ord uint32, opBlock []int, ownExact func(model.LocalIx) bool,
	w Charge, row func(i int, row []capture), skip func(i int)) {
	o := &b.Ops
	var defs, blocks map[model.LocalIx][]int // lazily: each local's defining ops, and their blocks
	var after *afterIndex
	for i, k := range o.Kind {
		if k != model.OpClosure {
			continue
		}
		sym := model.SymIx(o.A[i])
		v := opBlock[i]
		if int(sym) >= len(b.Syms.Ord) || rpoNum[v] < 0 || b.Syms.Kind[sym] == model.SymMethod {
			skip(i)
			continue
		}
		if defs == nil {
			defs, blocks = map[model.LocalIx][]int{}, map[model.LocalIx][]int{}
			for j := range o.Kind {
				if l, _, ok := defValue(b, j); ok {
					defs[l] = append(defs[l], j)
					blocks[l] = append(blocks[l], opBlock[j])
				}
			}
			w.Add(len(o.Kind))
			after = newAfterIndex(succ, rpoNum, w)
		}
		caps := captures(b, i)
		r := make([]capture, len(caps))
		for pos, c := range caps {
			l := model.LocalIx(c)
			r[pos] = capture{value: s.capDef[[2]uint32{uint32(i), uint32(pos)}], ord: ord}
			if b.Locals.Flags[l]&(model.LocalAddressTaken|model.LocalCapturedWritten) != 0 || r[pos].value == model.NoIndex {
				continue
			}
			r[pos].exact = true
			for _, j := range defs[l] {
				w.Add(1)
				if (opBlock[j] == v && j > i) ||
					o.Kind[j] == model.OpCaptureIn && model.CaptureMode(o.Sub[j]) == model.CaptureByReference && !ownExact(l) {
					r[pos].exact = false
					break
				}
			}
			if r[pos].exact && after.reachesAny(v, blocks[l]) {
				r[pos].exact = false
			}
		}
		row(i, r)
	}
}

// ExactCaptured are the locals of body b (derived facts d) that every closure b creates captures exactly
// (captureRows, the rule parentCaptures records for the closures): from its last definition before the first
// creation on, nothing writes the variable, so its value is one and no closure needs b's cell to see a later one.
// A local a Closure op captures that captureRows does not decide is not one. values are, per (Closure op, capture
// position) of such a local, the derived value reaching the op: what the closure holds. Nil when b creates no
// closure.
func ExactCaptured(b *model.Body, d *model.Derived, w Charge) (locals map[model.LocalIx]bool, values map[[2]uint32]uint32) {
	if !slices.Contains(b.Ops.Kind, model.OpClosure) {
		return nil, nil
	}
	f := FlowOf(b, d, w)
	s := buildSSA(b, f, storedCuts(d, nil), w)
	opBlock := make([]int, len(b.Ops.Kind))
	for v, sp := range b.Blocks.Ops {
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			opBlock[i] = v
		}
	}
	w.Add(len(b.Ops.Kind))
	own := map[model.LocalIx]bool{}
	for _, l := range d.Captures.Local {
		own[l] = true
	}
	exact, not := map[model.LocalIx]bool{}, map[model.LocalIx]bool{}
	values = map[[2]uint32]uint32{}
	captureRows(b, f.Succ, f.RPONum, s, 0, opBlock, func(l model.LocalIx) bool { return own[l] }, w,
		func(i int, row []capture) {
			for pos, c := range captures(b, i) {
				if l := model.LocalIx(c); row[pos].exact {
					exact[l] = true
					values[[2]uint32{uint32(i), uint32(pos)}] = row[pos].value
				} else {
					not[l] = true
				}
			}
		}, func(i int) {
			for _, c := range captures(b, i) {
				not[model.LocalIx(c)] = true
			}
		})
	for l := range not {
		delete(exact, l)
	}
	return exact, values
}
