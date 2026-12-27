package rust

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// The hunt reads a library's declarations only at a version the embedded shapes hold, from the files they were
// generated from: another std release, or a crate version no stub holds, is refused before anything is walked.
func TestLibraryCallables_onlyShapedVersions(t *testing.T) {
	t.Parallel()
	l, err := New()
	require.NoError(t, err)
	_, _, err = l.LibraryCallables(context.Background(), t.TempDir(), "std", "1.0.0")
	require.ErrorContains(t, err, "the std shapes are of 1.99.1, not 1.0.0")
	_, _, err = l.LibraryCallables(context.Background(), t.TempDir(), "no-such-crate", "1.0.0")
	require.ErrorContains(t, err, "the crate stubs hold no no-such-crate@1.0.0")
}

// A dependency is cited only at the registry version the library's Cargo.lock pins.
func TestLockedRegistryVersion(t *testing.T) {
	t.Parallel()
	lock := []byte("version = 4\n\n[[package]]\nname = \"hashbrown\"\nversion = \"0.17.1\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\n\n[[package]]\nname = \"std\"\nversion = \"0.0.0\"\n")
	for _, tc := range []struct {
		name, version string
		want          bool
	}{{"hashbrown", "0.17.1", true}, {"hashbrown", "0.16.1", false}, {"std", "0.0.0", false}, {"serde", "1.0.0", false}} {
		got, err := LockedRegistryVersion("Cargo.lock", lock, tc.name, tc.version)
		require.NoError(t, err)
		require.Equal(t, tc.want, got, "%s@%s", tc.name, tc.version)
	}
	_, err := LockedRegistryVersion("Cargo.lock", []byte("[[package"), "x", "1")
	require.Error(t, err)
}
