package indexer

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/run"
)

// KeptLedgerName is the file a kept run record holds its run's ledger in: the ledger compressed (KeepLedger).
const KeptLedgerName = run.KeptLedgerName

// LedgerName is the ledger file of a run directory, the one a run appends to.
const LedgerName = run.LedgerName

// KeepLedger writes the ledger of run directory src into directory dst compressed (KeptLedgerName), as a run's kept
// record holds it; the operator programs read it as they read a run's. A run directory with no ledger
// keeps nothing. It returns the ledger's size and the kept file's.
func KeepLedger(src, dst string) (size, kept int64, err error) {
	size, kept, err = run.KeepLedger(src, dst)
	if err != nil {
		return 0, 0, fmt.Errorf("indexer: %w", err)
	}
	return size, kept, nil
}
