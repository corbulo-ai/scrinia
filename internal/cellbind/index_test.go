package cellbind

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The definitions the Index answers, member by member: a closure is a set's members and, through their stored
// parents, the members of every closed set they are reached from.

func closure(x *model.AcrossFacts, s model.SetID) []uint32 {
	var out []uint32
	seen := map[uint32]bool{}
	todo := []model.SetID{s}
	done := map[model.SetID]bool{}
	for len(todo) > 0 {
		t := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if done[t] || x.Sets.Reason[t] != model.ReasonInvalid {
			continue
		}
		done[t] = true
		for _, m := range Members(x, t) {
			if seen[m] {
				continue
			}
			seen[m] = true
			out = append(out, m)
			if p := x.Objects.Parent[m]; p != model.SetID(model.NoIndex) {
				todo = append(todo, p)
			}
		}
	}
	return out
}

// shares reports whether sets a and b, closed under Parent, share a member, by the index's own meet.
func shares(ix *Index, a, b model.SetID) bool {
	x := ix.x
	if x.Sets.Reason[a] != model.ReasonInvalid || x.Sets.Reason[b] != model.ReasonInvalid {
		return false
	}
	ix.mu.Lock()
	defer ix.mu.Unlock()
	ix.build()
	return ix.meet(a, b)
}

func sharesDef(x *model.AcrossFacts, a, b model.SetID) bool {
	if x.Sets.Reason[a] != model.ReasonInvalid || x.Sets.Reason[b] != model.ReasonInvalid {
		return false
	}
	in := map[uint32]bool{}
	for _, m := range closure(x, a) {
		in[m] = true
	}
	for _, m := range closure(x, b) {
		if in[m] {
			return true
		}
	}
	return false
}

func mayNameDef(x *model.AcrossFacts, a, b model.SetID) bool {
	if x.Sets.Reason[a] != model.ReasonInvalid || x.Sets.Reason[b] != model.ReasonInvalid {
		return true
	}
	ca, cb := closure(x, a), closure(x, b)
	in := map[uint32]bool{}
	fa, ea, na := false, false, false
	for _, m := range ca {
		in[m] = true
		f := Foreign(x, m)
		fa, ea = fa || f, ea || x.Objects.Flags[m]&model.ObjExposed != 0
		na = na || f && named(x, m)
	}
	fb, eb, nb := false, false, false
	for _, m := range cb {
		if in[m] {
			return true
		}
		f := Foreign(x, m)
		fb, eb = fb || f, eb || x.Objects.Flags[m]&model.ObjExposed != 0
		nb = nb || f && named(x, m)
	}
	return na && (fb || eb) || nb && (fa || ea)
}

// walksDef is the definition of the walks down the stored field-of edges of x, made apart from Ancestors: edge[c][b]
// when b is a member of c's closed parent set; up[o][u] when a walk of one step or more leads from u down to o (the
// transitive closure of edge, Warshall's); open[o] when o is, or is inside, an object whose parent set is Open.
type walksDef struct {
	edge, up [][]bool
	open     []bool
}

var walksDefs = map[*model.AcrossFacts]*walksDef{}

// walksOf is x's walksDef, made once per facts.
func walksOf(x *model.AcrossFacts) *walksDef {
	if w, ok := walksDefs[x]; ok {
		return w
	}
	n := len(x.Objects.Kind)
	w := &walksDef{edge: make([][]bool, n), up: make([][]bool, n), open: make([]bool, n)}
	for c := range n {
		w.edge[c], w.up[c] = make([]bool, n), make([]bool, n)
		p := x.Objects.Parent[c]
		switch {
		case p == model.SetID(model.NoIndex):
		case x.Sets.Reason[p] != model.ReasonInvalid:
			w.open[c] = true
		default:
			for _, b := range Members(x, p) {
				w.edge[c][b], w.up[c][b] = true, true
			}
		}
	}
	for k := range n {
		for i := range n {
			if !w.up[i][k] {
				continue
			}
			for j := range n {
				w.up[i][j] = w.up[i][j] || w.up[k][j]
			}
		}
	}
	for o := range n {
		for u := range n {
			w.open[o] = w.open[o] || w.up[o][u] && x.Objects.Parent[u] != model.SetID(model.NoIndex) && x.Sets.Reason[x.Objects.Parent[u]] != model.ReasonInvalid
		}
	}
	walksDefs[x] = w
	return w
}

// inside reports whether o is b or inside it.
func (w *walksDef) inside(o, b uint32) bool { return o == b || w.up[o][b] }

