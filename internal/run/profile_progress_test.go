package run

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// TestProfile_progress: a long phase's progress over its items is stated through the unit's announcement as
// "<phase> <done>/<total>: <item>", at most once per ProgressEvery of the profile's clock (the first item at once),
// and never adds a phase row; a cancelled context stops the phase at its next item.
func TestProfile_progress(t *testing.T) {
	var now time.Time
	p := NewProfile(func() time.Time { return now })
	var said []string
	p.Announce(func(s string) { said = append(said, s) })
	end := p.Phase("chains and key values")
	ctx, cancel := context.WithCancel(context.Background())
	pr := p.Progress(ctx, "chains and key values", 5)
	for i, at := range []time.Duration{0, 3 * time.Second, ProgressEvery, ProgressEvery + time.Second, 2*ProgressEvery + time.Second} {
		now = time.Unix(0, 0).Add(at)
		require.NoError(t, pr.Item(func() (string, error) { return []string{"a", "b", "c", "d", "e"}[i], nil }))
	}
	end()
	require.Equal(t, []string{"chains and key values", "chains and key values 1/5: a", "chains and key values 3/5: c",
		"chains and key values 5/5: e"}, said)
	require.Len(t, p.Phases(), 1, "progress adds no phase")

	cancel()
	require.ErrorIs(t, pr.Item(func() (string, error) { return "f", nil }), context.Canceled)

	naming := errors.New("no name")
	now = now.Add(time.Hour)
	require.ErrorIs(t, p.Progress(context.Background(), "x", 1).Item(func() (string, error) { return "", naming }), naming,
		"an item that cannot be named fails loudly")

	var nilProfile *Profile
	require.NoError(t, nilProfile.Progress(context.Background(), "x", 1).Item(func() (string, error) { return "", naming }),
		"without a profile only the context is checked: nothing is named")
	require.ErrorIs(t, nilProfile.Progress(ctx, "x", 1).Item(nil), context.Canceled)
}
