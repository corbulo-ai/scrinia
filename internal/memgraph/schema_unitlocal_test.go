package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestSameBody: an edge of a UnitLocal family stays in one callable's body: two nodes one callable owns, the callable
// and a node it owns, a callable and a file pass; nodes of two callables, and a node no callable owns (a global), do
// not.
func TestSameBody(t *testing.T) {
	t.Parallel()
	// 0, 1 callables; 2, 3 values of 0; 4 a value of 1; 5 a global; 6 a file
	gr := &Graph{Kinds: []Kind{KindCallable, KindCallable, KindValue, KindValue, KindValue, KindDecl, KindFile},
		Owner: []uint32{model.NoIndex, model.NoIndex, 0, 0, 1, model.NoIndex, model.NoIndex}}
	require.True(t, gr.sameBody(2, 3))
	require.True(t, gr.sameBody(0, 2))
	require.True(t, gr.sameBody(0, 6))
	require.False(t, gr.sameBody(2, 4), "values of two callables")
	require.False(t, gr.sameBody(1, 2), "a callable and another's value")
	require.False(t, gr.sameBody(2, 5), "a global no callable owns")
}
