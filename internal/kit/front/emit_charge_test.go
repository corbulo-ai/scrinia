package front

import (
	"context"
	"errors"
	"fmt"
	"runtime"
	"sync"
	"sync/atomic"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/kit/ctree"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// chargedUnit is the unit an emit charges: its growth on a ledger of budget bytes, stopping at it as a unit with
// run.Spec.StopAtBudget does (a grow that would take what it holds past the budget is refused), and the most it held.
type chargedUnit struct {
	run.Unit
	mu                 sync.Mutex
	budget, held, peak int64
	admitted           int64
	stopped            bool
}

var errPastBudget = errors.New("past the unit's budget")

// Wrote keeps nothing: the run's report is no part of what these tests check.
func (u *chargedUnit) Wrote(run.Counter, int64) error { return nil }

// Cached holds nothing: the unit keeps no cache, so every file is emitted.
func (u *chargedUnit) Cached(model.Stage, run.Key) ([]byte, bool, error) { return nil, false, nil }

// Sub runs every sub-unit's work (a file's emit record).
func (u *chargedUnit) Sub(id run.UnitID, key run.Key, work func() ([]byte, error)) (run.Result, error) {
	out, err := work()
	if err != nil {
		var ue *run.UnitError
		if errors.As(err, &ue) {
			return run.Result{ID: id, Key: key, State: run.StateFailed, Err: ue}, nil
		}
		return run.Result{}, err
	}
	return run.Result{ID: id, Key: key, State: run.StateDone, Output: out}, nil
}

func (u *chargedUnit) Grow(_ context.Context, n int64) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if u.admitted+u.held+n > u.budget {
		u.stopped = true
		return errPastBudget
	}
	u.held += n
	u.peak = max(u.peak, u.held)
	return nil
}

func (u *chargedUnit) Shrink(n int64) error {
	u.mu.Lock()
	defer u.mu.Unlock()
	if n > u.held {
		return fmt.Errorf("shrinking %d of %d", n, u.held)
	}
	u.held -= n
	return nil
}

// keepingReader keeps keep[i] bytes of output i when it is added, reporting them as what it holds.
type keepingReader struct {
	keep []int64
	mu   sync.Mutex
	held int64
	read []string
}

func (r *keepingReader) Decode(o Output) func() {
	var i int
	if _, err := fmt.Sscanf(o.Path, "f%03d.src", &i); err != nil {
		panic(err)
	}
	return func() {
		r.mu.Lock()
		defer r.mu.Unlock()
		r.held += r.keep[i]
		r.read = append(r.read, o.Path)
	}
}

func (*keepingReader) Trees() ([]*ctree.File, error) { return nil, nil }

func (r *keepingReader) Held() int64 {
	r.mu.Lock()
	defer r.mu.Unlock()
	return r.held
}

// emitCharged emits n files at width, each emit estimated at a sixth of the resolve budget, charging unit u.
func emitCharged(ctx context.Context, t *testing.T, width, n int, u *chargedUnit, rd Reader) ([]Output, error) {
	t.Helper()
	lim, err := capacity.Effective(1<<30, width)
	require.NoError(t, err)
	budget := lim.Value(capacity.ResolveMemory)
	emit := func(_ context.Context, path string) ([]byte, error) {
		var i int
		if _, err := fmt.Sscanf(path, "f%03d.src", &i); err != nil {
			return nil, err
		}
		for k := 0; k < (n-i)*50; k++ { // the earlier files' emits the longest
			runtime.Gosched()
		}
		return []byte("out of " + path), nil
	}
	h := costedLang{fakeLang: fakeLang{emit: emit}, cost: budget / 6}
	u.budget = budget
	s := &steps{l: &Language{h: h}, lim: lim, admitted: u.admitted}
	for i := 0; i < n; i++ {
		s.files = append(s.files, lang.File{Path: fmt.Sprintf("f%03d.src", i)})
	}
	return s.emit(ctx, u, fakeSource{}, rd)
}

