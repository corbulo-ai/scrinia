package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMadeEndsReadNoSub checks the graph-building predicates the load joins read (madeEnds): they are read through
// the graph form of Holds, so no Sub and no Narrow at any depth. The written queries' placement of a Sub and a
// Narrow is the schema check's S5 (schema_test.go).
func TestMadeEndsReadNoSub(t *testing.T) {
	t.Parallel()
	for i := range madeEnds {
		require.Nil(t, madeEnds[i].Sub, "madeEnds: a Sub read at load")
		nested(t, "madeEnds", &madeEnds[i])
	}
}

// nested checks the predicates p reads through the graph form of Holds (its edge shapes' targets): no Sub, no Narrow.
func nested(t *testing.T, where string, p *NodePred) {
	t.Helper()
	for _, hs := range [][]HasEdge{p.Has, p.HasNot, p.DefHasNot, p.DefHas} {
		for i := range hs {
			require.Nil(t, hs[i].Edge.Narrow, "%s: a Narrow in an edge shape (HoldsEdge does not read it)", where)
			require.Nil(t, hs[i].To.Sub, "%s: a Sub in an edge shape's target", where)
			nested(t, where, &hs[i].To)
		}
	}
}
