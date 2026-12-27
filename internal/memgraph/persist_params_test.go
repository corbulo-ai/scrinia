package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestStatementParametersOnce: a call two rules describe (a held library's own beside the ported one) has an effect
// row per rule for each parameter; each argument is still one parameter, so $2 is the second argument.
func TestStatementParametersOnce(t *testing.T) {
	t.Parallel()
	b := &model.Body{}
	b.Ops.Kind = []model.OpKind{model.OpCall}
	b.Ops.Flags = []model.OpFlags{0}
	b.Ops.Extra = []model.Span{{}}
	x := &model.AcrossFacts{}
	for _, slot := range []uint32{4, 6, 7, 8, 6, 7, 8} {
		role := model.EffectQueryParam
		if slot == 4 {
			role = model.EffectQuery
		}
		x.Effects.Call = append(x.Effects.Call, 0)
		x.Effects.Label = append(x.Effects.Label, model.LabelStore)
		x.Effects.Role = append(x.Effects.Role, role)
		x.Effects.Operand = append(x.Effects.Operand, slot)
		x.Effects.Field = append(x.Effects.Field, model.NoStr)
	}
	calls, _ := effectStoreCalls(&fnInfo{b: b, x: x})
	require.Len(t, calls, 1)
	var slots []uint32
	for _, p := range calls[0].params {
		slots = append(slots, p.slot)
	}
	require.Equal(t, []uint32{6, 7, 8}, slots)
}
