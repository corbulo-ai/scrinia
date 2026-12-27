package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
)

// TestAddRows_isTheBuildOfEveryRow: on 30 generated row sets, the CSR of a prefix with the rest added (addRows) is
// the CSR of every row built at once, in both directions: a family's earlier rows first, families in order.
func TestAddRows_isTheBuildOfEveryRow(t *testing.T) {
	t.Parallel()
	for seed := range uint64(30) {
		next := func() uint64 { // splitmix64: case seed always draws the same rows
			seed += 0x9e3779b97f4a7c15
			z := seed
			z = (z ^ z>>30) * 0xbf58476d1ce4e5b9
			z = (z ^ z>>27) * 0x94d049bb133111eb
			return z ^ z>>31
		}
		n := 1 + int(next()%20)
		rows := make([]row, int(next()%200))
		for i := range rows {
			rows[i] = row{from: uint32(next() % uint64(n)), to: uint32(next() % uint64(n)), fam: graphaccess.Family(next() % 6),
				slot: uint32(i), aux: uint32(next() % 4)}
		}
		cut := 0
		if len(rows) > 0 {
			cut = int(next() % uint64(len(rows)+1))
		}
		for _, reverse := range []bool{false, true} {
			first := build(rows[:cut], famOrder(rows[:cut]), n, reverse)
			require.Equal(t, build(rows, famOrder(rows), n, reverse), addRows(&first, rows[cut:], reverse), "seed %d reverse %v", seed, reverse)
		}
	}
}
