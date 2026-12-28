package run

import (
	"bufio"
	"errors"
	"os"
	"os/exec"
	"sync/atomic"
	"syscall"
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

// The lease of a run in another process (TestHelperKilledRun, which blocks in its fifth unit) is seen as held and cannot
// be taken, also after a probe opened and closed its file; when that process is killed the lease is free at once.
func TestLeaseHeldByAnotherProcess(t *testing.T) {
	root := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperKilledRun$", "--", root)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	line, err := bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "blocked\n", line)
	out := testConfig(t, root).Out
	for range 2 {
		held, err := LeaseHeld(out)
		require.NoError(t, err)
		require.True(t, held)
		_, err = takeLease(out, "r")
		require.ErrorIs(t, err, ErrInFlight)
	}
	require.NoError(t, cmd.Process.Signal(syscall.SIGKILL))
	require.Error(t, cmd.Wait())
	held, err := LeaseHeld(out)
	require.NoError(t, err)
	require.False(t, held)
}
