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

// Cargo reads a lock whose own package has another version than its manifest (a release that raised the version and did
// not write the lock): it keeps the libraries' versions. So one own entry of the name is the package's whatever its
// version; an entry of the version goes first, and of several others none is chosen. An entry with a source is a
// library that has the package's name, never the package.
func TestLockEntryOfRaisedVersion(t *testing.T) {
	own := func(version, dep string) string {
		return "[[package]]\nname = \"app\"\nversion = \"" + version + "\"\ndependencies = [\n \"" + dep + "\",\n]\n\n"
	}
	const registry = "[[package]]\nname = \"app\"\nversion = \"0.2.0\"\nsource = \"registry+https://github.com/rust-lang/crates.io-index\"\n\n"
	for _, tc := range []struct{ name, lock, want string }{
		{"one own entry, a version behind", own("0.1.0", "a"), "a"},
		{"a library of the same name", registry + own("0.1.0", "a"), "a"},
		{"the version's own entry goes first", own("0.1.0", "a") + own("0.2.0", "b"), "b"},
		{"two own entries, neither the version's", own("0.1.0", "a") + own("0.3.0", "b"), ""},
		{"a library of the same name only", registry, ""},
	} {
		l := readLock("Cargo.lock", []byte(tc.lock))
		require.Empty(t, l.err, tc.name)
		e, ok := l.entry("app", "0.2.0")
		require.Equal(t, tc.want != "", ok, tc.name)
		if ok {
			require.Equal(t, []string{tc.want}, e.Dependencies, tc.name)
		}
	}
}
