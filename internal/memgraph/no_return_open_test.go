package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestNoReturnOpen: a call whose cut row is of an unknown status holds the row's reason, a call known to never
// return holds none, and every call of a callable whose facts are absent holds why they are: no cut row is held
// there, which says nothing of whether the call returns.
func TestNoReturnOpen(t *testing.T) {
	t.Parallel()
	read := func(gr *Graph, n uint32) []model.Reason {
		var out []model.Reason
		heldAttrs["noReturnOpen"].Each(gr, n, func(v uint32) { out = append(out, model.Reason(v)) })
		return out
	}
	gr := rowsGraph(2)
	gr.Flags = make([]Flag, len(gr.Kinds))
	d := gr.fns[0].d
	d.Cuts.Kind[0] = model.LeaveInvalid
	d.Cuts.Reason = []model.Reason{model.ReasonBuildModeDependent, model.ReasonInvalid}
	require.Equal(t, []model.Reason{model.ReasonBuildModeDependent}, read(gr, 1), "the unknown cut's reason")
	require.Empty(t, read(gr, 2), "a call that ends the process is known")
	require.Empty(t, read(gr, 3), "a block is no call")

	absent := rowsGraph(2)
	absent.Flags = make([]Flag, len(absent.Kinds))
	f := absent.fns[0]
	f.absent = true
	f.d.Head.Status, f.d.Head.Reason = model.DeriveAbsent, model.ReasonBudget
	f.b.Ops.Kind[1] = model.OpFieldRead
	absent.Flags[1], absent.Flags[2] = FlagAbsent, FlagAbsent
	require.Equal(t, []model.Reason{model.ReasonBudget}, read(absent, 1), "a call of a callable whose facts are absent")
	require.Empty(t, read(absent, 2), "a field read there is no call")
}
