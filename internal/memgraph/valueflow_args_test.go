package memgraph_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestValueFlow_candidateArgumentRows: run's call h(...fs, a, c) (testdata/value-flow/candidateArguments.txtar,
// m.js:8) binds each of h's parameters from both a and c (candidates after a spread). The argument row of that site
// for each parameter is closed on both functions, whichever binding the run met first
// (TestValueFlow_recordIndependentOfOrder's rows-reversed runs it the other way round); before, it held the first
// binding's alone.
func TestValueFlow_candidateArgumentRows(t *testing.T) {
	t.Parallel()
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "value-flow", "candidateArguments.txtar"))
	ctx := context.Background()
	for _, rev := range []bool{false, true} {
		r, err := memgraph.ValueFlowRecordOrdered(ctx, h.Graph, nil, nil, rev)
		require.NoError(t, err)
		var rows int
		for i := range r.ArgFn {
			if r.ArgPos[i] == 0 || r.ArgPos[i] == 1 {
				rows++
				require.Equal(t, model.ReasonInvalid, r.ArgWhy[i], "reversed %v: h's parameter %d at run's call is closed", rev, r.ArgPos[i])
				require.NotEqual(t, model.NoIndex, r.ArgSet[i], "reversed %v: parameter %d holds functions", rev, r.ArgPos[i])
				require.Equal(t, uint32(2), r.Sets[r.ArgSet[i]].N, "reversed %v: parameter %d is a or c", rev, r.ArgPos[i])
			}
		}
		require.Equal(t, 2, rows, "reversed %v: one row per parameter of h at run's call: %v", rev, r.ArgPos)
	}
}
