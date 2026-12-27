package derive

import "github.com/corbulo-ai/scrinia/internal/model"

// group facts a body's exit analysis needs from its siblings: which closure ordinals recover.
type siblings struct {
	recovers map[uint32]bool          // closure ordinal → its body calls recover
	always   map[uint32]bool          // closure ordinal → its body stops every panic when deferred (recoversAlways)
	caps     map[closureKey][]capture // closure → per capture position, what its parent body proves
}

// closureKey names a closure of a function group: its ordinal and declared name, as its creating Closure op's symbol
// states them. An ordinal alone is not one closure's: a Closure op may make a callable outside the group's
// numbering (an object literal's accessor half carries its member's ordinal), equal to a closure's.
type closureKey struct {
	ord  uint32
	name string
}

// capture is what a parent body proves about one capture of a closure it creates.
type capture struct {
	value uint32 // the parent's definition reaching the Closure op
	ord   uint32 // the parent's ordinal
	exact bool   // no write after creation, no address taken, no closure writes it
}

// returns gives one row per (Return exit, result slot): the value behind the returned one through exact
// definitions, its origin, and Open when a definition on the way is open (a deferred closure that writes a named
// result makes its read after the cleanup op open: useReasons).
func (p *predBuilder) returns(g *graph) model.ReturnTable {
	b := p.b
	var t model.ReturnTable
	for v := 0; v < g.n; v++ {
		if _, cut := g.cut[v]; g.rpoNum[v] < 0 || b.Blocks.Exit[v] != model.ExitReturn || cut {
			continue
		}
		sp := b.Blocks.Args[v]
		for slot, a := range b.Operands[sp.Off : sp.Off+sp.N] {
			val, open := uint32(a), false
			for steps := 0; steps < len(b.Ops.Kind); steps++ {
				p.w.Add(1)
				if val >= p.s.nops || b.Ops.Kind[val] != model.OpUse {
					break
				}
				if _, o := p.opens[model.OpIx(val)]; o {
					open = true
				}
				d, ok := p.s.useDef[model.OpIx(val)]
				if !ok || d == model.NoIndex {
					break
				}
				val = d
			}
			c := model.CompletenessExact
			if open {
				c = model.CompletenessOpen
			}
			t.Exit, t.Slot = append(t.Exit, model.BlockIx(v)), append(t.Slot, uint32(slot))
			t.Origin, t.Value = append(t.Origin, returnOrigin(b, p.s.nops, val)), append(t.Value, val)
			t.Prov = append(t.Prov, derivedFrom(b, c, uint32(a), val))
		}
	}
	return t
}

// recoveredBlock is the body's recovered-return block when it is reachable: the body has one (a defer statement)
// and some reachable deferred call may recover (the body has an EdgeCRecover row); NoBlock otherwise. A recovered
// block no deferred call can reach by recovering is dead: it has no merges, no def→use rows, no Returns rows.
func recoveredBlock(b *model.Body, df deferred, sib siblings) model.BlockIx {
	for blk, f := range b.Blocks.Flags {
		if f&model.BlockRecovered == 0 {
			continue
		}
		for _, d := range df.ops {
			if _, ok := recovering(b, df, sib, d); ok {
				return model.BlockIx(blk)
			}
		}
	}
	return model.NoBlock
}

