package run

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// growStep is a step of units that each grow in chunks of chunk bytes up to want[i] and return what they grew, the
// one unit asking past the step's budget stopping at it; a unit the ledger asks to yield returns the yield
// (capacity.ErrYield) as a publication run does, and the executor gives its growth back and runs its work again.
func growStep(t *testing.T, want []int64, chunk int64, panics int) Step {
	t.Helper()
	s := Step{Stage: model.StagePublish, Memory: capacity.QuestionMemory}
	for i, w := range want {
		name := fmt.Sprintf("grow %d", i)
		s.Units = append(s.Units, Spec{
			ID:           UnitID{Step: model.StagePublish, Kind: UnitGeneration, Name: name},
			Key:          func([]Result) (Key, error) { return KeyOf([]byte(name)), nil },
			StopAtBudget: true,
			Work: func(ctx context.Context, u Unit, _ []Result) ([]byte, error) {
				var grown int64
				for grown < w {
					if err := u.Grow(ctx, chunk); err != nil {
						return nil, err
					}
					grown += chunk
					if i == panics && grown >= w/2 {
						panic("a defect halfway through its growth")
					}
				}
				if err := u.Shrink(grown); err != nil {
					return nil, err
				}
				return []byte(fmt.Sprint(grown)), nil
			},
		})
	}
	return s
}

// outcome is a result's state, output and failure reason and limit: what width must not change.
func outcome(r Result) string {
	if r.Err != nil {
		return fmt.Sprintf("%v %v %v %s", r.State, r.Err.Class, r.Err.Reason, r.Err.Limit)
	}
	return fmt.Sprintf("%v %s", r.State, r.Output)
}

// TestGrow_pastTheBudgetStopsTheUnit: a unit that stops at its budget (Spec.StopAtBudget) asking to grow past its
// step's whole budget stops there, irreducible: it
// fails alone with reason Budget naming the limit (transient: a larger claim stops causing it), the step's units never
// hold more than the budget, the stop is a recorded-open limit hit, and the other units settle. The outcomes are the
// same at widths 1, 2, 4 and 8: a unit the ledger asks to yield runs its work again, never stops (a yield was
// a stop, and at width 4 a budget/8 and a budget/4 unit stopped beside the one asking past the budget). Before, the
// ledger forced the Grow and the unit grew on alone past the claim.
func TestGrow_pastTheBudgetStopsTheUnit(t *testing.T) {
	var got [][]string
	for _, width := range []int{1, 2, 4, 8} {
		cfg := testConfig(t, t.TempDir())
		cfg.Width = width
		e := open(t, cfg, ModeRun)
		budget := e.lim.Value(capacity.QuestionMemory)
		chunk := budget / 64
		res, err := e.Step(context.Background(), growStep(t, []int64{budget / 8, 2 * budget, budget / 8, budget / 4}, chunk, -1))
		require.NoError(t, err)
		rep, err := e.Close(OutcomeCompleted)
		require.NoError(t, err)
		var out []string
		for _, r := range res {
			out = append(out, outcome(r))
		}
		got = append(got, out)
		require.Equal(t, StateFailed, res[1].State, "width %d", width)
		require.Equal(t, model.ReasonBudget, res[1].Err.Reason)
		require.Equal(t, ClassTransient, res[1].Err.Class)
		require.Equal(t, "QuestionMemory", res[1].Err.Limit)
		require.LessOrEqual(t, rep.ChargedPeak, budget, "width %d: the step's units held more than its budget", width)
		require.Len(t, rep.Steps, 1)
		require.Equal(t, 1, rep.Steps[0].LimitHits["QuestionMemory "+OutcomeRecordedOpen.String()], "width %d: %v", width, out)
		require.Zero(t, rep.Steps[0].LimitHits["QuestionMemory "+OutcomeRanAlone.String()], "width %d", width)
		require.Empty(t, Systemic(rep, e.lim), "width %d: a generation unit stopped at its budget makes no run systemic", width)
	}
	for i := range got[1:] {
		require.Equal(t, got[0], got[i+1], "width 1 and width %d settle the same", []int{2, 4, 8}[i])
	}
}

