package npm

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// bunLock is a bun.lock (Bun 1.2's text lockfile, trailing commas included) of a root and one workspace member: npm
// packages from the default registry and from another, a nested copy, a scoped package, an alias, the member's own
// copy, the member itself (workspace:) and a git dependency.
const bunLock = `{
  "lockfileVersion": 1,
  "workspaces": {
    "": {
      "name": "app",
      "dependencies": { "hono": "^4.4.10", "@types/jest": "^29.5.3", "lodash-alias": "npm:lodash@4.17.21", "corp": "^1.0.0" },
    },
    "packages/web": {
      "name": "web",
      "dependencies": { "hono": "^3.0.0", "forked": "github:example/forked" },
    },
  },
  "packages": {
    "@types/jest": ["@types/jest@29.5.14", "", { "dependencies": { "expect": "^29.0.0" } }, "sha512-ZN+4sdnL"],

    "corp": ["corp@1.2.0", "https://npm.corp.example/api/npm/", {}, "sha512-Y29ycA=="],

    "expect": ["expect@29.7.0", "", {}, "sha512-2Zks0hf1"],

    "forked": ["forked@github:example/forked#0123456", {}, "example-forked-0123456"],

    "hono": ["hono@4.6.20", "", {}, "sha512-5qfNQeaI"],

    "lodash-alias": ["lodash@4.17.21", "", {}, "sha512-v2kDEe57"],

    "web": ["web@workspace:packages/web"],

    "web/hono": ["hono@3.12.0", "", {}, "sha512-aG9ubzM="],

    "@types/jest/pretty-format": ["pretty-format@29.7.0", "", {}, "sha512-UGRsdw=="],
  },
}
`

func TestReadBun(t *testing.T) {
	l := ReadLockfile("bun.lock", []byte(bunLock))
	require.Empty(t, l.Err)
	require.True(t, l.hoisted)
	require.Equal(t, map[string]bool{".": true, "packages/web": true}, l.Members)
	root := l.importers["."]
	require.Equal(t, LockEntry{Version: "29.5.14", Integrity: "sha512-ZN+4sdnL", Line: 14}, root["@types/jest"])
	require.Equal(t, LockEntry{Version: "4.6.20", Integrity: "sha512-5qfNQeaI", Line: 22}, root["hono"])
	require.Equal(t, LockEntry{Name: "lodash", Version: "4.17.21", Integrity: "sha512-v2kDEe57", Line: 24}, root["lodash-alias"], "an alias")
	require.Equal(t, LockEntry{Version: "1.2.0", Integrity: "sha512-Y29ycA==", Resolved: "https://npm.corp.example/api/npm/corp/-/corp-1.2.0.tgz", Line: 16},
		root["corp"], "another registry: the archive's URL under it")
	require.Equal(t, LockEntry{Version: "github:example/forked#0123456", Resolved: "forked@github:example/forked#0123456", Line: 20}, root["forked"],
		"a git source: named, no integrity")
	require.Equal(t, "workspace:packages/web", root["web"].Version)
	require.Equal(t, LockEntry{Version: "3.12.0", Integrity: "sha512-aG9ubzM=", Line: 28}, l.importers["packages/web"]["hono"], "the member's own copy")
	require.Equal(t, "3.12.0", l.installed["packages/web/node_modules/hono"].Version)
	require.Equal(t, "29.7.0", l.installed["node_modules/@types/jest/node_modules/pretty-format"].Version, "a nested copy")

	e, ok := l.Entry("packages/web", "hono", "^3.0.0")
	require.True(t, ok)
	require.Equal(t, "3.12.0", e.Version, "the member's own copy")
	e, ok = l.Entry("packages/web", "@types/jest", "^29.5.3")
	require.True(t, ok)
	require.Equal(t, "29.5.14", e.Version, "hoisted to the root")
}

func TestReadBun_binaryLockfileIsRefused(t *testing.T) {
	l := ReadLockfile("bun.lockb", []byte{0x23, 0x21, 0x2f, 0x75, 0x73, 0x72})
	require.Contains(t, l.Err, "binary lockfile, which is not read")
}
