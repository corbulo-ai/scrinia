package capacity

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"runtime/debug"
	"strings"
	"time"

	"github.com/corbulo-ai/scrinia/fanout"
)

// Unit is one unit of a fan-out: its name (in errors) and the bytes of claim it holds while it runs.
type Unit struct {
	Name string // unit name
	Cost int64  // estimated resident bytes; 0 holds no memory budget
}

// PanicError is a panic recovered inside a work function. capacity recovers every panic itself, so the shared
// fan-out never sees one (it would stop the whole fan-out and log); callers record it as the unit's failure.
type PanicError struct {
	Value any    // the panic value
	Stack []byte // the goroutine's stack at the panic
}

func (e *PanicError) Error() string { return fmt.Sprintf("panic: %v", e.Value) }

// Recover runs fn and turns a panic into a *PanicError.
func Recover(fn func() error) (err error) {
	defer func() {
		if r := recover(); r != nil {
			err = &PanicError{Value: r, Stack: debug.Stack()}
		}
	}()
	return fn()
}

// PanicSite is the function and file:line that raised the panic whose recovered stack is given ("" when the
// stack names none): the first frame outside the runtime below the stack's last panic call (a deferred function
// that panics again with the value it recovered leaves the first panic's frames below its own). A failure's
// message stays the panic value alone, the same wherever the code moves; the run report names the line beside it.
func PanicSite(stack string) string {
	lines := strings.Split(stack, "\n")
	from := -1
	for i, l := range lines {
		if strings.HasPrefix(l, "panic(") {
			from = i
		}
	}
	if from < 0 {
		return ""
	}
	for i := from + 2; i+1 < len(lines); i += 2 { // a frame is its function's line, then its file's
		fn, at := lines[i], strings.TrimSpace(lines[i+1])
		if strings.HasPrefix(fn, "runtime.") || strings.HasPrefix(fn, "panic(") {
			continue
		}
		if cut := strings.LastIndexByte(fn, '('); cut > 0 {
			fn = fn[:cut]
		}
		if cut := strings.IndexByte(at, ' '); cut > 0 {
			at = at[:cut]
		}
		return fmt.Sprintf("%s (%s)", fn, filepath.Base(at))
	}
	return ""
}

// Start runs fn on a supervised background task under a context cancelled with ctx: done is closed when fn has
// returned, and wait returns its error (a panic of fn is its error). A caller that must not wait for fn for ever
// selects on done beside its own bound.
func Start(ctx context.Context, name string, fn func(context.Context) error) (done <-chan struct{}, wait func() error) {
	t := fanout.Start(ctx, name, fn)
	return t.Done(), t.Wait
}

// Every runs tick every interval on a supervised background task (a command's watcher) until stop is called; a
// panic in tick ends the task, and stop returns it.
func Every(ctx context.Context, name string, interval time.Duration, tick func(context.Context)) (stop func() error) {
	return fanout.Every(ctx, name, interval, tick).Stop
}

// Memory is a running unit's charge against its fan-out's memory budget beyond its admitted cost, for work whose
// memory grows as it goes (fanout.Growth, on the ledger admission draws from): Grow charges n more bytes, waiting
// while they do not fit beside what the running units hold until others finish or shrink. When every running unit
// waits, a unit holding growth that an earlier waiter needs gets ErrYield (its growth returned: it starts its work
// over), and when only the others' admitted costs block the first waiter it is charged beyond the budget (forced:
// it runs as one over the claim does, and the caller reports it). GrowOrSplit never charges beyond the budget: where
// Grow would force the unit, it returns ErrOverBudget, charging nothing, and the unit splits, spills or stops its
// work; told to yield, it returns ErrYield as Grow does. Shrink returns bytes Grow or GrowOrSplit charged.
type Memory interface {
	Grow(ctx context.Context, n int64) (forced bool, err error)
	GrowOrSplit(ctx context.Context, n int64) error
	Shrink(n int64) error
}

// ErrOverBudget is Memory.GrowOrSplit's error to a unit whose growth does not fit beside the running units and is
// never forced (fanout.ErrOverBudget).
var ErrOverBudget = fanout.ErrOverBudget

// ErrYield is Memory.Grow's error to a unit that must start its work over (fanout.ErrYield).
var ErrYield = fanout.ErrYield

// OverClaim reports, before a unit starts, that its cost exceeds the whole memory budget of its fan-out: it runs
// anyway, holding the entire budget, so it runs alone (S1-4). The caller reports it; it is never a failure.
type OverClaim func(index int, cost, budget int64)

func config(l *Limits, memory LimitID, lane string) fanout.Config {
	width := l.Get(UnitWidth)
	return fanout.Config{
		Width:  fanout.Width{Lane: lane, N: int(width.Value), Derivation: width.Derivation},
		Weight: leftOf(l.Value(memory)), // what the store blobs held on the heap leave of the step's budget
	}
}

// Held is the bytes of its fan-out's memory budget a unit costing cost holds while it runs: its cost, or the whole
// budget for a unit that costs more (it runs alone, OverClaim). A run's charges are these bytes.
func Held(l *Limits, memory LimitID, cost int64) int64 {
	return min(cost, l.Value(memory))
}

// admit clamps a unit's cost to the budget, reporting an over-claim unit.
func admit(i int, u Unit, budget int64, over OverClaim) int64 {
	if u.Cost > budget {
		if over != nil {
			over(i, u.Cost, budget)
		}
		return budget
	}
	return u.Cost
}

