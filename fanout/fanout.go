// Package fanout is the one implementation of in-process concurrency for the
// backend and the agent module. Every
// goroutine either runs a unit of a Group — bounded by a derived Width,
// recovering its panic into the unit's error, cancelling the rest on the first
// failure, recording an irreducible unit without stopping the others — or is a
// supervised Task (a ticker, a watcher, a pipe).
//
// It lives in the agent module because the backend imports the agent module and
// not the reverse: both trees can import it.
package fanout

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"runtime/debug"
	"sort"
	"sync"

	"golang.org/x/sync/semaphore"
)

// Width is how many units of one fan-out run at once and how that number was
// derived. A width is derived from a capacity (a claim share, a measured unit
// cost, a process resource, a configured provider ceiling, the number of
// units) and never written as a bare number; Derivation states which.
type Width struct {
	Lane       string
	N          int
	Derivation string
}

// Validate reports a width that names no lane, is not positive, or does not
// say how it was derived.
func (w Width) Validate() error {
	if w.Lane == "" {
		return errors.New("fan-out width requires a lane")
	}
	if w.N <= 0 {
		return fmt.Errorf("fan-out %s requires a positive width, got %d", w.Lane, w.N)
	}
	if w.Derivation == "" {
		return fmt.Errorf("fan-out %s requires the derivation of its width", w.Lane)
	}
	return nil
}

// Within caps the width at the number of units the fan-out has: no more units
// run at once than exist. A width already within units is returned unchanged.
func (w Width) Within(units int) Width {
	if units <= 0 || w.N <= units {
		return w
	}
	return Width{Lane: w.Lane, N: units, Derivation: fmt.Sprintf("%s, capped at its %d units", w.Derivation, units)}
}

// PerUnit is the width of a fan-out that starts every unit at once: its
// concurrency is bounded by the process resources each unit holds (Config.Holds),
// not by a per-fan-out number.
func PerUnit(lane string, units int, bound string) Width {
	return Width{Lane: lane, N: max(units, 1), Derivation: fmt.Sprintf("one per unit (%d units), bounded by %s", units, bound)}
}

// Unit is one unit of work: its position in the fan-out's input, its name in
// errors and coverage, and its weight against Config.Weight.
type Unit struct {
	Index  int
	Name   string
	Weight int64
}

// Progress is a fan-out's state after a unit settles.
type Progress struct {
	Lane       string
	Completed  int64
	Unresolved int64
	Running    int64
}

// Config configures one fan-out.
type Config struct {
	Width Width
	// Holds are the process resources (WithResources) every unit holds while it
	// runs, acquired in Kind order before the unit starts.
	Holds []Kind
	// Weight is the capacity unit weights draw from; 0 means units carry no weight.
	Weight int64
	// WeightWindow, for an Ordered fan-out only, makes its reorder window the
	// Weight capacity instead of Width.N units: a unit holds its weight from its
	// submission until its commit, so a slow unit at the head of the order holds
	// back no more than what the capacity admits, and the other units keep the
	// whole width running behind it. Every unit must then carry weight.
	WeightWindow bool
	// Irreducible reports an error that fails its unit alone: the unit is
	// recorded in Unresolved and the other units continue. Every other error
	// cancels the fan-out.
	Irreducible func(error) bool
	// Progress, when set, is called serially after every unit settles.
	Progress func(Progress)
}

// UnresolvedUnit is a unit whose error Config.Irreducible accepted.
type UnresolvedUnit struct {
	Index int
	Name  string
	Err   error
}

// UnitError is the error that stopped a fan-out, naming the unit that
// returned it.
type UnitError struct {
	Lane  string
	Unit  string
	Index int
	Err   error
}

func (e *UnitError) Error() string {
	return fmt.Sprintf("%s: unit %s (#%d): %v", e.Lane, e.Unit, e.Index, e.Err)
}

func (e *UnitError) Unwrap() error { return e.Err }

// UnitPanic is a unit's panic, recovered on the unit's goroutine and returned
// as that unit's error; it stops the fan-out like any other failure.
type UnitPanic struct {
	Lane  string
	Unit  string
	Index int
	Value any
	Stack []byte
}

func (e *UnitPanic) Error() string {
	return fmt.Sprintf("%s: unit %s (#%d) panicked: %v", e.Lane, e.Unit, e.Index, e.Value)
}

// ErrStopped is returned by Go once the fan-out has stopped: a unit failed or
// the context ended. The caller stops submitting and calls Wait, which returns
// the cause.
var ErrStopped = errors.New("fan-out stopped")

