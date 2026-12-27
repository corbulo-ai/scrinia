package run

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestClose_writesUnfinishedProfiles: a run cancelled while a unit is in its second phase writes that unit's profile
// to the report at close: its first phase, its second measured to the close and stated open, each line marked
// unfinished. A unit that settled before writes nothing there: its profile is its own to write.
func TestClose_writesUnfinishedProfiles(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	lim, err := capacity.Effective(cfg.Claim, cfg.Width)
	require.NoError(t, err)
	t0 := time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)
	clock := &setClock{t: t0}
	e, err := Open(cfg, lim, Options{Mode: ModeRun, Clock: clock})
	require.NoError(t, err)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	key := func(name string) func([]Result) (Key, error) {
		return func([]Result) (Key, error) { return KeyOf([]byte(name)), nil }
	}
	settles := func(_ context.Context, u Unit, _ []Result) ([]byte, error) {
		p := NewProfile(e.Now)
		e.UnitProfile(u.ID(), p)
		p.Phase("only")()
		return []byte("settled"), nil
	}
	blocks := func(ctx context.Context, u Unit, _ []Result) ([]byte, error) {
		p := NewProfile(e.Now)
		e.UnitProfile(u.ID(), p)
		end := p.Phase("first")
		clock.set(t0.Add(2 * time.Second))
		end()
		p.Phase("second") // never ends: the run is cancelled in it
		p.Question("v:1", 3*time.Second, 7)
		clock.set(t0.Add(10 * time.Second))
		cancel()
		<-ctx.Done()
		return nil, ctx.Err()
	}
	_, err = e.Step(ctx, Step{Stage: model.StagePublish, Memory: capacity.QuestionMemory, Units: []Spec{
		{ID: UnitID{Step: model.StagePublish, Kind: UnitGeneration, Name: "settles g"}, Key: key("settles"), Work: settles},
		{ID: UnitID{Step: model.StagePublish, Kind: UnitGeneration, Name: "below g"}, Key: key("below"), Work: blocks, Deps: []int{0}},
	}})
	require.ErrorIs(t, err, context.Canceled)
	rep, err := e.Close(OutcomeCancelled)
	require.NoError(t, err)
	got := map[string]int64{}
	for _, c := range rep.Coverage {
		require.NotContains(t, c.Label, "settles g", "a settled unit's profile is its own to write")
		if strings.HasSuffix(c.Label, "(unfinished at close)") && !strings.Contains(c.Label, "cpu") {
			got[c.Label] = c.N
		}
	}
	require.Equal(t, map[string]int64{
		"below g run phase first wall microseconds (unfinished at close)":       2_000_000,
		"below g run phase second wall microseconds (unfinished at close)":      8_000_000,
		"below g run phase second open (unfinished at close)":                   1,
		"below g run questions (unfinished at close)":                           1,
		"below g run question steps (unfinished at close)":                      7,
		"below g run slowest question 1 v:1 microseconds (unfinished at close)": 3_000_000,
		"below g run slowest question 1 v:1 steps (unfinished at close)":        7,
	}, got)
	require.Contains(t, rep.Text(), "below g run phase second wall microseconds (unfinished at close)")
}
