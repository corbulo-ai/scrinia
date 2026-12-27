package lang

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// A held PyPI distribution has one directory whatever spelling names it (a lock's MarkupSafe, a report's and a
// library unit's markupsafe, Zope.Interface and zope_interface): its PEP 503 name. Another ecosystem's module path
// keeps its case encoding: two paths differing in case are two modules.
func TestHeldDirOfOneDistribution(t *testing.T) {
	t.Parallel()
	dir := func(eco, mod string) string {
		d, err := HeldDir("/h", eco, mod, "1.0")
		require.NoError(t, err)
		return d
	}
	require.Equal(t, "/h/pypi/markupsafe/@v/1.0", dir("pypi", "MarkupSafe"))
	require.Equal(t, dir("pypi", "markupsafe"), dir("pypi", "MarkupSafe"))
	require.Equal(t, dir("pypi", "zope-interface"), dir("pypi", "Zope.Interface"))
	require.Equal(t, dir("pypi", "zope-interface"), dir("pypi", "zope__interface"))
	require.Equal(t, "/h/eco/example.com/!burnt!sushi/toml/@v/1.0", dir("eco", "example.com/BurntSushi/toml"))
}

// A library slice's run path names its ecosystem, module and version. A package of a scope ("@acme/util") has an "@" as
// its module's first character: the version starts at the first "@" after it. A module name holds no other "@", so
// the cut is exact.
func TestLibraryOfRunPath(t *testing.T) {
	t.Parallel()
	tests := []struct {
		name, path    string
		eco, mod, ver string
		ok            bool
	}{
		{name: "a file of a module named by a path", path: "@lib/eco/example.com/lib@v1.2.0/sub/lib.src", eco: "eco", mod: "example.com/lib", ver: "v1.2.0", ok: true},
		{name: "the root of a module named by a path", path: "@lib/eco/example.com/lib@v1.2.0", eco: "eco", mod: "example.com/lib", ver: "v1.2.0", ok: true},
		{name: "a file of a plain package", path: "@lib/eco/pad@1.0.0/index.src", eco: "eco", mod: "pad", ver: "1.0.0", ok: true},
		{name: "a file of a scoped package", path: "@lib/eco/@acme/util@1.0.0/lib/index.src", eco: "eco", mod: "@acme/util", ver: "1.0.0", ok: true},
		{name: "the root of a scoped package", path: LibraryRunRoot("eco", "@acme/util", "1.0.0"), eco: "eco", mod: "@acme/util", ver: "1.0.0", ok: true},
		{name: "a checkout path", path: "src/app.src"},
		{name: "a checkout path under a scope directory", path: "deps/@acme/util/index.src"},
		{name: "no version", path: "@lib/eco/pad"},
		{name: "a scope with no version", path: "@lib/eco/@acme/util"},
		{name: "an empty module", path: "@lib/eco/@1.0.0/x.src"},
		{name: "no ecosystem", path: "@lib/pad@1.0.0"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			eco, mod, ver, ok := LibraryOfRunPath(tt.path)
			require.Equal(t, tt.ok, ok)
			if tt.ok {
				require.Equal(t, [3]string{tt.eco, tt.mod, tt.ver}, [3]string{eco, mod, ver})
			}
		})
	}
}
