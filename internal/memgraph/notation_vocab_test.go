package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestVocabs_builtOnceComplete: the vocabularies are built once, on first use, so a first use before every init
// had registered its families, flags or held attributes would freeze an incomplete table. Each holds every entry of
// its table.
func TestVocabs_builtOnceComplete(t *testing.T) {
	t.Parallel()
	fams := familyVocab()
	require.Len(t, fams, len(Families))
	for _, f := range Families {
		require.Equal(t, f, fams[FamilyName(f)], "family %s", FamilyName(f))
	}
	flags := flagVocab()
	require.Len(t, flags, len(flagTable))
	for _, f := range flagTable {
		require.Equal(t, f.Flag, flags[f.Name], "flag %s", f.Name)
	}
	kinds := kindVocab()
	require.Len(t, kinds, int(kindCount)-1)
	for k := KindInvalid + 1; k < kindCount; k++ {
		require.Equal(t, k, kinds[k.String()])
	}
}
