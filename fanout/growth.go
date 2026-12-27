package fanout

import (
	"context"
	"errors"
	"fmt"
	"slices"
)

// ErrYield is what Growth.Grow returns to a unit that must give back what it grew by and start its work over: every
// running unit was waiting to grow, so none could release anything, and this one held growth an earlier waiter
// needs. The unit returns all it holds (Shrink of Held) and starts over; its work, deterministic, gives the same
// result when it runs again.
var ErrYield = errors.New("fan-out: every running unit waits to grow; give back the growth and start the work over")

// ErrOverBudget is what Growth.GrowOrSplit returns to the unit the ledger would otherwise force beyond its capacity
// (Grow's forced case): the unit splits or spills its work, or stops at its budget, and never holds more than the
// capacity.
var ErrOverBudget = errors.New("fan-out: the growth does not fit the capacity beside the running units, and is not forced")

// Growth is one running unit's charge on its group's weight ledger beyond its admission weight, for memory its work
// takes as it goes (a charge that follows the work rather than an estimate made before it). A unit's work takes one
// with Group.Growth and never shares it; it returns what it holds with Shrink before the work returns.
type Growth struct {
	g    *Group
	held int64
	n    int64 // while waiting: the weight asked for
}

// Growth opens a running unit's growth on the group's ledger.
func (g *Group) Growth() *Growth { return &Growth{g: g} }

// Held is what the unit holds of its growth.
func (r *Growth) Held() int64 {
	r.g.mu.Lock()
	defer r.g.mu.Unlock()
	return r.held
}

// Grow adds n to what the unit holds. It waits, first come first served (and ahead of units waiting for admission),
// while n does not fit beside what the running units hold, until other units finish or shrink. When every running
// unit is waiting to grow, none can release anything, so the ledger breaks the wait: when the first would fit once
// the waiters behind it give back their growth, each of them holding growth is told to yield (ErrYield: it returns
// its growth); when it would not, the waiter holding the most growth (the first when none holds any) takes n beyond
// the capacity (forced: it runs as a unit costing more than the capacity runs, alone) and the caller reports it. It
// returns ctx's error when ctx ends first.
func (r *Growth) Grow(ctx context.Context, n int64) (forced bool, err error) {
	return r.grow(ctx, n, true)
}

// GrowOrSplit is Grow for a unit that can split, spill or stop its work instead of holding more than the capacity:
// where Grow would force it beyond the capacity, it returns ErrOverBudget, charging nothing: the unit closes the part
// of its work it holds and gives its growth back (or stops), and the waiters go on as they would once it shrinks or
// ends. It never forces. Told to yield its growth to an earlier waiter, it returns ErrYield as Grow does: a unit that
// can split closes its part there; one that cannot gives back what it holds and starts its work over. A yield is never
// a stop: the unit fits once the others are done, so stopping it there made its result depend on the width and the
// order units ran in.
func (r *Growth) GrowOrSplit(ctx context.Context, n int64) error {
	_, err := r.grow(ctx, n, false)
	return err
}

func (r *Growth) grow(ctx context.Context, n int64, force bool) (forced bool, err error) {
	g := r.g
	if n <= 0 || g.cfg.Weight <= 0 {
		return false, fmt.Errorf("fan-out %s: growing by %d of a weight capacity of %d", g.cfg.Width.Lane, n, g.cfg.Weight)
	}
	g.mu.Lock()
	defer g.mu.Unlock()
	if len(g.waiting) == 0 && g.held+n <= g.cfg.Weight {
		g.held, r.held = g.held+n, r.held+n
		return false, nil
	}
	r.n = n
	g.waiting = append(g.waiting, r)
	g.notifyLocked() // a waiter may now find every running unit waiting
	leave := func() {
		g.waiting = slices.DeleteFunc(g.waiting, func(w *Growth) bool { return w == r })
		r.n = 0
		g.notifyLocked()
	}
	for {
		first := g.waiting[0] == r
		if first && g.held+n <= g.cfg.Weight {
			leave()
			g.held, r.held = g.held+n, r.held+n
			return false, nil
		}
		if int64(len(g.waiting)) >= g.progress.Running { // every running unit waits: no one releases unless told to
			head, later := g.waiting[0], int64(0)
			for _, w := range g.waiting[1:] {
				later += w.held
			}
			switch {
			case g.held-later+head.n <= g.cfg.Weight:
				// the first fits once the later waiters give back their growth: each one holding growth yields
				if !first && r.held > 0 {
					leave()
					return false, ErrYield
				}
			case r == g.heaviestWaiterLocked() && !force:
				// the waiter the ledger would force does not take n beyond the capacity: it splits, spills or stops
				// its work (GrowOrSplit), and the others go on as they would once it shrinks or ends
				leave()
				return false, ErrOverBudget
			case r == g.heaviestWaiterLocked():
				// nothing the later waiters hold lets the first fit: the waiter holding the most growth goes on beyond
				// the capacity, the others waiting until it ends or shrinks. Forcing the first instead let a forced unit
				// that asked again be told to yield behind it, and every unit then yielded in turn, none ending.
				leave()
				g.held, r.held = g.held+n, r.held+n
				return true, nil
			}
		}
		changed := g.weightChanged
		g.mu.Unlock()
		select {
		case <-ctx.Done():
			g.mu.Lock()
			leave()
			return false, ctx.Err()
		case <-changed:
		}
		g.mu.Lock()
	}
}

// heaviestWaiterLocked is the waiting unit holding the most growth, the earliest of them on a tie (the first waiter
// when none holds any).
func (g *Group) heaviestWaiterLocked() *Growth {
	h := g.waiting[0]
	for _, w := range g.waiting[1:] {
		if w.held > h.held {
			h = w
		}
	}
	return h
}

// Shrink returns n of what the unit grew by, forced or not.
func (r *Growth) Shrink(n int64) error {
	g := r.g
	g.mu.Lock()
	defer g.mu.Unlock()
	if n <= 0 || n > r.held {
		return fmt.Errorf("fan-out %s: shrinking by %d with %d grown", g.cfg.Width.Lane, n, r.held)
	}
	g.held, r.held = g.held-n, r.held-n
	g.notifyLocked()
	return nil
}
