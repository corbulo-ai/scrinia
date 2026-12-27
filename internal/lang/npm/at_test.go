package npm

import (
	"testing"

	"github.com/stretchr/testify/require"
)

const lockV3 = `{"lockfileVersion": 3, "packages": {
  "": {"name": "app"},
  "node_modules/b": {"version": "5.0.0", "integrity": "sha512-Ng=="},
  "node_modules/old": {"name": "b", "version": "4.0.0"},
  "node_modules/a": {"version": "1.0.0"},
  "node_modules/a/node_modules/b": {"version": "4.9.6"},
  "packages/web/node_modules/b": {"version": "3.0.0"}}}`

// lockV1 is the tree a version 1 lockfile states: a's own copy of b below a, an alias, a git source and a package of the
// checkout.
const lockV1 = `{"lockfileVersion": 1, "dependencies": {
  "b": {"version": "5.0.0", "integrity": "sha512-Ng=="},
  "old": {"version": "npm:b@4.0.0"},
  "a": {"version": "1.0.0", "requires": {"b": "^4.0.0"}, "dependencies": {"b": {"version": "4.9.6"}}},
  "forked": {"version": "git+https://user:secret@example.com/forked.git#0123456", "from": "forked@example/forked"},
  "own": {"version": "file:packages/own"}}}`

// TestAt: the version a lockfile installs in one directory's own node_modules, and none where it installs the package
// elsewhere: a copy above is another directory's, and may be another version.
func TestAt(t *testing.T) {
	pnpm := "importers:\n  .:\n    dependencies:\n      b:\n        specifier: ^5.0.0\n        version: 5.0.0\n  packages/web:\n    dependencies:\n      b:\n        specifier: ^3.0.0\n        version: 3.0.0\n"
	yarn := "# yarn lockfile v1\n\nb@^3.0.0:\n  version \"3.0.0\"\n\nb@^5.0.0:\n  version \"5.0.0\"\n"
	for _, tt := range []struct{ name, file, text, dir, pkg, rng, want string }{
		{"npm, the root's", "package-lock.json", lockV3, ".", "b", "", "b@5.0.0"},
		{"npm, a package's own", "package-lock.json", lockV3, "node_modules/a", "b", "", "b@4.9.6"},
		{"npm, a member's own", "package-lock.json", lockV3, "packages/web", "b", "", "b@3.0.0"},
		{"npm, an alias", "package-lock.json", lockV3, ".", "old", "", "b@4.0.0"},
		{"npm, none there though declared", "package-lock.json", lockV3, "packages/web", "a", "^1.0.0", ""},
		{"npm version 1, the root's", "package-lock.json", lockV1, ".", "b", "", "b@5.0.0"},
		{"npm version 1, a package's own", "package-lock.json", lockV1, "node_modules/a", "b", "", "b@4.9.6"},
		{"npm version 1, an alias", "package-lock.json", lockV1, ".", "old", "", "b@4.0.0"},
		{"npm version 1, a package of the checkout", "package-lock.json", lockV1, ".", "own", "", ""},
		{"pnpm, the root's", "pnpm-lock.yaml", pnpm, ".", "b", "", "b@5.0.0"},
		{"pnpm, a member's", "pnpm-lock.yaml", pnpm, "packages/web", "b", "", "b@3.0.0"},
		{"pnpm, a directory of a member", "pnpm-lock.yaml", pnpm, "packages/web/src", "b", "", ""},
		{"yarn, by the range declared", "yarn.lock", yarn, "packages/web", "b", "^3.0.0", "b@3.0.0"},
		{"yarn, none declared", "yarn.lock", yarn, "packages/web", "b", "", ""},
	} {
		t.Run(tt.name, func(t *testing.T) {
			pin, ok := Lockfiles{ReadLockfile(tt.file, []byte(tt.text))}.At(tt.dir, tt.pkg, tt.rng)
			got := ""
			if ok {
				got = pin.Name + "@" + pin.Version
			}
			require.Equal(t, tt.want, got)
		})
	}
}

// TestAt_theNearestLockfileFirst: of two lockfiles that install the package in the directory, the first given answers; one
// that is not above the directory never does.
func TestAt_theNearestLockfileFirst(t *testing.T) {
	near := ReadLockfile("app/package-lock.json", []byte(`{"packages": {"node_modules/b": {"version": "1.0.0"}}}`))
	far := ReadLockfile("package-lock.json", []byte(`{"packages": {"app/node_modules/b": {"version": "2.0.0"}, "node_modules/b": {"version": "3.0.0"}}}`))
	pin, ok := Lockfiles{near, far}.At("app", "b", "")
	require.True(t, ok)
	require.Equal(t, "1.0.0", pin.Version)
	pin, ok = Lockfiles{near, far}.At(".", "b", "")
	require.True(t, ok)
	require.Equal(t, "3.0.0", pin.Version)
}

// TestVersion1_source: a version 1 entry installed from a git repository says so, without the credentials its address holds.
func TestVersion1_source(t *testing.T) {
	l := ReadLockfile("package-lock.json", []byte(lockV1))
	require.Contains(t, l.Err, "lockfile v1 is not read", "it states no importer")
	pin, ok := Lockfiles{l}.At(".", "forked", "")
	require.True(t, ok)
	planned := pin.Planned()
	require.Contains(t, planned.NotFetchable, "which is no registry")
	require.NotContains(t, planned.NotFetchable+planned.Version, "secret")
}
