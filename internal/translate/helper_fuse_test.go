package translate

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Finish refuses a body of MaxOps ops or more for every language: the body is never returned partial, and the
// refusal is a fuse trip of MaxOpsPerCallable. A body below the limit finishes.
func TestFinishFuse(t *testing.T) {
	saved := MaxOps
	MaxOps = 3
	defer func() { MaxOps = saved }()
	body := func(n int) (*model.Body, error) {
		b := NewBody(9, 0)
		b.Start(b.Block())
		for range n {
			b.OpaqueStmt(OpaqueSpec{Row: Row{No: 1}, Kind: model.OpaqueRegion, Reason: model.ReasonUnsupportedConstruct,
				Open: model.LayerControl, Sym: model.NoSym}, model.Prov(model.BasisSyntax, model.CompletenessOpen))
		}
		b.Ops().NoReturn(model.Site{}, model.ProvOpen(model.BasisSyntax, model.ReasonUnsupportedConstruct))
		return b.Finish()
	}
	_, err := body(2)
	require.NoError(t, err, "below the limit")
	got, err := body(3)
	require.Nil(t, got)
	var fe *capacity.FuseError
	require.True(t, errors.As(err, &fe), "%v", err)
	require.Equal(t, capacity.MaxOpsPerCallable, fe.Limit)
	require.Equal(t, int64(3), fe.Max)
}
