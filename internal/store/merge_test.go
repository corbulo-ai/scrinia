package store

import (
	"sort"
	"testing"

	"github.com/stretchr/testify/require"
)

// The bounded merge of sorted runs equals a sort of all rows, ties in run order, whatever the run count.
func TestMergeEqualsSort(t *testing.T) {
	seed := uint64(1)
	next := func(n int) int { // a fixed linear congruential sequence: deterministic, no randomness
		seed = seed*6364136223846793005 + 1442695040888963407
		return int(seed>>33) % n
	}
	for _, runs := range []int{1, 2, 7, 200} {
		data := make([][]int, runs)
		var all [][2]int
		for i := range data {
			n := next(30)
			for k := 0; k < n; k++ {
				data[i] = append(data[i], next(50))
			}
			sort.Ints(data[i])
			for _, v := range data[i] {
				all = append(all, [2]int{v, i})
			}
		}
		sort.SliceStable(all, func(a, b int) bool { return all[a][0] < all[b][0] || all[a][0] == all[b][0] && all[a][1] < all[b][1] })
		lens := make([]int, runs)
		for i := range data {
			lens[i] = len(data[i])
		}
		var got [][2]int
		merge(lens, func(a, b cursor) bool { return data[a.run][a.row] < data[b.run][b.row] },
			func(c cursor) { got = append(got, [2]int{data[c.run][c.row], c.run}) })
		require.Equal(t, all, got, "%d runs", runs)
	}
}
