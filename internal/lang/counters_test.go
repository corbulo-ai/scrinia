package lang

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

func TestCountersCountAddAndCoverage(t *testing.T) {
	typed := model.Prov(model.BasisTyped, model.CompletenessExact)
	b := &model.Body{}
	b.Ops.Kind = []model.OpKind{model.OpOpaqueStmt, model.OpOpaqueStmt, model.OpOpaqueStmt}
	b.Ops.Prov = []model.Provenance{typed, typed, model.Prov(model.BasisSyntax, model.CompletenessOpen)}
	b.Opaques.Reason = []model.Reason{model.ReasonBudget, model.ReasonBudget}

	c := NewCounters()
	c.CountBody(b)
	c.CountBody(&model.Body{})
	require.Equal(t, int64(2), c.Bodies)
	require.Equal(t, int64(3), c.Ops)
	require.Equal(t, int64(3), c.MaxOps)
	require.Equal(t, map[string]int64{model.BasisTyped.String(): 2, model.BasisSyntax.String(): 1}, c.ByBasis)
	require.Equal(t, map[string]int64{model.ReasonBudget.String(): 2}, c.Opaque)

	o := NewCounters()
	o.Ops, o.Bodies, o.MaxOps, o.Truncated = 10, 1, 10, 1
	o.Calls[TranslateFailures] = 1
	o.Rows[7] = 2
	c.Add(&o)
	require.Equal(t, int64(13), c.Ops)
	require.Equal(t, int64(10), c.MaxOps, "the largest callable, not a sum")
	require.Equal(t, map[uint16]int64{7: 2}, c.Rows)

	require.Equal(t, map[string]int64{"callable bodies": 3, "ops": 13, TranslateFailures: 1, "truncated bodies": 1,
		"not-modeled records: " + model.ReasonBudget.String(): 2}, c.Coverage())
	// Control: empty counters have every fixed row at zero and no not-modelled rows.
	e := NewCounters()
	require.Equal(t, map[string]int64{"callable bodies": 0, "ops": 0, TranslateFailures: 0, "truncated bodies": 0}, e.Coverage())
}
