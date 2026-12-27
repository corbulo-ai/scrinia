package golang

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// The language's version is its package's own code version (codeversion), the same on every call; what moves it is
// codeversion's to test.
func TestSourceVersionIsStable(t *testing.T) {
	a, err := sourceVersion()
	require.NoError(t, err)
	b, err := sourceVersion()
	require.NoError(t, err)
	require.Equal(t, a, b)
	require.NotEqual(t, [32]byte{}, a)
}
