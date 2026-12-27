package capacity

import (
	"context"
	"errors"
	"runtime"
	"runtime/metrics"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

func gcCyclesNow(t *testing.T) uint64 {
	t.Helper()
	s := []metrics.Sample{{Name: "/gc/cycles/total:gc-cycles"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

// TestMeter_overShareCollectsOnlyWhenItCanMakeRoom: a charge over the unit's share collects only when the
// charges made since the last collection could be what makes room. A unit whose live answers fill its share fails
// each further charge at once: before, every such charge forced a collection (error-flow/value-used-on-error-path
// on a large project: 255 s of CPU in forced collections), though nothing it held could be collected.
func TestMeter_overShareCollectsOnlyWhenItCanMakeRoom(t *testing.T) {
	ledger, err := NewAnswers(100)
	require.NoError(t, err)
	m, err := ledger.Meter("full", 100)
	require.NoError(t, err)
	ctx := context.Background()
	require.NoError(t, m.Charge(ctx, 90)) // held, never released: live answers
	before := gcCyclesNow(t)
	for range 50 {
		err := m.Charge(ctx, 20)
		require.True(t, errors.Is(err, ErrOverShare), "over its share: %v", err)
	}
	cycles := gcCyclesNow(t) - before
	require.LessOrEqual(t, cycles, uint64(3), "50 charges over the share forced %d collections", cycles)
	require.Equal(t, int64(90), m.Held())

	// answers dropped since the last collection are what a collection can free: a charge over the share still
	// collects then, and fits once their cleanups have run
	m.Close()
	other, err := NewAnswers(100)
	require.NoError(t, err)
	d, err := other.Meter("dropping", 100)
	require.NoError(t, err)
	dropped(ctx, t, d, 60)
	require.NoError(t, d.Charge(ctx, 60), "the dropped answer's charge ends at the collection the charge makes")
	require.Equal(t, int64(60), d.Held())
}

// dropped charges n bytes to m for an answer that is dropped at once; its charge ends when it is collected (Tie).
func dropped(ctx context.Context, t *testing.T, m *Meter, n int64) {
	t.Helper()
	answer := new([64]byte)
	require.NoError(t, m.Charge(ctx, n))
	charged := new(atomic.Int64)
	charged.Add(n)
	Tie(m, answer, charged)
}

// busyCleanups occupies every goroutine the runtime runs cleanups on until the test ends: each runs a cleanup that
// blocks. A cleanup queued meanwhile (an answer's charge ending) does not run until then. The runtime runs cleanups
// on up to a quarter of GOMAXPROCS goroutines (at least one, runtime/mcleanup.go maxCleanupGs), each taking the
// cleanups one collection queued as one block: one blocking cleanup per collection, as many collections as
// GOMAXPROCS, takes every one of them.
func busyCleanups(t *testing.T) {
	t.Helper()
	release := make(chan struct{})
	var started atomic.Int32
	for range runtime.GOMAXPROCS(0) {
		runtime.AddCleanup(new([64]byte), func(struct{}) {
			started.Add(1)
			<-release
		}, struct{}{})
		runtime.GC()
	}
	t.Cleanup(func() { close(release) })
	busy := int32(max(runtime.GOMAXPROCS(0)/4, 1))
	for started.Load() < busy {
		runtime.Gosched()
	}
}

// TestMeter_overShareEndsWhatTheCollectionCollected (N4): a charge over its unit's share that forces a collection
// fits once the collection found the unit's dropped answer unreachable, whether or not the runtime has run that
// answer's cleanup yet: the ledger reads what the collection collected. Before, the charge yielded to the cleanup
// goroutines a thousand times and then failed over its share, so the verdict depended on when they ran; with every
// cleanup goroutine busy (a slow cleanup elsewhere in the process) it always failed.
func TestMeter_overShareEndsWhatTheCollectionCollected(t *testing.T) {
	busyCleanups(t)
	ledger, err := NewAnswers(100)
	require.NoError(t, err)
	m, err := ledger.Meter("dropping", 100)
	require.NoError(t, err)
	ctx := context.Background()
	dropped(ctx, t, m, 60)
	require.NoError(t, m.Charge(ctx, 60), "the collection the charge forces collects the dropped answer")
	require.Equal(t, int64(60), m.Held())
	require.Equal(t, int64(60), ledger.Held())
}