// recoveredReturn derives the reachable recovered-return block rb. No successor edge enters it: control arrives
// from a panic anywhere in the body, after a deferred call recovered it. Each use of a named result there reads a
// merge flagged MergeRecovered whose inputs are every definition of the local in the reachable code, the entry
// definition included (the panic can come after any of them), From the block of the definition; the read is open
// when a closure writes the local or its address is taken (the deferred calls ran just before it). It has one
// Returns row per result slot.
func recoveredReturn(b *model.Body, g *graph, rb model.BlockIx, d *model.Derived, w *work) {
	nops := uint32(len(b.Ops.Kind))
	merged := map[model.LocalIx]uint32{}
	lo, hi := opsOf(b, int(rb))
	for i := lo; i < hi; i++ {
		if b.Ops.Kind[i] != model.OpUse {
			continue
		}
		l := model.LocalIx(b.Ops.A[i])
		m, ok := merged[l]
		if !ok {
			m = nops + uint32(len(d.Merges.Block))
			merged[l] = m
			first := uint32(len(d.In.From))
			seen := map[[2]uint32]bool{}
			for _, v := range g.rpo {
				vlo, vhi := opsOf(b, v)
				if c, cut := g.cut[v]; cut {
					vhi = c.op + 1
				}
				for j := vlo; j < vhi; j++ {
					w.Add(1)
					x, val, def := defValue(b, j)
					if !def || x != l || seen[[2]uint32{uint32(v), val}] {
						continue
					}
					seen[[2]uint32{uint32(v), val}] = true
					d.In.From, d.In.Value = append(d.In.From, model.BlockIx(v)), append(d.In.Value, val)
				}
			}
			d.Merges.Block, d.Merges.Local = append(d.Merges.Block, rb), append(d.Merges.Local, l)
			d.Merges.Flags = append(d.Merges.Flags, model.MergeRecovered)
			d.Merges.In = append(d.Merges.In, model.Span{Off: first, N: uint32(len(d.In.From)) - first})
		}
		r, c := model.DefUseExact, model.CompletenessExact
		switch f := b.Locals.Flags[l]; {
		case f&model.LocalCapturedWritten != 0:
			r, c = model.DefUseClosureMayWrite, model.CompletenessOpen
		case f&model.LocalAddressTaken != 0:
			r, c = model.DefUseAddressEscaped, model.CompletenessOpen
		}
		u := &d.DefUse
		u.From, u.To, u.Reason = append(u.From, m), append(u.To, model.OpIx(i)), append(u.Reason, r)
		u.Prov = append(u.Prov, derivedFrom(b, c, uint32(i)))
	}
	sp := b.Blocks.Args[rb]
	t := &d.Returns
	for slot, a := range b.Operands[sp.Off : sp.Off+sp.N] {
		val, c := uint32(a), model.CompletenessExact
		if val < nops && b.Ops.Kind[val] == model.OpUse {
			l := model.LocalIx(b.Ops.A[val])
			if b.Locals.Flags[l]&(model.LocalCapturedWritten|model.LocalAddressTaken) != 0 {
				c = model.CompletenessOpen
			}
			val = merged[l]
		}
		t.Exit, t.Slot = append(t.Exit, rb), append(t.Slot, uint32(slot))
		t.Origin, t.Value = append(t.Origin, returnOrigin(b, nops, val)), append(t.Value, val)
		t.Prov = append(t.Prov, derivedFrom(b, c, uint32(a)))
	}
}

// returnOrigins classifies returned values by their defining op; a capture is the closure's input, as in
// predicate subjects. Literals (nil or not) and extracts (of which call) are decided in returnOrigin.
var returnOrigins = map[model.OpKind]model.ReturnOrigin{
	model.OpConstructObject: model.ReturnFresh, model.OpConstructCollection: model.ReturnFresh,
	model.OpChanMake: model.ReturnFresh, model.OpClosure: model.ReturnFresh,
	model.OpParam: model.ReturnParam, model.OpCaptureIn: model.ReturnParam,
	model.OpCall: model.ReturnCallResult, model.OpFieldRead: model.ReturnField, model.OpGlobalRead: model.ReturnGlobal,
	model.OpOpaqueValue: model.ReturnOpaque, model.OpOpaqueCall: model.ReturnOpaque,
}

// absentReturns are the origins of a returned absent-value literal: nil, or the language's undefined value.
var absentReturns = map[model.LitKind]model.ReturnOrigin{model.LitNil: model.ReturnNil, model.LitUndefined: model.ReturnUndefined}

// extractOrigins classifies a returned Extract by the op it extracts from.
var extractOrigins = map[model.OpKind]model.ReturnOrigin{model.OpCall: model.ReturnCallResult, model.OpOpaqueCall: model.ReturnOpaque}

