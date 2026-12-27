package golang

import (
	"go/types"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A callee reference whose type could not be established is Open and says why (MissingType): model validation
// refuses an Open callee reference without a reason, and link opens a call or creation row through it for that
// reason. A reference with a signature is exact (the control).
func TestRefProv(t *testing.T) {
	t.Parallel()
	sig := types.NewSignatureType(nil, nil, nil, nil, nil, false)
	tests := []struct {
		name string
		typ  types.Type
		want model.Provenance
	}{
		{"no type", nil, model.ProvOpen(model.BasisTyped, model.ReasonMissingType)},
		{"invalid type", types.Typ[types.Invalid], model.ProvOpen(model.BasisTyped, model.ReasonMissingType)},
		{"signature", sig, typedExact},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			require.Equal(t, tt.want, refProv(tt.typ))
		})
	}
}
