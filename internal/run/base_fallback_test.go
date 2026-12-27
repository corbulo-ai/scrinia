package run

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// mapBase is a Base over outputs held by step and key.
type mapBase map[StageKey][]byte

func (b mapBase) Output(stage model.Stage, key Key) ([]byte, bool, error) {
	out, ok := b[StageKey{stage, key}]
	return out, ok, nil
}

// A unit whose cached output names a blob a sweep removed (its Reuse: ReuseGone) is reused from the base generation's
// output of the same key when that one holds, instead of running again refused: a pull request's re-review finds the
// cache entries of its previous head, whose generation was dropped, while the main line still holds the outputs.
// With no base output for the key, or one that does not hold either, the unit runs again and is refused, as before.
func TestRun_sweptOutputFallsBackToTheBase(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	p := newPlan(3, false)
	e := open(t, cfg, ModeRun)
	first := runStep(t, e, p.step())
	_, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)

	good := []byte("the base's output, its blobs stored")
	base := mapBase{
		{model.StageResolve, first[0].Key}: good,
		{model.StageResolve, first[1].Key}: []byte("the base's output, its blobs swept too"),
	}
	e = open(t, cfg, ModeRun)
	e.UseBase(base)
	s := p.step()
	for i := range s.Units {
		s.Units[i].Reuse = func(out []byte) (ReuseCheck, error) { return GoneUnless(bytes.Equal(out, good), nil), nil }
	}
	res, err := e.Step(context.Background(), s)
	require.NoError(t, err)
	r, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)

	require.Equal(t, StateReused, res[0].State, "unit 0: the base's output holds")
	require.Equal(t, good, res[0].Output)
	require.Equal(t, StateDone, res[1].State, "unit 1: the base's output names a swept blob too")
	require.Equal(t, StateDone, res[2].State, "unit 2: the base holds no output of its key")
	require.Equal(t, 2, r.Steps[0].Refused, "units 1 and 2 ran again refused")
	require.Equal(t, int64(1), p.calls[0].Load(), "unit 0 ran only in the first run")
}

// A sub-unit whose cached output its holds check refuses (a blob it names is gone) is reused from the base
// generation's output of its key when that one holds.
func TestSubReuse_sweptOutputFallsBackToTheBase(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	id := UnitID{Step: model.StageDerive, Kind: UnitBuildUnit, Name: "sub"}
	key := KeyOf([]byte("sub"))
	stale, good := []byte("cached, its blob swept"), []byte("the base's, its blobs stored")
	holds := func(out []byte) (bool, error) { return bytes.Equal(out, good), nil }
	// each run's parent unit has its own key, so it runs and settles the sub-unit (a unit that runs again)
	settle := func(e *Executor, parent string, work func() ([]byte, error)) Result {
		t.Helper()
		var got Result
		s := Step{Stage: model.StageDerive, Memory: capacity.ResolveMemory, Units: []Spec{{ID: UnitID{Step: model.StageDerive, Kind: UnitBuildUnit, Name: "parent"},
			Cost: 1, Key: func([]Result) (Key, error) { return KeyOf([]byte(parent)), nil },
			Work: func(_ context.Context, u Unit, _ []Result) ([]byte, error) {
				r, err := u.SubReuse(id, key, holds, work)
				got = r
				return []byte("parent"), err
			}}}}
		_, err := e.Step(context.Background(), s)
		require.NoError(t, err)
		_, err = e.Close(OutcomeCompleted)
		require.NoError(t, err)
		return got
	}
	settle(open(t, cfg, ModeRun), "first", func() ([]byte, error) { return stale, nil })

	e := open(t, cfg, ModeRun)
	e.UseBase(mapBase{{model.StageDerive, key}: good})
	ran := false
	r := settle(e, "second", func() ([]byte, error) { ran = true; return []byte("recomputed"), nil })
	require.False(t, ran, "the base's output holds: the sub-unit is not recomputed")
	require.Equal(t, StateReused, r.State)
	require.Equal(t, good, r.Output)
}
