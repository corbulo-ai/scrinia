package capacity

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestWindow_entersInOrderWithinTheBudget: entries enter in index order, an entry waits while the entries in flight
// hold the room it needs and enters once one commits, a commit's kept bytes stay charged, an entry alone whose
// estimate is more than the room left runs in that room, and an entry waiting ends with its context. Only a commit
// keeping more than the budget asks the unit's grow past it, which stops the unit.
func TestWindow_entersInOrderWithinTheBudget(t *testing.T) {
	var charged int64
	grow := func(_ context.Context, n int64) error { charged += n; return nil }
	shrink := func(n int64) error { charged -= n; return nil }
	w, err := NewWindow(100, 10, grow, shrink)
	require.NoError(t, err)
	ctx := context.Background()
	type entered struct {
		n   int64
		err error
	}
	enter := func(ctx context.Context, i int, n int64) <-chan entered {
		c := make(chan entered, 1)
		go func() {
			got, err := w.Enter(ctx, i, n)
			c <- entered{got, err}
		}()
		return c
	}

	second := enter(ctx, 1, 40) // waits for entry 0 to enter, then for room
	n, err := w.Enter(ctx, 0, 40)
	require.NoError(t, err)
	require.Equal(t, int64(40), n)
	require.Equal(t, entered{40, nil}, <-second)
	require.Equal(t, int64(80), charged)

	third := enter(ctx, 2, 40)               // 90 + 40 > 100: waits for a commit
	require.NoError(t, w.Settle(ctx, 40, 5)) // entry 0 keeps 5: 10 + 5 + 40 = 55
	require.Equal(t, entered{40, nil}, <-third)
	require.Equal(t, int64(85), charged, "the unit is charged what it holds beyond its admitted cost")

	wctx, cancel := context.WithCancel(ctx)
	fourth := enter(wctx, 3, 40) // 95 + 40 > 100 with two in flight: waits
	cancel()
	require.ErrorIs(t, (<-fourth).err, context.Canceled)

	// alone, an entry estimated past the room left runs in that room
	w2, err := NewWindow(100, 10, grow, shrink)
	require.NoError(t, err)
	charged = 0
	n, err = w2.Enter(ctx, 0, 200)
	require.NoError(t, err)
	require.Equal(t, int64(90), n)
	require.NoError(t, w2.Settle(ctx, n, 30))
	require.Equal(t, int64(30), charged)

	// a commit keeping more than the budget holds asks the unit's grow, which stops the unit there
	stop := errors.New("past the budget")
	w3, err := NewWindow(100, 10, func(_ context.Context, n int64) error {
		if charged+n > 90 {
			return stop
		}
		charged += n
		return nil
	}, shrink)
	require.NoError(t, err)
	charged = 0
	n, err = w3.Enter(ctx, 0, 40)
	require.NoError(t, err)
	require.ErrorIs(t, w3.Settle(ctx, n, 120), stop)
}
