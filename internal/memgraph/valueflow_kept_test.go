package memgraph_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
)

// TestValueFlow_keptProperties: an arrow written into a property of no declaration of an object its function makes
// and keeps (fromLiteral in TypeScript and JavaScript) is called by that function's reads alone: it does not escape.
// Written into an object held beyond the function — a parameter's (register), one stored where others read it (lit,
// an exported constant's object), one handed to another function whose read of the property is Open (handed's y) — which
// reads read it is no fact the index holds: it escapes (NoPointsTo), never left closed with no caller stated.
func TestValueFlow_keptProperties(t *testing.T) {
	t.Parallel()
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "value-flow", "keptProperties.txtar"))
	got, err := memgraph.ValueFlowEscapeReasons(context.Background(), h.Graph)
	require.NoError(t, err)
	for _, name := range []string{"register.func1", "lit.onDone", "y.onDone"} {
		require.Contains(t, got, name+" NoPointsTo")
	}
	for _, e := range got {
		require.NotContains(t, e, "x.onDone", "kept by fromLiteral and fromLiteralUntyped: called by their own reads alone")
	}
}
