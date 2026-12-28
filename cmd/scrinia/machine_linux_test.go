package main

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestContainerMemory: what a container may still take is its limit less what it uses; "max" and a machine without control groups are
// no limit.
func TestContainerMemory(t *testing.T) {
	dir := t.TempDir()
	_, limited, err := containerMemory(dir)
	require.NoError(t, err)
	require.False(t, limited)
	write(t, dir, map[string]string{"memory.max": "1000\n", "memory.current": "400\n"})
	left, limited, err := containerMemory(dir)
	require.NoError(t, err)
	require.True(t, limited)
	require.EqualValues(t, 600, left)
	write(t, dir, map[string]string{"memory.max": "max\n"})
	_, limited, err = containerMemory(dir)
	require.NoError(t, err)
	require.False(t, limited)
}
