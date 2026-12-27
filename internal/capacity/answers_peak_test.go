package capacity

import (
	"context"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAnswers_unitPeaks: the ledger keeps the most each unit held at once (charges less releases, not their sum),
// over each of its meters (a unit run again alone opens a second: the larger attempt is its peak), and of that the
// most its shared tabulations held while they lasted.
func TestAnswers_unitPeaks(t *testing.T) {
	ctx := context.Background()
	a, err := NewAnswers(1000)
	require.NoError(t, err)

	small, err := a.Meter("small", 100)
	require.NoError(t, err)
	require.NoError(t, small.Charge(ctx, 30))
	small.Release(30)
	require.NoError(t, small.Charge(ctx, 20))
	small.Close()

	twice, err := a.Meter("twice", 100)
	require.NoError(t, err)
	require.NoError(t, twice.Charge(ctx, 50))
	twice.Release(50)
	twice.Close()
	alone, err := a.Alone(ctx, "twice")
	require.NoError(t, err)
	require.NoError(t, alone.Charge(ctx, 70))
	alone.Release(70)
	alone.Close()

	tab, err := a.Meter("tab", 500)
	require.NoError(t, err)
	require.NoError(t, tab.Charge(ctx, 40)) // an answer
	grown := new(atomic.Int64)
	func() {
		table := new([64]byte)
		require.True(t, tab.ChargeNow(60))
		TieTabulation(tab, table, grown)
		grown.Add(60)
		tab.Tabulated(60)
		runtime.KeepAlive(table)
	}()
	runtime.GC() // the table is collected: its charge ends with it
	require.NoError(t, tab.Charge(ctx, 10))
	tab.Close()

	peaks := a.UnitPeaks()
	require.Equal(t, UnitPeak{Charged: 30}, peaks["small"])
	require.Equal(t, UnitPeak{Charged: 70}, peaks["twice"], "the larger of its two attempts")
	require.Equal(t, UnitPeak{Charged: 100, Tabulations: 60}, peaks["tab"])
	require.Equal(t, int64(50), tab.Held(), "the tabulation's charge ended when it was collected")
}
