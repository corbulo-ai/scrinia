package derive

import (
	"fmt"
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// solve finds the never-returning callables of one unit with base (the catalogue's and the named units' entries):
// the group solve of a group of one.
func solve(fns []*scanFn, base NoReturn, w *work) NoReturn {
	m := newMember(fns, base, nil)
	ms := []*member{m}
	prepare(ms)
	solveGroup(ms, base, w)
	return m.found
}

// gen is a deterministic pseudo-random sequence (xorshift64) for generated inputs.
type gen uint64

func (g *gen) intn(n int) int {
	*g ^= *g << 13
	*g ^= *g >> 7
	*g ^= *g << 17
	return int(uint64(*g) % uint64(n))
}

func (g *gen) perm(n int) []int {
	p := make([]int, n)
	for i := range p {
		p[i] = i
	}
	for i := n - 1; i > 0; i-- {
		j := g.intn(i + 1)
		p[i], p[j] = p[j], p[i]
	}
	return p
}

// chainFns is one unit of n callables, each calling the next in a block of its own, the last calling last: f0 →
// f1 → … → f(n-1) → last, every one returning only through its call.
func chainFns(unit string, n int, last model.KeyHash) []*scanFn {
	fns := make([]*scanFn, n)
	for i := range fns {
		callee := last
		if i+1 < n {
			callee = CallKey(unit, "", fmt.Sprint("f", i+1), 0)
		}
		fns[i] = &scanFn{id: CallKey(unit, "", fmt.Sprint("f", i), 0), exit: []model.ExitKind{model.ExitReturn},
			succ: [][]uint32{nil}, catch: []int{-1}, defers: [][]model.KeyHash{nil}, dpkgs: [][]model.KeyHash{nil}, calls: [][]model.KeyHash{{callee}}}
	}
	return fns
}

// The never-returns solve of one unit grows linearly with the unit's callables, stays constant per unit along a
// chain of units (each reading the previous one's export), and does not change when unrelated units' exports are
// added to its inputs.
func TestNoReturnCostGrowth(t *testing.T) {
	exit := CallKey("os", "", "Exit", 0)
	base := NoReturn{exit: model.LeaveProcessExit}
	cost := func(n int) uint64 {
		w := &work{max: ^uint64(0)}
		set := solve(chainFns("u", n, exit), base, w)
		require.Len(t, set, n)
		return w.n
	}
	small, large := cost(1000), cost(10000)
	require.LessOrEqual(t, large, 11*small, "work over 10x the callables: %d then %d", small, large)

	t.Run("a chain of units", func(t *testing.T) {
		in := base
		var per []uint64
		last := exit
		for u := 0; u < 50; u++ {
			name := fmt.Sprint("p", u)
			w := &work{max: ^uint64(0)}
			found := solve(chainFns(name, 10, last), in, w)
			require.Len(t, found, 10, name)
			per = append(per, w.n)
			last = CallKey(name, "", "f0", 0)
			in = NoReturn{exit: model.LeaveProcessExit}
			for k, x := range found {
				in[k] = x
			}
		}
		for _, n := range per {
			require.Equal(t, per[0], n)
		}
	})
	t.Run("unrelated units", func(t *testing.T) {
		w := &work{max: ^uint64(0)}
		solve(chainFns("u", 100, exit), base, w)
		wide := NoReturn{exit: model.LeaveProcessExit}
		for i := 0; i < 1000; i++ {
			wide[CallKey(fmt.Sprint("other", i), "", "Die", 0)] = model.LeaveProcessExit
		}
		w2 := &work{max: ^uint64(0)}
		solve(chainFns("u", 100, exit), wide, w2)
		require.Equal(t, w.n, w2.n)
	})
}

// A callee's presence condition is implied when each of its conjuncts is one of the caller's: an unconditional
// callee always is, a conditional one only for a caller carrying the same conjuncts (or more).
func TestImplies(t *testing.T) {
	a, b, c := PkgKey("a"), PkgKey("b"), PkgKey("c")
	for _, tt := range []struct {
		name           string
		caller, callee []model.KeyHash
		want           bool
	}{
		{"unconditional callee", nil, nil, true},
		{"unconditional callee, conditional caller", normalConj([]model.KeyHash{a}), nil, true},
		{"conditional callee, unconditional caller", nil, normalConj([]model.KeyHash{a}), false},
		{"same condition", normalConj([]model.KeyHash{a}), normalConj([]model.KeyHash{a}), true},
		{"caller has more", normalConj([]model.KeyHash{a, b, c}), normalConj([]model.KeyHash{c, a}), true},
		{"callee has more", normalConj([]model.KeyHash{a}), normalConj([]model.KeyHash{a, b}), false},
		{"different", normalConj([]model.KeyHash{b}), normalConj([]model.KeyHash{a}), false},
	} {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, implies(tt.caller, tt.callee))
		})
	}
}

