package typescript

import (
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/internal/langtest"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestPrivateBrandCheck: #target in this (ECMA-262 PrivateInExpression: whether the object has the private member)
// is an in-test of the key "#target", the name the index gives the private member, on this. It failed translation
// (expression private_property_identifier has no row: undici's webidl iterator, bundled in act's test actions).
func TestPrivateBrandCheck(t *testing.T) {
	l, err := New()
	require.NoError(t, err)
	tr := langtest.Translate(t, l, map[string]string{
		"tsconfig.json": `{"compilerOptions": {"module": "esnext", "allowJs": true}}`,
		"a.js": `export class It {
  #target = 1;
  static is(o) { return #target in o; }
}
`}, decodeCounts)
	require.Empty(t, tr.Errs)
	var keys []string
	for name, b := range tr.Bodies {
		if !strings.HasSuffix(name, "It.is") {
			continue
		}
		for i, k := range b.Ops.Kind {
			if k == model.OpOperator && model.OperatorKind(b.Ops.Sub[i]) == model.OperatorIn {
				key := b.Ops.A[i]
				require.Equal(t, model.OpLiteral, b.Ops.Kind[key])
				keys = append(keys, b.Strings.At(b.Lits.Text[b.Ops.A[key]]))
			}
		}
	}
	require.Equal(t, []string{"#target"}, keys)
}
