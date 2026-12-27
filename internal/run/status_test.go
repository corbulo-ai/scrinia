package run

import (
	"context"
	"sync"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// setClock reads the time the test sets.
type setClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *setClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *setClock) set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = t
}

// stallCheck is one Stalls.Check while the blocking unit runs: the time it is made at (seconds after the start)
// and the line it gives ("" for none).
type stallCheck struct {
	at   int
	want string
}

// TestStalls: unit "slow" (after "fast" settled at t0) blocks in its sub-units while the run's ledger is watched.
// No line is given before StallQuiet passes with nothing settled; then one line names the running unit, its
// running sub-unit and their seconds, and none again within StallQuiet; a sub-unit settling ends the stall, and the
// next line names the sub-unit running then.
func TestStalls(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	lim, err := capacity.Effective(cfg.Claim, cfg.Width)
	require.NoError(t, err)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := &setClock{t: t0}
	e, err := Open(cfg, lim, Options{Mode: ModeRun, Clock: clock})
	require.NoError(t, err)
	stalls := NewStalls(cfg.Out)
	var got []stallCheck
	checks := func(ats ...int) {
		for _, at := range ats {
			now := t0.Add(time.Duration(at) * time.Second)
			clock.set(now)
			line, ok, err := stalls.Check(now)
			require.NoError(t, err)
			require.Equal(t, ok, line != "")
			got = append(got, stallCheck{at: at, want: line})
		}
	}
	slow := func(_ context.Context, u Unit, _ []Result) ([]byte, error) {
		for _, sub := range []struct {
			name string
			at   []int
			end  int
		}{{"cycle one", []int{10, 31, 45}, 40}, {"cycle two", []int{65, 71}, 72}} {
			_, err := u.Sub(UnitID{Step: model.StageTranslate, Kind: UnitFunction, Name: sub.name}, KeyOf([]byte(sub.name)),
				func() ([]byte, error) {
					checks(sub.at...)
					clock.set(t0.Add(time.Duration(sub.end) * time.Second))
					return []byte("ok"), nil
				})
			if err != nil {
				return nil, err
			}
		}
		return []byte("slow"), nil
	}
	fast := func(context.Context, Unit, []Result) ([]byte, error) { return []byte("fast"), nil }
	key := func(name string) func([]Result) (Key, error) {
		return func([]Result) (Key, error) { return KeyOf([]byte(name)), nil }
	}
	runStep(t, e, Step{Stage: model.StageResolve, Memory: capacity.ResolveMemory, Units: []Spec{
		{ID: UnitID{Step: model.StageResolve, Kind: UnitBuildUnit, Name: "fast"}, Key: key("fast"), Work: fast},
		{ID: UnitID{Step: model.StageResolve, Kind: UnitBuildUnit, Name: "slow"}, Key: key("slow"), Work: slow, Deps: []int{0}},
	}})
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, []stallCheck{
		{at: 10},
		{at: 31, want: `no unit settled for 31s; running: Resolve "slow" 31s sub-unit "cycle one" 31s`},
		{at: 45},
		{at: 65},
		{at: 71, want: `no unit settled for 31s; running: Resolve "slow" 71s sub-unit "cycle two" 31s`},
	}, got)
	line, ok, err := stalls.Check(t0.Add(200 * time.Second))
	require.NoError(t, err)
	require.False(t, ok, "a closed run has no stall: %s", line)
}

// TestStatus_subUnits: a running sub-unit is its unit's, not a running unit of its own.
func TestStatus_subUnits(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	lim, err := capacity.Effective(cfg.Claim, cfg.Width)
	require.NoError(t, err)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := &setClock{t: t0}
	e, err := Open(cfg, lim, Options{Mode: ModeRun, Clock: clock})
	require.NoError(t, err)
	var snap Snapshot
	work := func(_ context.Context, u Unit, _ []Result) ([]byte, error) {
		clock.set(t0.Add(5 * time.Second))
		_, err := u.Sub(UnitID{Step: model.StageTranslate, Kind: UnitFunction, Name: "s"}, KeyOf([]byte("s")), func() ([]byte, error) {
			var err error
			snap, err = Status(cfg.Out, t0.Add(9*time.Second))
			return nil, err
		})
		return []byte("u"), err
	}
	runStep(t, e, Step{Stage: model.StageResolve, Memory: capacity.ResolveMemory, Units: []Spec{{
		ID: UnitID{Step: model.StageResolve, Kind: UnitBuildUnit, Name: "u"}, Work: work,
		Key: func([]Result) (Key, error) { return KeyOf([]byte("u")), nil }}}})
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, []RunningUnit{{Step: "Resolve", Unit: "u", Elapsed: 9 * time.Second, Sub: "s", SubElapsed: 4 * time.Second}}, snap.Running)
	require.Equal(t, []StepStatus{{Step: "Resolve", Running: 1}, {Step: "Translate"}}, snap.Steps)
}
