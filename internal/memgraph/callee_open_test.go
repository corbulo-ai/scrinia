package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// An index defect fails alone: a callable whose stored count of open-callee calls
// exceeds what its held rows name is a break at it, InternalFailure, naming the counts, never an error that ends the
// answer. Node 0 is a callable whose call layer stores 2 open calls but whose body is not held; node 1 stores none (the
// control); node 2 is an external node.
func TestCalleeOpenBreaks_indexDefectIsABreak(t *testing.T) {
	t.Parallel()
	gr := &Graph{cl: &model.CallLayer{Nodes: model.CallLayerNodes{
		Unit:       []uint32{0, 0, model.NoIndex},
		CalleeOpen: []uint32{2, 0, 0},
	}}, fns: []*fnInfo{nil, nil, nil}}

	got := gr.calleeOpenBreaks(0)
	require.Len(t, got, 1)
	require.Equal(t, uint32(0), got[0].At)
	require.Equal(t, "absent", got[0].Kind)
	require.Equal(t, model.ReasonInternalFailure, got[0].Reason)
	require.Contains(t, got[0].Detail, "an index defect: the call layer stores 2 calls with an open callee set")

	require.Empty(t, gr.calleeOpenBreaks(1), "no open call stored, none held: consistent")
	require.Empty(t, gr.calleeOpenBreaks(2), "an external node has no calls of its own")
}