// firstSteps are the first steps of every walk from b down to o: per object c directly inside b with o inside or equal
// to c, c's key, alone when c is o, longer when a walk of one step or more leads from c down to o; sorted.
func (w *walksDef) firstSteps(x *model.AcrossFacts, o, b uint32) []FirstStep {
	var out []FirstStep
	add := func(f FirstStep) {
		for _, g := range out {
			if g == f {
				return
			}
		}
		out = append(out, f)
	}
	for c := range w.edge {
		if !w.edge[c][b] || !w.inside(o, uint32(c)) {
			continue
		}
		k := KeyStep{x.Objects.KeyKind[c], x.Objects.Key[c]}
		if uint32(c) == o {
			add(FirstStep{k, true})
		}
		if w.up[o][c] {
			add(FirstStep{k, false})
		}
	}
	slices.SortFunc(out, func(p, q FirstStep) int {
		if c := compareSteps(p.Step, q.Step); c != 0 {
			return c
		}
		if p.Single == q.Single {
			return 0
		}
		if p.Single {
			return -1
		}
		return 1
	})
	return out
}

func relateDef(x *model.AcrossFacts, a model.SetID, c Cell) (out []Binding, open bool) {
	if x.Sets.Reason[a] != model.ReasonInvalid || x.Sets.Reason[c.Set] != model.ReasonInvalid {
		return nil, true
	}
	w := walksOf(x)
	cell := KeyStep{Kind: c.Var.Kind, Key: c.Var.Key}
	add := func(b Binding) {
		if c.Whole && b.Kind != BindBelow {
			b = Binding{Kind: BindBelow}
		}
		for _, o := range out {
			if o.Kind == b.Kind && SameDescent(o.Above, b.Above) {
				return
			}
		}
		out = append(out, b)
	}
	above, pairs := -1, [][2]uint32(nil)
	for _, am := range Members(x, a) {
		for _, sm := range Members(x, c.Set) {
			switch {
			case am == sm && c.Pointee:
				add(Binding{Kind: BindExact})
				continue
			case am == sm:
				add(Binding{Kind: BindSame})
				continue
			}
			open = open || w.open[am] || w.open[sm]
			if w.inside(am, sm) {
				for _, f := range w.firstSteps(x, am, sm) {
					switch {
					case c.Whole || c.Pointee:
						add(Binding{Kind: BindBelow})
					case f.Step == cell && f.Single:
						add(Binding{Kind: BindExact})
					case f.Step == cell:
						add(Binding{Kind: BindBelow})
					}
				}
				continue
			}
			if w.inside(sm, am) {
				switch {
				case c.Whole:
					add(Binding{Kind: BindBelow})
				case above < 0:
					above = len(out)
					out = append(out, Binding{Kind: BindAbove})
					fallthrough
				default:
					pairs = append(pairs, [2]uint32{am, sm})
				}
				continue
			}
			if siblingsDef(x, am, sm) {
				add(Binding{Kind: BindSame})
			}
		}
	}
	if above >= 0 && !c.Pointee {
		slices.SortFunc(pairs, func(p, q [2]uint32) int {
			if p[0] != q[0] {
				return int(p[0]) - int(q[0])
			}
			return int(p[1]) - int(q[1])
		})
		out[above].Above = &Descent{x: x, pairs: slices.Compact(pairs)}
	}
	return out, open
}

// bindingRow is a binding as the definitions state it: its kind and its descent's pairs (nil: the empty walk).
type bindingRow struct {
	Kind  BindKind
	Empty bool
	Pairs [][2]uint32
}

// rowsOf are bindings bs as rows: a descent is its pairs (its trajectories are read off the same facts).
func rowsOf(bs []Binding) []bindingRow {
	var out []bindingRow
	for _, b := range bs {
		r := bindingRow{Kind: b.Kind, Empty: b.Above == nil}
		if b.Above != nil {
			r.Pairs = b.Above.pairs
		}
		out = append(out, r)
	}
	return out
}

// caseSeq is a fixed, hand-written sequence of case choices: the splitmix64 mixer over a counter that starts at the
// case number, so case c always draws the same choices and the generated cases never change between runs.
type caseSeq struct{ state uint64 }

// intN is the next choice in [0, n).
func (q *caseSeq) intN(n int) int {
	q.state += 0x9e3779b97f4a7c15
	z := q.state
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	z ^= z >> 31
	return int(z % uint64(n))
}

