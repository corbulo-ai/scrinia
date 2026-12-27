package run

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/stretchr/testify/require"
)

func TestRun_resumeReusesEveryFinishedUnit(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	p := newPlan(6, true)
	e := open(t, cfg, ModeRun)
	first := runStep(t, e, p.step())
	r, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, map[State]int{StateDone: 6}, states(first))
	require.Equal(t, ExitClean, ExitCode(r, e.lim))

	e = open(t, cfg, ModeRun)
	second := runStep(t, e, p.step())
	r, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, map[State]int{StateReused: 6}, states(second))
	for i := range first {
		require.Equal(t, first[i].Output, second[i].Output)
		require.Equal(t, int64(1), p.calls[i].Load(), "unit %d ran again", i)
	}
	require.Equal(t, 6, r.Steps[0].Reused)
	require.InDelta(t, 1.0, r.Steps[0].HitRate, 1e-9)
	text, err := os.ReadFile(filepath.Join(cfg.Out, "report.txt"))
	require.NoError(t, err)
	require.Contains(t, string(text), "Resolve")
}

// What a unit's work wrote in its run (Unit.Wrote) is the Result's, never the output's: the unit that ran carries it,
// the same unit reused by a later run carries none, and its output is the same bytes either way. A counter that is
// no write of the run is refused.
func TestRun_wroteIsTheResultsNotTheOutputs(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	step := Step{Stage: model.StageLink, Memory: capacity.ResolveMemory, Units: []Spec{{
		ID: UnitID{Step: model.StageLink, Kind: UnitBuildUnit, Name: "writer"}, Cost: 1 << 20,
		Key: func([]Result) (Key, error) { return KeyOf([]byte("writer")), nil },
		Work: func(_ context.Context, u Unit, _ []Result) ([]byte, error) {
			if err := u.Wrote(CountLinkBlobsWritten, 3); err != nil {
				return nil, err
			}
			require.Error(t, u.Wrote(CountBodies, 1), "a count of the output's is no write of the run")
			return []byte("the output"), nil
		},
	}}}
	e := open(t, cfg, ModeRun)
	first := runStep(t, e, step)
	_, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, StateDone, first[0].State)
	require.Equal(t, Counts{{Counter: CountLinkBlobsWritten}: 3}, first[0].Wrote)

	e = open(t, cfg, ModeRun)
	second := runStep(t, e, step)
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, StateReused, second[0].State)
	require.Nil(t, second[0].Wrote, "a reused unit wrote nothing in this run")
	require.Equal(t, first[0].Output, second[0].Output)
}

func TestRun_failureClasses(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	p := newPlan(4, false)
	p.fail = func(i int) error {
		switch i {
		case 1:
			return Fail(ClassDeterministic, model.ReasonParseRecovery, "bad input")
		case 2:
			return Fail(ClassTransient, model.ReasonInternalFailure, "disk hiccup")
		case 3:
			panic("defect")
		}
		return nil
	}
	e := open(t, cfg, ModeRun)
	res := runStep(t, e, p.step())
	r, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, StateDone, res[0].State)
	require.Equal(t, ClassDeterministic, res[1].Err.Class)
	require.Equal(t, ClassTransient, res[2].Err.Class)
	require.Equal(t, ClassInternal, res[3].Err.Class)
	require.Contains(t, res[3].Err.Stack, "panic")
	require.Equal(t, "panic: defect", res[3].Err.Message, "the message is the panic value: the same wherever the code moves")
	require.Regexp(t, `(?m)^failed Resolve: \S+ internal/InternalFailure: panic: defect at \S+ \(executor_test\.\w+:\d+\)$`, r.Text(),
		"the report names the line that panicked")
	require.Equal(t, ExitUnitsFailed, ExitCode(r, e.lim))

	// Resume: deterministic and internal failures are cached (not re-run); the transient one runs again.
	e = open(t, cfg, ModeRun)
	res = runStep(t, e, p.step())
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, []int64{1, 1, 2, 1}, []int64{p.calls[0].Load(), p.calls[1].Load(), p.calls[2].Load(), p.calls[3].Load()})
	require.Equal(t, StateFailed, res[1].State)

	// Retry-failed re-runs the cached failures; the fixed defect now succeeds.
	p.fail = nil
	e = open(t, cfg, ModeRetryFailed)
	res = runStep(t, e, p.step())
	r, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, map[State]int{StateReused: 1, StateDone: 3}, states(res))
	require.Equal(t, ExitClean, ExitCode(r, e.lim))
}

func TestRun_systemicFailure(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	p := newPlan(10, false)
	p.fail = func(i int) error {
		if i < 9 {
			return Fail(ClassDeterministic, model.ReasonMissingDependency, "same cause")
		}
		return nil
	}
	e := open(t, cfg, ModeRun)
	runStep(t, e, p.step())
	r, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, ExitSystemic, ExitCode(r, e.lim))
	require.Equal(t, []string{"Resolve: deterministic/MissingDependency"}, Systemic(r, e.lim))
}

// Stored output is identical at width 1 and width 8, and at the smallest and a large claim (R6).
func TestRun_outputIndependentOfWidthAndClaim(t *testing.T) {
	var golden map[string]string
	for _, c := range []struct {
		width int
		claim int64
	}{{1, 256 << 20}, {8, 256 << 20}, {8, 64 << 30}} {
		cfg := testConfig(t, t.TempDir())
		cfg.Width, cfg.Claim = c.width, c.claim
		e := open(t, cfg, ModeRun)
		runStep(t, e, newPlan(20, false).step())
		_, err := e.Close(OutcomeCompleted)
		require.NoError(t, err)
		files := cacheFiles(t, cfg.Cache)
		if golden == nil {
			golden = files
			continue
		}
		require.Equal(t, golden, files)
	}
}

