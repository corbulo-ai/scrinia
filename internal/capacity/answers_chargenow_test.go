package capacity

import (
	"context"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestMeter_chargeNowNeverWaits: ChargeNow charges what fits now and, where Charge would wait or name the unit over
// its share, charges nothing and returns at once.
func TestMeter_chargeNowNeverWaits(t *testing.T) {
	a, err := NewAnswers(100)
	require.NoError(t, err)
	m, err := a.Meter("m", 50)
	require.NoError(t, err)
	other, err := a.Meter("other", 50)
	require.NoError(t, err)
	require.True(t, m.ChargeNow(30))
	require.NoError(t, other.Charge(context.Background(), 60))
	require.False(t, m.ChargeNow(20), "the budget full: Charge would wait")
	require.Equal(t, int64(30), m.Held())
	require.True(t, m.ChargeNow(10))
	require.False(t, other.ChargeNow(1), "the budget full, over its share: Charge would name it")
	require.Equal(t, int64(100), a.Held())
	m.Release(40)
	other.Release(60)
	other.Close()
	require.True(t, m.ChargeNow(1), "room again: it charges at once")
	require.Equal(t, int64(1), m.Held())
}
