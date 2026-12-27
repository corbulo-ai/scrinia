package run

import (
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestCacheFileAt_aFileGoneIsSkipped: a cache file removed after its directory was read (another run sharing the
// cache renamed its write into place, or evicted it) is not measured and is no error; eviction measuring the cache
// failed the whole run on it (lstat .tmp-N: no such file or directory, 6 of 60 concurrent corpus runs).
func TestCacheFileAt_aFileGoneIsSkipped(t *testing.T) {
	dir := t.TempDir()
	keep, gone := filepath.Join(dir, "keep"), filepath.Join(dir, ".tmp-1")
	require.NoError(t, os.WriteFile(keep, []byte("abc"), 0o600))
	require.NoError(t, os.WriteFile(gone, []byte("x"), 0o600))
	entries, err := os.ReadDir(dir)
	require.NoError(t, err)
	require.NoError(t, os.Remove(gone))
	var got []cacheFile
	for _, d := range entries {
		f, ok, err := cacheFileAt(filepath.Join(dir, d.Name()), d)
		require.NoError(t, err, d.Name())
		if ok {
			got = append(got, f)
		}
	}
	require.Len(t, got, 1)
	require.Equal(t, keep, got[0].path)
	require.Equal(t, int64(3), got[0].size)

	sub := filepath.Join(dir, "sub")
	require.NoError(t, os.Mkdir(sub, 0o700))
	info, err := os.Stat(sub)
	require.NoError(t, err)
	_, ok, err := cacheFileAt(sub, fs.FileInfoToDirEntry(info))
	require.NoError(t, err)
	require.False(t, ok, "a directory is no cache file")
}
