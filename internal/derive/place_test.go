package derive

import (
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// PlaceMerges over the locals (buildSSA) answers each random body as the definitions say, worked out by brute force
// from the body's ops and blocks alone:
//   - reaching definitions: the definitions of a local reaching a use or a capture are those an iterative
//     reaching-definitions analysis over the reachable blocks finds; one gives that definition's value, several a
//     merge whose inputs, through nested merges, are exactly that set (none: NoIndex);
//   - merges: at most one per (block, local), each at a join (two or more predecessors) of a reachable block, its
//     inputs one per predecessor in Flow.Pred order, each input (through nested merges) the definitions reaching
//     the end of that predecessor, and each read by some use or capture directly or through other merges (pruned);
//   - dominance frontiers: DF(x) holds y exactly when x dominates a predecessor of y and does not strictly dominate
//     y, dominance being "removing x disconnects the block from the entry" (the entry as a loop target included;
//     TestDominanceFrontierOfALoopIntoTheEntry is the smallest case);
//   - loops: the headers are the targets of back edges (u → h with h dominating u), and a block is inside a loop
//     exactly when it is a header or reaches one of its back edges' sources without passing through the header.
func TestPlaceMergesMatchesDefinitions(t *testing.T) {
	r := newRng(11)
	for iter := 0; iter < 600; iter++ {
		body := randomCapturingBody(t, r, 2+r.Intn(12))
		g := newGraph(body, nil, &work{max: 1 << 40})
		idom := idoms(g.n, g.rpo, func(v int) []int { return g.pred[v] }, &work{max: 1 << 40})
		dom := tree(g.n, idom, 0, &work{max: 1 << 40})
		flow := Flow{Succ: g.succ, Pred: g.pred, Idom: idom, RPONum: g.rpoNum}
		got := buildSSA(body, flow, nil, &work{max: 1 << 40})
		checkSSAByDefinition(t, iter, body, g, got)

		entry := reach(g.n, func(v int) []int { return g.succ[v] }, []int{0}, -1)
		doms := func(x, v int) bool { // x dominates v (both reachable)
			return x == v || !reach(g.n, func(u int) []int { return g.succ[u] }, []int{0}, x)[v]
		}
		df := dominanceFrontiers(flow, &work{max: 1 << 40})
		for x := 0; x < g.n; x++ {
			if !entry[x] {
				continue
			}
			want := []int{}
			for y := 0; y < g.n; y++ {
				if !entry[y] || x != y && doms(x, y) {
					continue
				}
				for _, p := range g.pred[y] {
					if doms(x, p) {
						want = append(want, y)
						break
					}
				}
			}
			require.Equal(t, want, append([]int{}, sortedInts(df[x])...), "iter %d: DF(b%d)", iter, x)
		}

		backs := map[int][]int{} // header → the sources of its back edges
		var heads []model.BlockIx
		for u := 0; u < g.n; u++ {
			if !entry[u] {
				continue
			}
			for _, h := range g.succ[u] {
				if doms(h, u) {
					if _, ok := backs[h]; !ok {
						heads = append(heads, model.BlockIx(h))
					}
					backs[h] = append(backs[h], u)
				}
			}
		}
		want := make([]bool, g.n)
		for h, us := range backs {
			want[h] = true
			inside := reach(g.n, func(v int) []int { return g.pred[v] }, us, h)
			for v := range inside {
				want[v] = want[v] || inside[v]
			}
		}
		require.Equal(t, want, inLoopOf(LoopsOf(flow, &dom, heads, &work{max: 1 << 40}), g.n), "iter %d: in-loop blocks", iter)
	}
}

// checkSSAByDefinition grades one buildSSA answer by brute-force reaching definitions (see
// TestPlaceMergesMatchesDefinitions).
func checkSSAByDefinition(t *testing.T, iter int, body *model.Body, g *graph, s *ssa) {
	t.Helper()
	o := &body.Ops
	nl := len(body.Locals.Role)
	type set = map[uint32]bool
	entry := reach(g.n, func(v int) []int { return g.succ[v] }, []int{0}, -1)
	// walk visits block v's accesses in op order over the per-local state cur: a definition replaces the local's
	// set; use(op, pos, local) sees cur as it is before the op (pos NoIndex for a Use, the capture position for a
	// Closure's capture: neither defines).
	walk := func(v int, cur []set, use func(op, pos uint32, l int)) {
		sp := body.Blocks.Ops[v]
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			switch k := o.Kind[i]; {
			case k == model.OpParam:
				cur[o.A[i]] = set{i: true}
			case k == model.OpDefine || k == model.OpAssign:
				cur[o.A[i]] = set{uint32(o.B[i]): true}
			case use == nil:
			case k == model.OpUse:
				use(i, model.NoIndex, int(o.A[i]))
			case k == model.OpClosure:
				ex := o.Extra[i]
				for c, l := range body.Operands[ex.Off : ex.Off+ex.N] {
					use(i, uint32(c), int(l))
				}
			}
		}
	}
	copyState := func(st []set) []set {
		out := make([]set, len(st))
		for l, x := range st {
			out[l] = set{}
			for k := range x {
				out[l][k] = true
			}
		}
		return out
	}
	in, out := make([][]set, g.n), make([][]set, g.n)
	for v := range in {
		in[v], out[v] = make([]set, nl), make([]set, nl)
		for l := 0; l < nl; l++ {
			in[v][l], out[v][l] = set{}, set{}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, v := range g.rpo {
			cur := make([]set, nl)
			for l := range cur {
				cur[l] = set{}
				for _, p := range g.pred[v] {
					for x := range out[p][l] {
						cur[l][x] = true
					}
				}
			}
			in[v] = copyState(cur)
			walk(v, cur, nil)
			for l := range cur {
				if len(cur[l]) != len(out[v][l]) {
					out[v][l], changed = cur[l], true
				}
			}
		}
	}
	nm := uint32(len(s.merges.Block))
	var flatten func(v uint32, seen map[uint32]bool, acc set)
	flatten = func(v uint32, seen map[uint32]bool, acc set) {
		if v == model.NoIndex {
			return
		}
		if v < s.nops {
			acc[v] = true
			return
		}
		require.Less(t, v-s.nops, nm, "iter %d: value %d is neither an op nor a merge", iter, v)
		if seen[v] {
			return
		}
		seen[v] = true
		sp := s.merges.In[v-s.nops]
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			flatten(s.in.Value[k], seen, acc)
		}
	}
	flat := func(v uint32) []uint32 {
		acc := set{}
		flatten(v, map[uint32]bool{}, acc)
		return sortedSet(acc)
	}
	// the answer reaching one use: the one definition itself, a merge for several, NoIndex for none
	read := map[uint32]bool{}
	reached := func(what string, got uint32, ok bool, want set) {
		require.True(t, ok, "iter %d: %s has no reaching value", iter, what)
		switch len(want) {
		case 0:
			require.Equal(t, model.NoIndex, got, "iter %d: %s", iter, what)
		case 1:
			require.Equal(t, sortedSet(want)[0], got, "iter %d: %s", iter, what)
		default:
			require.GreaterOrEqual(t, got, s.nops, "iter %d: %s: several definitions reach, no merge", iter, what)
			require.Equal(t, sortedSet(want), flat(got), "iter %d: %s", iter, what)
		}
		if got != model.NoIndex && got >= s.nops {
			read[got] = true
		}
	}
	uses, caps := 0, 0
	for _, v := range g.rpo {
		cur := copyState(in[v])
		walk(v, cur, func(op, pos uint32, l int) {
			if pos == model.NoIndex {
				uses++
				got, ok := s.useDef[model.OpIx(op)]
				reached(fmt.Sprintf("use v%d", op), got, ok, cur[l])
			} else {
				caps++
				got, ok := s.capDef[[2]uint32{op, pos}]
				reached(fmt.Sprintf("capture %d of v%d", pos, op), got, ok, cur[l])
			}
		})
	}
	require.Len(t, s.useDef, uses, "iter %d: a use of an unreachable block was answered", iter)
	require.Len(t, s.capDef, caps, "iter %d: a capture of an unreachable block was answered", iter)

	// merges: one per (block, local) at a reachable join; per predecessor the definitions reaching its end
	at := map[[2]int]bool{}
	for m := uint32(0); m < nm; m++ {
		blk, l := int(s.merges.Block[m]), int(s.merges.Local[m])
		require.False(t, at[[2]int{blk, l}], "iter %d: two merges of l%d at b%d", iter, l, blk)
		at[[2]int{blk, l}] = true
		require.True(t, entry[blk], "iter %d: merge %d at unreachable b%d", iter, m, blk)
		require.GreaterOrEqual(t, len(g.pred[blk]), 2, "iter %d: merge %d at b%d, no join", iter, m, blk)
		sp := s.merges.In[m]
		require.Equal(t, len(g.pred[blk]), int(sp.N), "iter %d: merge %d inputs", iter, m)
		for pi, p := range g.pred[blk] {
			k := sp.Off + uint32(pi)
			require.Equal(t, model.BlockIx(p), s.in.From[k], "iter %d: merge %d input %d", iter, m, pi)
			require.Equal(t, sortedSet(out[p][l]), flat(s.in.Value[k]), "iter %d: merge %d input from b%d", iter, m, p)
		}
		require.Equal(t, sortedSet(in[blk][l]), flat(s.nops+m), "iter %d: merge %d of l%d at b%d", iter, m, l, blk)
	}
	// pruned: every merge is read by a use or capture, directly or through other merges
	live := map[uint32]bool{}
	var mark func(v uint32)
	mark = func(v uint32) {
		if v == model.NoIndex || v < s.nops || live[v] {
			return
		}
		live[v] = true
		sp := s.merges.In[v-s.nops]
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			mark(s.in.Value[k])
		}
	}
	for v := range read {
		mark(v)
	}
	require.Len(t, live, int(nm), "iter %d: a merge no use reads", iter)
}

