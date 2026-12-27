package link

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A callable is Outside exactly when its declaration is DeclOutside, closures included: a function literal bound to
// an exported name (`export const f = () => …`) is callable from outside the repository, so its caller set is Open
// (OutsideCode, calls_unit.go), never the Exact set of the calls this repository makes. A literal that is not
// outside is not (the control); Go marks no closure DeclOutside, so Go's flags do not change.
func TestCallableFlags_outside(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name string
		kind model.CallableKind
		decl model.DeclFlags
		want uint8
	}{
		{"exported function literal", model.CallableClosure, model.DeclExported | model.DeclOutside | model.DeclHasBody, model.CallableOutside},
		{"function literal not outside", model.CallableClosure, model.DeclHasBody, 0},
		{"exported function", model.CallableFunction, model.DeclExported | model.DeclOutside | model.DeclHasBody, model.CallableOutside},
		{"exported in a package outside code cannot import", model.CallableFunction, model.DeclExported | model.DeclHasBody, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.want, callableFlags(false, model.RoleNone, tt.kind, tt.decl))
		})
	}
}
