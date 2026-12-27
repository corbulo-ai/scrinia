package derive

import (
	"runtime/debug"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Pathological shapes with answers given by formula: the 50,000-statement straight line,
// 2,000-deep nesting and a 5,000-case switch chain.
func TestPathologicalShapes(t *testing.T) {
	t.Run("straight line", func(t *testing.T) {
		const n = 50000
		x := newTyped()
		b, head, eff := x.b, x.h, x.eff()
		l := x.b.AddLocal(b.String("x"), x.typ, model.LocalVar, 0, model.Site{})
		lit := b.AddLit(model.LitInt, 1, model.NoStr)
		b.StartBlock(b.NewBlock())
		b.Define(eff, model.AssignCopy, l, b.Literal(head, lit, model.NoSym))
		for i := 0; i < n; i++ {
			b.Assign(eff, model.AssignCopy, l, b.Use(head, l))
		}
		b.Return(model.Site{}, prov)
		body, err := b.Finish()
		require.NoError(t, err)
		d := mustGroup(t, []Input{{Body: body}}, 1<<40, 0)[0]
		require.Equal(t, model.DeriveComplete, d.Head.Status)
		require.Empty(t, d.Merges.Block)
		require.Len(t, d.DefUse.To, n)
		require.Equal(t, uint32(1), d.Head.Cyclomatic)
		require.Equal(t, uint32(0), d.Head.Nesting)
	})
	t.Run("deep nesting", func(t *testing.T) {
		const depth = 2000
		x := newTyped()
		b, head := x.b, x.h
		boolT := b.AddType(model.TypeSpec{Kind: model.TypeBasic, Basic: model.BasicBool, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1})
		lit := b.AddLit(model.LitBool, 1, model.NoStr)
		bh := head
		bh.Type = boolT
		cur := b.NewBlock() // the entry is block 0
		exit := b.NewBlock()
		for i := 0; i < depth; i++ {
			b.StartBlock(cur)
			in := b.NewBlock()
			b.Branch(model.Site{}, prov, b.Literal(bh, lit, model.NoSym), in, exit)
			cur = in
		}
		b.StartBlock(cur)
		b.Jump(model.Site{}, prov, model.EdgeCNext, exit)
		b.StartBlock(exit)
		b.Return(model.Site{}, prov)
		body, err := b.Finish()
		require.NoError(t, err)
		d := mustGroup(t, []Input{{Body: body}}, 1<<40, 0)[0]
		require.Equal(t, model.DeriveComplete, d.Head.Status)
		inner := int(cur)
		depthOf := 0
		for v := inner; d.Dom.Parent[v] != model.NoBlock; v = int(d.Dom.Parent[v]) {
			depthOf++
		}
		require.Equal(t, depth, depthOf, "dominator depth of the innermost block")
		chain := 0
		for r := d.Guards.First[inner]; r != model.NoIndex; r = d.Guards.Up[r] {
			chain++
		}
		require.Equal(t, depth, chain, "guards of the innermost block")
		require.Len(t, d.Guards.Branch, depth, "one guard row per nesting level, stored once")
		require.Equal(t, uint32(depth+1), d.Head.Cyclomatic)
	})
	t.Run("switch chain", func(t *testing.T) {
		const cases = 5000
		x := newTyped()
		b, head := x.b, x.h
		boolT := b.AddType(model.TypeSpec{Kind: model.TypeBasic, Basic: model.BasicBool, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1})
		lit := b.AddLit(model.LitBool, 1, model.NoStr)
		bh := head
		bh.Type = boolT
		test := b.NewBlock()
		exit := b.NewBlock()
		for i := 0; i < cases; i++ {
			b.StartBlock(test)
			body, next := b.NewBlock(), b.NewBlock()
			b.Branch(model.Site{}, prov, b.Literal(bh, lit, model.NoSym), body, next)
			b.StartBlock(body)
			b.Jump(model.Site{}, prov, model.EdgeCNext, exit)
			test = next
		}
		b.StartBlock(test) // default
		b.Jump(model.Site{}, prov, model.EdgeCNext, exit)
		b.StartBlock(exit)
		b.Return(model.Site{}, prov)
		body, err := b.Finish()
		require.NoError(t, err)
		d := mustGroup(t, []Input{{Body: body}}, 1<<40, 0)[0]
		require.Equal(t, model.DeriveComplete, d.Head.Status)
		chain := 0
		for r := d.Guards.First[test]; r != model.NoIndex; r = d.Guards.Up[r] {
			require.Equal(t, uint32(1), d.Guards.Succ[r], "every guard of default is a false edge")
			chain++
		}
		require.Equal(t, cases, chain)
		require.Len(t, d.Guards.Branch, 2*cases, "one row per case edge (true and false), stored once")
	})
}

// Predicates are built iteratively (deep recursions are iterative, no hidden depth cap): a condition of
// 100,000 nested && (a1 && (a2 && (… && a100000))) derives within the work fuse to one And row per operator, with a
// goroutine stack that stays flat (the run's maximum stack is lowered far below what a recursive descent needs).
func TestPredsIterative(t *testing.T) {
	const n = 100000
	x := newTyped()
	b, head := x.b, x.h
	boolT := b.AddType(model.TypeSpec{Kind: model.TypeBasic, Basic: model.BasicBool, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1})
	lit := b.AddLit(model.LitBool, 1, model.NoStr)
	bh := head
	bh.Type = boolT
	type level struct {
		from, join model.BlockIx
		left       model.ValIx
	}
	levels := make([]level, n)
	cur := b.NewBlock()
	for i := 0; i < n; i++ {
		b.StartBlock(cur)
		l := b.Literal(bh, lit, model.NoSym)
		right, join := b.NewBlock(), b.NewBlock()
		b.Branch(model.Site{}, prov, l, right, join)
		levels[i] = level{from: cur, join: join, left: l}
		cur = right
	}
	b.StartBlock(cur)
	v := b.Literal(bh, lit, model.NoSym)
	for i := n - 1; i >= 0; i-- {
		b.Jump(model.Site{}, prov, model.EdgeCNext, levels[i].join)
		rfrom := cur
		b.StartBlock(levels[i].join)
		v = b.Merge(bh, model.MergeShortCircuit, model.Incoming{From: levels[i].from, Value: levels[i].left}, model.Incoming{From: rfrom, Value: v})
		cur = levels[i].join
	}
	then, exit := b.NewBlock(), b.NewBlock()
	b.Branch(model.Site{}, prov, v, then, exit)
	b.StartBlock(then)
	b.Jump(model.Site{}, prov, model.EdgeCNext, exit)
	b.StartBlock(exit)
	b.Return(model.Site{}, prov)
	body, err := b.Finish()
	require.NoError(t, err)
	saved := debug.SetMaxStack(1 << 20)
	defer debug.SetMaxStack(saved)
	d := mustGroup(t, []Input{{Body: body}}, maxWork, 0)[0]
	require.Equal(t, model.DeriveComplete, d.Head.Status)
	ands := 0
	for _, k := range d.Preds.Kind {
		if k == model.PredAnd {
			ands++
		}
	}
	require.Equal(t, n, ands)
	r := d.Preds.Root[cur]
	require.Equal(t, model.PredAnd, d.Preds.Kind[r], "the final branch's predicate is the outermost &&")
}

// leftChain is a body branching on a left-nested short-circuit chain l0 && l1 && … && l(n-1), written as Go nests
// it ((l0 && l1) && l2) …: every && but the last is the left operand of the next, so its join block branches on it.
// It returns the body and each level's branch block (the block whose exit tests the chain up to that level).
func leftChain(t *testing.T, n int) (*model.Body, []model.BlockIx) {
	t.Helper()
	x := newTyped()
	b, head := x.b, x.h
	boolT := b.AddType(model.TypeSpec{Kind: model.TypeBasic, Basic: model.BasicBool, Elem: model.NoType, Key: model.NoType, Sym: model.NoSym, Len: -1})
	lit := b.AddLit(model.LitBool, 1, model.NoStr)
	bh := head
	bh.Type = boolT
	cur := b.NewBlock()
	b.StartBlock(cur)
	v := b.Literal(bh, lit, model.NoSym)
	branches := make([]model.BlockIx, 0, n)
	for i := 1; i < n; i++ {
		right, join := b.NewBlock(), b.NewBlock()
		b.Branch(model.Site{}, prov, v, right, join)
		branches = append(branches, cur)
		b.StartBlock(right)
		l := b.Literal(bh, lit, model.NoSym)
		b.Jump(model.Site{}, prov, model.EdgeCNext, join)
		b.StartBlock(join)
		v = b.Merge(bh, model.MergeShortCircuit, model.Incoming{From: cur, Value: v}, model.Incoming{From: right, Value: l})
		cur = join
	}
	then, exit := b.NewBlock(), b.NewBlock()
	b.Branch(model.Site{}, prov, v, then, exit)
	branches = append(branches, cur)
	b.StartBlock(then)
	b.Jump(model.Site{}, prov, model.EdgeCNext, exit)
	b.StartBlock(exit)
	b.Return(model.Site{}, prov)
	body, err := b.Finish()
	require.NoError(t, err)
	return body, branches
}

// A left-nested && chain builds each value's predicate once: the predicate of level k's branch is an And row whose
// left child is level k-1's predicate row itself (shared, never rebuilt), so predicate rows and work grow as c·n.
func TestPredsLeftChainCostGrowth(t *testing.T) {
	work := map[int]uint32{}
	for _, n := range []int{1000, 10000} {
		body, branches := leftChain(t, n)
		d := mustGroup(t, []Input{{Body: body}}, 1<<40, 0)[0]
		require.Equal(t, model.DeriveComplete, d.Head.Status)
		p := &d.Preds
		require.LessOrEqual(t, len(p.Kind), 2*n, "n=%d: one row per value of the chain", n)
		for k := 1; k < len(branches); k++ {
			r := p.Root[branches[k]]
			require.Equal(t, model.PredAnd, p.Kind[r])
			left := p.Child[p.Children[r].Off]
			require.Equal(t, p.Root[branches[k-1]], left, "n=%d level %d: the left operand's predicate is shared", n, k)
		}
		work[n] = d.Head.Work
	}
	require.LessOrEqual(t, float64(work[10000]), 12*float64(work[1000]), "work grows near-linearly: %v", work)
}