// shuffle reorders n items through swap (Fisher-Yates over the sequence's choices).
func (q *caseSeq) shuffle(n int, swap func(i, j int)) {
	for i := n - 1; i > 0; i-- {
		swap(i, q.intN(i+1))
	}
}

// generatedFacts are across facts of n objects over k sets chosen by seq: each set a subset stored as a trie whose
// equal subtrees are one node (many sets share them, as the stored tries do), some sets Open, and each object's
// parent a set or none, so the parents form cycles; kinds, flags and keys from small vocabularies.
func generatedFacts(seq *caseSeq, n, k int) *model.AcrossFacts {
	x := &model.AcrossFacts{}
	kinds := []model.ObjectKind{model.ObjParam, model.ObjAlloc, model.ObjGlobal, model.ObjInterior, model.ObjRead, model.ObjStorage}
	keys := []KeyStep{{Kind: model.PartitionKind(1), Key: model.KeyHash{1}}, {Kind: model.PartitionKind(1), Key: model.KeyHash{2}},
		{Kind: model.PartitionKind(2), Key: model.KeyHash{3}}}
	leaves := map[uint32]uint32{}
	branches := map[[2]uint32]uint32{}
	node := func(key, bit, left, right uint32) uint32 {
		x.Sets.Key = append(x.Sets.Key, key)
		x.Sets.Bit = append(x.Sets.Bit, bit)
		x.Sets.Left = append(x.Sets.Left, left)
		x.Sets.Right = append(x.Sets.Right, right)
		return uint32(len(x.Sets.Key) - 1)
	}
	var trie func(ms []uint32) uint32
	trie = func(ms []uint32) uint32 {
		if len(ms) == 1 {
			if t, ok := leaves[ms[0]]; ok {
				return t
			}
			t := node(ms[0], 0, model.NoIndex, model.NoIndex)
			leaves[ms[0]] = t
			return t
		}
		l, r := trie(ms[:len(ms)/2]), trie(ms[len(ms)/2:])
		if t, ok := branches[[2]uint32{l, r}]; ok {
			return t
		}
		t := node(0, 1, l, r)
		branches[[2]uint32{l, r}] = t
		return t
	}
	for range k {
		var ms []uint32
		size := seq.intN(6)
		if seq.intN(5) == 0 {
			size = seq.intN(n) // a large set
		}
		lo := seq.intN(n)
		for m := range n {
			if len(ms) < size && (m >= lo || seq.intN(3) == 0) {
				ms = append(ms, uint32(m))
			}
		}
		switch {
		case seq.intN(10) == 0:
			x.Sets.Root = append(x.Sets.Root, model.NoIndex)
			x.Sets.Reason = append(x.Sets.Reason, model.ReasonNoPointsTo)
		case len(ms) == 0:
			x.Sets.Root = append(x.Sets.Root, model.NoIndex)
			x.Sets.Reason = append(x.Sets.Reason, model.ReasonInvalid)
		default:
			x.Sets.Root = append(x.Sets.Root, trie(ms))
			x.Sets.Reason = append(x.Sets.Reason, model.ReasonInvalid)
		}
	}
	for range n {
		x.Objects.Kind = append(x.Objects.Kind, kinds[seq.intN(len(kinds))])
		x.Objects.Flags = append(x.Objects.Flags, model.ObjectFlags(seq.intN(32)))
		parent := model.SetID(model.NoIndex)
		step := KeyStep{}
		if seq.intN(3) != 0 {
			parent = model.SetID(seq.intN(k))
			step = keys[seq.intN(len(keys))]
		}
		x.Objects.Parent = append(x.Objects.Parent, parent)
		x.Objects.KeyKind = append(x.Objects.KeyKind, step.Kind)
		x.Objects.Key = append(x.Objects.Key, step.Key)
	}
	return x
}

