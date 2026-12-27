package capacity

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// charging is m.Charge(ctx, n) started on its own goroutine, its error delivered when it returns.
func charging(ctx context.Context, m *Meter, n int64) <-chan error {
	done := make(chan error, 1)
	go func() { done <- m.Charge(ctx, n) }()
	return done
}

// waitingFor blocks until n charges of ledger a wait for room.
func waitingFor(t *testing.T, a *Answers, n int) {
	t.Helper()
	a.mu.Lock()
	defer a.mu.Unlock()
	for a.waiting < n {
		a.cond.Wait()
	}
}

// TestAnswers_chargeOverOnlyTheTotalWaits: a charge that keeps its unit within its share but takes every
// unit's answers over the budget waits for room, and is charged once the units holding the budget release it: the
// unit over its share is the one holding the room, not the one asking for it. Before, the charge failed over the
// share (the large project: 58 of 91 detectors failed over the claim, cheap ones among them, while a few heavy ones
// held the budget). A charge over the unit's own share when the budget is full fails: that unit is the one named.
func TestAnswers_chargeOverOnlyTheTotalWaits(t *testing.T) {
	ctx := context.Background()
	a, err := NewAnswers(100)
	require.NoError(t, err)
	heavy, err := a.Meter("heavy", 50)
	require.NoError(t, err)
	light, err := a.Meter("light", 50)
	require.NoError(t, err)
	require.NoError(t, heavy.Charge(ctx, 80), "under the budget a unit holds what it reads, past its share")
	require.NoError(t, light.Charge(ctx, 20))

	waits := charging(ctx, light, 10)
	waitingFor(t, a, 1)
	err = heavy.Charge(ctx, 1)
	require.True(t, errors.Is(err, ErrOverShare), "the budget full, the unit over its share is named: %v", err)
	require.Equal(t, int64(80), heavy.Held(), "a failed charge charges nothing")
	heavy.Release(80)
	heavy.Close()
	require.NoError(t, <-waits, "the charge within its share is charged once the room is released")
	require.Equal(t, int64(30), light.Held())
	require.Equal(t, int64(30), a.Held())
	require.Equal(t, int64(100), a.Peak())

	cancelled, cancel := context.WithCancel(ctx)
	full, err := a.Meter("full", 50)
	require.NoError(t, err)
	require.NoError(t, full.Charge(ctx, 70))
	waits = charging(cancelled, light, 10)
	waitingFor(t, a, 1)
	cancel()
	require.ErrorIs(t, <-waits, context.Canceled, "a waiting charge ends with its context")
	require.Equal(t, int64(30), light.Held())
}

// TestAnswers_sharesNeverSumPastTheBudget: the shares of the units open at once never sum past the budget.
// Four units of a 50-byte share each on a 100-byte budget hold 25 bytes each when the budget is full: a unit within 50
// and over 25 is over its share and is named, so the units within theirs never wait on one another. Before, every
// unit kept its 50 bytes while more of them ran than the budget holds (a run's detectors past their time slices
// beside the ones that took their slots): together they were over the budget though each was within its share.
func TestAnswers_sharesNeverSumPastTheBudget(t *testing.T) {
	ctx := context.Background()
	a, err := NewAnswers(100)
	require.NoError(t, err)
	var ms []*Meter
	for _, name := range []string{"m1", "m2", "m3", "m4"} {
		m, err := a.Meter(name, 50)
		require.NoError(t, err)
		ms = append(ms, m)
	}
	for _, m := range ms[:3] {
		require.NoError(t, m.Charge(ctx, 30))
	}
	require.NoError(t, ms[3].Charge(ctx, 10))
	waits := charging(ctx, ms[3], 1) // 11 of its 25: within its share
	waitingFor(t, a, 1)
	err = ms[0].Charge(ctx, 1) // 31 of its 25 (its 50 shared by four)
	require.True(t, errors.Is(err, ErrOverShare), "within its own 50, over its 25: %v", err)
	ms[0].Release(30)
	ms[0].Close()
	require.NoError(t, <-waits)
	require.LessOrEqual(t, a.Peak(), a.Budget())
}

// TestAnswers_aloneOpensBesideTheOthers: a unit run alone opens at once beside what the other units hold,
// with the whole budget as its share, and the others' charges that fit are charged beside it. When it needs room the
// others hold it waits, and while it waits another unit that needs more is named over its share: the others only give
// room back, so the unit run alone gets it. One over the whole budget fails, over its share. Before, it waited until no
// other unit held any charge (a unit past its slice holding answers kept it waiting until the run's deadline), and
// every other unit's charge waited for it to close.
func TestAnswers_aloneOpensBesideTheOthers(t *testing.T) {
	ctx := context.Background()
	a, err := NewAnswers(100)
	require.NoError(t, err)
	other, err := a.Meter("other", 50)
	require.NoError(t, err)
	require.NoError(t, other.Charge(ctx, 10))

	opening, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	alone, err := a.Alone(opening, "alone")
	require.NoError(t, err, "it opens beside the other unit's charge")
	require.Equal(t, a.Budget(), alone.Share())
	require.NoError(t, other.Charge(ctx, 5), "a charge that fits is charged beside the unit run alone")
	require.NoError(t, alone.Charge(ctx, 85), "the budget minus what the other holds")

	waits := charging(ctx, alone, 10) // within the whole budget: it waits for the room the other holds
	waitingFor(t, a, 1)
	err = other.Charge(ctx, 1)
	require.True(t, errors.Is(err, ErrOverShare), "the unit run alone waits: the one that needs more is named: %v", err)
	require.Equal(t, int64(15), other.Held(), "a failed charge charges nothing")
	other.Release(15)
	other.Close()
	require.NoError(t, <-waits, "the room the other gave back is the unit run alone's")
	require.Equal(t, int64(95), alone.Held())
	err = alone.Charge(ctx, 6)
	require.True(t, errors.Is(err, ErrOverShare), "over the whole budget: %v", err)
	require.LessOrEqual(t, a.Peak(), a.Budget())

	second := make(chan error, 1)
	go func() {
		m, err := a.Alone(ctx, "second")
		if err == nil {
			m.Close()
		}
		second <- err
	}()
	waitingFor(t, a, 1)
	select {
	case err := <-second:
		t.Fatalf("a second unit run alone opened beside the first: %v", err)
	default:
	}
	alone.Release(95)
	alone.Close()
	require.NoError(t, <-second, "the next unit run alone opens once the first closed")
}
