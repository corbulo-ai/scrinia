package capacity

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// TestClaimHolding: the claim ClaimHolding gives holds the bytes in its limit (Effective's value at that claim is at
// least them), and is the smallest that does: a claim one byte smaller does not, unless it is the smallest claim.
func TestClaimHolding(t *testing.T) {
	for _, id := range []LimitID{ResolveMemory, QuestionMemory, DiscoverMemory, HeldMemory} {
		for _, bytes := range []int64{0, 1, 2, 3, 4, 5, MinClaimBytes(), 12_200_000_000, 12_884_901_888, 12_884_901_889, 75 << 30} {
			claim, err := ClaimHolding(id, bytes)
			require.NoError(t, err)
			require.GreaterOrEqual(t, claim, MinClaimBytes())
			require.GreaterOrEqual(t, limits(t, claim, 1).Value(id), bytes, "limit %d, %d bytes: claim %d", id, bytes, claim)
			if claim > MinClaimBytes() {
				require.Less(t, limits(t, claim-1, 1).Value(id), bytes, "limit %d, %d bytes: claim %d is not the smallest", id, bytes, claim)
			}
		}
	}
	// the 16 GiB standard claim's QuestionMemory (12,884,901,888 bytes) holds its own budget and no byte more
	c, err := ClaimHolding(QuestionMemory, 12_884_901_888)
	require.NoError(t, err)
	require.Equal(t, int64(16<<30), c)
	c, err = ClaimHolding(QuestionMemory, 12_884_901_889)
	require.NoError(t, err)
	require.Greater(t, c, int64(16<<30))
	_, err = ClaimHolding(UnitWidth, 1)
	require.Error(t, err, "a limit not derived from the claim")
	_, err = ClaimHolding(QuestionMemory, -1)
	require.Error(t, err)
}