func returnOrigin(b *model.Body, nops, v uint32) model.ReturnOrigin {
	if v >= nops {
		return model.ReturnMerge
	}
	o := &b.Ops
	if o.Kind[v] == model.OpLiteral {
		if r, ok := absentReturns[b.Lits.Kind[o.A[v]]]; ok {
			return r
		}
		return model.ReturnLiteral
	}
	if o.Kind[v] == model.OpExtract {
		if r, ok := extractOrigins[o.Kind[o.A[v]]]; ok {
			return r
		}
		return model.ReturnValue
	}
	if r, ok := returnOrigins[o.Kind[v]]; ok {
		return r
	}
	return model.ReturnValue
}

// exitEdgeKinds is the edge from a Return or Panic exit block to its virtual exit.
var exitEdgeKinds = map[model.ExitKind]model.EdgeKind{model.ExitReturn: model.EdgeCReturn, model.ExitPanic: model.EdgeCPanic}

// deferred is a body's reachable deferred calls: the Call.Defer ops in op order, the blocks reachable from each
// one's block (where it may be registered on the way) and the closure ordinal of each whose callee is a closure
// literal.
type deferred struct {
	ops     []int
	reach   [][]bool
	ords    map[int]uint32
	recover map[model.KeyHash]bool // per named callee whose status the never-returns unit knows: it calls recover
}

func deferredCalls(b *model.Body, g *graph, opBlock []int, rec map[model.KeyHash]bool, w *work) deferred {
	df := deferred{ords: map[int]uint32{}, recover: rec}
	o := &b.Ops
	for i, k := range o.Kind {
		if k != model.OpCall || model.CallMode(o.Sub[i]) != model.CallDefer || g.rpoNum[opBlock[i]] < 0 {
			continue
		}
		df.ops = append(df.ops, i)
		df.reach = append(df.reach, reachable(g, opBlock[i], w))
		c := o.A[i]
		if o.Kind[c] != model.OpClosure {
			continue
		}
		df.ords[i] = b.Syms.Ord[o.A[c]]
	}
	return df
}

