package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMakersOf_computedOncePerType: every dispatch row of a candidate of a type asks its makers; they are
// computed once per type and the answer is the same each time.
func TestMakersOf_computedOncePerType(t *testing.T) {
	t.Parallel()
	a := &rta{makers: map[uint32][]uint32{1: {10}, 2: {20}}, heldBy: map[uint32][]uint32{1: {2}}, boxedBy: map[uint32][]typeStep{},
		containedBy: map[uint32][]typeStep{}, madeBy: map[uint32][]uint32{}}
	first := a.makersOf(1)
	require.ElementsMatch(t, []uint32{10, 20}, first)
	for range 5 {
		require.Equal(t, first, a.makersOf(1))
	}
	require.Equal(t, int64(1), a.computed)
}