// TestIndex_answersAreTheDefinitions: on 40 generated cases with shared subtries, Open and empty sets and parent
// cycles, every pair's MayName and Shares and every operand and cell's Relate are the member-by-member definitions',
// asked in a shuffled order so each answer meets the memos in a different state.
func TestIndex_answersAreTheDefinitions(t *testing.T) {
	for seed := range uint64(40) {
		seq := &caseSeq{state: seed}
		n, k := 4+seq.intN(40), 4+seq.intN(40)
		x := generatedFacts(seq, n, k)
		ix := NewIndex(x)
		type pair struct{ a, b model.SetID }
		var pairs []pair
		for a := range k {
			for b := range k {
				pairs = append(pairs, pair{model.SetID(a), model.SetID(b)})
			}
		}
		seq.shuffle(len(pairs), func(i, j int) { pairs[i], pairs[j] = pairs[j], pairs[i] })
		for _, p := range pairs {
			require.Equal(t, mayNameDef(x, p.a, p.b), ix.MayName(p.a, p.b), "seed %d MayName(%d, %d)", seed, p.a, p.b)
			require.Equal(t, sharesDef(x, p.a, p.b), shares(ix, p.a, p.b), "seed %d Shares(%d, %d)", seed, p.a, p.b)
			if x.Sets.Reason[p.a] == model.ReasonInvalid { // a closed set is exactly its members
				require.Equal(t, mayNameDef(x, p.a, p.b), ix.MayNameAny(Members(x, p.a), p.b), "seed %d MayNameAny(%d, %d)", seed, p.a, p.b)
			}
			for _, c := range []Cell{
				{Var: Var{Kind: model.PartitionKind(1), Key: model.KeyHash{1}}, Set: p.b},
				{Var: Var{Kind: model.PartitionKind(2), Key: model.KeyHash{3}}, Set: p.b, Whole: true},
				{Var: Var{Kind: model.PartitionKind(1), Key: model.KeyHash{2}}, Set: p.b, Pointee: true},
			} {
				wb, wo := relateDef(x, p.a, c)
				gb, gotOpen := ix.Relate(p.a, c)
				require.Equal(t, wo, gotOpen, "seed %d Relate(%d, %v) open", seed, p.a, c)
				require.Equal(t, rowsOf(wb), rowsOf(gb), "seed %d Relate(%d, %v)", seed, p.a, c)
				if gotOpen {
					require.NotEqual(t, model.ReasonInvalid, ix.RelateOpen(p.a, c), "seed %d RelateOpen(%d, %v) names the reason Relate is open", seed, p.a, c)
				}
			}
		}
		require.Positive(t, ix.Work())
	}
}

// TestAllAnyMember_areTheMembersDefinitions: on 40 generated cases with shared subtries and empty sets, AllMembers
// and AnyMember answer what a loop over Members answers, for every set and a predicate per object subset, and visit
// Members' prefix up to the first deciding member (a predicate with effects sees the order a Members loop does).
func TestAllAnyMember_areTheMembersDefinitions(t *testing.T) {
	for seed := range uint64(40) {
		seq := &caseSeq{state: seed}
		n, k := 4+seq.intN(40), 4+seq.intN(40)
		x := generatedFacts(seq, n, k)
		for s := range x.Sets.Root {
			if x.Sets.Reason[s] != model.ReasonInvalid {
				continue
			}
			ms := Members(x, model.SetID(s))
			for range 4 {
				in := map[uint32]bool{}
				for m := range n {
					if seq.intN(2) == 0 {
						in[uint32(m)] = true
					}
				}
				wantAll, wantAny := len(ms) > 0, false
				allSeen, anySeen := len(ms), len(ms)
				for i, m := range ms {
					if !in[m] && wantAll {
						wantAll, allSeen = false, i+1
					}
					if in[m] && !wantAny {
						wantAny, anySeen = true, i+1
					}
				}
				var all, some []uint32
				require.Equal(t, wantAll, AllMembers(x, model.SetID(s), func(m uint32) bool { all = append(all, m); return in[m] }),
					"seed %d set %d", seed, s)
				require.Equal(t, wantAny, AnyMember(x, model.SetID(s), func(m uint32) bool { some = append(some, m); return in[m] }),
					"seed %d set %d", seed, s)
				require.Equal(t, ms[:allSeen], all, "seed %d set %d: AllMembers visits Members' order to the first miss", seed, s)
				require.Equal(t, ms[:anySeen], some, "seed %d set %d: AnyMember visits Members' order to the first hit", seed, s)
			}
		}
	}
}

