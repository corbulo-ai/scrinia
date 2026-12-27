package run

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"flag"
	"fmt"
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"sync"
	"syscall"
	"testing"
	"time"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// cacheBytes is the bytes of every file under the cache root, temporary files of writes in flight included: what
// the cache holds on disk at the moment it is read.
func cacheBytes(t *testing.T, root string) int64 {
	t.Helper()
	var n int64
	err := filepath.WalkDir(root, func(_ string, d fs.DirEntry, err error) error {
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				return nil
			}
			return err
		}
		if d.IsDir() {
			return nil
		}
		info, err := d.Info()
		if errors.Is(err, fs.ErrNotExist) {
			return nil // renamed or evicted since the directory was read
		}
		if err != nil {
			return err
		}
		n += info.Size()
		return nil
	})
	require.NoError(t, err)
	return n
}

// sampler records the most bytes the cache held at any sample.
type sampler struct {
	t    *testing.T
	root string
	mu   sync.Mutex
	most int64
	n    int
}

// sample measures the cache with no eviction running: a walk is no snapshot, and one meeting an entry a concurrent
// eviction removes and then the write it made room for would count bytes the disk never held at once. Writes in
// flight are counted (their reserved temporary files).
func (s *sampler) sample() {
	spaces.mu.Lock()
	sp := spaces.m[s.root]
	spaces.mu.Unlock()
	if sp != nil {
		sp.mu.Lock()
		defer sp.mu.Unlock()
	}
	b := cacheBytes(s.t, s.root)
	s.mu.Lock()
	defer s.mu.Unlock()
	s.most = max(s.most, b)
	s.n++
}

// boundStep is n resolve units named prefix-i, each settling subs translate sub-units of subSize bytes and
// returning unitSize bytes; every unit and sub-unit samples the cache first (when s is set) and block, when set,
// runs before unit i returns.
func boundStep(prefix string, n, unitSize, subs, subSize int, s *sampler, block func(ctx context.Context, i int) error) Step {
	st := Step{Stage: model.StageResolve, Memory: capacity.ResolveMemory}
	for i := range n {
		name := fmt.Sprintf("%s-%02d", prefix, i)
		st.Units = append(st.Units, Spec{
			ID:   UnitID{Step: model.StageResolve, Kind: UnitBuildUnit, Name: name},
			Cost: 1 << 20,
			Key:  func([]Result) (Key, error) { return KeyOf([]byte(name)), nil },
			Work: func(ctx context.Context, u Unit, _ []Result) ([]byte, error) {
				if s != nil {
					s.sample()
				}
				for j := range subs {
					sub := fmt.Sprintf("%s/%d", name, j)
					id := UnitID{Step: model.StageTranslate, Kind: UnitFunction, Name: sub}
					if _, err := u.Sub(id, KeyOf([]byte(sub)), func() ([]byte, error) {
						if s != nil {
							s.sample()
						}
						return bytes.Repeat([]byte{'s'}, subSize), nil
					}); err != nil {
						return nil, err
					}
				}
				if block != nil {
					if err := block(ctx, i); err != nil {
						return nil, err
					}
				}
				return bytes.Repeat([]byte(name[:1]), unitSize), nil
			},
		})
	}
	return st
}

// seedOld writes n entries of size bytes into the project cache as an earlier run left them, used long ago.
func seedOld(t *testing.T, root string, n, size int) {
	t.Helper()
	old := &fixedClock{t: time.Date(2020, 1, 1, 0, 0, 0, 0, time.UTC)}
	c := newCache(root, old)
	for i := range n {
		k := KeyOf([]byte(fmt.Sprintf("old-%d", i)))
		require.NoError(t, c.put(model.StageResolve, k, bytes.Repeat([]byte{'o'}, size), nil, true))
		_, _, err := c.get(model.StageResolve, k) // its modification time: long ago
		require.NoError(t, err)
	}
}

// outputs counts the run's settled outputs as its publication reads them (EachOutput).
func outputs(t *testing.T, e *Executor) int {
	t.Helper()
	n := 0
	require.NoError(t, e.EachOutput(func(model.Stage, Key, []byte, [][32]byte) error {
		n++
		return nil
	}))
	return n
}

