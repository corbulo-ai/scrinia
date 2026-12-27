package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestSubtypesInvalidIsClosed: on Implementers and HierarchyPostings a stored ReasonInvalid means the subtype set
// is CLOSED — it reads as the Closed value, never as an open set (the reason-less open break of 2.5a) and never as
// the absence of a value; every open reason keeps its own name, and Closed is no Reason's name or value.
func TestSubtypesInvalidIsClosed(t *testing.T) {
	t.Parallel()
	a := heldAttrs["subtypes"]
	require.NotNil(t, a)
	vocab := a.Vocab()
	require.Equal(t, setClosed, subtypeValue(model.ReasonInvalid))
	require.Equal(t, vocab["Closed"], subtypeValue(model.ReasonInvalid))
	require.True(t, a.Valid(subtypeValue(model.ReasonInvalid)))
	require.NotContains(t, vocab, model.ReasonInvalid.String())
	for _, r := range model.ReasonValues() {
		require.NotEqual(t, "Closed", r.String())
		require.NotEqual(t, setClosed, uint32(r))
		require.Equal(t, uint32(r), subtypeValue(r))
		require.Equal(t, vocab[r.String()], subtypeValue(r))
		require.True(t, a.Valid(subtypeValue(r)))
	}
	require.False(t, a.Valid(uint32(model.ReasonInvalid)), "a raw Invalid stored as the value is a load error")
	require.Len(t, vocab, len(model.ReasonValues())+1)
}
