package run

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// overBudget is a step's memory ledger on which every Grow is forced beyond the budget: a unit growing alone.
type overBudget struct{}

func (overBudget) Grow(context.Context, int64) (bool, error) { return true, nil }
func (overBudget) Shrink(int64) error                        { return nil }

func (overBudget) GrowOrSplit(context.Context, int64) error { return capacity.ErrOverBudget }

// ledgerEvents counts the ledger's records under out by event.
func ledgerEvents(t *testing.T, out string) (map[string]int, []LedgerRecord) {
	t.Helper()
	recs, _, _, err := readLedger(filepath.Join(out, "ledger.jsonl"))
	require.NoError(t, err)
	n := map[string]int{}
	for _, r := range recs {
		n[r.Event]++
	}
	return n, recs
}

// TestLimitHit_onceAUnitRanAlone: a unit forced beyond its budget on every Grow ran alone once: one limit-hit
// record, one OverClaim entry and one limit hit in the report, however often it grew (a unit grown 200,879 times put
// as many records in the ledger and named itself as often on one report line).
func TestLimitHit_onceAUnitRanAlone(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	e := open(t, cfg, ModeRun)
	id := UnitID{Step: model.StagePublish, Kind: UnitGeneration, Name: "below g"}
	h := &handle{exec: e, id: id, work: map[capacity.LimitID]int64{}, mem: overBudget{}, memory: capacity.ResolveMemory}
	for range 1000 {
		require.NoError(t, h.Grow(context.Background(), 1<<10))
	}
	rep, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	n, _ := ledgerEvents(t, cfg.Out)
	require.Equal(t, 1, n["limit-hit"])
	require.Len(t, rep.Steps, 1)
	require.Equal(t, []string{"below g"}, rep.Steps[0].OverClaim)
	require.Equal(t, map[string]int{e.lim.Get(capacity.ResolveMemory).Name + " ran-alone": 1}, rep.Steps[0].LimitHits)
}

// TestStopAtBudget_neverForced: a unit that stops at its budget is never forced past the ledger's free
// weight: on the ledger that would force every Grow, its first Grow fails it with a Budget failure naming the step's
// limit (stopped at its budget: recorded open, never systemic), it charges nothing, and no unit ran alone.
func TestStopAtBudget_neverForced(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	e := open(t, cfg, ModeRun)
	id := UnitID{Step: model.StagePublish, Kind: UnitGeneration, Name: "reach g"}
	h := &handle{exec: e, id: id, work: map[capacity.LimitID]int64{}, mem: overBudget{}, memory: capacity.QuestionMemory,
		stop: true, budget: e.lim.Value(capacity.QuestionMemory)}
	err := h.Grow(context.Background(), 1<<10)
	var ue *UnitError
	require.ErrorAs(t, err, &ue)
	require.Equal(t, model.ReasonBudget, ue.Reason)
	require.True(t, ue.StoppedAtBudget(), "the failure names the limit: %+v", ue)
	require.Zero(t, h.grown, "nothing is charged")
	rep, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Len(t, rep.Steps, 1)
	require.Empty(t, rep.Steps[0].OverClaim, "no unit ran alone")
	require.Equal(t, map[string]int{e.lim.Get(capacity.QuestionMemory).Name + " recorded-open": 1}, rep.Steps[0].LimitHits)
}

// TestLedger_unitChargedCoalesced: a unit's charges within one second are one unit-charged record, and the record
// written when it settles states its whole charge; the report's charged peak still folds every charge.
func TestLedger_unitChargedCoalesced(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	lim, err := capacity.Effective(cfg.Claim, cfg.Width)
	require.NoError(t, err)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := &setClock{t: t0}
	e, err := Open(cfg, lim, Options{Mode: ModeRun, Clock: clock})
	require.NoError(t, err)
	id := UnitID{Step: model.StagePublish, Kind: UnitGeneration, Name: "below g"}
	e.emit(UnitStarted{ID: id, Attempt: 1, At: t0})
	for i := range 10000 {
		clock.set(t0.Add(time.Duration(i) * 50 * time.Microsecond)) // 10,000 charges within 0.5 s
		e.emit(UnitCharged{ID: id, Bytes: 7})
	}
	e.emit(UnitFinished{ID: id, State: StateDone, Ran: true, Start: t0, End: clock.Now()})
	rep, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	n, recs := ledgerEvents(t, cfg.Out)
	require.LessOrEqual(t, n["unit-charged"], 2)
	var last LedgerRecord
	for _, r := range recs {
		if r.Event == "unit-charged" {
			last = r
		}
	}
	require.Equal(t, int64(7*10000), last.Charged)
	require.Equal(t, int64(7*10000), last.Peak)
	require.Equal(t, int64(7*10000), rep.ChargedPeak)
}

