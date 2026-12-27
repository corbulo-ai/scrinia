package cellbind

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// withSet adds a closed set of members (a trie of branches over singles' leaves, member i being leaf i) and returns it.
func withSet(x *model.AcrossFacts, members ...uint32) model.SetID {
	node := func(key, bit, left, right uint32) uint32 {
		x.Sets.Key = append(x.Sets.Key, key)
		x.Sets.Bit = append(x.Sets.Bit, bit)
		x.Sets.Left = append(x.Sets.Left, left)
		x.Sets.Right = append(x.Sets.Right, right)
		return uint32(len(x.Sets.Key) - 1)
	}
	root := members[len(members)-1]
	for i := len(members) - 2; i >= 0; i-- {
		root = node(0, 1, members[i], root)
	}
	x.Sets.Root = append(x.Sets.Root, root)
	x.Sets.Reason = append(x.Sets.Reason, model.ReasonInvalid)
	return model.SetID(len(x.Sets.Root) - 1)
}

var (
	keyF  = KeyStep{Kind: model.PartitionKind(1), Key: model.KeyHash{1}}
	keyG  = KeyStep{Kind: model.PartitionKind(1), Key: model.KeyHash{2}}
	keyH  = KeyStep{Kind: model.PartitionKind(1), Key: model.KeyHash{3}}
	keyNx = KeyStep{Kind: model.PartitionKind(1), Key: model.KeyHash{4}}
)

// everyPathFacts: P a parameter (object 0); A = P.f (1) and B = P.g (2); C = (A or B).h (3): C is inside P by two
// paths, f.h and g.h (a diamond); N = (P or N).nx (4): a list node, inside P by nx, and inside itself by nx, so inside
// P by nx.nx, nx.nx.nx, … (a cycle of parents). Sets 0–4 are the objects alone, 5 is Open, 6 is {A, B}, 7 {P, N}.
func everyPathFacts() *model.AcrossFacts {
	x := singles([]model.ObjectKind{model.ObjParam, model.ObjInterior, model.ObjInterior, model.ObjInterior, model.ObjInterior},
		make([]model.ObjectFlags, 5))
	ab, pn := withSet(x, 1, 2), withSet(x, 0, 4)
	none := model.SetID(model.NoIndex)
	x.Objects.Parent = []model.SetID{none, 0, 0, ab, pn}
	x.Objects.KeyKind = []model.PartitionKind{0, keyF.Kind, keyG.Kind, keyH.Kind, keyNx.Kind}
	x.Objects.Key = []model.KeyHash{{}, keyF.Key, keyG.Key, keyH.Key, keyNx.Key}
	return x
}

func bindKinds(bs []Binding) []BindKind {
	var out []BindKind
	for _, b := range bs {
		out = append(out, b.Kind)
	}
	return out
}

// TestRelate_everyKeyPath: every key path counts, read off the trajectories. C is inside P's g cell
// through B as well as inside its f cell through A, so an operand pointing at C binds below P's cell of either key;
// N is P's nx cell itself (one step) and also below it (nx.nx, round the cycle), so it binds exactly and below. A
// callee's write through C is a part write of P's g cell too.
func TestRelate_everyKeyPath(t *testing.T) {
	x := everyPathFacts()
	ix := NewIndex(x)
	cell := func(k KeyStep, s model.SetID) Cell { return Cell{Var: Var{Kind: k.Kind, Key: k.Key}, Set: s} }

	bs, open := ix.Relate(3, cell(keyF, 0))
	require.False(t, open)
	require.Equal(t, []BindKind{BindBelow}, bindKinds(bs), "C is below P's f cell (f.h)")
	bs, _ = ix.Relate(3, cell(keyG, 0))
	require.Equal(t, []BindKind{BindBelow}, bindKinds(bs), "C is below P's g cell (g.h): the second path")
	bs, _ = ix.Relate(4, cell(keyNx, 0))
	require.Equal(t, []BindKind{BindExact, BindBelow}, bindKinds(bs), "N is P's nx cell (nx) and below it (nx.nx)")

	x.Partitions.Kind = []model.PartitionKind{keyH.Kind}
	x.Partitions.Key = []model.KeyHash{keyH.Key}
	x.Prev.Def = []model.OpIx{0}
	x.Prev.Partition = []uint32{0}
	x.Origins.Op = []model.OpIx{0}
	x.Origins.Operand = []uint32{0}
	x.Origins.Set = []model.SetID{3}
	b := &model.Body{}
	b.Ops.Kind = []model.OpKind{model.OpStore}
	for _, k := range []KeyStep{keyF, keyG} {
		var got []uint32
		PartWrites(b, x, []uint32{0}, &k, false, func(w, _ uint32) { got = append(got, w) })
		require.Equal(t, []uint32{0}, got, "the write through C is below P by %v", k)
	}
}