// Ordered runs work over units, width and memory bounded, and calls commit with each result in input order, never
// concurrently. The first error from work or commit stops the fan-out and is returned. At most the width's count of
// units are between their start and their commit (the reorder window), so a slow unit holds back the starts of the
// units after it.
func Ordered[R any](ctx context.Context, l *Limits, memory LimitID, lane string, units []Unit, over OverClaim,
	work func(ctx context.Context, i int) (R, error), commit func(i int, r R) error) error {
	return ordered(ctx, l, memory, lane, units, over, false, work, commit)
}

// OrderedHeld is Ordered whose units each hold their cost from their start until their commit, not until their
// work returns: what is between start and commit is bounded by the memory budget instead of by a count, so a slow
// unit at the head of the order holds back only what the budget would not admit, and the width stays busy behind
// it. For units whose result holds what they cost until it is committed (a decoded emitter output). Every unit must
// cost something.
func OrderedHeld[R any](ctx context.Context, l *Limits, memory LimitID, lane string, units []Unit, over OverClaim,
	work func(ctx context.Context, i int) (R, error), commit func(i int, r R) error) error {
	return ordered(ctx, l, memory, lane, units, over, true, work, commit)
}

func ordered[R any](ctx context.Context, l *Limits, memory LimitID, lane string, units []Unit, over OverClaim, held bool,
	work func(ctx context.Context, i int) (R, error), commit func(i int, r R) error) error {
	cfg := config(l, memory, lane)
	cfg.WeightWindow = held
	o, err := fanout.NewOrdered(ctx, cfg, 0, commit)
	if err != nil {
		return fmt.Errorf("%s: %w", lane, err)
	}
	for i, u := range units {
		unit := fanout.Unit{Index: i, Name: u.Name, Weight: admit(i, u, cfg.Weight, over)}
		err := o.Go(unit, func(ctx context.Context) (R, error) {
			var r R
			err := Recover(func() error {
				var werr error
				r, werr = work(ctx, i)
				return werr
			})
			return r, err
		})
		if err != nil {
			break
		}
	}
	if err := o.Wait(); err != nil {
		return fmt.Errorf("%s: %w", lane, err)
	}
	return nil
}

// DAG runs work over units, width and memory bounded; unit i starts once every unit in deps[i] has finished. Units
// become ready in index order, so the schedule is deterministic up to timing; results must not depend on it. The
// first error from work stops the fan-out and is returned; a dependency cycle is an error before anything runs. work
// gets the fan-out's Memory for a unit whose charge grows with its work.
func DAG(ctx context.Context, l *Limits, memory LimitID, lane string, units []Unit, deps [][]int, over OverClaim,
	work func(ctx context.Context, i int, mem Memory) error) error {
	n := len(units)
	if len(deps) != n {
		return fmt.Errorf("%s: %d dependency lists for %d units", lane, len(deps), n)
	}
	waiting := make([]int, n)
	dependents := make([][]int, n)
	for i, ds := range deps {
		for _, d := range ds {
			if d < 0 || d >= n || d == i {
				return fmt.Errorf("%s: unit %s depends on invalid unit %d", lane, units[i].Name, d)
			}
			waiting[i]++
			dependents[d] = append(dependents[d], i)
		}
	}
	if err := acyclic(waiting, dependents); err != nil {
		return fmt.Errorf("%s: %w", lane, err)
	}
	cfg := config(l, memory, lane)
	g, err := fanout.NewGroup(ctx, cfg)
	if err != nil {
		return fmt.Errorf("%s: %w", lane, err)
	}
	finished := make(chan int, n)
	var ready []int
	for i := range units {
		if waiting[i] == 0 {
			ready = append(ready, i)
		}
	}
	started, done := 0, 0
	var submitErr error
	for done < n && submitErr == nil {
		for len(ready) > 0 && submitErr == nil {
			i := ready[0]
			ready = ready[1:]
			unit := fanout.Unit{Index: i, Name: units[i].Name, Weight: admit(i, units[i], cfg.Weight, over)}
			submitErr = g.Go(unit, func(ctx context.Context) error {
				err := Recover(func() error { return work(ctx, i, g.Growth()) })
				finished <- i
				return err
			})
			if submitErr == nil {
				started++
			}
		}
		if submitErr != nil || started == done {
			break
		}
		i := <-finished
		done++
		for _, j := range dependents[i] {
			waiting[j]--
			if waiting[j] == 0 {
				ready = insertSorted(ready, j)
			}
		}
	}
	waitErr := g.Wait()
	if err := errors.Join(waitErr, ignoreStopped(submitErr)); err != nil {
		return fmt.Errorf("%s: %w", lane, err)
	}
	if done < n && started == done && waitErr == nil {
		return fmt.Errorf("%s: %d of %d units never became ready", lane, n-done, n)
	}
	return nil
}

func ignoreStopped(err error) error {
	if errors.Is(err, fanout.ErrStopped) {
		return nil
	}
	return err
}

func insertSorted(xs []int, x int) []int {
	i := len(xs)
	xs = append(xs, x)
	for i > 0 && xs[i-1] > x {
		xs[i] = xs[i-1]
		i--
	}
	xs[i] = x
	return xs
}

// acyclic reports a dependency cycle (Kahn's algorithm on a copy of the counts).
func acyclic(waiting []int, dependents [][]int) error {
	left := append([]int(nil), waiting...)
	var queue []int
	for i, w := range left {
		if w == 0 {
			queue = append(queue, i)
		}
	}
	seen := 0
	for len(queue) > 0 {
		i := queue[0]
		queue = queue[1:]
		seen++
		for _, j := range dependents[i] {
			left[j]--
			if left[j] == 0 {
				queue = append(queue, j)
			}
		}
	}
	if seen != len(waiting) {
		return fmt.Errorf("dependency cycle among %d units", len(waiting)-seen)
	}
	return nil
}
