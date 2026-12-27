package indexer

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// A run's memory claim is what its units may hold: a step's running units hold their estimated costs within 3/4 of
// the claim (capacity ResolveMemory, QuestionMemory), and the smallest claim is the working set of the process's own
// questions beside them (capacity HeldMemory). The functions below size a run's claim before it runs, from
// what the repository's previous run measured or, for a first run, from its source bytes. A claim below the need
// never fails a run: its units run narrower within it (a unit holds its cost; the step admits what fits).

// unitShareNum/unitShareDen is the share of a claim a step's running units may hold together (capacity
// ResolveMemory: 3/4).
const unitShareNum, unitShareDen = 3, 4

// PeakHeadroom is the factor a previous run's charged peak is multiplied by to size the next run of the repository.
// Stated, not measured: no two consecutive runs' typed peaks are recorded yet (the record starts with this claim),
// and a run after the project's cache was evicted runs every unit the previous run reused, so its peak can exceed the
// previous one by the units reused. 2 covers a cold run after a warm one that reused half its units' peak; a run
// above it is narrowed, never failed, and its own peak sizes the run after it.
const PeakHeadroom = 2

// filledShare is how close to its units' share of the claim a run's charged peak must be for the run to have filled
// its claim: a run that did charges whatever it is given (measured on the 32 GiB claim: Uniswap and Aave charged
// 24.6 GB, 95% of the 24 GiB share), so its peak says only that it needs at least the claim it had.
const filledNum, filledDen = 9, 10

// MinRunClaimBytes is the smallest claim a run accepts (capacity MinClaim).
func MinRunClaimBytes() int64 { return capacity.MinClaimBytes() }

// RunClaimFromPeak is the claim the next run of a repository needs, from its previous run's charged peak (Report.
// ChargedPeak) under the claim it ran with: the peak with PeakHeadroom, scaled from the units' share back to a whole
// claim, plus the smallest claim for the process's own questions. A run whose peak filled its units' share needs at
// least the claim it had (filled). The derivation names every number.
func RunClaimFromPeak(peak, claim int64) (need int64, filled bool, derivation string, err error) {
	if peak < 0 || claim < MinRunClaimBytes() {
		return 0, false, "", fmt.Errorf("a previous run's charged peak %d under claim %d", peak, claim)
	}
	share := claim / unitShareDen * unitShareNum
	if peak*filledDen >= share*filledNum {
		return claim, true, fmt.Sprintf("the previous run charged %d bytes, %d%% or more of its units' share (%d of its "+
			"%d-byte claim): it filled its claim, so it needs at least that claim", peak, 100*filledNum/filledDen, share, claim), nil
	}
	need = ceilDiv(peak*PeakHeadroom*unitShareDen, unitShareNum) + MinRunClaimBytes()
	return need, false, fmt.Sprintf("the previous run's charged peak %d bytes × headroom %d, over the units' share %d/%d of "+
		"a claim, plus the smallest claim %d for the process's own questions", peak, PeakHeadroom, unitShareNum, unitShareDen,
		MinRunClaimBytes()), nil
}

// RunClaimFromSource is the claim a first run of a repository needs, from the bytes of the source it reads: every
// source byte held at once at the most a unit holds per source byte (the larger of the measured resolve and syntax
// tree costs, capacity ResolveBytesPerSourceByte and SyntaxTreeBytesPerSourceByte), scaled from the units' share back
// to a whole claim, plus the smallest claim. It is an upper bound: units run a step's width at a time.
func RunClaimFromSource(sourceBytes int64) (need int64, derivation string, err error) {
	if sourceBytes < 0 {
		return 0, "", fmt.Errorf("negative source bytes %d", sourceBytes)
	}
	lim, err := capacity.Effective(MinRunClaimBytes(), 1)
	if err != nil {
		return 0, "", err
	}
	resolve, tree := lim.Value(capacity.ResolveBytesPerSourceByte), lim.Value(capacity.SyntaxTreeBytesPerSourceByte)
	perByte := max(resolve, tree)
	need = ceilDiv(sourceBytes*perByte*unitShareDen, unitShareNum) + MinRunClaimBytes()
	return need, fmt.Sprintf("%d source bytes × %d bytes per source byte (the larger of ResolveBytesPerSourceByte %d and "+
		"SyntaxTreeBytesPerSourceByte %d), over the units' share %d/%d of a claim, plus the smallest claim %d",
		sourceBytes, perByte, resolve, tree, unitShareNum, unitShareDen, MinRunClaimBytes()), nil
}

func ceilDiv(a, b int64) int64 { return (a + b - 1) / b }
