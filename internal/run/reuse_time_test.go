package run

import (
	"os"
	"path/filepath"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/stretchr/testify/require"
)

// A unit's reuse decision (its key, the cache lookup and its Reuse check, which looks its blobs up in the store) is
// timed and reported per step as reuse, apart from busy, the work of the units that ran: a run whose units are all
// reused but whose checks are slow names the time in its step row instead of leaving a gap between wall and busy.
func TestReport_reuseTimeIsItsOwnColumn(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	p := newPlan(6, false)
	e := open(t, cfg, ModeRun)
	runStep(t, e, p.step())
	_, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)

	clock := newClock()
	lim, err := capacity.Effective(cfg.Claim, cfg.Width)
	require.NoError(t, err)
	e, err = Open(cfg, lim, Options{Mode: ModeRun, Clock: clock})
	require.NoError(t, err)
	s := p.step()
	for i := range s.Units {
		s.Units[i].Reuse = func([]byte) (ReuseCheck, error) {
			clock.mu.Lock()
			clock.t = clock.t.Add(time.Second) // a slow store check
			clock.mu.Unlock()
			return Held(nil), nil
		}
	}
	require.Equal(t, map[State]int{StateReused: 6}, states(runStep(t, e, s)))
	r, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Zero(t, r.Steps[0].Busy, "no unit ran")
	require.GreaterOrEqual(t, r.Steps[0].Reuse, 6*time.Second, "every unit's check is the step's reuse time")

	text, err := os.ReadFile(filepath.Join(cfg.Out, "report.txt"))
	require.NoError(t, err)
	header := strings.Fields(strings.Split(string(text), "\n")[1])
	require.Contains(t, header, "reuse")
}

// A unit whose cached output its Reuse refuses because a blob the output names is gone (the store was swept under it)
// runs again and is counted as refused, in the step's report and its text: reuse inputs a sweep destroyed are named by
// the next run instead of showing only as units done. One whose check found an input outside its key changed (a
// catalogue rule: ReuseStale) runs again too, and is no refusal.
func TestReport_refusedReuseIsNamed(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	p := newPlan(4, false)
	e := open(t, cfg, ModeRun)
	runStep(t, e, p.step())
	_, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)

	e = open(t, cfg, ModeRun)
	s := p.step()
	for i := range s.Units {
		s.Units[i].Reuse = func([]byte) (ReuseCheck, error) {
			switch i {
			case 1:
				return GoneUnless(false, nil), nil
			case 3:
				return StaleUnless(false), nil
			}
			return Held(nil), nil
		}
	}
	require.Equal(t, map[State]int{StateReused: 2, StateDone: 2}, states(runStep(t, e, s)))
	r, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, 1, r.Steps[0].Refused, "only the unit whose blob is gone is refused")
	text, err := os.ReadFile(filepath.Join(cfg.Out, "report.txt"))
	require.NoError(t, err)
	require.Contains(t, string(text), "refused Resolve: 1 units ran again")
}

// A Reuse check that found the output's blobs stored hands them on (ReuseCheck.Holds): the reused unit's holds are
// those, and its Holds, which would read the output's blobs again (a link unit reopens its portion blob), is not
// called; a unit that runs computes them with Holds.
func TestRun_reuseHandsOnTheBlobsItChecked(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	p := newPlan(3, false)
	var holdsCalls atomic.Int64
	held := [][32]byte{{1}}
	withHolds := func(s Step) Step {
		for i := range s.Units {
			s.Units[i].Holds = func([]byte) ([][32]byte, error) { holdsCalls.Add(1); return held, nil }
			s.Units[i].Reuse = func([]byte) (ReuseCheck, error) { return Held(held), nil }
		}
		return s
	}
	e := open(t, cfg, ModeRun)
	runStep(t, e, withHolds(p.step()))
	_, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, int64(3), holdsCalls.Load(), "a unit that ran computes its holds")

	holdsCalls.Store(0)
	e = open(t, cfg, ModeRun)
	require.Equal(t, map[State]int{StateReused: 3}, states(runStep(t, e, withHolds(p.step()))))
	var got [][][32]byte
	require.NoError(t, e.EachOutput(func(_ model.Stage, _ Key, _ []byte, holds [][32]byte) error {
		got = append(got, holds)
		return nil
	}))
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Zero(t, holdsCalls.Load(), "a reused unit's holds are its check's")
	require.Equal(t, [][][32]byte{held, held, held}, got)
}
