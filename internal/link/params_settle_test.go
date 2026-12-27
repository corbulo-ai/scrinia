package link

import (
	"fmt"
	"sort"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// settleFixture is a parameter graph with several open dependencies under different reasons: roots r1 (callers not
// closed), r2 (no caller) and r3 (argument of no class) are open by their own reason; a takes from all three; the
// chain c1 → c2 → c3 → r2 is open through r2 alone; b takes from a, c1 and k (closed, class K); m takes from k and
// n (closed, classes K and N).
func settleFixture() (map[demand]*paramState, map[string]demand) {
	names := []string{"r1", "r2", "r3", "a", "c1", "c2", "c3", "b", "k", "n", "m"}
	ds := map[string]demand{}
	states := map[demand]*paramState{}
	for i, nm := range names {
		var key model.KeyHash
		copy(key[:], nm)
		d := demand{unit: i % 3, key: key, pos: uint32(i)}
		ds[nm] = d
		states[d] = &paramState{classes: map[classRef]bool{}, deps: map[demand]bool{}}
	}
	own := map[string]string{"r1": "callers not closed", "r2": "no caller", "r3": "argument of no class"}
	for nm, why := range own {
		states[ds[nm]].open = why
	}
	states[ds["k"]].classes[classRef{Pkg: "p", Name: "K"}] = true
	states[ds["n"]].classes[classRef{Pkg: "p", Name: "N"}] = true
	for nm, deps := range map[string][]string{
		"a": {"r1", "r2", "r3"}, "c1": {"c2"}, "c2": {"c3"}, "c3": {"r2"}, "b": {"a", "c1", "k"}, "m": {"k", "n"},
	} {
		for _, dep := range deps {
			states[ds[nm]].deps[ds[dep]] = true
		}
	}
	return states, ds
}

// settled prints each parameter of the fixture as settle leaves it: its reason, else its classes.
func settled(states map[demand]*paramState, ds map[string]demand) string {
	names := make([]string, 0, len(ds))
	for nm := range ds {
		names = append(names, nm)
	}
	sort.Strings(names)
	var b strings.Builder
	for _, nm := range names {
		s := states[ds[nm]]
		fmt.Fprintf(&b, "%s: %q %v\n", nm, s.why(), sortedClasses(s.classes))
	}
	return b.String()
}

// TestSettle_sameReasonsEveryRun: settle over a fixture with several open dependencies under different reasons gives
// byte-identical reasons and classes on 50 runs. An open parameter's
// reason is the smallest own reason among the open parameters it takes from, transitively, stated once: a takes
// "argument of no class" over "callers not closed" and "no caller"; c1, three steps from r2, states r2's reason
// once, never nested per step; b reaches all three roots, through a and through c1. The closed parameters keep their
// classes: m holds K and N.
func TestSettle_sameReasonsEveryRun(t *testing.T) {
	const runs = 50
	via := func(why string) string { return "a caller's parameter is open (" + why + ")" }
	t.Run("no limit", func(t *testing.T) {
		var first string
		var states map[demand]*paramState
		var ds map[string]demand
		for i := range runs {
			states, ds = settleFixture()
			settle(states)
			got := settled(states, ds)
			if i == 0 {
				first = got
				continue
			}
			require.Equal(t, first, got, "run %d", i)
		}
		require.Equal(t, via("argument of no class"), states[ds["a"]].why())
		require.Equal(t, via("no caller"), states[ds["c1"]].why())
		require.Equal(t, via("no caller"), states[ds["c3"]].why())
		require.Equal(t, via("argument of no class"), states[ds["b"]].why())
		require.Equal(t, "no caller", states[ds["r2"]].why())
		require.Equal(t, []classRef{{Pkg: "p", Name: "K"}, {Pkg: "p", Name: "N"}}, sortedClasses(states[ds["m"]].classes))
		require.Equal(t, "", states[ds["m"]].why())
	})
}

// chainStates is a chain of n parameters, each taking from the next (p0 ← p1 ← … ← pn-1), the last closed with class
// K; the demands sort in chain order, so a pass in sorted order meets each parameter before the one it takes from.
func chainStates(n int) (map[demand]*paramState, []demand) {
	states := map[demand]*paramState{}
	ds := make([]demand, n)
	for i := range n {
		var key model.KeyHash
		copy(key[:], fmt.Sprintf("p%08d", i))
		ds[i] = demand{key: key}
		states[ds[i]] = &paramState{classes: map[classRef]bool{}, deps: map[demand]bool{}}
	}
	for i := 0; i+1 < n; i++ {
		states[ds[i]].deps[ds[i+1]] = true
	}
	states[ds[n-1]].classes[classRef{Pkg: "p", Name: "K"}] = true
	return states, ds
}

// TestSettle_workLinearInTheChain (GROW): settling a chain of n parameters charges work linear in n, and
// every parameter of the chain holds the leaf's class. A pass of the parameters in sorted order that meets each one
// before the one it takes from moves the class one step a pass: n passes of n parameters. Doubling n at most doubles
// the work (2.2x allowed).
func TestSettle_workLinearInTheChain(t *testing.T) {
	work := func(n int) int64 {
		states, ds := chainStates(n)
		w := settle(states)
		for _, d := range ds {
			require.Equal(t, []classRef{{Pkg: "p", Name: "K"}}, sortedClasses(states[d].classes))
			require.Equal(t, "", states[d].why())
		}
		return w
	}
	small, large := work(200), work(400)
	require.LessOrEqual(t, float64(large), 2.2*float64(small), "work %d at 200 parameters, %d at 400", small, large)
}

// naiveSettle is the reference fixpoint settle replaced: every parameter in sorted order, again until
// nothing changes; an open one takes the smallest root reason of those it takes from, a closed one their classes.
// Kept as the oracle of TestSettle_equalsTheNaiveFixpoint only.
func naiveSettle(states map[demand]*paramState) {
	for changed := true; changed; {
		changed = false
		for _, d := range sortedDemands(states) {
			s := states[d]
			if s.open != "" {
				continue
			}
			for _, dep := range sortedDemands(s.deps) {
				t := states[dep]
				if r := t.root(); r != "" {
					if s.via == "" || r < s.via {
						s.via = r
						changed = true
					}
					continue
				}
				if s.via != "" {
					continue
				}
				for c := range t.classes {
					if !s.classes[c] {
						s.classes[c] = true
						changed = true
					}
				}
			}
		}
	}
}

// TestSettle_equalsTheNaiveFixpoint (ORACLE): on 300 random take-from graphs (cycles, own reasons, classes),
// every parameter settles to the reason the naive fixpoint gives it, and every parameter that is not open to the
// same classes.
func TestSettle_equalsTheNaiveFixpoint(t *testing.T) {
	reasons := []string{"callers not closed", "no caller", "argument of no class"}
	for seed := range 300 {
		rnd := newSplitMix(uint64(seed)*0x9e3779b97f4a7c15 + 7)
		n := 2 + rnd.IntN(25)
		build := func() (map[demand]*paramState, []demand) {
			r := newSplitMix(uint64(seed)*0x9e3779b97f4a7c15 + 7)
			r.IntN(25)
			states := map[demand]*paramState{}
			ds := make([]demand, n)
			for i := range n {
				var key model.KeyHash
				copy(key[:], fmt.Sprintf("q%04d", r.IntN(1000)))
				ds[i] = demand{unit: i % 3, key: key, pos: uint32(i)}
				states[ds[i]] = &paramState{classes: map[classRef]bool{}, deps: map[demand]bool{}}
			}
			for i := range n {
				s := states[ds[i]]
				switch r.IntN(6) {
				case 0:
					s.open = reasons[r.IntN(len(reasons))]
				case 1, 2:
					s.classes[classRef{Pkg: "p", Name: fmt.Sprintf("C%d", r.IntN(4))}] = true
				}
				for range r.IntN(4) {
					s.deps[ds[r.IntN(n)]] = true
				}
			}
			return states, ds
		}
		got, ds := build()
		settle(got)
		want, _ := build()
		naiveSettle(want)
		for _, d := range ds {
			require.Equal(t, want[d].why(), got[d].why(), "seed %d %v", seed, d)
			if want[d].why() == "" {
				require.Equal(t, sortedClasses(want[d].classes), sortedClasses(got[d].classes), "seed %d %v", seed, d)
			}
		}
	}
}

// splitMix is a fixed sequence of numbers from a seed (SplitMix64): the random graphs are the same on every run, and
// the package reads no randomness.
type splitMix struct{ s uint64 }

func newSplitMix(seed uint64) *splitMix { return &splitMix{s: seed} }

// IntN is the next number of the sequence below n.
func (m *splitMix) IntN(n int) int {
	m.s += 0x9e3779b97f4a7c15
	z := m.s
	z = (z ^ (z >> 30)) * 0xbf58476d1ce4e5b9
	z = (z ^ (z >> 27)) * 0x94d049bb133111eb
	z ^= z >> 31
	return int(z % uint64(n))
}