// TestDescent_everyWalk: P's set against C's cell is one BindAbove whose descent holds both paths (f.h and g.h), so
// it spells no one key path; descending it in a callee whose parameter has both reaches both of the callee's h
// objects and steps from each object on the way by its key. N inside P by nx and round its cycle spells no one path
// either; C inside A by h alone spells h.
func TestDescent_everyWalk(t *testing.T) {
	x := everyPathFacts()
	ix := NewIndex(x)
	cell := func(k KeyStep, s model.SetID) Cell { return Cell{Var: Var{Kind: k.Kind, Key: k.Key}, Set: s} }
	above := func(a model.SetID, c Cell) *Descent {
		bs, open := ix.Relate(a, c)
		require.False(t, open)
		require.Len(t, bs, 1)
		require.Equal(t, BindAbove, bs[0].Kind)
		return bs[0].Above
	}
	d := above(0, cell(keyH, 3))
	require.Equal(t, [][2]uint32{{0, 3}}, d.pairs)
	_, one := d.Steps()
	require.False(t, one, "two key paths, f.h and g.h")
	steps, one := above(1, cell(keyH, 3)).Steps()
	require.True(t, one)
	require.Equal(t, []KeyStep{keyH}, steps, "C is A's h cell")
	_, one = above(0, cell(keyNx, 4)).Steps()
	require.False(t, one, "nx, nx.nx, …: a cycle")

	// the callee is the same facts: its parameter P has A and B below it, and C below both
	type at struct {
		v uint32
		k KeyStep
	}
	var stepped []at
	got := d.Descend(0, func(v uint32, k KeyStep) []uint32 { return InteriorsOf(x, v, k) }, func(v uint32, k KeyStep) {
		stepped = append(stepped, at{v, k})
	})
	require.Equal(t, []uint32{3}, got, "C, by either path")
	require.ElementsMatch(t, []at{{0, keyF}, {0, keyG}, {1, keyH}, {2, keyH}}, stepped)
	require.Equal(t, []uint32{7}, (*Descent)(nil).Descend(7, nil, nil), "the empty walk is the object itself")
}

// dagFacts are n objects (0 a parameter, the rest interior) where each object but the last has a parent set of one
// or two later objects, chosen by seq, by one of three keys: parents form no cycle, so every key path is finite.
func dagFacts(seq *caseSeq, n int) *model.AcrossFacts {
	kinds := []model.ObjectKind{model.ObjParam}
	for range n - 1 {
		kinds = append(kinds, model.ObjInterior)
	}
	x := singles(kinds, make([]model.ObjectFlags, n))
	keys := []KeyStep{keyF, keyG, keyH}
	for o := range n - 1 {
		ms := []uint32{uint32(o + 1 + seq.intN(n-1-o))}
		if m := uint32(o + 1 + seq.intN(n-1-o)); seq.intN(2) == 0 && m != ms[0] {
			ms = append(ms, m)
			slices.Sort(ms)
		}
		x.Objects.Parent[o] = withSet(x, ms...)
		k := keys[seq.intN(len(keys))]
		x.Objects.KeyKind = append(x.Objects.KeyKind, k.Kind)
		x.Objects.Key = append(x.Objects.Key, k.Key)
	}
	x.Objects.KeyKind = append(x.Objects.KeyKind, 0)
	x.Objects.Key = append(x.Objects.Key, model.KeyHash{})
	return x
}

// keyPaths are every key path from b down to o, enumerated over the stored rows (finite: parents form no cycle).
func keyPaths(x *model.AcrossFacts, b, o uint32) [][]KeyStep {
	if b == o {
		return [][]KeyStep{nil}
	}
	var out [][]KeyStep
	for c := range x.Objects.Kind {
		p := x.Objects.Parent[c]
		if p == model.SetID(model.NoIndex) || !slices.Contains(Members(x, p), b) {
			continue
		}
		k := KeyStep{x.Objects.KeyKind[c], x.Objects.Key[c]}
		for _, rest := range keyPaths(x, uint32(c), o) {
			out = append(out, append([]KeyStep{k}, rest...))
		}
	}
	return out
}

