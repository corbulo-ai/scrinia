package run

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"
)

// A kept run record holds its ledger compressed: KeepLedger writes it, ReadLedger reads the same records from it as
// from the run's own ledger, HasLedger finds either, and the kept ledger's mark equals the run directory's, read from
// its header, until the run's ledger changes. The kept file is a fraction of the ledger's size.
func TestKeepLedger_readsAsTheRunsLedger(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	e := open(t, cfg, ModeRun)
	runStep(t, e, newPlan(200, true).step())
	_, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	read := func(out string) []LedgerRecord {
		var recs []LedgerRecord
		for r, err := range ReadLedger(out) {
			require.NoError(t, err)
			recs = append(recs, r)
		}
		return recs
	}
	want := read(cfg.Out)
	require.Greater(t, len(want), 200)

	kept := filepath.Join(t.TempDir(), "run")
	size, keptSize, err := KeepLedger(cfg.Out, kept)
	require.NoError(t, err)
	st, err := os.Stat(filepath.Join(cfg.Out, LedgerName))
	require.NoError(t, err)
	require.Equal(t, st.Size(), size)
	require.Less(t, keptSize*4, size, "the kept ledger is compressed")
	require.NoFileExists(t, filepath.Join(kept, LedgerName), "only the compressed ledger is kept")

	require.Equal(t, want, read(kept))
	has, err := HasLedger(kept)
	require.NoError(t, err)
	require.True(t, has)

	runMark, err := LedgerMarkOf(cfg.Out)
	require.NoError(t, err)
	keptMark, err := LedgerMarkOf(kept)
	require.NoError(t, err)
	require.Equal(t, runMark, keptMark)
	f, err := os.OpenFile(filepath.Join(cfg.Out, LedgerName), os.O_APPEND|os.O_WRONLY, 0)
	require.NoError(t, err)
	line, err := encodeLine(LedgerRecord{Seq: 9999, Event: "opened"})
	require.NoError(t, err)
	_, err = f.Write(line)
	require.NoError(t, err)
	require.NoError(t, f.Close())
	runMark, err = LedgerMarkOf(cfg.Out)
	require.NoError(t, err)
	require.NotEqual(t, runMark, keptMark, "a ledger written since it was kept is another ledger")

	none := t.TempDir()
	size, keptSize, err = KeepLedger(none, filepath.Join(none, "kept"))
	require.NoError(t, err)
	require.Zero(t, size+keptSize, "a run directory with no ledger keeps nothing")
	has, err = HasLedger(none)
	require.NoError(t, err)
	require.False(t, has)
}
