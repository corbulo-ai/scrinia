package run

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestReadLedger_sameAsStatus: ReadLedger yields the records a status read folds, in order, and stops where it stops:
// at a line not yet whole (a writer mid-line), whose record a later read yields once it is.
func TestReadLedger_sameAsStatus(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	e := open(t, cfg, ModeRun)
	runStep(t, e, newPlan(3, true).step())
	_, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	path := filepath.Join(cfg.Out, "ledger.jsonl")
	whole, err := os.ReadFile(path)
	require.NoError(t, err)
	extra, err := encodeLine(LedgerRecord{Seq: 999, Event: "opened"})
	require.NoError(t, err)
	require.NoError(t, os.WriteFile(path, append(whole, extra[:len(extra)/2]...), 0o644)) // a writer mid-line

	read := func() []LedgerRecord {
		var out []LedgerRecord
		for r, err := range ReadLedger(cfg.Out) {
			require.NoError(t, err)
			out = append(out, r)
		}
		return out
	}
	got := read()
	sr := NewStatusReader(cfg.Out)
	folded, err := sr.next()
	require.NoError(t, err)
	require.Equal(t, folded, got)
	require.Equal(t, "closed", got[len(got)-1].Event, "the half-written line is not yielded")

	require.NoError(t, os.WriteFile(path, append(whole, extra...), 0o644)) // the line is whole now
	got = read()
	require.Equal(t, int64(999), got[len(got)-1].Seq)
	more, err := sr.next()
	require.NoError(t, err)
	require.Equal(t, []LedgerRecord{got[len(got)-1]}, more, "the status read resumes at the line it stopped at")

	empty := t.TempDir()
	for _, err := range ReadLedger(empty) {
		require.NoError(t, err)
		t.Fatal("a run directory with no ledger yields nothing")
	}
}
