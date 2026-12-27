package lang

import (
	"errors"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// hitsUnit records the limits a fuse reports.
type hitsUnit struct {
	partsUnit
	hits []run.LimitOutcome
}

func (u *hitsUnit) LimitHit(l capacity.LimitID, o run.LimitOutcome) {
	if l != capacity.MaxOpsPerCallable {
		panic("unexpected limit")
	}
	u.hits = append(u.hits, o)
}

func TestFuseTripsOnceAtItsLimit(t *testing.T) {
	ru := &hitsUnit{}
	c := NewCounters()
	f := NewFuse(5)
	require.False(t, f.Over(4, ru, &c), "below the limit")
	require.False(t, f.Tripped())
	require.Empty(t, ru.hits)
	require.Zero(t, c.Truncated)

	require.True(t, f.Over(5, ru, &c), "at the limit")
	require.True(t, f.Over(0, ru, &c), "once tripped it stays tripped")
	require.True(t, f.Tripped())
	require.Equal(t, int64(1), c.Truncated, "one truncated callable per trip")
	require.Equal(t, []run.LimitOutcome{run.OutcomeFuseDefect}, ru.hits, "reported once, as a fuse defect")
}

func TestFuseFailure(t *testing.T) {
	var ue *run.UnitError
	require.True(t, errors.As(FuseFailure("p.f", 40), &ue))
	require.Equal(t, model.ReasonBudget, ue.Reason)
	require.Equal(t, run.ClassInternal, ue.Class)
	require.Contains(t, ue.Message, "p.f: the translation passed the MaxOpsPerCallable fuse (40 ops)")
}

func TestSettleFused(t *testing.T) {
	id, key := run.UnitID{Name: "p.f"}, run.Key{1}
	absent := func() ([]byte, error) { return []byte("absent"), nil }
	tests := []struct {
		name     string
		res      run.Result
		want     run.Result
		failures int64
	}{
		{"a settled sub-unit is kept", run.Result{ID: id, Key: key, State: run.StateDone, Output: []byte("x")},
			run.Result{ID: id, Key: key, State: run.StateDone, Output: []byte("x")}, 0},
		{"another failure is kept (counted where it is settled)",
			run.Result{ID: id, Key: key, State: run.StateFailed, Err: &run.UnitError{Reason: model.ReasonInternalFailure}},
			run.Result{ID: id, Key: key, State: run.StateFailed, Err: &run.UnitError{Reason: model.ReasonInternalFailure}}, 0},
		{"a fuse failure is settled as its Absent fragment",
			run.Result{ID: id, Key: key, State: run.StateFailed, Err: &run.UnitError{Reason: model.ReasonBudget}},
			run.Result{ID: id, Key: key, State: run.StateDone, Output: []byte("absent")}, 1},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := NewCounters()
			got, err := c.SettleFused(tt.res, absent)
			require.NoError(t, err)
			require.Equal(t, tt.want, got)
			require.Equal(t, tt.failures, c.Calls[TranslateFailures])
		})
	}
	c := NewCounters()
	boom := errors.New("boom")
	_, err := c.SettleFused(run.Result{State: run.StateFailed, Err: &run.UnitError{Reason: model.ReasonBudget}},
		func() ([]byte, error) { return nil, boom })
	require.ErrorIs(t, err, boom, "a failure building the Absent fragment stops the unit")
}