// TestEmitChargesWhatTheUnitHolds: with a reader and a unit, each file is charged its estimate from its start
// until its adding and then what the reader keeps of it, so the unit's charge at the end is its reader's held bytes,
// and at no time does it pass the unit's budget: the files between start and adding narrow as what the unit keeps
// grows. At width 1, 4 and 8 the reader reads the same files in the same order and the unit ends charged the same.
// A program keeping more than its budget stops the unit at its budget, and only once what it keeps fills it: a file
// alone whose estimate passes the room left runs in that room. Cancelling ends the emits, and a panic is emit's
// error.
func TestEmitChargesWhatTheUnitHolds(t *testing.T) {
	const n = 40
	lim, err := capacity.Effective(1<<30, 1)
	require.NoError(t, err)
	budget := lim.Value(capacity.ResolveMemory)
	keep := make([]int64, n)
	for i := range keep {
		keep[i] = budget / 64 // the program keeps 40/64 of the budget: the window narrows from six files to two
	}
	at := func(width int) ([]string, *chargedUnit) {
		u := &chargedUnit{admitted: budget / 100}
		rd := &keepingReader{keep: keep}
		outs, err := emitCharged(context.Background(), t, width, n, u, rd)
		require.NoError(t, err)
		require.Len(t, outs, n)
		require.False(t, u.stopped)
		require.Equal(t, rd.Held(), u.held, "the unit ends charged what its reader keeps")
		require.LessOrEqual(t, u.admitted+u.peak, budget, "the unit never holds more than its budget")
		return rd.read, u
	}
	one, u1 := at(1)
	require.Len(t, one, n)
	for _, w := range []int{4, 8} {
		got, u := at(w)
		require.Equal(t, one, got, "width %d", w)
		require.Equal(t, u1.held, u.held, "width %d", w)
	}

	// the program keeps more than the budget holds: the unit stops at its budget, with no file in flight
	for i := range keep {
		keep[i] = budget / 16
	}
	u := &chargedUnit{admitted: budget / 100}
	_, err = emitCharged(context.Background(), t, 8, n, u, &keepingReader{keep: keep})
	require.ErrorIs(t, err, errPastBudget)
	require.True(t, u.stopped)
	require.LessOrEqual(t, u.admitted+u.peak, budget)
	require.Greater(t, u.admitted+u.held, budget-budget/16, "it stopped only once what it kept filled its budget")

	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	_, err = emitCharged(ctx, t, 4, n, &chargedUnit{}, &keepingReader{keep: make([]int64, n)})
	require.ErrorIs(t, err, context.Canceled)

	_, err = emitCharged(context.Background(), t, 4, n, &chargedUnit{}, &keepingReader{keep: nil}) // keep[i] panics
	var pe *capacity.PanicError
	require.ErrorAs(t, err, &pe)
}

// TestEmitChargedWidthBusyBehindALongFile: with a reader and a unit to charge (the C/C++ program unit's path), a file
// whose compiler runs long does not stop the files after it from starting, as without a unit
// (TestEmitWidthBusyBehindALongFile): the files between start and adding are what the unit's budget holds beside what
// it keeps (capacity.Window), not the width's count. At width 4, each emit a sixteenth of the resolve budget and the
// program keeping nothing, the first file ends only after eight later files have been emitted. Before, the fan-out
// kept only the width's count of files between start and adding, so the three behind the first were all that ran
// while it did (ClickHouse's program unit on prod: two compilers alive of eight, six files emitted and waiting on
// the one at the head).
func TestEmitChargedWidthBusyBehindALongFile(t *testing.T) {
	const n = 40
	lim, err := capacity.Effective(1<<30, 4)
	require.NoError(t, err)
	budget := lim.Value(capacity.ResolveMemory)
	var done atomic.Int32
	emit := func(_ context.Context, path string) ([]byte, error) {
		// the first file yields until eight later files are emitted, up to a bound of yields that no schedule
		// behind it reaches unless the later files run (a test reads no clock)
		for k := 0; path == "f000.src" && done.Load() < 8; k++ {
			if k == 20_000_000 {
				return nil, errors.New("no file after the first was emitted while it ran")
			}
			runtime.Gosched()
		}
		if path != "f000.src" {
			done.Add(1)
		}
		return []byte("out of " + path), nil
	}
	u := &chargedUnit{admitted: budget / 100, budget: budget}
	rd := &keepingReader{keep: make([]int64, n)}
	s := &steps{l: &Language{h: costedLang{fakeLang: fakeLang{emit: emit}, cost: budget / 16}}, lim: lim, admitted: u.admitted}
	for i := 0; i < n; i++ {
		s.files = append(s.files, lang.File{Path: fmt.Sprintf("f%03d.src", i)})
	}
	outs, err := s.emit(context.Background(), u, fakeSource{}, rd)
	require.NoError(t, err)
	require.Len(t, outs, n)
	for _, o := range outs {
		require.NoError(t, o.Err, o.Path)
	}
	require.Len(t, rd.read, n)
	for i, p := range rd.read {
		require.Equal(t, fmt.Sprintf("f%03d.src", i), p)
	}
	require.False(t, u.stopped)
	require.LessOrEqual(t, u.admitted+u.peak, budget, "the unit never holds more than its budget")
	require.Equal(t, int64(0), u.held, "the unit ends charged what its reader keeps")
}
