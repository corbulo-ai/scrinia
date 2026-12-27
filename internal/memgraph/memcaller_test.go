package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestCallerEntry_kindsWithNoRule: spec 8 §2.1a's rule per member kind on fed rows, for the kinds no entry rule
// decides — ObjFunction, ObjBound, a kind added later — Open (NotBuilt) for a read's own cell and for a caller's,
// never skipped (lane rule 1); a read object is Open for a caller's cell (it names the cell by no variable stating what
// it held when read), and so is a captured one whose op is no capture (captureMakers). Made objects, parameters, results and package
// variables are checked on fixtures (TestLineageAnswers, the memory-entry and memory-global fixtures).
func TestCallerEntry_kindsWithNoRule(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		kind model.ObjectKind
		role cellRole
	}{
		{"function value, own", model.ObjFunction, cellOwn},
		{"method value, own", model.ObjBound, cellOwn},
		{"unknown kind, own", model.ObjectKind(250), cellOwn},
		{"function value, caller", model.ObjFunction, cellCaller},
		{"unknown kind, caller", model.ObjectKind(250), cellCaller},
		{"read object, caller", model.ObjRead, cellCaller},
		{"captured variable, caller", model.ObjCapture, cellCaller},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			b, x := heldFacts(tt.kind, model.OpLiteral)
			x.Objects.Op = []model.OpIx{0}
			x.Objects.Flags = []model.ObjectFlags{model.ObjPrivate}
			r := &run{gr: &Graph{Kinds: []Kind{KindValue}}}
			r.callerTables()
			d := r.callerEntry(&fnInfo{b: b, x: x}, cellKey{role: tt.role})
			require.Equal(t, model.ReasonNotBuilt, d.reason)
			require.False(t, d.params)
			require.False(t, d.made)
		})
	}
}
