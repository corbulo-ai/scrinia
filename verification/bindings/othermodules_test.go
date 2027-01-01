package bindings

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestNoOtherCalls: a few functions are named, and of many how many they are.
func TestNoOtherCalls(t *testing.T) {
	require.Equal(t, "no other module calls m.A, m.B, m.C", NoOtherCalls([]string{"m.A", "m.B", "m.C"}))
	require.Equal(t, "no other module calls m.A, m.B, m.C and 2 more exported functions that lead here", NoOtherCalls([]string{"m.A", "m.B", "m.C", "m.D", "m.E"}))
	require.Equal(t, []string{"no other module brings a type of its own for m.I, m.J, m.K and 1 more interface that is called through here", "no other module calls m.A"},
		noOther([]taking{{"m.I", false}, {"m.J", false}, {"m.K", false}, {"m.L", false}, {"m.A", true}}))
}
