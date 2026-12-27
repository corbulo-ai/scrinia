package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestEntryKindBits: every kind of the model is one of entryKind's values, by its own bit or as a value stated
// another way, and no two values share a bit.
func TestEntryKindBits(t *testing.T) {
	t.Parallel()
	seen := map[uint32]string{}
	for name, b := range entryKindBits {
		require.NotZero(t, b, name)
		require.Zero(t, b&(b-1), "%s is one bit", name)
		require.Empty(t, seen[b], "%s has the bit of %s", name, seen[b])
		seen[b] = name
	}
	for _, k := range model.EntryKindValues() {
		b, stated := rowEntryBit(k), statedEntryKinds[k]
		require.NotEqual(t, stated, b != 0, k.String())
		if b != 0 {
			require.Equal(t, b, entryKindBits[k.String()], k.String())
		}
	}
}
