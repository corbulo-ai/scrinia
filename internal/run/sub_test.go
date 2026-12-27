package run

import (
	"context"
	"os"
	"strconv"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// subStep is one unit settling three sub-units: one succeeds, one panics, one fails transiently. The unit is
// re-run every time (Rerun), so each run settles its sub-units again through the cache.
func subStep(calls *[3]atomic.Int64, results *[3]Result) Step {
	work := func(_ context.Context, u Unit, _ []Result) ([]byte, error) {
		subs := []func() ([]byte, error){
			func() ([]byte, error) { calls[0].Add(1); return []byte("ok"), nil },
			func() ([]byte, error) { calls[1].Add(1); panic("translation defect") },
			func() ([]byte, error) {
				calls[2].Add(1)
				return nil, Fail(ClassTransient, model.ReasonInternalFailure, "disk busy")
			},
		}
		for i, w := range subs {
			id := UnitID{Step: model.StageTranslate, Kind: UnitFunction, Name: string(rune('a' + i))}
			r, err := u.Sub(id, KeyOf([]byte{byte(i)}), w)
			if err != nil {
				return nil, err
			}
			results[i] = r
		}
		return []byte("unit"), nil
	}
	return Step{Stage: model.StageResolve, Memory: capacity.ResolveMemory, Units: []Spec{{
		ID:  UnitID{Step: model.StageResolve, Kind: UnitBuildUnit, Name: "u"},
		Key: func([]Result) (Key, error) { return KeyOf([]byte("u")), nil }, Work: work, Rerun: true}}}
}

// A sub-unit's result is cached like a unit's: a success and a deterministic or internal failure are reused, a
// transient failure is not; a panicking sub-unit fails alone (T2) and the unit completes; -retry-failed re-runs
// the cached failure.
func TestSub_cacheRulesAndPanicIsolation(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	var calls [3]atomic.Int64
	var res [3]Result
	runOnce := func(mode Mode) Result {
		e := open(t, cfg, mode)
		out := runStep(t, e, subStep(&calls, &res))
		_, err := e.Close(OutcomeCompleted)
		require.NoError(t, err)
		return out[0]
	}
	u := runOnce(ModeRun)
	require.Equal(t, StateDone, u.State)
	require.Equal(t, StateDone, res[0].State)
	require.Equal(t, StateFailed, res[1].State)
	require.Equal(t, ClassInternal, res[1].Err.Class)
	require.Equal(t, StateFailed, res[2].State)
	require.Equal(t, ClassTransient, res[2].Err.Class)

	runOnce(ModeRun)
	require.Equal(t, StateReused, res[0].State)
	require.Equal(t, StateFailed, res[1].State)
	require.Equal(t, []int64{1, 1, 2}, []int64{calls[0].Load(), calls[1].Load(), calls[2].Load()})

	runOnce(ModeRetryFailed)
	require.Equal(t, []int64{1, 2, 3}, []int64{calls[0].Load(), calls[1].Load(), calls[2].Load()})
}

type fixedClock struct{ t time.Time }

func (c *fixedClock) Now() time.Time { c.t = c.t.Add(time.Hour); return c.t }

// Eviction removes the least recently used entries first; reading an entry makes it recent.
func TestEvict_leastRecentlyUsedFirst(t *testing.T) {
	root := t.TempDir()
	clk := &fixedClock{t: time.Date(2100, 1, 1, 0, 0, 0, 0, time.UTC)} // after every real write time
	write := newCache(root, clk)
	keys := []Key{KeyOf([]byte("1")), KeyOf([]byte("2")), KeyOf([]byte("3"))}
	for _, k := range keys {
		require.NoError(t, write.put(model.StageResolve, k, []byte("0123456789"), nil, true))
	}
	read := newCache(root, clk)
	for _, k := range []Key{keys[0], keys[2]} {
		_, ok, err := read.get(model.StageResolve, k)
		require.NoError(t, err)
		require.True(t, ok)
	}
	exists := func(k Key) bool {
		_, err := os.Stat(write.path(model.StageResolve, k))
		return err == nil
	}
	ev, err := EvictCache(root, 36)
	require.NoError(t, err)
	require.Equal(t, 1, ev.Evicted)
	require.False(t, exists(keys[1]), "the entry never read since it was written is the least recent")
	ev, err = EvictCache(root, 18)
	require.NoError(t, err)
	require.Equal(t, 1, ev.Evicted)
	require.False(t, exists(keys[0]))
	require.True(t, exists(keys[2]))
}

// translateSubs is one resolve unit settling n translate sub-units, the first failed of which fail for one reason.
func translateSubs(n, failed int) Step {
	work := func(_ context.Context, u Unit, _ []Result) ([]byte, error) {
		for i := range n {
			id := UnitID{Step: model.StageTranslate, Kind: UnitFunction, Name: "f" + strconv.Itoa(i)}
			_, err := u.Sub(id, KeyOf([]byte(id.Name)), func() ([]byte, error) {
				if i < failed {
					return nil, Fail(ClassDeterministic, model.ReasonParseRecovery, "same cause")
				}
				return []byte("ok"), nil
			})
			if err != nil {
				return nil, err
			}
		}
		return []byte("unit"), nil
	}
	return Step{Stage: model.StageResolve, Memory: capacity.ResolveMemory, Units: []Spec{{
		ID:  UnitID{Step: model.StageResolve, Kind: UnitBuildUnit, Name: "u"},
		Key: func([]Result) (Key, error) { return KeyOf([]byte("u")), nil }, Work: work, Rerun: true}}}
}

// A step made of sub-units plans none, so the share of a reason is taken over the sub-units that settled: 9 of
// 1,000 failing for one reason is unit failures (0.9 %), 300 of 1,000 is systemic (30 % > SystemicShare 25 %).
// A second run over the same cache reuses the 700 and re-reads the 300 cached failures: still 30 %.
func TestSystemic_shareOfSubUnitsThatSettled(t *testing.T) {
	for _, c := range []struct {
		name     string
		failed   int
		exit     int
		systemic []string
	}{
		{"9 of 1000 fail alone", 9, ExitUnitsFailed, nil},
		{"300 of 1000 is systemic", 300, ExitSystemic, []string{"Translate: deterministic/ParseRecovery"}},
	} {
		t.Run(c.name, func(t *testing.T) {
			cfg := testConfig(t, t.TempDir())
			for range 2 {
				e := open(t, cfg, ModeRun)
				runStep(t, e, translateSubs(1000, c.failed))
				r, err := e.Close(OutcomeCompleted)
				require.NoError(t, err)
				var tr StepReport
				for _, s := range r.Steps {
					if s.Stage == model.StageTranslate {
						tr = s
					}
				}
				require.Equal(t, 0, tr.Units)
				require.Equal(t, c.failed, tr.Failed)
				require.Equal(t, 1000, tr.Reused+tr.Done+tr.Failed)
				require.Equal(t, c.exit, ExitCode(r, e.lim))
				require.Equal(t, c.systemic, Systemic(r, e.lim))
			}
		})
	}
}

// TestSub_settledFromSeveralGoroutines: a unit's work settles its sub-units from several goroutines at once (a
// compiled file's emit record is settled where the file is emitted, kit/front): every one is settled once, and a
// second run reuses every one. Under -race, a count of settled sub-units kept without synchronisation fails here.
func TestSub_settledFromSeveralGoroutines(t *testing.T) {
	const n, goroutines = 64, 8
	cfg := testConfig(t, t.TempDir())
	var ran atomic.Int64
	states := make([]State, n)
	step := Step{Stage: model.StageResolve, Memory: capacity.ResolveMemory, Units: []Spec{{
		ID:    UnitID{Step: model.StageResolve, Kind: UnitBuildUnit, Name: "u"},
		Key:   func([]Result) (Key, error) { return KeyOf([]byte("u")), nil },
		Rerun: true,
		Work: func(_ context.Context, u Unit, _ []Result) ([]byte, error) {
			errs := make(chan error, goroutines)
			for g := range goroutines {
				go func() {
					for i := g; i < n; i += goroutines {
						id := UnitID{Step: model.StageResolve, Kind: UnitFile, Name: "emit f" + strconv.Itoa(i)}
						r, err := u.Sub(id, KeyOf([]byte(id.Name)), func() ([]byte, error) {
							ran.Add(1)
							return []byte(id.Name), nil
						})
						if err != nil {
							errs <- err
							return
						}
						states[i] = r.State
					}
					errs <- nil
				}()
			}
			for range goroutines {
				if err := <-errs; err != nil {
					return nil, err
				}
			}
			return []byte("unit"), nil
		},
	}}}
	for _, want := range []State{StateDone, StateReused} {
		e := open(t, cfg, ModeRun)
		out := runStep(t, e, step)
		_, err := e.Close(OutcomeCompleted)
		require.NoError(t, err)
		require.Equal(t, StateDone, out[0].State)
		for i, s := range states {
			require.Equal(t, want, s, "sub-unit %d", i)
		}
	}
	require.Equal(t, int64(n), ran.Load(), "each sub-unit ran once, in the first run")
}
