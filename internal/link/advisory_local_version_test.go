package link

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

// A version naming a path is the repository's own package (npm workspace:, file:): never held, never an error.
func TestIsHeld_LocalVersionIsNeverHeld(t *testing.T) {
	for _, version := range []string{"workspace:packages/utilities", "file:../lib"} {
		t.Run(version, func(t *testing.T) {
			ok, err := isHeld(t.TempDir(), "eco", "utilities", version)
			require.NoError(t, err)
			assert.False(t, ok)
		})
	}
}

// So is one that is an address, as a lock file may write it where a version stands: it names no directory, and nothing is held of it.
func TestIsHeld_addressIsNeverHeld(t *testing.T) {
	ok, err := isHeld(t.TempDir(), "eco", "odd", "https://codeload.example.com/someone/odd/tar.gz/0123456789abcdef")
	require.NoError(t, err)
	assert.False(t, ok)
}
