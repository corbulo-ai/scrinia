package fanout

import (
	"context"
	"fmt"
	"sync"

	"golang.org/x/sync/semaphore"
)

// Ordered is a Group whose results are committed serially in input order.
// At most Config.Width.N units are produced but not yet committed (the
// reorder window), so a slow unit holds back at most that many results; with
// Config.WeightWindow the window is the weight capacity instead, each unit
// holding its weight from its submission until its commit.
type Ordered[R any] struct {
	group  *Group
	commit func(int, R) error
	window *semaphore.Weighted
	byWt   bool // the window is Config.Weight, held per unit by its weight

	mu        sync.Mutex
	submitted int
	next      int
	pending   map[int]R
	skipped   map[int]bool
	held      map[int]int64 // per submitted, uncommitted unit what it holds of the window
}

// NewOrdered opens an ordered fan-out whose first unit has index start; commit
// is called once per resolved unit, in index order, never concurrently. A unit
// whose error Config.Irreducible accepts is skipped in the commit order.
func NewOrdered[R any](ctx context.Context, cfg Config, start int, commit func(index int, value R) error) (*Ordered[R], error) {
	if commit == nil {
		return nil, fmt.Errorf("ordered fan-out %s requires a commit function", cfg.Width.Lane)
	}
	if start < 0 {
		return nil, fmt.Errorf("ordered fan-out %s requires a non-negative start, got %d", cfg.Width.Lane, start)
	}
	if cfg.WeightWindow && cfg.Weight <= 0 {
		return nil, fmt.Errorf("ordered fan-out %s: a weight window needs a weight capacity, got %d", cfg.Width.Lane, cfg.Weight)
	}
	group, err := NewGroup(ctx, cfg)
	if err != nil {
		return nil, err
	}
	window := int64(cfg.Width.N)
	if cfg.WeightWindow {
		window = cfg.Weight
	}
	return &Ordered[R]{
		group: group, commit: commit, window: semaphore.NewWeighted(window), byWt: cfg.WeightWindow,
		submitted: start, next: start, pending: map[int]R{}, skipped: map[int]bool{}, held: map[int]int64{},
	}, nil
}

// Context is the fan-out's context (Group.Context).
func (o *Ordered[R]) Context() context.Context { return o.group.Context() }

// Go starts fn as unit. Units are submitted in consecutive index order from
// start; Go blocks while the reorder window is full (or, with a weight window,
// cannot take the unit's weight), and otherwise as Group.Go does.
func (o *Ordered[R]) Go(unit Unit, fn func(context.Context) (R, error)) error {
	o.mu.Lock()
	expected := o.submitted
	o.mu.Unlock()
	if unit.Index != expected || fn == nil {
		err := fmt.Errorf("ordered fan-out %s: unit %s has index %d, expected %d", o.group.cfg.Width.Lane, unit.Name, unit.Index, expected)
		o.group.fail(err)
		return err
	}
	hold := int64(1)
	if o.byWt {
		hold = unit.Weight
		if hold <= 0 || hold > o.group.cfg.Weight {
			err := fmt.Errorf("ordered fan-out %s: unit %s weighs %d: a weight window admits a unit of weight 1 to %d", o.group.cfg.Width.Lane, unit.Name, hold, o.group.cfg.Weight)
			o.group.fail(err)
			return err
		}
	}
	if err := o.window.Acquire(o.group.ctx, hold); err != nil {
		return o.group.stopped()
	}
	o.mu.Lock()
	o.submitted++
	o.held[unit.Index] = hold
	o.mu.Unlock()
	err := o.group.Go(unit, func(ctx context.Context) error {
		value, err := fn(ctx)
		if err != nil {
			if o.group.cfg.Irreducible != nil && o.group.cfg.Irreducible(err) {
				if commitErr := o.deliver(unit.Index, value, false); commitErr != nil {
					return commitErr
				}
			}
			return err
		}
		return o.deliver(unit.Index, value, true)
	})
	if err != nil {
		o.mu.Lock()
		delete(o.held, unit.Index)
		o.mu.Unlock()
		o.window.Release(hold)
	}
	return err
}

// Wait waits for every unit and returns the error that stopped the fan-out;
// on success every submitted unit has been committed or skipped.
func (o *Ordered[R]) Wait() error {
	if err := o.group.Wait(); err != nil {
		return err
	}
	o.mu.Lock()
	defer o.mu.Unlock()
	if o.next != o.submitted {
		return fmt.Errorf("ordered fan-out %s committed through unit %d of %d", o.group.cfg.Width.Lane, o.next, o.submitted)
	}
	return nil
}

// Abort stops the fan-out with err (Group.Abort).
func (o *Ordered[R]) Abort(err error) { o.group.Abort(err) }

// Unresolved returns the skipped units (Group.Unresolved).
func (o *Ordered[R]) Unresolved() []UnresolvedUnit { return o.group.Unresolved() }

// deliver records a unit's result and commits every result that is now next in
// order. Commits run under the lock, so they are serial and in index order.
func (o *Ordered[R]) deliver(index int, value R, resolved bool) error {
	o.mu.Lock()
	defer o.mu.Unlock()
	if resolved {
		o.pending[index] = value
	} else {
		o.skipped[index] = true
	}
	for {
		if o.skipped[o.next] {
			delete(o.skipped, o.next)
		} else if ready, ok := o.pending[o.next]; ok {
			delete(o.pending, o.next)
			if err := o.commit(o.next, ready); err != nil {
				return fmt.Errorf("committing unit %d: %w", o.next, err)
			}
		} else {
			return nil
		}
		hold := o.held[o.next]
		delete(o.held, o.next)
		o.next++
		o.window.Release(hold)
	}
}