// genGroup is a generated group of n build units naming each other in cycles: unit i names unit i+1 (mod n) and
// up to two others; each has m callables, each calling, in one block, one or two callables of its own unit or of
// the units it names; the first callable of unit 0 calls os.Exit instead. It returns the members' callables and
// whom each member names.
func genGroup(r *gen, n, m int, exit model.KeyHash) ([][]*scanFn, [][]int) {
	names := make([][]int, n)
	for i := range names {
		set := map[int]bool{(i + 1) % n: true}
		for k := 0; k < 2; k++ {
			if j := r.intn(n); j != i {
				set[j] = true
			}
		}
		for j := range set {
			names[i] = append(names[i], j)
		}
		sort.Ints(names[i])
	}
	key := func(u, f int) model.KeyHash { return CallKey(fmt.Sprint("p", u), "", fmt.Sprint("f", f), 0) }
	fns := make([][]*scanFn, n)
	for i := range fns {
		for f := 0; f < m; f++ {
			var calls []model.KeyHash
			for c := 0; c < 1+r.intn(2); c++ {
				switch u := names[i][r.intn(len(names[i]))]; {
				case i == 0 && f == 0:
					calls = append(calls, exit)
				case r.intn(3) == 0:
					calls = append(calls, key(i, r.intn(m)))
				default:
					calls = append(calls, key(u, r.intn(m)))
				}
			}
			fns[i] = append(fns[i], &scanFn{id: key(i, f), decl: key(i, f), exit: []model.ExitKind{model.ExitReturn},
				succ: [][]uint32{nil}, catch: []int{-1}, defers: [][]model.KeyHash{nil}, dpkgs: [][]model.KeyHash{nil}, calls: [][]model.KeyHash{calls}})
		}
	}
	return fns, names
}

// solveMembers solves a generated group as one never-returns unit, the members in the given order.
func solveMembers(fns [][]*scanFn, names [][]int, base NoReturn, order []int) []NoReturn {
	at := make([]int, len(order))
	for p, u := range order {
		at[u] = p
	}
	ms := make([]*member, len(order))
	for p, u := range order {
		ms[p] = newMember(fns[u], base, nil)
	}
	for p, u := range order {
		for _, j := range names[u] {
			link(ms, p, at[j], base)
		}
	}
	prepare(ms)
	solveGroup(ms, base, &work{max: ^uint64(0)})
	out := make([]NoReturn, len(order))
	for p, u := range order {
		out[u] = ms[p].found
	}
	return out
}

