package local

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestContainerMemory: what a container may still take is its limit less what it uses; "max" and a machine without control groups are
// no limit.
func TestContainerMemory(t *testing.T) {
	dir := t.TempDir()
	write := func(name, text string) {
		require.NoError(t, os.WriteFile(filepath.Join(dir, name), []byte(text), 0o644))
	}
	_, limited, err := containerMemory(dir)
	require.NoError(t, err)
	require.False(t, limited)
	write("memory.max", "1000\n")
	write("memory.current", "400\n")
	left, limited, err := containerMemory(dir)
	require.NoError(t, err)
	require.True(t, limited)
	require.EqualValues(t, 600, left)
	write("memory.max", "max\n")
	_, limited, err = containerMemory(dir)
	require.NoError(t, err)
	require.False(t, limited)
}
