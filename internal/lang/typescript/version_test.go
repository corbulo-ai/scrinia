package typescript

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestSourceVersionIsStable: the version is non-zero, the same on every load, and changes with a grammar's
// fingerprint (TR4).
func TestSourceVersionIsStable(t *testing.T) {
	a, err := New()
	require.NoError(t, err)
	b, err := New()
	require.NoError(t, err)
	require.NotEqual(t, [32]byte{}, a.Version())
	require.Equal(t, a.Version(), b.Version())
	g := *a.grammars
	g.ts, g.js = a.grammars.js, a.grammars.ts
	swapped, err := sourceVersion(&g)
	require.NoError(t, err)
	require.NotEqual(t, a.Version(), swapped)
}