// TestLedger_unitChargedPeakBetweenRecords: a charge grown and returned between two records is stated by the next
// record's peak, and a second later a charge is written again.
func TestLedger_unitChargedPeakBetweenRecords(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	lim, err := capacity.Effective(cfg.Claim, cfg.Width)
	require.NoError(t, err)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := &setClock{t: t0}
	e, err := Open(cfg, lim, Options{Mode: ModeRun, Clock: clock})
	require.NoError(t, err)
	id := UnitID{Step: model.StagePublish, Kind: UnitGeneration, Name: "below g"}
	e.emit(UnitStarted{ID: id, Attempt: 1, At: t0})
	e.emit(UnitCharged{ID: id, Bytes: 10}) // written: 10
	clock.set(t0.Add(300 * time.Millisecond))
	e.emit(UnitCharged{ID: id, Bytes: 90}) // 100, not written
	e.emit(UnitCharged{ID: id, Bytes: -60})
	clock.set(t0.Add(1100 * time.Millisecond))
	e.emit(UnitCharged{ID: id, Bytes: -20}) // written: 20, peak 100
	clock.set(t0.Add(1200 * time.Millisecond))
	e.emit(UnitFinished{ID: id, State: StateDone, Ran: true, Start: t0, End: clock.Now()}) // nothing pending
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	_, recs := ledgerEvents(t, cfg.Out)
	var got [][2]int64
	for _, r := range recs {
		if r.Event == "unit-charged" {
			got = append(got, [2]int64{r.Charged, r.Peak})
		}
	}
	require.Equal(t, [][2]int64{{10, 10}, {20, 100}}, got)
}

// TestStatus_oldLedgerWithRunOnEveryRecord: the ledger states the run identity on its opened and closed records only,
// and a status read takes it from the opened record, both of a ledger written so and of one written before, which
// states it on every record.
func TestStatus_oldLedgerWithRunOnEveryRecord(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	e := open(t, cfg, ModeRun)
	runStep(t, e, newPlan(2, true).step())
	_, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	_, recs := ledgerEvents(t, cfg.Out)
	for _, r := range recs {
		if r.Event == "opened" || r.Event == "closed" {
			require.Equal(t, cfg.RunID(), r.Run, r.Event)
		} else {
			require.Empty(t, r.Run, "%s record #%d states the run", r.Event, r.Seq)
		}
	}
	snap, err := Status(cfg.Out, e.Now()) // the run's clock: no unit runs, so the time measures nothing
	require.NoError(t, err)
	require.Equal(t, cfg.RunID(), snap.Run)
	require.Equal(t, []StepStatus{{Step: "Resolve", Done: 2}}, snap.Steps)

	t0 := time.Date(2026, 12, 5, 19, 35, 0, 0, time.UTC)
	old := writeLedger(t, // states "run-1" on every record
		LedgerRecord{Event: "opened", Start: &t0},
		LedgerRecord{Event: "unit-started", Step: "Publish", Unit: "network m", Start: &t0},
		LedgerRecord{Event: "unit-finished", Step: "Publish", Unit: "network m", State: "done", End: &t0},
	)
	snap, err = Status(old, t0)
	require.NoError(t, err)
	require.Equal(t, "run-1", snap.Run)
	require.Equal(t, []StepStatus{{Step: "Publish", Done: 1}}, snap.Steps)
}