// TestGrow_cancelledWhileAsking: a Grow waiting for room ends with the context's error and leaves nothing asked: a
// later Grow within the budget is not refused for it.
func TestGrow_cancelledWhileAsking(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	e := open(t, cfg, ModeRun)
	ctx, cancel := context.WithCancel(context.Background())
	var asked atomic.Int64
	mem := waits{asked: &asked}
	h := &handle{exec: e, id: UnitID{Step: model.StagePublish, Kind: UnitGeneration, Name: "below g"}, work: map[capacity.LimitID]int64{},
		mem: mem, memory: capacity.QuestionMemory, budget: e.lim.Value(capacity.QuestionMemory), stop: true}
	n := h.budget * 3 / 4
	_, wait := capacity.Start(context.Background(), "grow under test", func(context.Context) error { return h.Grow(ctx, n) })
	for asked.Load() == 0 {
		runtime.Gosched()
	}
	cancel()
	require.ErrorIs(t, wait(), context.Canceled)
	require.Zero(t, h.asking)
	require.Zero(t, h.grown)
	mem.free = true
	h.mem = mem
	require.NoError(t, h.Grow(context.Background(), n), "nothing of the cancelled ask is held")
}

// TestGrow_panicReturnsTheGrowth: a unit that panics after growing fails alone (internal) and its growth is returned;
// the step's other units settle as they do without it, at width 1 and 4.
func TestGrow_panicReturnsTheGrowth(t *testing.T) {
	for _, width := range []int{1, 4} {
		cfg := testConfig(t, t.TempDir())
		cfg.Width = width
		e := open(t, cfg, ModeRun)
		budget := e.lim.Value(capacity.QuestionMemory)
		res, err := e.Step(context.Background(), growStep(t, []int64{budget / 4, budget / 2, budget / 4}, budget/64, 1))
		require.NoError(t, err)
		require.Equal(t, StateDone, res[0].State)
		require.Equal(t, StateFailed, res[1].State)
		require.Equal(t, ClassInternal, res[1].Err.Class)
		require.Equal(t, StateDone, res[2].State)
		rep, err := e.Close(OutcomeCompleted)
		require.NoError(t, err)
		require.LessOrEqual(t, rep.ChargedPeak, budget)
		require.Equal(t, []string{"Publish: repository-wide unit grow 1 failed"}, Systemic(rep, e.lim), "control: a defect of a generation unit is systemic")
	}
}

// waits is a ledger whose Grow waits for its context unless free.
type waits struct {
	asked *atomic.Int64
	free  bool
}

func (w waits) Grow(ctx context.Context, n int64) (bool, error) {
	if w.free {
		return false, nil
	}
	w.asked.Add(n)
	<-ctx.Done()
	return false, ctx.Err()
}

func (w waits) GrowOrSplit(ctx context.Context, n int64) error {
	_, err := w.Grow(ctx, n)
	return err
}

func (waits) Shrink(int64) error { return errors.New("waits: nothing was grown") }

// TestGrow_yieldRunsTheWorkAgain: a unit the ledger asks to yield has its growth given back and its work run
// again, from the start, until an attempt returns; its result is the one it gives with no yield, and each yield is a
// recorded LimitHit (OutcomeYielded). A run cancelled while its unit keeps yielding ends with the context's error, the
// unit pending, nothing of its growth held: the attempts stop.
func TestGrow_yieldRunsTheWorkAgain(t *testing.T) {
	for _, mode := range []string{"yields twice", "cancelled"} {
		t.Run(mode, func(t *testing.T) {
			cfg := testConfig(t, t.TempDir())
			cfg.Width = 4
			lim, err := capacity.Effective(cfg.Claim, cfg.Width)
			require.NoError(t, err)
			ctx, cancel := context.WithCancel(context.Background())
			defer cancel()
			var asks, ones atomic.Int64
			e, err := Open(cfg, lim, Options{Mode: ModeRun, Clock: newClock(), From: model.StageResolve, Yields: func(id UnitID) bool {
				if mode == "cancelled" {
					if asks.Add(1) == 5 {
						cancel()
					}
					return true
				}
				return id.Name == "grow 1" && ones.Add(1) <= 2 // grow 1's first two Grows
			}})
			require.NoError(t, err)
			budget := lim.Value(capacity.QuestionMemory)
			res, err := e.Step(ctx, growStep(t, []int64{budget / 8, budget / 4}, budget/64, -1))
			if mode == "cancelled" {
				require.ErrorIs(t, err, context.Canceled)
				_, err = e.Close(OutcomeCancelled)
				require.NoError(t, err)
				return
			}
			require.NoError(t, err)
			require.Equal(t, []string{fmt.Sprintf("done %d", budget/8), fmt.Sprintf("done %d", budget/4)},
				[]string{outcome(res[0]), outcome(res[1])})
			rep, err := e.Close(OutcomeCompleted)
			require.NoError(t, err)
			require.Equal(t, 2, rep.Steps[0].LimitHits["QuestionMemory "+OutcomeYielded.String()])
			require.LessOrEqual(t, rep.ChargedPeak, budget)
		})
	}
}