// TestCacheBound_holdsWhileTheRunWrites: the cache's bound holds at every moment of a run, not only after its
// close. The cache starts over its bound (an earlier run's entries); the run writes 8 unit outputs and 16 sub-unit
// outputs, more than the bound together. Opening trims the earlier entries; each write evicts what no live run uses,
// least recently used first; a sub-unit output with no room left is not cached (its unit recomputes it when it runs
// again); every unit output is kept, so the run publishes all of them, and the next run reuses every unit.
func TestCacheBound_holdsWhileTheRunWrites(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	const bound = 64 << 10
	cfg.CacheBound = bound
	seedOld(t, cfg.ProjectCache(), 20, 4<<10)
	require.Greater(t, cacheBytes(t, cfg.ProjectCache()), int64(bound), "the cache starts over its bound")

	s := &sampler{t: t, root: cfg.ProjectCache()}
	e := open(t, cfg, ModeRun)
	s.sample()
	res := runStep(t, e, boundStep("u", 8, 4<<10, 2, 4<<10, s, nil))
	require.Equal(t, map[State]int{StateDone: 8}, states(res), "no unit fails for the bound")
	s.sample()
	require.Equal(t, 8, outputs(t, e), "every unit output is still in the cache to publish")
	r, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	s.sample()
	require.LessOrEqual(t, s.most, int64(bound), "the cache held at most its bound at every one of %d samples", s.n)
	require.Positive(t, r.CacheTrimmed, "the earlier run's bytes over the bound went at open")
	require.Positive(t, r.CacheEvicted, "sub-unit outputs made room for later writes")
	require.LessOrEqual(t, r.CacheBytes, int64(bound))

	e = open(t, cfg, ModeRun)
	res = runStep(t, e, boundStep("u", 8, 4<<10, 2, 4<<10, nil, nil))
	_, err = e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, map[State]int{StateReused: 8}, states(res), "the next run reuses every unit")
}

// TestCacheBound_unitOutputsPastTheBoundAreKept: a run whose own unit outputs pass the bound writes them all the
// same (it reads them back to publish: refusing one would fail the run), evicting everything else; a sub-unit output
// finding no room is not cached, and no unit fails; its close trims the cache to the bound, its oldest outputs first.
func TestCacheBound_unitOutputsPastTheBoundAreKept(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	const bound = 16 << 10
	cfg.CacheBound = bound
	cfg.Width = 1
	e := open(t, cfg, ModeRun)
	res := runStep(t, e, boundStep("w", 8, 4<<10, 2, 1<<10, nil, nil))
	require.Equal(t, map[State]int{StateDone: 8}, states(res))
	require.Equal(t, 8, outputs(t, e))
	require.Greater(t, cacheBytes(t, cfg.ProjectCache()), int64(bound), "the run's own outputs pass the bound")
	r, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Positive(t, r.CacheRefused, "sub-unit outputs with no room are not cached")
	require.LessOrEqual(t, cacheBytes(t, cfg.ProjectCache()), int64(bound), "the close trims to the bound")
	require.Equal(t, r.CacheBytes, cacheBytes(t, cfg.ProjectCache()))
}

// killedBound is the cache bound of TestCacheBound_aRunKilledBeforeItsCloseIsTrimmedAtTheNextStart and its child.
const killedBound = 16 << 10

// TestHelperKilledBoundRun is the child process of TestCacheBound_aRunKilledBeforeItsCloseIsTrimmedAtTheNextStart: it
// writes unit outputs past the bound, prints "blocked" and waits to be killed. Skipped without the child's argument.
func TestHelperKilledBoundRun(t *testing.T) {
	args := flag.Args()
	if len(args) != 1 {
		t.Skip("child process of TestCacheBound_aRunKilledBeforeItsCloseIsTrimmedAtTheNextStart")
	}
	cfg := testConfig(t, args[0])
	cfg.CacheBound, cfg.Width = killedBound, 1
	e := open(t, cfg, ModeRun)
	_, err := e.Step(context.Background(), boundStep("k", 9, 4<<10, 0, 0, nil, func(ctx context.Context, i int) error {
		if i == 8 {
			_, err := os.Stdout.WriteString("blocked\n")
			require.NoError(t, err)
			<-ctx.Done()
		}
		return nil
	}))
	require.NoError(t, err)
}

// TestCacheBound_aRunKilledBeforeItsCloseIsTrimmedAtTheNextStart: a run killed before its close (a deploy)
// leaves its cache over the bound; the next run of the project trims it when it opens, before it writes.
func TestCacheBound_aRunKilledBeforeItsCloseIsTrimmedAtTheNextStart(t *testing.T) {
	root := t.TempDir()
	cmd := exec.Command(os.Args[0], "-test.run=^TestHelperKilledBoundRun$", "--", root)
	stdout, err := cmd.StdoutPipe()
	require.NoError(t, err)
	require.NoError(t, cmd.Start())
	line, err := bufio.NewReader(stdout).ReadString('\n')
	require.NoError(t, err)
	require.Equal(t, "blocked\n", line)
	require.NoError(t, cmd.Process.Signal(syscall.SIGKILL))
	require.Error(t, cmd.Wait())

	cfg := testConfig(t, root)
	cfg.CacheBound, cfg.Width = killedBound, 1
	left := cacheBytes(t, cfg.ProjectCache())
	require.Greater(t, left, int64(killedBound), "the killed run left its cache over the bound")

	e := open(t, cfg, ModeRun)
	opened := cacheBytes(t, cfg.ProjectCache())
	require.LessOrEqual(t, opened, int64(killedBound), "trimmed at open, before any write")
	res := runStep(t, e, boundStep("k", 9, 4<<10, 0, 0, nil, nil))
	require.Equal(t, 9, states(res)[StateReused]+states(res)[StateDone], "no unit fails")
	r, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, left-opened, r.CacheTrimmed, "the report states the bytes trimmed at open")
}

