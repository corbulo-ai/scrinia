package run

import (
	"math"
	"runtime/debug"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestOpened_statesTheProcessMemoryLimit: the run states the process's GOMEMLIMIT and GOGC as it opened, in the
// ledger's opened record and on the report's memory line, so a run's memory reads beside the limit the Go runtime
// collected against.
func TestOpened_statesTheProcessMemoryLimit(t *testing.T) {
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(3 << 30))
	defer debug.SetGCPercent(debug.SetGCPercent(50))
	cfg := testConfig(t, t.TempDir())
	e := open(t, cfg, ModeRun)
	rep, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	_, recs := ledgerEvents(t, cfg.Out)
	require.Equal(t, "opened", recs[0].Event)
	require.NotNil(t, recs[0].MemLimit)
	require.NotNil(t, recs[0].GCPercent)
	require.Equal(t, int64(3<<30), *recs[0].MemLimit)
	require.Equal(t, int64(50), *recs[0].GCPercent)
	require.Equal(t, int64(3<<30), rep.MemLimit)
	require.Equal(t, int64(50), rep.GCPercent)
	require.Contains(t, rep.Text(), "GOMEMLIMIT 3072.0 MiB · GOGC 50% ·")
}

// TestOpened_noMemoryLimitAndGCOff: an unset GOMEMLIMIT reads as none and GOGC=off as off, never as a number.
func TestOpened_noMemoryLimitAndGCOff(t *testing.T) {
	defer debug.SetMemoryLimit(debug.SetMemoryLimit(math.MaxInt64))
	defer debug.SetGCPercent(debug.SetGCPercent(-1))
	cfg := testConfig(t, t.TempDir())
	e := open(t, cfg, ModeRun)
	rep, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, int64(math.MaxInt64), rep.MemLimit)
	require.Equal(t, int64(-1), rep.GCPercent)
	var memory string
	for _, l := range strings.Split(rep.Text(), "\n") {
		if strings.HasPrefix(l, "memory:") {
			memory = l
		}
	}
	require.Contains(t, memory, "GOMEMLIMIT none · GOGC off ·")
}
