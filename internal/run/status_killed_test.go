package run

import (
	"os"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// writeLedger writes recs as a run's ledger under a new Out and returns the Out.
func writeLedger(t *testing.T, recs ...LedgerRecord) string {
	t.Helper()
	out := t.TempDir()
	var b []byte
	for i, r := range recs {
		r.Seq, r.Run = int64(i+1), "run-1"
		line, err := encodeLine(r)
		require.NoError(t, err)
		b = append(b, line...)
	}
	require.NoError(t, os.WriteFile(filepath.Join(out, "ledger.jsonl"), b, 0o644))
	return out
}

// TestStatus_unitsAProcessLeft: a process that opens a run after an earlier one died leaves the earlier one's
// started-not-finished units out of the running units: they are killed units, each with the process that left it
// (the run's first opening is process 1) and the phase it was in, never running. The stall line names the units the
// current process runs, and the killed ones as killed.
func TestStatus_unitsAProcessLeft(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 19, 35, 0, 0, time.UTC)
	at := func(s int) *time.Time { x := t0.Add(time.Duration(s) * time.Second); return &x }
	out := writeLedger(t,
		LedgerRecord{Event: "opened", Start: at(0)},
		LedgerRecord{Event: "unit-started", Step: "Publish", Unit: "network m", Start: at(1)},
		LedgerRecord{Event: "unit-finished", Step: "Publish", Unit: "network m", State: "done", End: at(30)},
		LedgerRecord{Event: "unit-started", Step: "Publish", Unit: "persist m", Start: at(38)},
		LedgerRecord{Event: "progress", Step: "Publish", Unit: "persist m", UnitPhase: "chains and key values"},
		// the process dies; the next one opens the run 3 h 45 min later
		LedgerRecord{Event: "opened", Start: at(13500)},
		LedgerRecord{Event: "unit-started", Step: "Publish", Unit: "below m", Start: at(13510)},
		LedgerRecord{Event: "progress", Step: "Publish", Unit: "below m", UnitPhase: "load"},
	)
	now := t0.Add(13600 * time.Second)
	snap, err := Status(out, now)
	require.NoError(t, err)
	require.Equal(t, []RunningUnit{{Step: "Publish", Unit: "below m", Elapsed: 90 * time.Second, Phase: "load"}}, snap.Running)
	require.Equal(t, []KilledUnit{{Step: "Publish", Unit: "persist m", Phase: "chains and key values", Process: 1,
		Started: *at(38), Left: *at(13500)}}, snap.Killed)
	require.Equal(t, []StepStatus{{Step: "Publish", Done: 1, Running: 1, Killed: 1}}, snap.Steps)

	stalls := NewStalls(out)
	line, ok, err := stalls.Check(now)
	require.NoError(t, err)
	require.True(t, ok)
	require.Equal(t, `no unit settled for 100s; running: Publish "below m" 90s phase "load"; `+
		`killed with process 1: Publish "persist m" after 13462s in phase "chains and key values"`, line)
}

// TestStatus_aDeadRunNotYetReopened: until a later process opens the run, the units of the last one stay running:
// nothing says it died (a status read of a run whose process is gone shows what it was doing).
func TestStatus_aDeadRunNotYetReopened(t *testing.T) {
	t0 := time.Date(2026, 12, 5, 19, 35, 0, 0, time.UTC)
	at := func(s int) *time.Time { x := t0.Add(time.Duration(s) * time.Second); return &x }
	out := writeLedger(t,
		LedgerRecord{Event: "opened", Start: at(0)},
		LedgerRecord{Event: "unit-started", Step: "Publish", Unit: "persist m", Start: at(38)},
	)
	snap, err := Status(out, t0.Add(100*time.Second))
	require.NoError(t, err)
	require.Equal(t, []RunningUnit{{Step: "Publish", Unit: "persist m", Elapsed: 62 * time.Second}}, snap.Running)
	require.Empty(t, snap.Killed)
}
