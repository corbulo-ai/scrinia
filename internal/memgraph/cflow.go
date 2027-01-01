package memgraph

import (
	"cmp"
	"fmt"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/derive"
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The op-level control-flow families , joins of stored rows made at load (the
// body's block spans and successors, the call rows and the call layer re-shaped; no fact is computed, no dominance),
// numbered in control.go's range 40–49 and registered in the init below. A block's node stands for the end of the
// block (its exit, after its last op); its start is its first op, or the block itself when it holds no op (an empty
// block is crossed block to block). So no path of these edges re-enters a block's ops from its own end.
//   - FamCflow, one callable's own flow, Aux the step: an op → the next op of its block span (next-op); a block's last
//     op → the block (leave); a block → each successor's start (succ; Kind the Succs kind, Slot its position); and,
//     where the body's derived facts are present, a raising exit → the start of the catcher block its CPanic row names
//     (raise; Compl and Reason the row's), or, where the catcher is a Handler that names a class and the stored rows
//     decide its test for the class raised, the start of the block that class goes to (cflow_class.go). A raise
//     that leaves the callable has no FamCflow edge: its row to the callable's exit block is FamCflowRet's.
//     A deferred call (a call row marked AuxDefer: Go's defer) is no step where it is registered: the next-op rows
//     pass over it. It runs at the exits whose cleanup rows name it (cleanup): at an exit whose derived CCleanup rows
//     are exact (the defer dominates the exit and is in no loop), the exit's Cleanup op → the first deferred call to
//     run, each → the next in the rows' order (last registered first), the last → what follows the Cleanup op.
//   - FamCflowCall: a call op → the start of each repository callee's entry block (block 0): the op's call rows to a
//     callable with a body, and through a dispatch node every candidate the call layer stores. Kind the call row's,
//     Slot the call op's node (the site), Compl the row's (a candidate's: the call layer's). A spawned call does not
//     run in this flow, and a creation row is no call: neither has an edge; nor has the call making a coroutine that
//     only awaits and library calls run, or nothing does (coroutinesRunElsewhere): the callback rows enter it, and an
//     await op → the start of each callable it runs or waits for (awaitedCallables: a coroutine its operand can be, a
//     function a task or future it can be runs), returning to what follows the await. A deferred call is entered where its
//     cleanup step reaches it, and its callee returns to the deferred call's cleanup successors. Where the stored rows
//     do not decide what runs there is a break (cleanupOpen, a cflow break of common.json): at an exit with a cleanup
//     row that is not exact or no Cleanup op, and at a deferred call ending the cleanup of exits that leave
//     differently (a return and a raise: one deferred call node, so the path cannot tell which exit it leaves by).
//   - FamCflowRet: a callee's Return exit → the call's continuation in the caller (the op after the call, or the
//     call's block when the call ends it), through the site that entered it: the same rows as FamCflowCall, Slot
//     the site, Aux return. Landing after the call, a returned path never enters the call again. And a raise that
//     leaves a callee, through the callee's exit block (its virtual block, model.NoBlock), so that the rows grow with
//     the callee's raising blocks plus its call sites, never with their product:
//     raise-out, one per raising block: a block whose derived CPanic row says the raise leaves the callable → the
//     callable's exit block (no site: the step is inside the callee).
//     One row per call of the callee, from the callee's exit block, Slot the site, where the caller's stored rows
//     send a raise at that call:
//     raise, to the start of the catcher: the block the caller's CPanic row names where its block is cut at the
//     call (an EdgeCExit row to the call) and its raise is caught; else, for a call in a protected region, the
//     region's catcher (derive.CatcherOf); where that is a Handler beginning with a test of the raised object's
//     class (classTested), the block the classes the callees let out go to, where the stored rows decide the test
//     for each of them (cflow_class.go).
//     raise-through, to the caller's own exit block: the call is in no protected region of a caller whose derived
//     rows run nothing of it on a raise (no deferred call, no recover), so the raise leaves the caller as it leaves
//     the callee, and the caller's calls carry it on, each by its own row.
//     raise-class-test, to the call op: the catcher is such a Handler, and the stored rows do not decide its test
//     for the classes the callees let out.
//     raise-unrouted, to the call op: the caller stores no route for a raise at the call (a call in no protected
//     region of a caller that runs deferred code on a raise, or whose derived facts are absent; a protected call
//     that hands the callee to a library, which runs it: EdgeKCallback, unless the block is cut at the call).
//     Which callees hold these rows is read from each callable's own stored rows, never gathered over the calls
//     below it (raiseGets): one with a raising block that leaves it, or with a call that lets a raise through. A
//     callee whose callees never raise holds rows no path takes. A row to the call op states that the route stops
//     at that call. It is written only where a row may be written into the callee's exit block (raiseArrives),
//     and it is no break by itself: the return rule that takes it states the break (Rule.Break, the cflow-return
//     rules of queries/common.json), so a break stands at the call only in an answer whose path arrives there
//     over the row, a raise having left the callee entered at that site.
const (
	FamCflow graphaccess.Family = 42 + iota
	FamCflowCall
	FamCflowRet
)

// The cflow steps (FamCflow's Aux).
const (
	cflowNextOp uint32 = iota + 1
	cflowLeave
	cflowSucc
	cflowRaise
	cflowCleanup
)

func cflowSteps() map[string]uint32 {
	return map[string]uint32{"next-op": cflowNextOp, "leave": cflowLeave, "succ": cflowSucc, "raise": cflowRaise, "cleanup": cflowCleanup}
}

// cflowCallOneOf is the Aux of a cflow-call row into a function value that is one of several an interface's method may be: a lambda among
// those of its type, whoever made them. What a call runs because its name says so has none.
const cflowCallOneOf uint32 = 1

// The cflow-ret rows' kinds (FamCflowRet's Aux).
const (
	cflowRetReturn uint32 = iota + 1
	cflowRetRaise
	cflowRetUnrouted
	cflowRetThrough
	cflowRetOut
	cflowRetClassTest
)

func cflowRets() map[string]uint32 {
	return map[string]uint32{"return": cflowRetReturn, "raise": cflowRetRaise, "raise-unrouted": cflowRetUnrouted,
		"raise-through": cflowRetThrough, "raise-out": cflowRetOut, "raise-class-test": cflowRetClassTest}
}

func init() {
	Families = append(Families, FamCflow, FamCflowCall, FamCflowRet)
	familyNames[FamCflow] = "cflow"
	familyNames[FamCflowCall] = "cflow-call"
	familyNames[FamCflowRet] = "cflow-ret"
	familyDecls[FamCflow] = famDecl{Fanout: PerNode, Pairs: []pair{{KindValue, KindValue}, {KindValue, KindBlock}, {KindBlock, KindValue}, {KindBlock, KindBlock}},
		Kinds: append([]model.EdgeKind{model.EdgeInvalid}, controlKinds...), AuxValues: cflowSteps(), Slot: true,
		SlotMeans: "succ: the successor's position among its block's successors", Compl: true}
	call := famDecl{Fanout: ProgramWide, Pairs: []pair{{KindValue, KindValue}, {KindValue, KindBlock}}, EdgeFamilies: []model.EdgeFamily{model.FamilyCall},
		Slot: true, SlotMeans: "the call site", Compl: true, Binds: true, Flag: true} // Flag: a dispatch candidate's model.CandidateReach
	ret := call
	call.AuxBits = map[string]uint32{"OneOf": cflowCallOneOf}
	familyDecls[FamCflowCall] = call
	ret.Pairs = []pair{{KindBlock, KindValue}, {KindBlock, KindBlock}}
	ret.AuxValues = cflowRets()
	familyDecls[FamCflowRet] = ret
}

// classTested reports whether handler block h begins with the language's test of the raised object's class: it ends
// in a Branch on a TypeAssert of its own Catch op (a handler that names a class; the side the object does not pass
// raises it again).
func classTested(b *model.Body, h model.BlockIx) bool {
	sp := b.Blocks.Args[h]
	if b.Blocks.Exit[h] != model.ExitBranch || sp.N == 0 || uint32(b.Operands[sp.Off]) >= uint32(len(b.Ops.Kind)) {
		return false
	}
	test, ok := b.AsTypeAssert(model.OpIx(b.Operands[sp.Off]))
	return ok && uint32(test.Value()) < uint32(len(b.Ops.Kind)) && b.Ops.Kind[test.Value()] == model.OpCatch
}

// blockStart is block blk's start: its first op that is no deferred call, or the block itself when it holds none.
func (f *fnInfo) blockStart(blk model.BlockIx) uint32 {
	sp := f.b.Blocks.Ops[blk]
	for i := sp.Off; i < sp.Off+sp.N; i++ {
		if !f.isDeferred(i) {
			return f.value(i)
		}
	}
	return f.block(blk)
}

// isDeferred reports whether op i is a deferred call (markDeferred).
func (f *fnInfo) isDeferred(i uint32) bool { return int(i) < len(f.deferred) && f.deferred[i] }

// nextFlow is what runs after op i of block blk: the next op of the block that is no deferred call, or the block (its
// end) when none follows.
func (f *fnInfo) nextFlow(blk, i uint32) uint32 {
	sp := f.b.Blocks.Ops[blk]
	for j := i + 1; j < sp.Off+sp.N; j++ {
		if !f.isDeferred(j) {
			return f.value(j)
		}
	}
	return f.block(model.BlockIx(blk))
}

// markDeferred marks every callable's deferred calls: its call ops with a call row marked AuxDefer.
func (gr *Graph) markDeferred() {
	for _, f := range gr.fns {
		if f == nil {
			continue
		}
		o := &f.b.Ops
		for i, k := range o.Kind {
			if k == model.OpCall && gr.deferredCall(f.value(uint32(i))) {
				if f.deferred == nil {
					f.deferred = make([]bool, len(o.Kind))
				}
				f.deferred[i] = true
			}
		}
	}
}

// cleanupChains are callable f's stored cleanup steps (Derived.Cleanup, FamCflow cleanup) as its nodes: next maps a
// node to the nodes its steps reach, in the stored order; replaced are the Cleanup ops whose own next-op or leave row
// the chain replaces (each starts a chain).
func cleanupChains(f *fnInfo) (next map[uint32][]uint32, replaced map[uint32]bool) {
	next, replaced = map[uint32][]uint32{}, map[uint32]bool{}
	cs := &f.d.Cleanup
	for r, from := range cs.From {
		if int(from) < len(f.b.Ops.Kind) && f.b.Ops.Kind[from] == model.OpCleanup {
			replaced[from] = true
		}
		at := f.cleanupNode(from)
		next[at] = append(next[at], f.cleanupNode(cs.To[r]))
	}
	return next, replaced
}

// cleanupNode is the node of f that cleanup-step node x names (model.CleanupSteps): an op's value, or past the ops a
// block's end.
func (f *fnInfo) cleanupNode(x uint32) uint32 {
	if nops := uint32(len(f.b.Ops.Kind)); x >= nops {
		return f.block(model.BlockIx(x - nops))
	}
	return f.value(x)
}

// fnCflowRows appends callable c's (facts f) cflow, cflow-call and cflow-ret rows. A stored row naming a block or op
// the body does not have fails the load.
func (gr *Graph) fnCflowRows(out []row, c uint32, f *fnInfo, clock *famClock) ([]row, error) {
	return gr.cflowRowsOf(out, c, f, clock, false)
}

// cflowRowsOf appends callable c's cflow rows (fnCflowRows), or, with valueOnly, only the rows of its calls through
// a function value whose callee set the reach record states closed (FamCflowValueCall, FamCflowValueRet: cflow_value.go).
func (gr *Graph) cflowRowsOf(out []row, c uint32, f *fnInfo, clock *famClock, valueOnly bool) ([]row, error) {
	mark := func(fam graphaccess.Family) {
		if clock != nil {
			clock.mark(fam)
		}
	}
	mark(FamCflow)
	rows := out // the plain cflow rows land here; with valueOnly, nowhere
	if valueOnly {
		rows = nil
	}
	b := f.b
	nb, nops := uint32(len(b.Blocks.Exit)), uint32(len(b.Ops.Kind))
	opBlock := make([]uint32, nops)
	for i := range opBlock {
		opBlock[i] = model.NoIndex
	}
	for blk, sp := range b.Blocks.Ops {
		if sp.Off+sp.N > nops {
			return nil, gr.badBody(c, "block %d's ops %d+%d are no ops of the body", blk, sp.Off, sp.N)
		}
	}
	chain, replaced := cleanupChains(f)
	var whens map[[2]uint32]model.CallbackWhen
	if f.x != nil {
		whens = callbackWhens(f)
	}
	for blk, sp := range b.Blocks.Ops {
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			opBlock[i] = uint32(blk)
			if f.isDeferred(i) || replaced[i] {
				continue // a deferred call runs at its exits' cleanup; a Cleanup op's next step is its chain's
			}
			step := cflowNextOp
			if to := f.nextFlow(uint32(blk), i); to == f.block(model.BlockIx(blk)) {
				step = cflowLeave
			}
			rows = append(rows, row{from: f.value(i), to: f.nextFlow(uint32(blk), i), fam: FamCflow, aux: step, compl: model.CompletenessExact})
		}
		ss := b.Blocks.Succs[blk]
		for i := range ss.N {
			to := b.Succs.To[ss.Off+i]
			if uint32(to) >= nb { // fnBlockRows has checked the successor table
				return nil, gr.badBody(c, "block %d's successor %d is no block of the body", blk, i)
			}
			rows = append(rows, row{from: f.block(model.BlockIx(blk)), to: f.blockStart(to), fam: FamCflow, kind: b.Succs.Kind[ss.Off+i],
				aux: cflowSucc, slot: i, compl: model.CompletenessExact})
		}
	}
	for _, from := range slices.Sorted(maps.Keys(chain)) {
		for _, to := range chain[from] {
			rows = append(rows, row{from: from, to: to, fam: FamCflow, aux: cflowCleanup, compl: model.CompletenessExact})
		}
	}
	if f.d.Head.Status == model.DeriveComplete {
		e := &f.d.Edges
		for i, k := range e.Kind {
			if k != model.EdgeCPanic || e.To[i] == model.NoIndex {
				continue // a raise that leaves the callable ends at its exit
			}
			if e.From[i] >= nb || e.To[i] >= nb {
				return nil, gr.badBody(c, "derived CPanic row %d (%d → %d) names no block of the body", i, e.From[i], e.To[i])
			}
			to := model.BlockIx(e.To[i])
			if !valueOnly && classTested(b, to) {
				// the handler names a class: where the raise's own class decides its tests, the raise goes there
				if decided, ok := gr.ownRaiseRoute(f, model.BlockIx(e.From[i]), to); ok {
					to = decided
				}
			}
			rows = append(rows, row{from: f.block(model.BlockIx(e.From[i])), to: f.blockStart(to), fam: FamCflow,
				aux: cflowRaise, compl: e.Prov[i].Compl, reason: cmp.Or(e.Reason[i], e.Prov[i].Why)})
		}
	}
	if !valueOnly {
		out = rows
	}
	mark(FamCflowCall)
	callFam, retFam := FamCflowCall, FamCflowRet
	if valueOnly {
		callFam, retFam = FamCflowValueCall, FamCflowValueRet
	} else {
		for _, blk := range f.raisesOut() {
			out = append(out, row{from: f.block(blk), to: f.block(model.NoBlock), fam: FamCflowRet, aux: cflowRetOut, compl: model.CompletenessExact})
		}
	}
	routes := newRaiseRoutes(f, opBlock)
	runElsewhere := gr.coroutinesRunElsewhere(f)
	for i := range nops {
		v := f.value(i)
		if opBlock[i] == model.NoIndex {
			continue // an op in no block runs at no point of the flow
		}
		// the call's continuations: what runs after it, its next op or its block when the call ends it; a deferred
		// call's, its cleanup successors
		conts := []uint32{f.nextFlow(opBlock[i], i)}
		if f.isDeferred(i) {
			conts = chain[v]
		}
		// where this callable's stored rows send a callee's raise at the call (the FamCflowRet rows): the row's
		// Aux and the node it ends at
		step, raised, protected := routes.at(i)
		h := derive.CatcherOf(b, int(opBlock[i]))
		if h >= 0 && uint32(h) >= nb {
			return nil, gr.badBody(c, "block %d's protecting region names catcher %d, no block of the body", opBlock[i], h)
		}
		if step == cflowRetClassTest && !valueOnly {
			// the handler names a class: where the classes the callees let out decide its tests, the raise goes there
			if decided, ok := gr.siteRaiseRoute(f, i, model.BlockIx(h)); ok {
				step, raised = cflowRetRaise, f.blockStart(decided)
			}
		}
		// enter writes the rows of a call of kind kind (its link row k, NoIndex for none) into callee t; each row into and
		// out of a dispatch candidate's body carries the candidate's decision (reach): a question applies its code to
		// it (candidateRuns)
		enter := func(t uint32, kind model.EdgeKind, k uint32, compl model.Completeness, reason model.Reason, reach uint8) {
			tf := gr.fns[t]
			if tf == nil || len(tf.b.Blocks.Exit) == 0 {
				return
			}
			out = append(out, row{from: v, to: tf.blockStart(0), fam: callFam, kind: kind, slot: v, compl: compl, reason: reason,
				flag: reach})
			if !gr.returnsHere(i, kind, k, whens) {
				return // the library invokes the method after the call returns: its return leads nowhere in this callable
			}
			for blk, ex := range tf.b.Blocks.Exit {
				if ex == model.ExitReturn {
					for _, cont := range conts {
						out = append(out, row{from: tf.block(model.BlockIx(blk)), to: cont, fam: retFam, kind: kind, aux: cflowRetReturn,
							slot: v, compl: compl, reason: reason, flag: reach})
					}
				}
			}
			if tf.d.Head.Status != model.DeriveComplete {
				return // the callee's values are absent: the absent break stands at them
			}
			// the callee's raise, from its exit block: one row for the site
			ret := row{from: tf.block(model.NoBlock), to: raised, fam: retFam, kind: kind, aux: step, slot: v, compl: compl,
				reason: reason, flag: reach}
			if kind == model.EdgeKCallback && protected {
				// the library that runs the callee stands between its raise and this callable's region
				ret.to, ret.aux = v, cflowRetUnrouted
			}
			switch ret.aux {
			case cflowRetRaise, cflowRetThrough:
				if !gr.raiseGets(t) {
					return // no raise leaves the callee, and none passes through it
				}
			default:
				if !gr.raiseArrives(t) {
					return // no row is written into the callee's exit block: nothing stops here
				}
			}
			out = append(out, ret)
		}
		if valueOnly {
			// a call through a function value whose callee set the reach record states closed: each callable of the
			// creations its stored rows name, a closed set's member (exact where it is the one)
			if ts := gr.closedCallees[v]; len(ts) > 0 && !f.isDeferred(i) {
				compl := model.CompletenessClosedSet
				if len(ts) == 1 {
					compl = model.CompletenessExact
				}
				for _, t := range ts {
					enter(t, model.EdgeKFuncValue, model.NoIndex, compl, model.ReasonInvalid, 0)
				}
			}
			continue
		}
		from := len(out)
		gr.enteredAt(f, i, runElsewhere[i], enter)
		var ofSeveral []int
		for k := from; k < len(out); k++ {
			if r := &out[k]; r.fam == FamCflowCall && r.kind == model.EdgeKInterface && gr.sigClosures[gr.Owner[r.to]] {
				ofSeveral = append(ofSeveral, k)
			}
		}
		if len(ofSeveral) > 1 {
			for _, k := range ofSeveral {
				out[k].aux = cflowCallOneOf
			}
		}
	}
	return out, nil
}

// enteredAt visits each callable control flow enters at op i of f by its stored call rows (the FamCflowCall rows'
// callees): the op's call rows to a callable with facts, through a dispatch node every candidate, each with the
// row's kind, link row k (NoIndex for none), completeness, reason and a candidate's decision; and what an await
// runs. elsewhere: a coroutine a library call runs (or nothing does) runs nothing of its body at the call making
// it: its callback rows step into it from the library call.
func (gr *Graph) enteredAt(f *fnInfo, i uint32, elsewhere bool,
	visit func(t uint32, kind model.EdgeKind, k uint32, compl model.Completeness, reason model.Reason, reach uint8)) {
	gr.Fwd.Edges(f.value(i), graphaccess.FamLink, func(k uint32) {
		x, kind, aux := gr.Fwd.To[k], gr.Fwd.Kind[k], callFlags(gr.Fwd.Kind[k], gr.Fwd.Aux[k])
		if !callKinds[kind] || gr.Kinds[x] != KindCallable || aux&(model.AuxCreation|model.AuxSpawn) != 0 {
			return
		}
		if gr.Fn(x) {
			if !elsewhere || !gr.isCoroutine(x) {
				visit(x, kind, k, gr.Fwd.Compl[k], gr.Fwd.Reason[k], 0)
			}
			return
		}
		gr.callRows(&gr.Fwd, x, WithTestCode, func(r uint32) {
			if t := gr.Fwd.To[r]; !elsewhere || !gr.isCoroutine(t) {
				visit(t, kind, k, gr.Fwd.Compl[r], gr.Fwd.Reason[r], gr.Fwd.Flag[r])
			}
		})
	})
	if f.b.Ops.Kind[i] == model.OpAwait {
		// an await runs the coroutine it awaits, or waits for the function a task or future it awaits runs: a
		// call of it here, returning to what follows the await
		gr.awaitedCallables(f, i, func(t uint32, kind model.EdgeKind) {
			visit(t, kind, model.NoIndex, model.CompletenessClosedSet, model.ReasonInvalid, 0)
		})
	}
}

// returnsHere reports whether a callee entered at op i by a call of kind kind (its link row k) returns or raises
// into this callable: not a method a library invokes after the call returns.
func (gr *Graph) returnsHere(i uint32, kind model.EdgeKind, k uint32, whens map[[2]uint32]model.CallbackWhen) bool {
	return kind != model.EdgeKCallback || k == model.NoIndex || !whens[[2]uint32{i, gr.Fwd.Aux[k]}].After()
}

// badBody is the load's error for callable c's stored body naming what it does not have.
func (gr *Graph) badBody(c uint32, what string, args ...any) error {
	return fmt.Errorf("memgraph: callable %s: %s", gr.NodeID(c), fmt.Sprintf(what, args...))
}

// cleanupOpen reports whether at node n the stored cleanup rows do not decide what runs (Derived.CleanupOpen): an exit
// block with a cleanup row that is not exact or with no Cleanup op, or a deferred call ending the cleanup of exits that
// leave differently.
func (gr *Graph) cleanupOpen(n uint32) bool {
	c := gr.Owner[n]
	if c == model.NoIndex || int(c) >= len(gr.fns) || gr.fns[c] == nil {
		return false
	}
	f := gr.fns[c]
	nops := uint32(len(f.b.Ops.Kind))
	var x uint32
	switch {
	case n >= f.off[0] && n-f.off[0] < nops:
		x = n - f.off[0] // an op's value
	case n >= f.off[1] && n-f.off[1] < uint32(len(f.b.Blocks.Exit)):
		x = nops + n - f.off[1] // a block's end
	default:
		return false
	}
	_, found := slices.BinarySearch(f.d.CleanupOpen.Node, x)
	return found
}

// deferredCall reports whether value v is a deferred call: one of its call rows is marked AuxDefer.
func (gr *Graph) deferredCall(v uint32) bool {
	deferred := false
	gr.Fwd.Edges(v, graphaccess.FamLink, func(k uint32) {
		deferred = deferred || (callKinds[gr.Fwd.Kind[k]] && callFlags(gr.Fwd.Kind[k], gr.Fwd.Aux[k])&model.AuxDefer != 0)
	})
	return deferred
}
