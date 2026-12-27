package link

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A call row made through a reference op is no more complete than the reference: an Open reference makes an Exact
// row Open, with the reason the reference states (model validation refuses an Open callee reference that states
// none, in every body). An Exact reference leaves the target's row as it is (the control), and a row already Open
// keeps its own reason.
func TestThroughRef(t *testing.T) {
	t.Parallel()
	refExact := model.Prov(model.BasisTyped, model.CompletenessExact)
	refUnstated := model.Prov(model.BasisTyped, model.CompletenessOpen)
	refStated := model.Provenance{Basis: model.BasisTyped, Compl: model.CompletenessOpen, Why: model.ReasonMissingType}
	tests := []struct {
		name       string
		ref, prov  model.Provenance
		reason     model.Reason
		wantCompl  model.Completeness
		wantReason model.Reason
	}{
		{"exact reference, exact target", refExact, exact, model.ReasonInvalid, model.CompletenessExact, model.ReasonInvalid},
		{"open reference with its reason", refStated, exact, model.ReasonInvalid, model.CompletenessOpen, model.ReasonMissingType},
		{"open reference without a reason", refUnstated, exact, model.ReasonInvalid, model.CompletenessOpen, model.ReasonInvalid},
		{"open reference, target already open", refStated, open, model.ReasonMissingDependency, model.CompletenessOpen, model.ReasonMissingDependency},
		{"exact reference, open target", refExact, open, model.ReasonStubVersion, model.CompletenessOpen, model.ReasonStubVersion},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			prov, reason := throughRef(tt.ref, tt.prov, tt.reason)
			require.Equal(t, tt.wantCompl, prov.Compl)
			require.Equal(t, tt.wantReason, reason)
		})
	}
}
