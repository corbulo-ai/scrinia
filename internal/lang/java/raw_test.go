package java

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestCheckTypeOrder: a type row made of itself or of a later row (a cycle the reader would follow without end) is
// a document's failure; rows made of earlier rows pass.
func TestCheckTypeOrder(t *testing.T) {
	ok := &doc{Types: []*Type{{P: "int"}, {Arr: 1}, {Var: "T", Bound: 2}, {And: []int{1, 2}}}}
	require.NoError(t, ok.check())
	for _, ty := range []*Type{{Arr: 2}, {Var: "T", Bound: 3}, {Or: []int{1, 2}}} {
		d := &doc{Types: []*Type{{P: "int"}, ty, {P: "long"}}}
		require.ErrorContains(t, d.check(), "type row 2 is made of row")
	}
}