// A cycle of build units is one never-returns unit. On generated cyclic unit graphs: the groups are
// exactly the strongly connected components (two units share a group iff each reaches the other), sorted and
// ordered by their first unit; the group's members' exports, together, equal one solve over all their callables
// at once (the keys are distinct, so that solve is the repository-wide one); and each member's export does not
// depend on the order of the members.
func TestNoReturnGroupCycles(t *testing.T) {
	exit := CallKey("os", "", "Exit", 0)
	base := NoReturn{exit: model.LeaveProcessExit}
	r := gen(7)
	for trial := 0; trial < 20; trial++ {
		n := 2 + r.intn(12)
		t.Run(fmt.Sprint("graph ", trial), func(t *testing.T) {
			// The groups of a random graph against reachability.
			g := make([][]int, n)
			for i := range g {
				for j := 0; j < n; j++ {
					if j != i && r.intn(4) == 0 {
						g[i] = append(g[i], j)
					}
				}
			}
			reach := make([][]bool, n)
			for i := range reach {
				reach[i] = make([]bool, n)
				stack := []int{i}
				reach[i][i] = true
				for len(stack) > 0 {
					v := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					for _, w := range g[v] {
						if !reach[i][w] {
							reach[i][w] = true
							stack = append(stack, w)
						}
					}
				}
			}
			groups := noReturnGroups(g)
			seen := make([]int, n)
			for i := range seen {
				seen[i] = -1
			}
			for gi, ms := range groups {
				require.True(t, sort.IntsAreSorted(ms))
				if gi > 0 {
					require.Less(t, groups[gi-1][0], ms[0])
				}
				for _, u := range ms {
					require.Equal(t, -1, seen[u], "unit %d in two groups", u)
					seen[u] = gi
				}
			}
			for i := 0; i < n; i++ {
				for j := 0; j < n; j++ {
					require.Equal(t, reach[i][j] && reach[j][i], seen[i] == seen[j], "units %d and %d", i, j)
				}
			}

			// One cyclic group solved as one unit.
			fns, names := genGroup(&r, n, 6, exit)
			order := r.perm(n)
			got := solveMembers(fns, names, base, order)
			var all []*scanFn
			for _, fs := range fns {
				all = append(all, fs...)
			}
			want := solve(all, base, &work{max: ^uint64(0)})
			union := NoReturn{}
			for _, x := range got {
				for k, v := range x {
					union[k] = v
				}
			}
			require.Equal(t, want, union)
			require.NotEmpty(t, union[CallKey("p0", "", "f0", 0)])
			ident := make([]int, n)
			for i := range ident {
				ident[i] = i
			}
			require.Equal(t, solveMembers(fns, names, base, ident), got)
		})
	}

	t.Run("a cycle that only calls itself returns", func(t *testing.T) {
		n := 5
		fns := make([][]*scanFn, n)
		names := make([][]int, n)
		for i := range fns {
			next := (i + 1) % n
			names[i] = []int{next}
			fns[i] = []*scanFn{{id: CallKey(fmt.Sprint("p", i), "", "f", 0), exit: []model.ExitKind{model.ExitReturn},
				succ: [][]uint32{nil}, catch: []int{-1}, defers: [][]model.KeyHash{nil}, dpkgs: [][]model.KeyHash{nil}, calls: [][]model.KeyHash{{CallKey(fmt.Sprint("p", next), "", "f", 0)}}}}
		}
		for _, x := range solveMembers(fns, names, base, []int{0, 1, 2, 3, 4}) {
			require.Empty(t, x)
		}
	})
}

// manySitesFns is one unit of a never-returning die (it calls exit) and a caller f with n call sites of die, each in
// a branch of its own beside a way that returns: f returns, so the solve examines it again each time it is queued.
func manySitesFns(n int, exit model.KeyHash) []*scanFn {
	die := CallKey("u", "", "die", 0)
	f := &scanFn{id: CallKey("u", "", "f", 0)}
	var arms []uint32
	for i := 1; i <= n+1; i++ {
		arms = append(arms, uint32(i))
	}
	add := func(e model.ExitKind, succ []uint32, calls []model.KeyHash) {
		f.exit, f.succ, f.catch = append(f.exit, e), append(f.succ, succ), append(f.catch, -1)
		f.defers, f.dpkgs, f.calls = append(f.defers, nil), append(f.dpkgs, nil), append(f.calls, calls)
	}
	add(model.ExitBranch, arms, nil)
	for i := 1; i <= n; i++ {
		add(model.ExitJump, []uint32{uint32(n + 1)}, []model.KeyHash{die})
	}
	add(model.ExitReturn, nil, nil)
	return []*scanFn{{id: die, exit: []model.ExitKind{model.ExitReturn}, succ: [][]uint32{nil}, catch: []int{-1},
		defers: [][]model.KeyHash{nil}, dpkgs: [][]model.KeyHash{nil}, calls: [][]model.KeyHash{{exit}}}, f}
}

// The solve's work grows linearly with the call sites of one callee: a caller is queued once when the callee is
// found, not once per site, so its body is examined a constant number of times (2-patterns #23).
func TestNoReturnManySitesGrowth(t *testing.T) {
	exit := CallKey("os", "", "Exit", 0)
	base := NoReturn{exit: model.LeaveProcessExit}
	var counts []uint64
	for _, n := range []int{500, 1000, 2000, 4000} {
		w := &work{max: ^uint64(0)}
		found := solve(manySitesFns(n, exit), base, w)
		require.Equal(t, NoReturn{CallKey("u", "", "die", 0): model.LeaveProcessExit}, found)
		counts = append(counts, w.n)
	}
	for i := 1; i < len(counts); i++ {
		require.LessOrEqual(t, float64(counts[i]), 2.2*float64(counts[i-1]), "work per doubling of the sites: %v", counts)
	}
}
