package capacity

import (
	"context"
	"errors"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestAnswers: every unit's charges stay within the budget; a charge over it fails for a unit over its share and
// charges nothing (a unit within its share waits: answers_wait_test.go), and the ledger keeps the most charged at
// once.
func TestAnswers(t *testing.T) {
	ctx := context.Background()
	a, err := NewAnswers(100)
	require.NoError(t, err)
	_, err = a.Meter("too wide", 101)
	require.Error(t, err)
	m1, err := a.Meter("one", 60)
	require.NoError(t, err)
	m2, err := a.Meter("two", 40)
	require.NoError(t, err)
	require.NoError(t, m1.Charge(ctx, 50))
	require.NoError(t, m2.Charge(ctx, 40))
	require.NoError(t, m1.Charge(ctx, 10), "within the budget")
	err = m1.Charge(ctx, 1)
	require.True(t, errors.Is(err, ErrOverShare), "%v", err)
	require.Equal(t, int64(60), m1.Held(), "a failed charge charges nothing")
	require.Equal(t, int64(100), a.Held())
	m1.Release(60)
	m2.Release(40)
	m1.Close()
	m2.Close()
	require.Zero(t, a.Held())
	require.Equal(t, int64(100), a.Peak())
	require.Error(t, m1.Charge(ctx, -1))
	_, err = NewAnswers(0)
	require.Error(t, err)
}