// TestIndex_cycleOfParents: objects whose parents reach each other round a cycle (a loop's back edge) are one
// component: every set on the cycle reaches every member of it, a set above the cycle reaches it too, and a set
// beside it reaches none of it.
func TestIndex_cycleOfParents(t *testing.T) {
	// objects 0 → {1} → {2} → {0} (a cycle of parents); 3 a parameter whose parent is {0}; 4 a parameter alone
	kinds := []model.ObjectKind{model.ObjAlloc, model.ObjAlloc, model.ObjAlloc, model.ObjParam, model.ObjParam}
	x := singles(kinds, make([]model.ObjectFlags, len(kinds)))
	x.Objects.Parent = []model.SetID{1, 2, 0, 0, model.SetID(model.NoIndex)}
	x.Objects.KeyKind = make([]model.PartitionKind, len(kinds))
	x.Objects.Key = make([]model.KeyHash, len(kinds))
	ix := NewIndex(x)
	for a := range model.SetID(3) {
		for b := range model.SetID(3) {
			require.True(t, shares(ix, a, b), "sets %d and %d meet on the cycle", a, b)
		}
		require.True(t, shares(ix, 3, a), "the parameter's closure holds the cycle")
		require.True(t, shares(ix, a, 3), "symmetric")
		require.False(t, shares(ix, a, 4), "the lone parameter is beside the cycle")
		require.False(t, ix.MayName(a, 4), "objects created here, never exposed, and a parameter")
	}
	require.True(t, ix.MayName(3, 4), "two parameters may be one object")
}

// siblingsDef: interior objects of one key whose parent sets share a member.
func siblingsDef(x *model.AcrossFacts, am, sm uint32) bool {
	o := &x.Objects
	if o.Kind[am] != model.ObjInterior || o.Kind[sm] != model.ObjInterior || o.KeyKind[am] != o.KeyKind[sm] || o.Key[am] != o.Key[sm] ||
		o.Parent[am] == model.SetID(model.NoIndex) || o.Parent[sm] == model.SetID(model.NoIndex) {
		return false
	}
	for _, p := range Members(x, o.Parent[am]) {
		for _, q := range Members(x, o.Parent[sm]) {
			if p == q {
				return true
			}
		}
	}
	return false
}

// TestIndex_latestAndOutsideAreMayNameAny: on 40 generated cases, an object's Latest place is the latest place of a
// closed set whose closure meets the object's (member by member), and MayNameAny of the object against a closed set
// is exactly that meet or the foreign route Outside and ObjOutside name.
func TestIndex_latestAndOutsideAreMayNameAny(t *testing.T) {
	for seed := range uint64(40) {
		seq := &caseSeq{state: seed}
		n, k := 4+seq.intN(40), 4+seq.intN(40)
		x := generatedFacts(seq, n, k)
		ix := NewIndex(x)
		var sets []model.SetID
		var at []int32
		for s := range k {
			sets, at = append(sets, model.SetID(s)), append(at, int32(seq.intN(16)))
		}
		latest := ix.Latest(sets, at)
		for o := range x.Objects.Kind {
			obj := map[uint32]bool{}
			for _, m := range objectClosure(x, uint32(o)) {
				obj[m] = true
			}
			want := Unnamed
			for i, s := range sets {
				if x.Sets.Reason[s] != model.ReasonInvalid {
					continue
				}
				meets := false
				for _, m := range closure(x, s) {
					meets = meets || obj[m]
				}
				if meets {
					want = max(want, at[i])
				}
				outO, namedO := ix.ObjOutside(uint32(o))
				outS, namedS := ix.Outside(s)
				require.Equal(t, ix.MayNameAny([]uint32{uint32(o)}, s), meets || namedO && outS || outO && namedS,
					"seed %d object %d set %d", seed, o, s)
			}
			require.Equal(t, want, latest[o], "seed %d Latest of object %d", seed, o)
		}
	}
}

// objectClosure is object o and, through its stored parent, the closure of the set it is reached from.
func objectClosure(x *model.AcrossFacts, o uint32) []uint32 {
	out := []uint32{o}
	if p := x.Objects.Parent[o]; p != model.SetID(model.NoIndex) {
		for _, m := range closure(x, p) {
			if m != o {
				out = append(out, m)
			}
		}
	}
	return out
}

