package indexer

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Evicting a project's cache removes its least recently used entries first, down to the bound, and only that
// project's: another project's cache beside it is untouched.
func TestEvictProjectCache(t *testing.T) {
	root := t.TempDir()
	write := func(project, name string, size int, used time.Time) string {
		p := filepath.Join(root, project, "Parse", name[:2], name)
		require.NoError(t, os.MkdirAll(filepath.Dir(p), 0o755))
		require.NoError(t, os.WriteFile(p, make([]byte, size), 0o644))
		require.NoError(t, os.Chtimes(p, used, used))
		return p
	}
	base := time.Date(2026, 12, 4, 0, 0, 0, 0, time.UTC)
	oldest := write("p", "aa-old", 100, base)
	middle := write("p", "bb-mid", 100, base.Add(time.Hour))
	newest := write("p", "cc-new", 100, base.Add(2*time.Hour))
	other := write("q", "aa-other", 100, base)

	ev, err := EvictProjectCache(root, "p", 150)
	require.NoError(t, err)
	require.Equal(t, CacheEviction{BytesBefore: 300, BytesAfter: 100, Evicted: 2}, ev)
	require.NoFileExists(t, oldest)
	require.NoFileExists(t, middle)
	require.FileExists(t, newest)
	require.FileExists(t, other, "another project's cache")

	ev, err = EvictProjectCache(root, "p", 0)
	require.NoError(t, err)
	require.Equal(t, CacheEviction{BytesBefore: 100, BytesAfter: 0, Evicted: 1}, ev)

	ev, err = EvictProjectCache(root, "absent", 0)
	require.NoError(t, err)
	require.Equal(t, CacheEviction{}, ev, "a project with no cache evicts nothing")

	_, err = EvictProjectCache(root, "../q", 0)
	require.Error(t, err)
}
