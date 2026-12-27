package run

import (
	"errors"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"
)

// A watcher testing the lease (LeaseHeld, as an attaching process does every few seconds) never makes a run that
// starts at that moment see the lease held: with nobody running, every takeLease succeeds however often a watcher
// tests it meanwhile. Control: while a run holds the lease, LeaseHeld says so and another takeLease is ErrInFlight.
func TestLeaseProbeNeverBlocksATakingRun(t *testing.T) {
	out := t.TempDir()
	l, err := takeLease(out, "r")
	require.NoError(t, err)
	held, err := LeaseHeld(out)
	require.NoError(t, err)
	require.True(t, held, "control: a run holds it")
	_, err = takeLease(out, "r")
	require.ErrorIs(t, err, ErrInFlight, "control: a second run attaches")
	require.NoError(t, l.release())
	held, err = LeaseHeld(out)
	require.NoError(t, err)
	require.False(t, held)

	var stop atomic.Bool
	probeErr := make(chan error, 1)
	go func() {
		for !stop.Load() {
			if _, err := LeaseHeld(out); err != nil {
				probeErr <- err
				return
			}
		}
		probeErr <- nil
	}()
	for i := 0; i < 2000; i++ {
		l, err := takeLease(out, "r")
		if errors.Is(err, ErrInFlight) {
			stop.Store(true)
			require.NoError(t, <-probeErr)
			t.Fatalf("take %d saw a watcher's probe as a running run", i)
		}
		require.NoError(t, err)
		require.NoError(t, l.release())
	}
	stop.Store(true)
	require.NoError(t, <-probeErr)
}
