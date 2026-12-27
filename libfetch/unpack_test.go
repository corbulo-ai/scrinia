package libfetch

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// untarOf writes the tarball of es and unpacks it as an npm package into a fresh directory, returning the directory,
// the bytes the unpack counts and its error.
func untarOf(t *testing.T, sp space, es ...entry) (string, int64, error) {
	t.Helper()
	archive := filepath.Join(t.TempDir(), "archive")
	require.NoError(t, os.WriteFile(archive, tgzOf(t, es...), 0o644))
	dir := filepath.Join(t.TempDir(), "src")
	n, err := unpack(item{eco: ecoNPM, module: "https-proxy-agent", version: "7.0.6"}, archive, dir, sp)
	return dir, n, err
}

// Reduced from https-proxy-agent 7.0.6's tarball as the registry serves it: dist/index.js is stated twice, once as
// package/./dist/index.js and once as package/dist/index.js (pac-proxy-agent 7.2.0, proxy-agent 6.5.0 and seven more
// of node-saml's locked packages have the same shape). npm unpacks it (node-tar: a file entry replaces the file an
// earlier entry wrote at its path, unless keep is set, which npm does not set): the later entry is the file. The
// bytes counted are those of the files left, the replaced copy's freed.
func TestUnpackDuplicateEntry(t *testing.T) {
	t.Parallel()
	dir, n, err := untarOf(t, space{},
		entry{name: "package/LICENSE", body: "MIT\n"},
		entry{name: "package/./dist/index.js", body: "first copy\n"},
		entry{name: "package/dist/index.js", body: "second\n"},
		entry{name: "package/package.json", body: `{"name":"https-proxy-agent","version":"7.0.6"}`})
	require.NoError(t, err)
	require.Equal(t, "second\n", read(t, filepath.Join(dir, "dist/index.js")))
	require.Equal(t, "MIT\n", read(t, filepath.Join(dir, "LICENSE")))
	require.Equal(t, int64(len("MIT\n")+len("second\n")+len(`{"name":"https-proxy-agent","version":"7.0.6"}`)), n)

	// a bound counts the files left: the second copy fits where only one copy of dist/index.js does
	_, _, err = untarOf(t, space{bounded: true, left: int64(len("first copy\n") + len("MIT\n"))},
		entry{name: "package/LICENSE", body: "MIT\n"},
		entry{name: "package/./dist/index.js", body: "first copy\n"},
		entry{name: "package/dist/index.js", body: "first copy\n"})
	require.NoError(t, err)
}

// What stays refused with duplicates allowed: a file entry where an earlier entry made a directory (node-tar removes
// only an empty directory there, and an archive that needs more is not unpacked here), and a duplicate spelled to leave
// the root.
func TestUnpackDuplicateRefused(t *testing.T) {
	t.Parallel()
	_, _, err := untarOf(t, space{},
		entry{name: "package/dist/index.js", body: "x\n"},
		entry{name: "package/dist", body: "y\n"})
	require.ErrorIs(t, err, ErrNotATree)
	_, _, err = untarOf(t, space{},
		entry{name: "package/index.js", body: "x\n"},
		entry{name: "package/../package/index.js", body: "y\n"})
	require.ErrorContains(t, err, "leaves the archive's root")
}

// Two entries whose names differ only in case are both held where the disk tells them apart. Where it does not (macOS),
// the archive is refused: the second would otherwise replace the first and the source would be short without a word.
func TestUnpackNamesThatDifferInCase(t *testing.T) {
	t.Parallel()
	probe := t.TempDir()
	require.NoError(t, os.WriteFile(filepath.Join(probe, "a"), nil, 0o644))
	_, err := os.Stat(filepath.Join(probe, "A"))
	oneOnDisk := err == nil
	for _, second := range []string{"package/lib/Node.js", "package/Lib/other.js"} {
		dir, _, err := untarOf(t, space{}, entry{name: "package/lib/node.js", body: "first\n"}, entry{name: second, body: "second\n"})
		if oneOnDisk {
			require.ErrorContains(t, err, "this disk holds only one of them", second)
			continue
		}
		require.NoError(t, err)
		require.Equal(t, "first\n", read(t, filepath.Join(dir, "lib/node.js")))
		require.Equal(t, "second\n", read(t, filepath.Join(dir, second[len("package/"):])))
	}
}
