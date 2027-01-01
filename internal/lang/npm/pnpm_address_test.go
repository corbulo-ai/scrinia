package npm

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// What pnpm writes where a version stands: the version of a registry, with another package's name before it for an alias, or where the package
// comes from, in the forms of its locks from version 5 to 9.
func TestReadPNPM_versions(t *testing.T) {
	t.Parallel()
	const commit = "0123456789abcdef0123456789abcdef01234567"
	for version, want := range map[string]LockEntry{
		"1.2.3":                           {Version: "1.2.3"},
		"1.2.3(react@18.2.0)":             {Version: "1.2.3"},
		"other@1.2.3":                     {Name: "other", Version: "1.2.3"},
		"'@scope/other@1.2.3'":            {Name: "@scope/other", Version: "1.2.3"},
		"/@scope/other@1.2.3":             {Name: "@scope/other", Version: "1.2.3"},
		"https://h.example.com/a/b.tgz":   {Version: "https://h.example.com/a/b.tgz"},
		"odd@https://h.example.com/b.tgz": {Name: "odd", Version: "https://h.example.com/b.tgz"},
		"'@scope/odd@https://token@h.example.com/b.tgz'":                  {Name: "@scope/odd", Version: "https://h.example.com/b.tgz"},
		"git+ssh://git@h.example.com/a/b.git#" + commit:                   {Version: "git+ssh://git@h.example.com/a/b.git#" + commit},
		"'@scope/odd@git+ssh://git@h.example.com/a/b.git#" + commit + "'": {Name: "@scope/odd", Version: "git+ssh://git@h.example.com/a/b.git#" + commit},
		"github.com/a/b/" + commit:                                        {Version: "github.com/a/b/" + commit},
		"file:../odd-1.0.0.tgz":                                           {Version: "file:../odd-1.0.0.tgz"},
		"file:packages/own":                                               {},
		"link:packages/own":                                               {},
		"link:../own":                                                     {},
		"link:../../packages/own.js":                                      {},
		"file:../own":                                                     {},
	} {
		l := ReadLockfile("pnpm-lock.yaml", []byte("lockfileVersion: '9.0'\nimporters:\n  .:\n    dependencies:\n      it:\n        specifier: x\n        version: "+version+"\n"))
		require.Empty(t, l.Err, version)
		got, there := l.importers["."]["it"]
		require.Equal(t, want.Version != "", there, version)
		require.Equal(t, want.Version, got.Version, version)
		require.Equal(t, want.Name, got.Name, version)
		if got.Resolved != "" {
			require.Equal(t, got.Version, got.Resolved, version)
			require.Contains(t, Pin{Name: "it", Version: got.Version, Resolved: got.Resolved}.Planned().NotFetchable, "installs it from "+got.Version+", which is no registry", version)
		}
	}
}
