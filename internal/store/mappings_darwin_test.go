package store

import (
	"os"
	"path/filepath"
	"syscall"
	"testing"

	"github.com/stretchr/testify/require"
)

// A process on macOS holds more mappings than the 152,596 blobs of the call layer that passed Linux's limit: mapBudget
// sets none there. Each mapping is of the same page, so that no two are joined into one.
func TestMappingsHaveNoLimit(t *testing.T) {
	page := syscall.Getpagesize()
	name := filepath.Join(t.TempDir(), "page")
	require.NoError(t, os.WriteFile(name, make([]byte, page), 0o600))
	f, err := os.Open(name)
	require.NoError(t, err)
	var held [][]byte
	for len(held) < 160_000 {
		data, err := syscall.Mmap(int(f.Fd()), 0, page, syscall.PROT_READ, syscall.MAP_SHARED)
		require.NoError(t, err, "mapping %d", len(held))
		held = append(held, data)
	}
	for _, data := range held {
		require.NoError(t, syscall.Munmap(data))
	}
	require.NoError(t, f.Close())
}