// A loop back into the entry block: b0 → b1 → b0, b1 → b2. b0 dominates b1, a predecessor of b0, and does not
// strictly dominate itself, so by the definition b0 is in DF(b0) (and in DF(b1)): a variable b1 writes and b0
// reads before writing meets the value it had on entry at b0.
func TestDominanceFrontierOfALoopIntoTheEntry(t *testing.T) {
	f := Flow{Succ: [][]int{{1}, {0, 2}, {}}, Pred: [][]int{{1}, {0}, {1}}, Idom: []int{0, 0, 1}, RPONum: []int{0, 1, 2}}
	df := dominanceFrontiers(f, &work{max: 1 << 20})
	require.Equal(t, []int{0}, sortedInts(df[0]), "DF(b0)")
	require.Equal(t, []int{0}, sortedInts(df[1]), "DF(b1)")
	require.Empty(t, df[2], "DF(b2)")
}

// The same loop, with a variable b0 reads before b1 writes it (op 7 reads, op 5 writes): the read meets both the
// value on entry and the loop's. One merge at b0 holds them, the loop's from b1 and the entry's last, from no block.
func TestEntryMergeOfALoopIntoTheEntry(t *testing.T) {
	f := Flow{Succ: [][]int{{1}, {0, 2}, {}}, Pred: [][]int{{1}, {0}, {1}}, Idom: []int{0, 0, 1}, RPONum: []int{0, 1, 2}}
	vars := sites{n: 1, blocks: [][]Access{{{Var: 0, Site: Site{Op: 7, Pos: model.NoIndex}}}, {{Var: 0, Def: true, Value: 5}}, nil}}
	p := PlaceMerges(f, vars, 100, &work{max: 1 << 20})
	require.Equal(t, []int{0}, p.Block, "one merge, at the entry")
	require.Equal(t, [][]uint32{{5, model.NoIndex}}, p.In, "the loop's value from b1, then the value on entry")
	require.Equal(t, []Reached{{Site: Site{Op: 7, Pos: model.NoIndex}, Value: 100}}, p.Uses, "the read meets the merge")
	require.Equal(t, 1, p.InBlock(f, 0, 0))
	require.Equal(t, int(model.NoBlock), p.InBlock(f, 0, 1), "the value on entry comes from the call")
}

