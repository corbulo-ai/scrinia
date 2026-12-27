package model

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestProvenanceValid(t *testing.T) {
	tests := []struct {
		name string
		p    Provenance
		want bool
	}{
		{"syntax exact", Prov(BasisSyntax, CompletenessExact), true},
		{"derived from a name heuristic", DerivedProv(BasisNameHeuristic, CompletenessOpen), true},
		{"zero value", Provenance{}, false},
		{"derived without weakest input", Provenance{Basis: BasisDerived, Compl: CompletenessExact}, false},
		{"derived whose weakest input is derived", DerivedProv(BasisDerived, CompletenessExact), false},
		{"weakest set on a non-derived fact", Provenance{Basis: BasisTyped, Weakest: BasisLLM, Compl: CompletenessExact}, false},
		{"undefined completeness", Provenance{Basis: BasisTyped, Compl: Completeness(9)}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, tt.p.Valid())
		})
	}
}

func TestWeaker(t *testing.T) {
	require.True(t, Weaker(Prov(BasisLLM, CompletenessExact), Prov(BasisTyped, CompletenessExact)))
	require.True(t, Weaker(DerivedProv(BasisNameHeuristic, CompletenessExact), Prov(BasisCatalogue, CompletenessExact)))
	require.False(t, Weaker(DerivedProv(BasisSyntax, CompletenessExact), Prov(BasisTyped, CompletenessExact)))
}
