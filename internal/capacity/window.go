package capacity

import (
	"context"
	"fmt"
	"sync"
)

// Window charges one unit for an ordered fan-out inside it. Each entry holds an estimate from its start until its
// commit, and its commit keeps part of what the entry held for the rest of the unit (an emitter output's decoded
// declarations, kit/front emit). Both are charged to the unit through grow and shrink (run.Unit's Grow and Shrink),
// so the unit's charge on its step's ledger follows what it holds, and a unit that stops at its budget
// (run.Spec.StopAtBudget) narrows before it stops. Entries enter in index order. An entry waits while the entries
// before it, still in flight, hold the room its estimate needs within the budget, and enters as they commit. With
// none in flight, an entry whose estimate is more than the room left runs alone holding that room, as a fan-out's
// unit costing more than its budget runs alone holding the budget (admit): an estimate is no measure of what one
// entry needs. What a commit keeps is measured, so a commit never waits: what it keeps beyond its entry's charge is
// grown at once, and once the unit keeps more than its budget, its grow stops it, irreducible at this claim, naming
// the bytes it needs.
type Window struct {
	grow   func(ctx context.Context, n int64) error
	shrink func(n int64) error
	budget int64

	mu       sync.Mutex
	cond     *sync.Cond
	held     int64 // the unit's charge: its admitted cost, the entries in flight and what commits kept
	inflight int   // entries entered and not committed
	next     int   // the index of the next entry to enter
	// growing makes the unit's grows one at a time: the unit's growth is one account of its step's ledger, which
	// takes one grow at a time (fanout.Growth)
	growing sync.Mutex
}

// NewWindow is the window of a unit charged admitted bytes by admission, within budget bytes of its step's memory.
func NewWindow(budget, admitted int64, grow func(ctx context.Context, n int64) error, shrink func(n int64) error) (*Window, error) {
	if admitted < 0 || budget <= 0 {
		return nil, fmt.Errorf("capacity: a window of %d admitted bytes in a budget of %d", admitted, budget)
	}
	w := &Window{grow: grow, shrink: shrink, budget: budget, held: admitted}
	w.cond = sync.NewCond(&w.mu)
	return w, nil
}

// Enter enters entry i, which holds n bytes until its commit (Settle), and returns the bytes it was charged: n, or
// with no entry in flight the room the budget has left when n is more. It waits for the entries before i to enter,
// then while entries in flight hold what n would take past the budget. Its error is the unit's grow's (a stop at the
// budget, a yield) or ctx's.
func (w *Window) Enter(ctx context.Context, i int, n int64) (int64, error) {
	w.mu.Lock()
	var stop func() bool
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	for w.next != i || w.inflight > 0 && w.held+n > w.budget {
		if err := ctx.Err(); err != nil {
			w.mu.Unlock()
			return 0, err
		}
		w.wait(ctx, &stop)
	}
	n = max(0, min(n, w.budget-w.held))
	w.mu.Unlock()
	var err error
	if n > 0 {
		w.growing.Lock()
		err = w.grow(ctx, n)
		w.growing.Unlock()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.next++
	if err != nil {
		w.cond.Broadcast()
		return 0, err
	}
	w.held += n
	w.inflight++
	w.cond.Broadcast()
	return n, nil
}

// Settle commits an entry that was charged n bytes (Enter) and kept kept bytes for the rest of the unit: what it was
// charged beyond kept is returned, what it kept beyond n is grown.
func (w *Window) Settle(ctx context.Context, n, kept int64) error {
	var err error
	switch {
	case kept < n:
		err = w.shrink(n - kept)
	case kept > n:
		w.growing.Lock()
		err = w.grow(ctx, kept-n)
		w.growing.Unlock()
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	w.inflight--
	if err == nil { // else the entry's n is still charged, and nothing beyond it
		w.held += kept - n
	}
	w.cond.Broadcast()
	if err != nil {
		return fmt.Errorf("settling a window entry of %d bytes keeping %d: %w", n, kept, err)
	}
	return nil
}

// wait waits, holding mu, for the next change of the window or the end of ctx (stop ends the latter's watch; the
// caller calls it once it no longer waits).
func (w *Window) wait(ctx context.Context, stop *func() bool) {
	if *stop == nil {
		*stop = context.AfterFunc(ctx, func() {
			w.mu.Lock()
			defer w.mu.Unlock()
			w.cond.Broadcast()
		})
	}
	w.cond.Wait()
}
