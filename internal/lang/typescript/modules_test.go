package typescript

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/lang/npm"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A dependency specifier is classified by npm's rules (npm-package-arg): an alias names its target, a git
// specifier its ref, a path and a URL their source; a registry specifier is exact, a range or any version.
func TestReadSpec(t *testing.T) {
	tests := []struct {
		name, spec string
		want       npmSpec
	}{
		{"express", "^4.18.2", npmSpec{name: "express", requested: "^4.18.2", form: model.FormRange, source: model.ReqRegistry}},
		{"left-pad", "1.3.0", npmSpec{name: "left-pad", requested: "1.3.0", form: model.FormExact, source: model.ReqRegistry}},
		{"left-pad", "=v1.3.0-rc.1", npmSpec{name: "left-pad", requested: "=v1.3.0-rc.1", form: model.FormExact, source: model.ReqRegistry}},
		{"x", "*", npmSpec{name: "x", requested: "*", form: model.FormAny, source: model.ReqRegistry}},
		{"x", "", npmSpec{name: "x", requested: "", form: model.FormAny, source: model.ReqRegistry}},
		{"x", "latest", npmSpec{name: "x", requested: "latest", form: model.FormAny, source: model.ReqRegistry}},
		{"x", ">=1.0.0 <2", npmSpec{name: "x", requested: ">=1.0.0 <2", form: model.FormRange, source: model.ReqRegistry}},
		{"x", "1.x", npmSpec{name: "x", requested: "1.x", form: model.FormRange, source: model.ReqRegistry}},
		{"my-lodash", "npm:lodash@^4.17.21", npmSpec{name: "lodash", asName: "my-lodash", requested: "^4.17.21", form: model.FormRange, source: model.ReqRegistry}},
		{"core", "npm:@scope/core@1.0.0", npmSpec{name: "@scope/core", asName: "core", requested: "1.0.0", form: model.FormExact, source: model.ReqRegistry}},
		{"a", "workspace:*", npmSpec{name: "a", requested: "workspace:*", form: model.FormWorkspace, source: model.ReqWorkspace}},
		{"a", "catalog:", npmSpec{name: "a", requested: "catalog:", form: model.FormCatalog, source: model.ReqRegistry}},
		{"a", "file:../a", npmSpec{name: "a", requested: "file:../a", form: model.FormPath, source: model.ReqPath, location: "../a"}},
		{"a", "link:./a", npmSpec{name: "a", requested: "link:./a", form: model.FormPath, source: model.ReqPath, location: "./a"}},
		{"a", "https://x.example/a-1.0.0.tgz", npmSpec{name: "a", requested: "https://x.example/a-1.0.0.tgz", form: model.FormURL, source: model.ReqURL, location: "https://x.example/a-1.0.0.tgz"}},
		{"f", "github:someone/left-pad#v1.3.0", npmSpec{name: "f", requested: "github:someone/left-pad#v1.3.0", form: model.FormRef, source: model.ReqGit, revision: "v1.3.0", location: "github:someone/left-pad#v1.3.0"}},
		{"f", "someone/left-pad", npmSpec{name: "f", requested: "someone/left-pad", form: model.FormRef, source: model.ReqGit, location: "someone/left-pad"}},
		{"f", "git+ssh://git@github.com/a/b.git#main", npmSpec{name: "f", requested: "git+ssh://git@github.com/a/b.git#main", form: model.FormRef, source: model.ReqGit, revision: "main", location: "git+ssh://git@github.com/a/b.git#main"}},
	}
	for _, tt := range tests {
		t.Run(tt.name+" "+tt.spec, func(t *testing.T) {
			require.Equal(t, tt.want, readSpec(tt.name, tt.spec))
		})
	}
}