// TestDescent_isEveryKeyPath (ORACLE): on 40 generated facts whose parents form no cycle, for every pair of an object
// and one inside it, the descent's walks are every key path enumerated: descending them from an object of the same
// facts reaches what descending each path level by level reaches (the old one-path read, a path at a time), steps
// from exactly the (object, key) pairs those levels step from, and spells one path exactly when every path is one.
func TestDescent_isEveryKeyPath(t *testing.T) {
	for seed := range uint64(40) {
		seq := &caseSeq{state: seed}
		n := 3 + seq.intN(9)
		x := dagFacts(seq, n)
		for s := range uint32(n) {
			for a := range uint32(n) {
				paths := keyPaths(x, a, s)
				if a == s || len(paths) == 0 {
					continue
				}
				d := newDescent(x, [][2]uint32{{a, s}}, func(o uint32) Ancestry { return Ancestors(x, o) })
				for pm := range uint32(n) {
					type at struct {
						v uint32
						k KeyStep
					}
					wantAt, want := map[at]bool{}, map[uint32]bool{}
					for _, p := range paths {
						level := []uint32{pm}
						for _, k := range p {
							var next []uint32
							for _, v := range level {
								wantAt[at{v, k}] = true
								next = append(next, InteriorsOf(x, v, k)...)
							}
							level = next
						}
						for _, v := range level {
							want[v] = true
						}
					}
					gotAt := map[at]bool{}
					got := d.Descend(pm, func(v uint32, k KeyStep) []uint32 { return InteriorsOf(x, v, k) }, func(v uint32, k KeyStep) {
						require.False(t, gotAt[at{v, k}], "seed %d: a step is taken once", seed)
						gotAt[at{v, k}] = true
					})
					var wantList []uint32
					for v := range want {
						wantList = append(wantList, v)
					}
					slices.Sort(wantList)
					require.Equal(t, wantList, got, "seed %d descent %d→%d from %d", seed, a, s, pm)
					require.Equal(t, wantAt, gotAt, "seed %d descent %d→%d from %d: steps", seed, a, s, pm)
				}
				steps, one := d.Steps()
				same := true
				for _, p := range paths {
					same = same && slices.Equal(p, paths[0])
				}
				require.Equal(t, same, one, "seed %d %d→%d spells one path", seed, a, s)
				if one {
					require.Equal(t, paths[0], steps, "seed %d %d→%d", seed, a, s)
				}
			}
		}
	}
}

// nestedFacts are 2n objects in n levels, a diamond per level: L_i (2i) by key f and R_i (2i+1) by key g, each inside
// both of level i+1, and the last level inside L_0 (a cycle of parents): 2^n key paths between two levels, and walks
// of every length.
func nestedFacts(n int) *model.AcrossFacts {
	kinds := make([]model.ObjectKind, 2*n)
	for i := range kinds {
		kinds[i] = model.ObjInterior
	}
	x := singles(kinds, make([]model.ObjectFlags, 2*n))
	for i := range n {
		up := withSet(x, 0)
		if i+1 < n {
			up = withSet(x, uint32(2*i+2), uint32(2*i+3))
		}
		x.Objects.Parent[2*i], x.Objects.Parent[2*i+1] = up, up
		x.Objects.KeyKind = append(x.Objects.KeyKind, keyF.Kind, keyG.Kind)
		x.Objects.Key = append(x.Objects.Key, keyF.Key, keyG.Key)
	}
	return x
}

// TestAncestors_linear (GROW): on n nested levels of diamonds closed by a cycle, an object's trajectory holds and reads
// a number of rows linear in n (every key path is a walk over it, none enumerated or copied), and the index's work to
// relate the bottom object to the top one's cell, and the top to the bottom's, is linear too: doubling n at most
// doubles it (≤ 2.2×).
func TestAncestors_linear(t *testing.T) {
	work := func(n int) (held, steps, relate int64) {
		x := nestedFacts(n)
		up := Ancestors(x, 0)
		for _, in := range up.Down {
			held += int64(len(in)) + 1
		}
		ix := NewIndex(x)
		top := model.SetID(2*n - 2)
		bs, _ := ix.Relate(0, Cell{Var: Var{Kind: keyF.Kind, Key: keyF.Key}, Set: top})
		require.NotEmpty(t, bs)
		bs, _ = ix.Relate(top, Cell{Var: Var{Kind: keyF.Kind, Key: keyF.Key}, Set: 0})
		require.NotEmpty(t, bs)
		return held, up.steps, ix.Work()
	}
	h1, s1, r1 := work(256)
	h2, s2, r2 := work(512)
	for _, c := range []struct {
		what   string
		lo, hi int64
	}{{"rows held", h1, h2}, {"steps", s1, s2}, {"relate work", r1, r2}} {
		require.LessOrEqual(t, float64(c.hi), 2.2*float64(c.lo), "%s: %d at 256 levels, %d at 512", c.what, c.lo, c.hi)
	}
}