// Group runs units concurrently, Config.Width.N at once.
type Group struct {
	cfg    Config
	ctx    context.Context
	cancel context.CancelCauseFunc
	slots  *semaphore.Weighted
	holds  []Kind
	wg     sync.WaitGroup

	mu         sync.Mutex
	failure    error
	refused    error
	unresolved []UnresolvedUnit
	progress   Progress
	// The weight ledger (Config.Weight): what the running units hold, their admission weights and what they grew by
	// while running (Growth). waiting are the growths waiting for weight, first come first served; weightChanged is
	// closed and replaced whenever held falls, a unit stops running or a growth starts waiting, waking every waiter
	// to look again.
	held          int64
	waiting       []*Growth
	weightChanged chan struct{}
}

// NewGroup opens a fan-out under ctx.
func NewGroup(ctx context.Context, cfg Config) (*Group, error) {
	if ctx == nil {
		return nil, errors.New("fan-out requires a context")
	}
	if err := cfg.Width.Validate(); err != nil {
		return nil, err
	}
	if cfg.Weight < 0 {
		return nil, fmt.Errorf("fan-out %s has a negative weight capacity", cfg.Width.Lane)
	}
	holds, err := normalizeHolds(cfg.Holds)
	if err != nil {
		return nil, fmt.Errorf("fan-out %s: %w", cfg.Width.Lane, err)
	}
	groupCtx, cancel := context.WithCancelCause(ctx)
	g := &Group{
		cfg: cfg, ctx: groupCtx, cancel: cancel, holds: holds,
		slots:    semaphore.NewWeighted(int64(cfg.Width.N)),
		progress: Progress{Lane: cfg.Width.Lane}, weightChanged: make(chan struct{}),
	}
	return g, nil
}

// notifyLocked wakes every unit waiting on the weight ledger; g.mu is held.
func (g *Group) notifyLocked() {
	close(g.weightChanged)
	g.weightChanged = make(chan struct{})
}

// admitWeight takes a unit's admission weight once it fits beside what the running units hold and no running unit
// is waiting to grow: a running unit's growth goes first, so admission never takes what it waits for.
func (g *Group) admitWeight(ctx context.Context, w int64) error {
	g.mu.Lock()
	for len(g.waiting) > 0 || g.held+w > g.cfg.Weight {
		changed := g.weightChanged
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-changed:
		}
		g.mu.Lock()
	}
	g.held += w
	g.mu.Unlock()
	return nil
}

// releaseWeight returns w to the ledger.
func (g *Group) releaseWeight(w int64) {
	g.mu.Lock()
	g.held -= w
	g.notifyLocked()
	g.mu.Unlock()
}

// Held is what the running units hold of Config.Weight now: their admission weights and their growth.
func (g *Group) Held() int64 {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.held
}

// Context is the fan-out's context: it ends when a unit fails or the parent
// context ends. A source feeding Go reads under it.
func (g *Group) Context() context.Context { return g.ctx }

// Go starts fn as unit once a slot, the unit's weight and its process
// resources are free; it blocks until then. It returns ErrStopped (wrapping
// the cause) once the fan-out has stopped, and an error for an invalid unit;
// either way the caller stops submitting and calls Wait.
func (g *Group) Go(unit Unit, fn func(context.Context) error) error {
	if fn == nil || unit.Name == "" || unit.Index < 0 || unit.Weight < 0 {
		err := fmt.Errorf("fan-out %s: unit %q (#%d) is invalid: it needs a name, a non-negative index and weight, and a function", g.cfg.Width.Lane, unit.Name, unit.Index)
		g.fail(err)
		return err
	}
	if unit.Weight > 0 && unit.Weight > g.cfg.Weight {
		err := fmt.Errorf("fan-out %s: unit %s weighs %d, above the whole capacity %d", g.cfg.Width.Lane, unit.Name, unit.Weight, g.cfg.Weight)
		g.fail(err)
		return err
	}
	if err := g.slots.Acquire(g.ctx, 1); err != nil {
		return g.stopped()
	}
	if unit.Weight > 0 {
		if err := g.admitWeight(g.ctx, unit.Weight); err != nil {
			g.slots.Release(1)
			return g.stopped()
		}
	}
	unitCtx, release, err := acquireHolds(g.ctx, g.holds)
	if err != nil {
		g.releaseAdmission(unit)
		if g.ctx.Err() != nil {
			return g.stopped()
		}
		g.fail(fmt.Errorf("fan-out %s: unit %s: %w", g.cfg.Width.Lane, unit.Name, err))
		return g.stopped()
	}
	// A unit admitted after the fan-out stopped does not start. One whose stop
	// comes after this check starts with its context ended and is settled as a
	// running unit that sees its context end (no check can close that window).
	if g.ctx.Err() != nil {
		release()
		g.releaseAdmission(unit)
		return g.stopped()
	}
	g.mu.Lock()
	g.progress.Running++
	g.mu.Unlock()
	g.wg.Add(1)
	go func() {
		defer g.wg.Done()
		err := g.call(unitCtx, unit, fn)
		release()
		g.releaseAdmission(unit)
		g.settle(unit, err)
	}()
	return nil
}

