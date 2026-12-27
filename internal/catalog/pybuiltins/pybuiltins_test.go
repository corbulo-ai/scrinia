package pybuiltins

import (
	"testing"

	"github.com/stretchr/testify/require"

	c "github.com/corbulo-ai/scrinia/internal/catalog"
)

// TestPopMayBeNone: list.pop returns an element and dict.pop the value or its default, any of which may be None
// ([None].pop(), {}.pop(k, None)): the result is never stated non-None.
func TestPopMayBeNone(t *testing.T) {
	for _, recv := range []string{"list", "dict"} {
		found := false
		for _, e := range Package.Entries {
			if e.Callee == c.M(pkg, recv, "pop") {
				found = true
				require.Equal(t, c.NilMaybe, e.Summary.Results[0].Nil, recv)
			}
		}
		require.True(t, found, recv)
	}
}
