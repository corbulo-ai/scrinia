package npm

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestBerryResolution(t *testing.T) {
	for _, tt := range []struct {
		in, name, protocol, rest string
		ok                       bool
	}{
		{"zod@npm:3.22.4", "zod", "npm", "3.22.4", true},
		{"@scope/pad@npm:1.0.0", "@scope/pad", "npm", "1.0.0", true},
		{"app@workspace:.", "app", "workspace", ".", true},
		{"dayjs@patch:dayjs@npm%3A1.11.4#./p.patch::version=1.11.4", "dayjs", "patch", "dayjs@npm%3A1.11.4#./p.patch::version=1.11.4", true},
		{"x@https://github.com/e/x.git#commit=01", "x", "https", "//github.com/e/x.git#commit=01", true},
		{"zod", "", "", "", false},
		{"@scope/pad", "", "", "", false},
		{"", "", "", "", false},
	} {
		t.Run(tt.in, func(t *testing.T) {
			name, protocol, rest, ok := berryResolution(tt.in)
			require.Equal(t, tt.ok, ok)
			if ok {
				require.Equal(t, [3]string{tt.name, tt.protocol, tt.rest}, [3]string{name, protocol, rest})
			}
		})
	}
}

// A Yarn Berry lockfile's checksum is recorded under its cache key (a lock of cache key 8 writes the bare hash, a
// later one "<key>/<hash>"); a yarn v1 lockfile's integrity stays as written, with no protocol.
func TestReadYarn_berryChecksums(t *testing.T) {
	berry := ReadLockfile("yarn.lock", []byte("__metadata:\n  version: 6\n  cacheKey: 8\n\n\"zod@npm:^3.22.4\":\n  version: 3.22.4\n"+
		"  resolution: \"zod@npm:3.22.4\"\n  checksum: 80bf\n\n\"a@npm:^1.0.0\":\n  version: 1.0.0\n  resolution: \"a@npm:1.0.0\"\n  checksum: 10c0/abcd\n"))
	require.Empty(t, berry.Err)
	require.NotNil(t, berry.Berry)
	require.Equal(t, LockEntry{Name: "zod", Version: "3.22.4", Resolved: "zod@npm:3.22.4", Integrity: "yarn-checksum:8/80bf", Line: 5, protocol: "npm"},
		berry.ranges["zod@^3.22.4"])
	require.Equal(t, "yarn-checksum:10c0/abcd", berry.ranges["a@^1.0.0"].Integrity)

	v1 := ReadLockfile("yarn.lock", []byte("# yarn lockfile v1\n\nzod@^3.22.4:\n  version \"3.22.4\"\n"+
		"  resolved \"https://registry.yarnpkg.com/zod/-/zod-3.22.4.tgz#abc\"\n  integrity sha512-iC+8\n"))
	require.Nil(t, v1.Berry)
	require.Equal(t, LockEntry{Version: "3.22.4", Resolved: "https://registry.yarnpkg.com/zod/-/zod-3.22.4.tgz#abc", Integrity: "sha512-iC+8", Line: 3},
		v1.ranges["zod@^3.22.4"])
}
