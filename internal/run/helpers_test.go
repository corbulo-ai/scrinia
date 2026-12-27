package run

import (
	"context"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/config"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/stretchr/testify/require"
)

// fakeClock advances one millisecond per reading: deterministic, and no test reads the real clock (TR2).
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(time.Millisecond)
	return c.t
}

func newClock() *fakeClock { return &fakeClock{t: time.Date(2026, 1, 1, 0, 0, 0, 0, time.UTC)} }

func testConfig(t *testing.T, root string) config.Config {
	t.Helper()
	c := config.Config{Checkout: filepath.Join(root, "src"), Out: filepath.Join(root, "out"),
		Cache: filepath.Join(root, "cache"), Scratch: filepath.Join(root, "scratch"), Project: "p", Repository: "r",
		Commit: "c1", Claim: 1 << 30, Width: 4, CacheBound: 1 << 30, ScratchBound: 1 << 30, Store: filepath.Join(root, "store"), Retain: 3}
	require.NoError(t, c.Validate(capacity.MinClaimBytes()))
	return c
}

func open(t *testing.T, cfg config.Config, mode Mode) *Executor {
	t.Helper()
	lim, err := capacity.Effective(cfg.Claim, cfg.Width)
	require.NoError(t, err)
	e, err := Open(cfg, lim, Options{Mode: mode, Clock: newClock(), From: model.StageResolve})
	require.NoError(t, err)
	return e
}

// plan is a synthetic step: unit i depends on unit i-1 when chained; its output is derived from its inputs; fail
// decides an injected failure per unit. calls counts how often each unit's work ran.
type plan struct {
	n       int
	chained bool
	fail    func(i int) error
	calls   []atomic.Int64
	block   func(ctx context.Context, i int) error
}

func newPlan(n int, chained bool) *plan {
	return &plan{n: n, chained: chained, calls: make([]atomic.Int64, n)}
}

func (p *plan) step() Step {
	s := Step{Stage: model.StageResolve, Memory: capacity.ResolveMemory}
	for i := 0; i < p.n; i++ {
		var deps []int
		if p.chained && i > 0 {
			deps = []int{i - 1}
		}
		s.Units = append(s.Units, Spec{
			ID: UnitID{Step: model.StageResolve, Kind: UnitBuildUnit, Name: fmt.Sprintf("unit-%02d", i)}, Deps: deps,
			Cost: 1 << 20,
			Key: func(ds []Result) (Key, error) {
				parts := [][]byte{[]byte(fmt.Sprint(i))}
				for _, d := range ds {
					parts = append(parts, d.Output)
				}
				return KeyOf(parts...), nil
			},
			Work: func(ctx context.Context, u Unit, ds []Result) ([]byte, error) {
				p.calls[i].Add(1)
				u.Charge(capacity.ConstraintWork, 1)
				if p.block != nil {
					if err := p.block(ctx, i); err != nil {
						return nil, err
					}
				}
				if p.fail != nil {
					if err := p.fail(i); err != nil {
						return nil, err
					}
				}
				out := []byte(fmt.Sprintf("out-%d", i))
				for _, d := range ds {
					out = append(out, d.Output...)
				}
				return out, nil
			},
		})
	}
	return s
}

func runStep(t *testing.T, e *Executor, s Step) []Result {
	t.Helper()
	res, err := e.Step(context.Background(), s)
	require.NoError(t, err)
	return res
}

func states(res []Result) map[State]int {
	m := map[State]int{}
	for _, r := range res {
		m[r.State]++
	}
	return m
}

// cacheFiles returns every cache entry's bytes by path relative to the cache root.
func cacheFiles(t *testing.T, root string) map[string]string {
	t.Helper()
	out := map[string]string{}
	err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		b, err := os.ReadFile(p)
		if err != nil {
			return err
		}
		rel, err := filepath.Rel(root, p)
		out[rel] = string(b)
		return err
	})
	require.NoError(t, err)
	return out
}