func sortedInts(xs []int) []int {
	out := append([]int{}, xs...)
	sort.Ints(out)
	return out
}

// randomCapturingBody is randomBody with a parameter and closures: blocks define, assign and use three locals, and
// create closures capturing some of them.
func randomCapturingBody(t *testing.T, r *rng, n int) *model.Body {
	t.Helper()
	x := newTyped()
	b, head, eff := x.b, x.h, x.eff()
	locals := make([]model.LocalIx, 3)
	for i := range locals {
		locals[i] = b.AddLocal(b.String(fmt.Sprintf("l%d", i)), x.typ, model.LocalVar, 0, model.Site{})
	}
	fn := b.AddSym(model.SymFunction, b.String("p"), b.String("f.func1"), model.NoStr, 1, model.NoStr, model.NoStr, model.NoStr, 0)
	lit := b.AddLit(model.LitInt, 1, model.NoStr)
	blocks := make([]model.BlockIx, n)
	for i := range blocks {
		blocks[i] = b.NewBlock()
	}
	for i, blk := range blocks {
		b.StartBlock(blk)
		if i == 0 {
			b.Param(head, model.ParamPositional, locals[0], 0)
			for _, l := range locals[1:] {
				b.Define(eff, model.AssignCopy, l, b.Literal(head, lit, model.NoSym))
			}
		}
		for k := r.Intn(5); k > 0; k-- {
			l := locals[r.Intn(len(locals))]
			switch r.Intn(4) {
			case 0:
				b.Assign(eff, model.AssignCopy, l, b.Literal(head, lit, model.NoSym))
			case 1:
				caps := []model.LocalIx{l}
				if r.Intn(2) == 0 {
					caps = append(caps, locals[r.Intn(len(locals))])
				}
				b.Closure(head, fn, caps...)
			default:
				b.Use(head, l)
			}
		}
		to := func() model.BlockIx { return blocks[r.Intn(n)] }
		switch r.Intn(5) {
		case 0:
			b.Return(model.Site{}, prov)
		case 1, 2:
			b.Branch(model.Site{}, prov, b.Use(head, locals[0]), to(), to())
		default:
			b.Jump(model.Site{}, prov, model.EdgeCNext, to())
		}
	}
	body, err := b.Finish()
	require.NoError(t, err)
	return body
}

