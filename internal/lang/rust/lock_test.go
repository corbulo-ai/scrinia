package rust

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A version 1 Cargo.lock (Cargo before 1.41) states its registry packages' checksums in its [metadata] table, one
// "checksum <name> <version> (<source>)" key each, not on the package: they are the packages' checksums all the same.
// A package of the workspace (no source) has none.
func TestReadLockV1Checksums(t *testing.T) {
	l := readLock("Cargo.lock", []byte(`[[package]]
name = "app"
version = "0.1.0"
dependencies = [
 "anyhow 1.0.40 (registry+https://github.com/rust-lang/crates.io-index)",
]

[[package]]
name = "anyhow"
version = "1.0.40"
source = "registry+https://github.com/rust-lang/crates.io-index"

[metadata]
"checksum anyhow 1.0.40 (registry+https://github.com/rust-lang/crates.io-index)" = "28b2cd92db5cbd74e8e5028f7e27dd7aa3090e89e4f2a197cc7c8dfb69c7063b"
`))
	require.Empty(t, l.err)
	require.Len(t, l.Packages, 2)
	require.Equal(t, "", l.Packages[0].Checksum)
	require.Equal(t, "28b2cd92db5cbd74e8e5028f7e27dd7aa3090e89e4f2a197cc7c8dfb69c7063b", l.Packages[1].Checksum)
	app, ok := l.entry("app", "0.1.0")
	require.True(t, ok)
	sel, ok := l.selected(app, "anyhow")
	require.True(t, ok)
	require.Equal(t, "1.0.40", sel.Version)
}