// TestRelate_openParentIsUnknown: an object whose stored parent set is Open is inside what no row states, so its
// ancestry is Open and a relation the stored parents do not show is undecided, never absent. Objects: 0 a parameter
// P; 1 an interior I of an Open set; 2 an interior J of I by key k. P's ancestry is closed; I's and J's are Open.
// Relate of I's set against a cell of P's has no stored binding and is undecided (I may be inside P); Relate of J's
// set against I's cell of key k binds exactly (J is that cell) and is still undecided beyond it (I may be inside
// other objects, J with it); Relate of P's set against P's own cell is the same object, decided.
func TestRelate_openParentIsUnknown(t *testing.T) {
	x := singles([]model.ObjectKind{model.ObjParam, model.ObjInterior, model.ObjInterior}, make([]model.ObjectFlags, 3))
	open := model.SetID(3) // singles' last set is Open
	k := KeyStep{Kind: model.PartitionKind(1), Key: model.KeyHash{7}}
	x.Objects.Parent = []model.SetID{model.SetID(model.NoIndex), open, 1}
	x.Objects.KeyKind = []model.PartitionKind{0, k.Kind, k.Kind}
	x.Objects.Key = []model.KeyHash{{}, {9}, k.Key}

	require.False(t, Ancestors(x, 0).Open, "P has no parent")
	require.True(t, Ancestors(x, 1).Open, "I's parent set is Open")
	up := Ancestors(x, 2)
	require.True(t, up.Open, "J is inside I, whose parent set is Open")
	require.Equal(t, []FirstStep{{k, true}}, up.FirstSteps(x, 1), "J is I's cell of key k")

	ix := NewIndex(x)
	cellOf := func(s model.SetID) Cell { return Cell{Var: Var{Kind: k.Kind, Key: k.Key}, Set: s} }
	bs, undecided := ix.Relate(1, cellOf(0))
	require.Empty(t, bs, "no stored row puts I inside P")
	require.True(t, undecided, "I may be inside P: its parent set is Open")
	require.Equal(t, x.Sets.Reason[open], ix.RelateOpen(1, cellOf(0)), "the reason is the Open parent set's")
	bs, undecided = ix.Relate(2, cellOf(1))
	require.Equal(t, []Binding{{Kind: BindExact}}, bs, "J is I's cell of key k")
	require.True(t, undecided, "J's ancestry is Open beyond I")
	require.Equal(t, x.Sets.Reason[open], ix.RelateOpen(2, cellOf(1)), "J's ancestry reaches the Open parent set through I")
	bs, undecided = ix.Relate(0, cellOf(0))
	require.Equal(t, []Binding{{Kind: BindSame}}, bs)
	require.False(t, undecided, "P is P")
	require.Equal(t, model.ReasonInvalid, ix.RelateOpen(0, cellOf(0)), "decided: no reason")
	for _, c := range []Cell{cellOf(0), cellOf(1)} {
		for s := range model.SetID(3) {
			wb, wo := relateDef(x, s, c)
			gb, gotOpen := ix.Relate(s, c)
			require.Equal(t, wo, gotOpen, "Relate(%d, %v) open is the definition's", s, c)
			require.Equal(t, rowsOf(wb), rowsOf(gb), "Relate(%d, %v) is the definition's", s, c)
		}
	}
}

// TestPartWrites_openParentMayBeAPart: a callee's write through an interior object whose stored parent set is Open
// (op 0, an OpStore whose base set is J's alone) may be below the parameter object P by any path: it is a part write
// of P's cells, for every binding PartWrites is asked. A write through P's own object only (op 1) is no write below P
// by k; it is a part for whole, and for an exact binding (its variable, keyed by k, is not P's whole cells).
func TestPartWrites_openParentMayBeAPart(t *testing.T) {
	x := singles([]model.ObjectKind{model.ObjParam, model.ObjInterior}, make([]model.ObjectFlags, 2))
	x.Objects.Parent = []model.SetID{model.SetID(model.NoIndex), 2} // J's parent is singles' Open set
	k := KeyStep{Kind: model.PartitionKind(1), Key: model.KeyHash{7}}
	x.Objects.KeyKind = []model.PartitionKind{0, k.Kind}
	x.Objects.Key = []model.KeyHash{{}, k.Key}
	x.Partitions.Kind = []model.PartitionKind{k.Kind}
	x.Partitions.Key = []model.KeyHash{k.Key}
	x.Prev.Def = []model.OpIx{0, 1}
	x.Prev.Partition = []uint32{0, 0}
	x.Origins.Op = []model.OpIx{0, 1}
	x.Origins.Operand = []uint32{0, 0}
	x.Origins.Set = []model.SetID{1, 0}
	b := &model.Body{}
	b.Ops.Kind = []model.OpKind{model.OpStore, model.OpStore}
	for _, tc := range []struct {
		name  string
		first *KeyStep
		whole bool
		want  []uint32
	}{
		{"exact", nil, false, []uint32{0, 1}},
		{"below by k", &k, false, []uint32{0}},
		{"whole", nil, true, []uint32{0, 1}},
	} {
		var got []uint32
		PartWrites(b, x, []uint32{0}, tc.first, tc.whole, func(w, _ uint32) { got = append(got, w) })
		require.Equal(t, tc.want, got, tc.name)
	}
}
