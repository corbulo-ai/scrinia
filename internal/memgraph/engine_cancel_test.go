package memgraph

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// A recording run (a cohort's or a nearest answer's) that is cancelled before its walk ends returns the context's
// error: the run has no result to attach its facts to, so it never dereferences one.
func TestRunRecorded_cancelledReturnsItsError(t *testing.T) {
	t.Parallel()
	gr := narrowedGraph(nil)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	var res *Result
	var err error
	require.NotPanics(t, func() {
		res, err = gr.runRecorded(ctx, &Desc{Name: "q"}, []uint32{0}, ProductionCode, nil)
	})
	require.ErrorIs(t, err, context.Canceled)
	require.Nil(t, res)
}
