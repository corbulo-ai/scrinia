package across

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestVersionComputedOnce: a function group's key reads the version (groupInputs), so after the first call reading it
// costs nothing: no allocation, never the package's sources stripped again per group.
func TestVersionComputedOnce(t *testing.T) {
	first, err := Version()
	require.NoError(t, err)
	allocs := testing.AllocsPerRun(10, func() {
		v, err := Version()
		if err != nil || v != first {
			t.Fatalf("version moved: %x %v", v, err)
		}
	})
	require.Zero(t, allocs, "reading the version again allocates: it is computed again")
}
