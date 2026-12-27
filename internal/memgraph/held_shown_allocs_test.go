package memgraph_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// TestPlace_allocatesPerNodeNotPerAttribute: placing a node shows its held attributes with one visitor for the node,
// not a closure for each attribute its kind carries and each enum it holds. Placing Sentry's 812,000 field writes and
// their operands (the self-literal detectors' finds) spent 38 s of 75 s showing the attributes, most of it allocating
// those closures. A find of every value of a small program allocated 194 times per node placed; it allocates 37 (the
// question's own reading, the node's texts and its attributes' list).
func TestPlace_allocatesPerNodeNotPerAttribute(t *testing.T) {
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "held", "keyed-starts.txtar"))
	require.Empty(t, h.Failed)
	find := []byte(`{"name": "every-value", "ask": "find", "start": {"kinds": ["value"]}}`)
	s, err := h.Reader.Run(context.Background(), query.Written{Text: find})
	require.NoError(t, err)
	nodes := len(s.Nodes)
	require.Greater(t, nodes, 20)
	allocs := testing.AllocsPerRun(5, func() {
		_, err := h.Reader.Run(context.Background(), query.Written{Text: find})
		require.NoError(t, err)
	})
	t.Logf("%.0f allocations placing %d nodes", allocs, nodes)
	require.Less(t, allocs/float64(nodes), 60.0, "allocations per node placed")
}