// exitEdges adds EdgeCReturn / EdgeCPanic from each exit block (EdgeCExit from a block cut by a call that never
// returns, To the call, Aux its kind), EdgeCCleanup from each exit to every deferred call
// that may be registered on a path to it (Aux: position, last registered first; Exact when the defer dominates the
// exit and is in no loop), and EdgeCRecover from each panic exit to a reaching defer whose closure recovers (Aux:
// the recovered-return block rb, where control resumes). The reachable recovered-return block (rb, NoBlock when
// none) is a return exit of its own: EdgeCReturn, and EdgeCCleanup to every reachable deferred call, Open (which
// of them were registered when the panic came is not known). A block whose raise its region catches (graph.caught)
// does not leave the callable: its EdgeCPanic goes To the catcher block (Aux: the protecting region), with no
// cleanup or recover rows (a caught cut keeps its EdgeCExit row too).
func exitEdges(b *model.Body, g *graph, dom *model.BlockTree, opBlock []int, inLoop []bool, sib siblings,
	df deferred, rb model.BlockIx, e *model.BodyEdges) {
	addWhy := func(k model.EdgeKind, from, to, aux uint32, c model.Completeness, why model.Reason) {
		e.Kind, e.From, e.To = append(e.Kind, k), append(e.From, from), append(e.To, to)
		e.Aux, e.Prov, e.Reason = append(e.Aux, aux), append(e.Prov, derivedFrom(b, c, to)), append(e.Reason, why)
	}
	add := func(k model.EdgeKind, from, to, aux uint32, c model.Completeness) {
		addWhy(k, from, to, aux, c, model.ReasonInvalid)
	}
	// A raise its region catches does not leave the callable: its EdgeCPanic goes To the catcher, Aux the region.
	caught := func(v int) {
		add(model.EdgeCPanic, uint32(v), uint32(catcher(b, v)), uint32(b.Blocks.Try[v]), model.CompletenessExact)
	}
	resume := uint32(rb) // NoBlock is NoIndex: no recover row exists without a recovered block to resume in
	defers, reach := df.ops, df.reach
	for v := 0; v < g.n; v++ {
		if g.rpoNum[v] < 0 {
			continue
		}
		kind, ok := exitEdgeKinds[b.Blocks.Exit[v]]
		cleanup := model.CompletenessExact // how sure a reaching defer runs on this exit
		c, cut := g.cut[v]
		switch {
		case cut:
			k := c.kind
			// A cut block leaves at its never-returning call: the process exits (no deferred call runs), the
			// goroutine exits (they run), or it panics (they run, and a recover may resume); Mixed: they may run.
			add(model.EdgeCExit, uint32(v), uint32(c.op), uint32(k), model.CompletenessExact)
			if g.caught[v] {
				caught(v)
				continue // the raise goes to its catcher in this body: no deferred call runs for it
			}
			x, runs := cutCleanup[k]
			if !runs {
				continue // the process exits: no deferred call runs
			}
			kind, cleanup = x.edge, x.compl
		case g.caught[v]:
			caught(v)
			continue
		case !ok:
			continue
		default:
			add(kind, uint32(v), model.NoIndex, 0, model.CompletenessExact)
		}
		pos := uint32(0)
		for k := len(defers) - 1; k >= 0; k-- {
			d := defers[k]
			if !reach[k][v] {
				continue
			}
			c := model.CompletenessOpen
			if dominates(dom, opBlock[d], v) && !inLoop[opBlock[d]] && cleanup == model.CompletenessExact {
				c = model.CompletenessExact
			}
			add(model.EdgeCCleanup, uint32(v), uint32(d), pos, c)
			pos++
			if r, ok := recovering(b, df, sib, d); ok && kind == model.EdgeCPanic {
				if !r {
					c = model.CompletenessOpen
				}
				add(model.EdgeCRecover, uint32(v), uint32(d), resume, c)
			}
		}
	}
	if rb != model.NoBlock {
		add(model.EdgeCReturn, uint32(rb), model.NoIndex, 0, model.CompletenessExact)
		pos := uint32(0)
		for k := len(defers) - 1; k >= 0; k-- {
			add(model.EdgeCCleanup, uint32(rb), uint32(defers[k]), pos, model.CompletenessOpen)
			pos++
		}
	}
	// The implicit panic source (a failed assertion, a nil dereference, a callee's panic) is From NoIndex: a panic
	// there may come before the defer is registered, so the deferred call is a candidate (ClosedSet) when it is
	// known to call recover; a deferred callee that is not known (a function value, a library callee) is Open,
	// ReasonOpenDispatch.
	for _, d := range defers {
		sure, ok := recovering(b, df, sib, d)
		switch {
		case ok && sure:
			add(model.EdgeCRecover, model.NoIndex, uint32(d), resume, model.CompletenessClosedSet)
		case ok:
			addWhy(model.EdgeCRecover, model.NoIndex, uint32(d), resume, model.CompletenessOpen, model.ReasonOpenDispatch)
		}
	}
}

// recovering reports whether defer op d may recover: ok when it is a closure of the group whose body calls recover,
// or a named function the never-returns unit knows calls recover (sure true); not ok for a closure or a known named
// function that does not; ok and not sure for any other callee (a library callee, a function value: Open).
func recovering(b *model.Body, df deferred, sib siblings, d int) (sure, ok bool) {
	if ord, isClosure := df.ords[d]; isClosure {
		return true, sib.recovers[ord]
	}
	if k, named := deferredStatic(b, d); named {
		if r, known := df.recover[k]; known {
			return r, r
		}
	}
	return false, true
}

func reachable(g *graph, from int, w *work) []bool {
	seen := make([]bool, g.n)
	stack := []int{from}
	seen[from] = true
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, s := range g.flow[v] {
			w.Add(1)
			if !seen[s] {
				seen[s] = true
				stack = append(stack, s)
			}
		}
	}
	return seen
}

// cutCleanup is, per kind of a cut that runs deferred calls, the exit their cleanup edges hang from (a panic's, where
// a recover may resume, or a goroutine exit's) and how sure they run (a Mixed cut may be a process exit).
var cutCleanup = map[model.NoReturnKind]struct {
	edge  model.EdgeKind
	compl model.Completeness
}{
	model.LeaveGoroutineExit: {model.EdgeCExit, model.CompletenessExact},
	model.LeavePanic:         {model.EdgeCPanic, model.CompletenessExact},
	model.LeaveMixed:         {model.EdgeCPanic, model.CompletenessOpen},
}
