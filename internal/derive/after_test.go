package derive

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// walkAfter is the plain answer: the blocks reachable from v's successors.
func walkAfter(succ [][]int, v int) []bool {
	seen := make([]bool, len(succ))
	stack := append([]int(nil), succ[v]...)
	for len(stack) > 0 {
		x := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		if !seen[x] {
			seen[x] = true
			stack = append(stack, succ[x]...)
		}
	}
	return seen
}

// reachedFromEntry is the rpo-number shape newAfterIndex takes: ≥ 0 for a block block 0 reaches.
func reachedFromEntry(succ [][]int) []int {
	seen := walkAfter(succ, 0)
	out := make([]int, len(succ))
	for v := range out {
		out[v] = -1
		if seen[v] || v == 0 {
			out[v] = 0
		}
	}
	return out
}

func TestAfterIndex_reachesAny(t *testing.T) {
	tests := []struct {
		name   string
		succ   [][]int
		v      int
		blocks []int
		want   bool
	}{
		{name: "a later block of a chain", succ: [][]int{{1}, {2}, {}}, v: 0, blocks: []int{2}, want: true},
		{name: "an earlier block of a chain", succ: [][]int{{1}, {2}, {}}, v: 2, blocks: []int{0}, want: false},
		{name: "the block itself, no cycle", succ: [][]int{{1}, {}}, v: 1, blocks: []int{1}, want: false},
		{name: "the block itself, its own successor", succ: [][]int{{1}, {1, 2}, {}}, v: 1, blocks: []int{1}, want: true},
		{name: "an earlier block of the same loop", succ: [][]int{{1}, {2}, {1, 3}, {}}, v: 2, blocks: []int{1}, want: true},
		{name: "the other arm of a diamond", succ: [][]int{{1, 2}, {3}, {3}, {}}, v: 1, blocks: []int{2}, want: false},
		{name: "the join of a diamond", succ: [][]int{{1, 2}, {3}, {3}, {}}, v: 1, blocks: []int{2, 3}, want: true},
		{name: "an unreachable block", succ: [][]int{{1}, {}, {1}}, v: 0, blocks: []int{2}, want: false},
		{name: "no blocks", succ: [][]int{{1}, {}}, v: 0, blocks: nil, want: false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			x := newAfterIndex(tt.succ, reachedFromEntry(tt.succ), &work{})
			require.Equal(t, tt.want, x.reachesAny(tt.v, tt.blocks))
		})
	}
}

// TestAfterIndex_matchesWalk: on every graph of four blocks with at most two successors each, every question one
// index answers in turn (each reachable block against each set of blocks) is the plain walk's answer.
func TestAfterIndex_matchesWalk(t *testing.T) {
	const n = 4
	var outs [][]int // every successor list of at most two distinct blocks
	outs = append(outs, nil)
	for a := 0; a < n; a++ {
		outs = append(outs, []int{a})
		for b := a + 1; b < n; b++ {
			outs = append(outs, []int{a, b})
		}
	}
	succ := make([][]int, n)
	var each func(v int)
	each = func(v int) {
		if v < n {
			for _, o := range outs {
				succ[v] = o
				each(v + 1)
			}
			return
		}
		rpo := reachedFromEntry(succ)
		x := newAfterIndex(succ, rpo, &work{})
		for q := 0; q < n; q++ {
			if rpo[q] < 0 {
				continue
			}
			after := walkAfter(succ, q)
			for set := 0; set < 1<<n; set++ {
				var blocks []int
				want := false
				for d := 0; d < n; d++ {
					if set&(1<<d) != 0 {
						blocks = append(blocks, d)
						want = want || after[d]
					}
				}
				if got := x.reachesAny(q, blocks); got != want {
					require.Equal(t, want, got, "graph %v, v %d, blocks %v", succ, q, blocks)
				}
			}
		}
	}
	each(0)
}