// Wait waits for every started unit and returns the error that stopped the
// fan-out: the first unit failure, or the context's error when the context
// ended before every unit was started. It returns nil when every submitted
// unit completed or was recorded unresolved.
func (g *Group) Wait() error {
	g.wg.Wait()
	g.mu.Lock()
	failure, refused := g.failure, g.refused
	g.mu.Unlock()
	g.cancel(nil)
	if failure != nil {
		return failure
	}
	return refused
}

// Abort stops the fan-out with err, as a unit failure would: units not yet
// started never start, running units see their context end, and Wait returns
// err unless a unit failed first. A source feeding Go aborts with its own
// error.
func (g *Group) Abort(err error) {
	if err == nil {
		err = fmt.Errorf("fan-out %s aborted", g.cfg.Width.Lane)
	}
	g.fail(err)
}

// Unresolved returns the units whose errors Config.Irreducible accepted, in
// input order.
func (g *Group) Unresolved() []UnresolvedUnit {
	g.mu.Lock()
	defer g.mu.Unlock()
	out := append([]UnresolvedUnit(nil), g.unresolved...)
	sort.Slice(out, func(i, j int) bool { return out[i].Index < out[j].Index })
	return out
}

func (g *Group) call(ctx context.Context, unit Unit, fn func(context.Context) error) (err error) {
	defer func() {
		if recovered := recover(); recovered != nil {
			stack := debug.Stack()
			slog.Error("fan-out unit panicked", "lane", g.cfg.Width.Lane, "unit", unit.Name, "index", unit.Index,
				"panic", fmt.Sprint(recovered), "stack", string(stack))
			err = &UnitPanic{Lane: g.cfg.Width.Lane, Unit: unit.Name, Index: unit.Index, Value: recovered, Stack: stack}
		}
	}()
	return fn(ctx)
}

func (g *Group) settle(unit Unit, err error) {
	var panicked *UnitPanic
	irreducible := err != nil && !errors.As(err, &panicked) && g.cfg.Irreducible != nil && g.cfg.Irreducible(err)
	g.mu.Lock()
	defer g.mu.Unlock()
	g.progress.Running--
	g.notifyLocked() // a waiter in Grow may now find every running unit waiting
	switch {
	case err == nil:
		g.progress.Completed++
	case irreducible:
		g.progress.Unresolved++
		g.unresolved = append(g.unresolved, UnresolvedUnit{Index: unit.Index, Name: unit.Name, Err: err})
	case panicked != nil:
		g.failLocked(panicked)
	default:
		g.failLocked(&UnitError{Lane: g.cfg.Width.Lane, Unit: unit.Name, Index: unit.Index, Err: err})
	}
	if g.cfg.Progress != nil {
		g.cfg.Progress(g.progress)
	}
}

func (g *Group) fail(err error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	g.failLocked(err)
}

// failLocked records the first failure and cancels the fan-out with it. Later
// failures are the cancellation's consequences, not its cause.
func (g *Group) failLocked(err error) {
	if g.failure != nil {
		return
	}
	g.failure = err
	g.cancel(err)
}

// stopped records why Go refused a unit and returns ErrStopped wrapping it.
func (g *Group) stopped() error {
	g.mu.Lock()
	defer g.mu.Unlock()
	cause := g.failure
	if cause == nil {
		cause = fmt.Errorf("fan-out %s: %w", g.cfg.Width.Lane, context.Cause(g.ctx))
		if g.refused == nil {
			g.refused = cause
		}
	}
	return fmt.Errorf("%w: %w", ErrStopped, cause)
}

func (g *Group) releaseAdmission(unit Unit) {
	if unit.Weight > 0 {
		g.releaseWeight(unit.Weight)
	}
	g.slots.Release(1)
}

// Run runs fn over items, Config.Width.N at once, and returns the results in
// input order. A unit whose error Config.Irreducible accepts has the zero
// value in results and is listed in the returned unresolved units.
func Run[T, R any](ctx context.Context, cfg Config, items []T, name func(int, T) string,
	fn func(context.Context, int, T) (R, error)) ([]R, []UnresolvedUnit, error) {
	if name == nil || fn == nil {
		return nil, nil, fmt.Errorf("fan-out %s requires a unit name and a function", cfg.Width.Lane)
	}
	group, err := NewGroup(ctx, cfg)
	if err != nil {
		return nil, nil, err
	}
	results := make([]R, len(items))
	for i := range items {
		item := items[i]
		if err := group.Go(Unit{Index: i, Name: name(i, item)}, func(ctx context.Context) error {
			value, err := fn(ctx, i, item)
			if err != nil {
				return err
			}
			results[i] = value
			return nil
		}); err != nil {
			break
		}
	}
	if err := group.Wait(); err != nil {
		return nil, nil, err
	}
	return results, group.Unresolved(), nil
}