// TestCacheBound_twoRunsOfOneProject: two runs of one project in one process (two repositories) write its cache at
// once. They share one space: the cache holds its bound at every sample, neither evicts an output the other reads
// back (each publishes all of its own), and each close keeps the other's entries.
func TestCacheBound_twoRunsOfOneProject(t *testing.T) {
	root := t.TempDir()
	const bound = 64 << 10
	cfgs := [2]struct {
		prefix string
		e      *Executor
	}{{prefix: "a"}, {prefix: "b"}}
	var s *sampler
	for i := range cfgs {
		cfg := testConfig(t, root)
		cfg.Repository, cfg.Out, cfg.CacheBound = cfgs[i].prefix, filepath.Join(root, "out-"+cfgs[i].prefix), bound
		if s == nil {
			seedOld(t, cfg.ProjectCache(), 20, 4<<10)
			s = &sampler{t: t, root: cfg.ProjectCache()}
		}
		cfgs[i].e = open(t, cfg, ModeRun)
	}
	var wg sync.WaitGroup
	results := make([][]Result, len(cfgs))
	errs := make([]error, len(cfgs))
	for i := range cfgs {
		wg.Add(1)
		go func() {
			defer wg.Done()
			results[i], errs[i] = cfgs[i].e.Step(context.Background(), boundStep(cfgs[i].prefix, 6, 4<<10, 2, 4<<10, s, nil))
		}()
	}
	wg.Wait()
	for i := range cfgs {
		require.NoError(t, errs[i])
		require.Equal(t, map[State]int{StateDone: 6}, states(results[i]))
		require.Equal(t, 6, outputs(t, cfgs[i].e), "run %s publishes every output", cfgs[i].prefix)
	}
	_, err := cfgs[0].e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Equal(t, 6, outputs(t, cfgs[1].e), "the first close keeps the live run's outputs")
	_, err = cfgs[1].e.Close(OutcomeCompleted)
	require.NoError(t, err)
	s.sample()
	require.LessOrEqual(t, s.most, int64(bound), "at most the bound at every one of %d samples", s.n)
}

// TestCacheBound_publishBlobsPastTheBoundAreKept: a unit's Publish sub-unit is a blob the run's publication reads
// back from the cache (store.SettleBlob: a resolve unit's parts), so a run whose outputs pass the bound writes it all
// the same, as a unit's output; another sub-unit's output finding no room is still not cached. Refused, the blob was
// lost: publication re-ran its unit, whose blob was refused again, and the run failed with a part still lost after
// re-running its unit (AWS: 936 resolve units on a full cache, every attempt).
func TestCacheBound_publishBlobsPastTheBoundAreKept(t *testing.T) {
	cfg := testConfig(t, t.TempDir())
	const bound = 16 << 10
	cfg.CacheBound = bound
	cfg.Width = 1
	e := open(t, cfg, ModeRun)
	st := boundStep("w", 8, 4<<10, 2, 1<<10, nil, nil)
	blobKey := func(name string) Key { return KeyOf([]byte("blob " + name)) }
	for i := range st.Units {
		name, work := st.Units[i].ID.Name, st.Units[i].Work
		st.Units[i].Work = func(ctx context.Context, u Unit, deps []Result) ([]byte, error) {
			id := UnitID{Step: model.StagePublish, Kind: UnitPart, Name: name + "#0"}
			if _, err := u.Sub(id, blobKey(name), func() ([]byte, error) { return bytes.Repeat([]byte{'p'}, 2<<10), nil }); err != nil {
				return nil, err
			}
			return work(ctx, u, deps)
		}
	}
	res := runStep(t, e, st)
	require.Equal(t, map[State]int{StateDone: 8}, states(res))
	for _, r := range res {
		_, ok, err := e.Output(model.StagePublish, blobKey(r.ID.Name))
		require.NoError(t, err)
		require.True(t, ok, "the part of %s is in the cache for its publication", r.ID.Name)
	}
	r, err := e.Close(OutcomeCompleted)
	require.NoError(t, err)
	require.Positive(t, r.CacheRefused, "the other sub-unit outputs with no room are not cached")
}