// sites is a VarSource given as data: per block its accesses in order.
type sites struct {
	n      int
	blocks [][]Access
}

func (s sites) Vars() int { return s.n }

func (s sites) Accesses(v int, w Charge, visit func(Access)) {
	for _, a := range s.blocks[v] {
		w.Add(1)
		visit(a)
	}
}

// A diamond written by hand, over two variables standing for memory partitions: b0 defines x (value 10) and y
// (11), b1 redefines x (12), b2 uses y, b3 (the join) uses x and y. x gets one merge at b3 with inputs 12 (from b1)
// and 10 (from b2); y, defined once, gets none, and both of its uses read 11. A loop b0 → b1 → b1 / b2 marks b1
// inside it and b0, b2 outside.
func TestPlaceMergesByHand(t *testing.T) {
	def := func(x int, v uint32) Access { return Access{Var: x, Def: true, Value: v} }
	use := func(x int, op uint32) Access { return Access{Var: x, Site: Site{Op: op, Pos: model.NoIndex}} }
	diamond := Flow{
		Succ:   [][]int{{1, 2}, {3}, {3}, {}},
		Pred:   [][]int{{}, {0}, {0}, {1, 2}},
		Idom:   []int{0, 0, 0, 0},
		RPONum: []int{0, 2, 1, 3},
	}
	src := sites{n: 2, blocks: [][]Access{{def(0, 10), def(1, 11)}, {def(0, 12)}, {use(1, 20)}, {use(0, 30), use(1, 31)}}}
	p := PlaceMerges(diamond, src, 100, &work{max: 1 << 20})
	require.Equal(t, []int{3}, p.Block)
	require.Equal(t, []int{0}, p.Var)
	require.Equal(t, [][]uint32{{12, 10}}, p.In)
	reached := map[uint32]uint32{}
	for _, u := range p.Uses {
		reached[u.Site.Op] = u.Value
	}
	require.Equal(t, map[uint32]uint32{20: 11, 30: 100, 31: 11}, reached)

	loop := Flow{Succ: [][]int{{1}, {1, 2}, {}}, Pred: [][]int{{}, {0, 1}, {1}}, Idom: []int{0, 0, 1}, RPONum: []int{0, 1, 2}}
	dom := tree(3, loop.Idom, 0, &work{max: 1 << 20})
	require.Equal(t, []bool{false, true, false}, inLoopOf(LoopsOf(loop, &dom, []model.BlockIx{1}, &work{max: 1 << 20}), 3))
}

// FlowOf rebuilds, from a body and its stored facts, the very flow derive per function placed its merges over.
func TestFlowOfIsDerivesFlow(t *testing.T) {
	r := newRng(29)
	for iter := 0; iter < 300; iter++ {
		body := randomCapturingBody(t, r, 2+r.Intn(12))
		g := newGraph(body, nil, &work{max: 1 << 40})
		idom := idoms(g.n, g.rpo, func(v int) []int { return g.pred[v] }, &work{max: 1 << 40})
		want := Flow{Succ: g.succ, Pred: g.pred, Idom: idom, RPONum: g.rpoNum}
		d := mustOne(t, Input{Body: body}, siblings{recovers: map[uint32]bool{}, caps: map[closureKey][]capture{}}, &work{max: 1 << 40})
		w := &work{max: 1 << 40}
		require.Equal(t, want, FlowOf(body, d, w), "iter %d", iter)
		require.NotZero(t, w.n, "iter %d: FlowOf charges", iter)
	}
}

// inLoopOf marks the n blocks that LoopsOf's rows m place in a loop.
func inLoopOf(m model.LoopMembers, n int) []bool {
	in := make([]bool, n)
	for _, b := range m.Block {
		in[b] = true
	}
	return in
}