func TestRun_cancelThenResume(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	cfg.Width = 1
	p := newPlan(8, true)
	ctx, cancel := context.WithCancel(context.Background())
	p.block = func(ctx context.Context, i int) error {
		if i == 3 {
			cancel()
			return ctx.Err()
		}
		return nil
	}
	e := open(t, cfg, ModeRun)
	_, err := e.Step(ctx, p.step())
	require.True(t, errors.Is(err, context.Canceled), "%v", err)
	r, err := e.Close(OutcomeCancelled)
	require.NoError(t, err)
	require.Equal(t, ExitCancelled, ExitCode(r, e.lim))
	entries, err := os.ReadDir(cfg.Scratch)
	require.NoError(t, err)
	require.Empty(t, entries, "scratch is removed on cancel")

	p.block = nil
	e = open(t, cfg, ModeRun)
	res := runStep(t, e, p.step())
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, map[State]int{StateReused: 3, StateDone: 5}, states(res))

	clean := testConfig(t, t.TempDir())
	clean.Width = 1
	e = open(t, clean, ModeRun)
	runStep(t, e, newPlan(8, true).step())
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, cacheFiles(t, clean.Cache), cacheFiles(t, cfg.Cache))
}

func TestRun_tornLedgerTailIsRepaired(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	e := open(t, cfg, ModeRun)
	runStep(t, e, newPlan(3, false).step())
	_, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	path := filepath.Join(cfg.Out, "ledger.jsonl")
	f, err := os.OpenFile(path, os.O_APPEND|os.O_WRONLY, 0o644)
	require.NoError(t, err)
	_, err = f.WriteString(`{"crc":"00000000","r":{"seq":99,`)
	require.NoError(t, err)
	require.NoError(t, f.Close())

	e = open(t, cfg, ModeRun)
	runStep(t, e, newPlan(3, false).step())
	r, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, 1, r.LedgerRepaired)
	recs, _, dropped, err := readLedger(path)
	require.NoError(t, err)
	require.Zero(t, dropped)
	for i, rec := range recs {
		require.Equal(t, int64(i+1), rec.Seq)
	}
}

func TestRun_leaseAndIdentity(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	e := open(t, cfg, ModeRun)
	lim := e.lim
	_, err := Open(cfg, lim, Options{Mode: ModeRun, Clock: newClock()})
	require.ErrorIs(t, err, ErrInFlight)
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	other := cfg
	other.Commit = "c2"
	_, err = Open(other, lim, Options{Mode: ModeRun, Clock: newClock()})
	require.ErrorIs(t, err, ErrOtherRun)
}

func TestRun_fromStepAndPlan(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	p := newPlan(3, true)
	e := open(t, cfg, ModeRun)
	runStep(t, e, p.step())
	_, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)

	e = open(t, cfg, ModePlan)
	res := runStep(t, e, p.step())
	r, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, map[State]int{StateReused: 3}, states(res))
	require.Equal(t, 3, r.Steps[0].Reused)

	e = open(t, cfg, ModeFromStep)
	res = runStep(t, e, p.step())
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, map[State]int{StateDone: 3}, states(res))
	require.Equal(t, int64(2), p.calls[0].Load())

	fresh := testConfig(t, t.TempDir())
	e = open(t, fresh, ModePlan)
	res = runStep(t, e, newPlan(3, true).step())
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, map[State]int{StatePlanned: 3}, states(res))
	_, err = os.Stat(fresh.Out)
	require.True(t, os.IsNotExist(err), "plan writes nothing")
}

func TestStatus(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	e := open(t, cfg, ModeRun)
	runStep(t, e, newPlan(4, false).step())
	_, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	snap, err := Status(cfg.Out, newClock().Now())
	require.NoError(t, err)
	require.True(t, snap.Closed)
	require.Equal(t, "completed", snap.Outcome)
	require.Equal(t, []StepStatus{{Step: "Resolve", Done: 4}}, snap.Steps)
	require.Empty(t, snap.Running)
}

// TestRun_progressRecordsTheirTime: a unit's progress records (the phases it states, its sub-units' count) carry
// their time, so the ledger alone places a unit's phases and a long phase's position (a large project's below sat 90
// minutes on one statement, placed only by the worker's log).
func TestRun_progressRecordsTheirTime(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	e := open(t, cfg, ModeRun)
	p := newPlan(1, false)
	s := p.step()
	work := s.Units[0].Work
	s.Units[0].Work = func(ctx context.Context, u Unit, deps []Result) ([]byte, error) {
		e.UnitPhase(u.ID(), "a phase")
		sub := UnitID{Step: u.ID().Step, Kind: UnitBuildUnit, Name: "a sub-unit"}
		if _, err := u.Sub(sub, KeyOf([]byte("a sub-unit")), func() ([]byte, error) { return []byte{1}, nil }); err != nil {
			return nil, err
		}
		return work(ctx, u, deps)
	}
	runStep(t, e, s)
	_, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	recs, _, _, err := readLedger(filepath.Join(cfg.Out, "ledger.jsonl"))
	require.NoError(t, err)
	stated := 0
	for _, rec := range recs {
		if rec.Event == "progress" {
			require.NotNil(t, rec.At, "progress record %d has its time", rec.Seq)
			require.False(t, rec.At.IsZero())
			stated++
		}
	}
	require.Equal(t, 2, stated, "the phase and the sub-unit count")
}
