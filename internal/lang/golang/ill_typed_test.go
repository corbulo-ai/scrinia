package golang

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Translation runs on packages with type errors (a PR head, a work-in-progress file). An expression only the type
// checker rejects is an opaque record with a type-check reason at its place; the rest of the body is translated,
// and the unit never fails on it.
func TestIllTypedExpressionsAreOpaque(t *testing.T) {
	cases := []struct {
		name string
		src  string
		op   model.OpKind
	}{
		{"keyless map element", "package p\n\nfunc f(x int) int {\n\tm := map[string]int{x}\n\t_ = m\n\treturn x + 1\n}\n", model.OpOpaqueStmt},
		{"len with no operand", "package p\n\nfunc f(x int) int {\n\t_ = len()\n\treturn x + 1\n}\n", model.OpOpaqueCall},
		{"min with no operand", "package p\n\nfunc f(x int) int {\n\t_ = min()\n\treturn x + 1\n}\n", model.OpOpaqueCall},
		{"append with no operand", "package p\n\nfunc f(x int) int {\n\t_ = append()\n\treturn x + 1\n}\n", model.OpOpaqueCall},
		{"new with no operand", "package p\n\nfunc f(x int) int {\n\t_ = new()\n\treturn x + 1\n}\n", model.OpOpaqueCall},
		{"copy with one operand", "package p\n\nfunc f(x int, s []int) int {\n\tcopy(s)\n\treturn x + 1\n}\n", model.OpOpaqueCall},
		{"conversion with two operands", "package p\n\nfunc f(x int) int {\n\t_ = int64(x, x)\n\treturn x + 1\n}\n", model.OpOpaqueCall},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			b := translateOne(t, tc.src)
			require.Equal(t, 1, countOps(b, tc.op))
			require.NotEmpty(t, b.Opaques.Reason)
			for _, r := range b.Opaques.Reason {
				require.Equal(t, model.ReasonTypeCheckError, r)
			}
			require.Equal(t, 1, countOps(b, model.OpOperator), "the statements after the ill-typed one are translated (x + 1)")
			require.Equal(t, 1, countExits(b, model.ExitReturn))
		})
	}
}
