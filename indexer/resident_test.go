package indexer

import (
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

// The process's resident memory is read in bytes: 64 MB written to are in it, and the peak is no less.
func TestResidentMemoryIsReadInBytes(t *testing.T) {
	const size = 64 << 20
	held := make([]byte, size)
	for i := 0; i < size; i += 4096 {
		held[i] = 1
	}
	now, peak := rss(), peakRSS()
	runtime.KeepAlive(held)
	require.Greater(t, now, int64(size))
	require.Less(t, now, int64(size)*1000, "bytes, not a multiple of them")
	require.GreaterOrEqual(t, peak, int64(size))
}
