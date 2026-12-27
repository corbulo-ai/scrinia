package memgraph

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/testexec"
)

// TestKeyPred_lookupDoesNotGrowWithTheKeysListed: a key attribute's predicate decides a node's key in the same time
// whether it lists 256 keys or 65,536 (a find of the string literals spelling a repository's member names lists
// thousands, tested on every literal). Before, each key was compared with every key listed: 256 times the work. The
// time is the CPU time of the lookups, the two sizes measured back to back (testexec.ThreadCPUGrowth), not their wall
// time, which a loaded box stretches.
func TestKeyPred_lookupDoesNotGrowWithTheKeysListed(t *testing.T) {
	t.Parallel()
	lit := heldAttrs["lit"]
	require.NotNil(t, lit, "lit is a held key attribute")
	lookups := func(n int) func() {
		keys := make([]string, n)
		for i := range keys {
			keys[i] = fmt.Sprintf("member%06d", i)
		}
		p := keyPred(lit, keys)
		require.True(t, p.hasKey(keys[n/2]))
		require.False(t, p.hasKey("absent"))
		return func() { // 10,000 lookups a call: far above the one reading of the thread's CPU time a call takes
			for range 10000 {
				p.hasKey("absent")
			}
		}
	}
	growth := testexec.ThreadCPUGrowth(t, lookups(256), lookups(65536))
	t.Logf("a lookup among 65,536 keys: %.2fx the CPU of one among 256", growth)
	require.Less(t, growth, 4.0, "a lookup among 65,536 keys took %.2fx the CPU of one among 256", growth)
}

// TestKeyPred_prefixKeysMatchByPrefix: a prefix attribute keeps its listed keys and no set (a node matches by prefix).
func TestKeyPred_prefixKeysMatchByPrefix(t *testing.T) {
	t.Parallel()
	for name, h := range heldAttrs {
		if h.Keys == nil {
			continue
		}
		p := keyPred(h, []string{"a/"})
		require.Equal(t, []string{"a/"}, p.Keys, name)
		require.Equal(t, h.Prefix, p.keySet == nil, name)
	}
}
