package derive

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// reach is the set of blocks reachable from the roots along next, never entering block skip.
func reach(n int, next func(int) []int, roots []int, skip int) []bool {
	seen := make([]bool, n)
	stack := append([]int(nil), roots...)
	for len(stack) > 0 {
		v := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if v == skip || seen[v] {
			continue
		}
		seen[v] = true
		stack = append(stack, next(v)...)
	}
	return seen
}

// Dominators and post-dominators equal the brute-force definition (d dominates v iff removing d disconnects v from
// the entry; d post-dominates v iff removing d disconnects v from every exit), and every reaching definition equals
// a brute-force iterative reaching-definitions analysis: one definition gives that op, several give a merge whose
// inputs, through nested merges, are exactly that set.
func TestDerivedFactsMatchBruteForce(t *testing.T) {
	r := newRng(7)
	for iter := 0; iter < 400; iter++ {
		body := randomBody(t, r, 2+r.Intn(10))
		d := mustGroup(t, []Input{{Body: body}}, 1<<40, 0)[0]
		require.Equal(t, model.DeriveComplete, d.Head.Status)
		g := newGraph(body, nil, &work{max: 1 << 40})
		entry := reach(g.n, func(v int) []int { return g.succ[v] }, []int{0}, -1)
		var exits []int
		for v := 0; v < g.n; v++ {
			if g.exit[v] {
				exits = append(exits, v)
			}
		}
		for dd := 0; dd < g.n; dd++ {
			without := reach(g.n, func(v int) []int { return g.succ[v] }, []int{0}, dd)
			back := reach(g.n, func(v int) []int { return g.pred[v] }, exits, dd)
			toExit := reach(g.n, func(v int) []int { return g.pred[v] }, exits, -1)
			for v := 0; v < g.n; v++ {
				if !entry[v] || dd == v {
					continue
				}
				require.Equal(t, entry[dd] && !without[v], dominates(&d.Dom, dd, v), "iter %d: b%d dom b%d", iter, dd, v)
				if toExit[v] && toExit[dd] {
					require.Equal(t, !back[v], dominates(&d.PostDom, dd, v), "iter %d: b%d postdom b%d", iter, dd, v)
				}
			}
		}
		checkReachingDefs(t, iter, body, g, entry, d)
	}
}

func checkReachingDefs(t *testing.T, iter int, body *model.Body, g *graph, entry []bool, d *model.Derived) {
	t.Helper()
	nops := uint32(len(body.Ops.Kind))
	o := &body.Ops
	// in[v][l] = set of defining ops of local l reaching the start of block v.
	type set map[uint32]bool
	in := make([][3]set, g.n)
	out := make([][3]set, g.n)
	for v := range in {
		for l := 0; l < 3; l++ {
			in[v][l], out[v][l] = set{}, set{}
		}
	}
	transfer := func(v int, cur *[3]set, visit func(op int, cur *[3]set)) {
		sp := body.Blocks.Ops[v]
		for i := sp.Off; i < sp.Off+sp.N; i++ {
			if visit != nil {
				visit(int(i), cur)
			}
			if o.Kind[i] == model.OpDefine || o.Kind[i] == model.OpAssign {
				cur[o.A[i]] = set{uint32(o.B[i]): true}
			}
		}
	}
	for changed := true; changed; {
		changed = false
		for _, v := range g.rpo {
			var cur [3]set
			for l := 0; l < 3; l++ {
				cur[l] = set{}
				for _, p := range g.pred[v] {
					if entry[p] {
						for x := range out[p][l] {
							cur[l][x] = true
						}
					}
				}
				in[v][l] = cur[l]
			}
			transfer(v, &cur, nil)
			for l := 0; l < 3; l++ {
				if len(cur[l]) != len(out[v][l]) {
					out[v][l], changed = cur[l], true
				}
			}
		}
	}
	got := map[uint32]uint32{}
	for i, to := range d.DefUse.To {
		got[uint32(to)] = d.DefUse.From[i]
		require.Equal(t, model.DefUseExact, d.DefUse.Reason[i])
	}
	var flatten func(v uint32, seen map[uint32]bool, acc set)
	flatten = func(v uint32, seen map[uint32]bool, acc set) {
		if v < nops {
			acc[v] = true
			return
		}
		if seen[v] {
			return
		}
		seen[v] = true
		sp := d.Merges.In[v-nops]
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			flatten(d.In.Value[k], seen, acc)
		}
	}
	for _, v := range g.rpo {
		cur := [3]set{in[v][0], in[v][1], in[v][2]}
		for l := range cur {
			c := set{}
			for x := range cur[l] {
				c[x] = true
			}
			cur[l] = c
		}
		transfer(v, &cur, func(op int, cur *[3]set) {
			if o.Kind[op] != model.OpUse {
				return
			}
			want := cur[o.A[op]]
			def, ok := got[uint32(op)]
			require.True(t, ok, "iter %d: use v%d has no def", iter, op)
			acc := set{}
			flatten(def, map[uint32]bool{}, acc)
			require.Equal(t, sortedSet(want), sortedSet(acc), "iter %d: defs of use v%d", iter, op)
		})
	}
}

func sortedSet(s map[uint32]bool) []uint32 {
	out := make([]uint32, 0, len(s))
	for x := range s {
		out = append(out, x)
	}
	sort.Slice(out, func(i, j int) bool { return out[i] < out[j] })
	return out
}
