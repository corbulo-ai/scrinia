package translate

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// An Absent body is one not-modelled record over the callable's whole span and a no-return exit, nothing else;
// its site counts from the callable's start.
func TestAbsentBody(t *testing.T) {
	exit := model.Prov(model.BasisTyped, model.CompletenessExact)
	b, err := AbsentBody(9, Row{No: 14}, 100, 160, exit)
	require.NoError(t, err)
	require.NoError(t, model.Validate(b))
	require.Equal(t, []model.OpKind{model.OpOpaqueStmt}, b.Ops.Kind, "no partial ops")
	require.Equal(t, []model.OpaqueKind{model.OpaqueTruncated}, b.Opaques.Kind)
	require.Equal(t, []model.Reason{model.ReasonBudget}, b.Opaques.Reason)
	require.Equal(t, []model.Layers{model.LayerControl | model.LayerValue | model.LayerCall}, b.Opaques.Open)
	require.Equal(t, []model.ConstructID{{Lang: 9, Row: 14}}, b.Opaques.Construct)
	require.Equal(t, []model.Site{{Start: 0, End: 60}}, b.Opaques.Site)
	require.Equal(t, []model.SymIx{model.NoSym}, b.Opaques.Sym)
	require.Equal(t, []model.Provenance{model.Prov(model.BasisSyntax, model.CompletenessOpen)}, b.Ops.Prov)
	require.Equal(t, []model.ExitKind{model.ExitNoReturn}, b.Blocks.Exit, "one block; it never returns")

	// Control: a body built through the same helper API with a return is not absent.
	c := NewBody(9, 100)
	c.Start(c.Block())
	c.Ops().Return(c.Site(150, 160), exit)
	cb, err := c.Finish()
	require.NoError(t, err)
	require.Empty(t, cb.Opaques.Kind)
	require.Contains(t, cb.Blocks.Exit, model.ExitReturn)
	require.NotContains(t, cb.Blocks.Exit, model.ExitNoReturn)
}