// yarn.lock entries carry their header line, version, resolved URL and integrity, keyed by every "name@range" of the
// header; berry's "@npm:" ranges and resolution/checksum lines read the same way.
func TestReadYarnEntries(t *testing.T) {
	b := []byte(`# yarn lockfile v1


express@^4.18.2, express@^4.17.0:
  version "4.18.2"
  resolved "https://registry.yarnpkg.com/express/-/express-4.18.2.tgz#abc"
  integrity sha512-AAA==
  dependencies:
    accepts "~1.3.8"

"my-lodash@npm:lodash@^4.17.21":
  version: 4.17.21
  resolution: "lodash@npm:4.17.21"
  checksum: 10c0/def
`)
	l := npm.ReadLockfile("yarn.lock", b)
	require.Empty(t, l.Err)
	want := npm.LockEntry{Version: "4.18.2", Resolved: "https://registry.yarnpkg.com/express/-/express-4.18.2.tgz#abc", Integrity: "sha512-AAA==", Line: 4}
	for _, rng := range []string{"^4.18.2", "^4.17.0"} {
		e, ok := l.Entry(".", "express", rng)
		require.True(t, ok, rng)
		require.Equal(t, want, e)
	}
	e, ok := l.Entry(".", "my-lodash", "npm:lodash@^4.17.21")
	require.True(t, ok)
	require.Equal(t, npm.LockEntry{Version: "4.17.21", Resolved: "lodash@npm:4.17.21", Integrity: "10c0/def", Line: 11}, e)
}

// pnpm-lock.yaml importers give each dependency's key line and version (an alias's "own@version" names its target),
// the packages section its integrity; every importer is a member the lockfile covers.
func TestReadPNPMEntries(t *testing.T) {
	b := []byte(`lockfileVersion: '9.0'

importers:

  .:
    dependencies:
      express:
        specifier: ^4.18.2
        version: 4.18.2
      my-lodash:
        specifier: npm:lodash@^4.17.21
        version: lodash@4.17.21

  packages/app:
    dependencies:
      core:
        specifier: workspace:*
        version: link:../core

packages:

  express@4.18.2:
    resolution: {integrity: sha512-EEE==}

  lodash@4.17.21:
    resolution: {integrity: sha512-LLL==}
`)
	l := npm.ReadLockfile("pnpm-lock.yaml", b)
	require.Empty(t, l.Err)
	require.Equal(t, map[string]bool{".": true, "packages/app": true}, l.Members)
	e, ok := l.Entry(".", "express", "^4.18.2")
	require.True(t, ok)
	require.Equal(t, npm.LockEntry{Version: "4.18.2", Integrity: "sha512-EEE==", Line: 7}, e)
	e, ok = l.Entry(".", "my-lodash", "npm:lodash@^4.17.21")
	require.True(t, ok)
	require.Equal(t, npm.LockEntry{Name: "lodash", Version: "4.17.21", Integrity: "sha512-LLL==", Line: 10}, e)
	_, ok = l.Entry("packages/app", "core", "workspace:*")
	require.False(t, ok, "a workspace link is no installed version")
}

// A package-lock.json without "packages" (lockfile v1) is not read and says so: requirements it would cover are
// Open Configuration, never Unpinned.
func TestNPMLockfileV1IsNotRead(t *testing.T) {
	l := npm.ReadLockfile("package-lock.json", []byte(`{"name": "a", "lockfileVersion": 1, "dependencies": {}}`))
	require.Contains(t, l.Err, "lockfile v1 is not read")
}

// The covering lockfile: one in the package's directory; else the nearest above that lists the
// directory as an importer; else the nearest yarn.lock above; else none (a package lockfile-less beside a root lock
// that does not list it).
func TestCoveringLockfile(t *testing.T) {
	npmRoot := &npm.Lockfile{Path: "package-lock.json", Dir: ".", Members: map[string]bool{".": true, "packages/app": true}}
	yarnRoot := &npm.Lockfile{Path: "yarn.lock", Dir: ".", Members: map[string]bool{}}
	own := &npm.Lockfile{Path: "tools/x/pnpm-lock.yaml", Dir: "tools/x", Members: map[string]bool{".": true}}
	m := &manifests{locks: npm.Lockfiles{npmRoot, own}}
	require.Same(t, npmRoot, m.locks.Covering("."))
	require.Same(t, npmRoot, m.locks.Covering("packages/app"))
	require.Nil(t, m.locks.Covering("packages/widgets"))
	require.Same(t, own, m.locks.Covering("tools/x"))
	m = &manifests{locks: npm.Lockfiles{yarnRoot}}
	require.Same(t, yarnRoot, m.locks.Covering("packages/widgets"))
}
