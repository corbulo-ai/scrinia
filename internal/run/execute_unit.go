package run

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// handle is the Unit a work function sees.
type handle struct {
	exec *Executor
	id   UnitID
	work map[capacity.LimitID]int64
	subs atomic.Int64 // sub-units settled: a unit's work may settle them from several goroutines (Sub)
	mu   sync.Mutex   // guards wrote: a unit's work may write from several goroutines
	// wrote is what the work wrote in this run (Wrote), handed to the unit's Result
	wrote Counts
	// mem is the step's ledger (nil for a unit run outside a step's fan-out: planning); memory its budget's limit;
	// budget that limit's bytes; admitted what admission holds for the unit (capacity.Held); cost the unit's own
	// estimated cost (Spec.Cost), above admitted when it costs more than the whole budget; grown what the unit
	// charged beyond its admitted cost and has not returned, asking what Grows under way ask (both guarded by mu)
	mem      capacity.Memory
	memory   capacity.LimitID
	budget   int64
	admitted int64
	cost     int64
	grown    int64
	asking   int64
	// stop: a Grow past budget stops the unit (Spec.StopAtBudget)
	stop bool
	// subsKept: the unit's sub-units outlive it (a whole-generation unit, Spec.SubsKept); their outputs are pinned
	// and listed apart (cache.subs)
	subsKept bool
	// prof is the unit's profile (Unit.Profile); nil outside runUnit
	prof *Profile
	// ranAlone: a Grow was forced beyond the ledger's free weight while every running unit waited, and its LimitHit
	// sent (guarded by mu); stated once. The unit itself stays within the budget (Grow).
	ranAlone bool
}

func (h *handle) ID() UnitID { return h.id }

func (h *handle) Profile() *Profile { return h.prof }

// Grow charges n more bytes to the unit on its step's ledger. A unit that stops at its budget (Spec.StopAtBudget)
// never holds more than its step's whole budget (of the run's claim, capacity.Limits): a Grow that would take what it
// holds (its admitted cost and its growth) past it stops the unit, irreducible at this claim, with a Budget failure
// naming the limit (ClassTransient: a larger claim stops causing it, so it is never cached), and the step records it
// unresolved (OutcomeRecordedOpen). A unit that can split or spill its work does so before it asks. Otherwise a Grow
// waits for the others as the ledger says (capacity.Memory). A unit that stops at its budget is never forced past
// the ledger's free weight (capacity.Memory.GrowOrSplit): where it would be, it stops the same way; any other unit
// forced past it is reported once (OutcomeRanAlone). Told to yield (capacity.ErrYield), it returns that error: the
// executor gives back the unit's growth and runs its work again (runUnit), so a yield never stops a unit.
func (h *handle) Grow(ctx context.Context, n int64) error {
	if h.mem == nil {
		return fmt.Errorf("run: unit %s has no memory ledger to grow on", h.id.Name)
	}
	if y := h.exec.opt.Yields; y != nil && y(h.id) {
		return capacity.ErrYield
	}
	h.mu.Lock()
	held := h.admitted + h.grown + h.asking
	// own is what the unit holds by its own cost: a unit that costs more than the whole budget is admitted at the
	// budget (capacity.Held) and runs alone, so what it needs is its cost and growth, not the budget it was clamped to
	// (Keycloak's publication units, admitted at the 3.26 GB budget for a held generation that costs more,
	// named a claim 1.1% above the one they stopped under, which stops them again)
	own := max(h.cost, h.admitted) + h.grown + h.asking
	injected := h.stop && n > 0 && h.exec.opt.Stops != nil && h.exec.opt.Stops(h.id)
	if injected {
		own = max(own, h.budget) // an injected stop needs what a unit at its whole budget asking n more needs
	}
	if h.stop && n > 0 && (held+n > h.budget || injected) {
		h.mu.Unlock()
		h.exec.emit(LimitHit{ID: h.id, Limit: h.memory, Outcome: OutcomeRecordedOpen})
		name := h.exec.lim.Get(h.memory).Name
		e := Fail(ClassTransient, model.ReasonBudget, "%s holds %d bytes and asks %d more, past its step's memory budget %s (%d bytes of the run's claim)",
			h.id.Name, held, n, name, h.budget)
		return h.stopped(e, name, own+n)
	}
	h.asking += n
	h.mu.Unlock()
	var forced bool
	var err error
	if h.stop {
		// a unit that stops at its budget is never forced beyond the ledger's free weight: where it would be, it
		// stops as past its budget (the others' held weight leaves it no room within the run's claim)
		err = h.mem.GrowOrSplit(ctx, n)
	} else {
		forced, err = h.mem.Grow(ctx, n)
	}
	h.mu.Lock()
	h.asking -= n
	if errors.Is(err, capacity.ErrOverBudget) {
		h.mu.Unlock()
		h.exec.emit(LimitHit{ID: h.id, Limit: h.memory, Outcome: OutcomeRecordedOpen})
		name := h.exec.lim.Get(h.memory).Name
		e := Fail(ClassTransient, model.ReasonBudget, "%s holds %d bytes and asks %d more, which do not fit beside the running units within its step's memory budget %s (%d bytes of the run's claim)",
			h.id.Name, held, n, name, h.budget)
		return h.stopped(e, name, max(h.budget, own)+n)
	}
	if err != nil {
		h.mu.Unlock()
		return err
	}
	h.grown += n
	first := forced && !h.ranAlone
	h.ranAlone = h.ranAlone || forced
	h.mu.Unlock()
	h.exec.emit(UnitCharged{ID: h.id, Bytes: n})
	if first {
		h.exec.emit(LimitHit{ID: h.id, Limit: h.memory, Outcome: OutcomeRanAlone})
	}
	return nil
}

// stopped completes the Budget failure e of a unit stopped at its budget, limit name, needing needs bytes of it
// (UnitError.Needs) and so the claim that holds them (UnitError.NeedsClaim).
func (h *handle) stopped(e *UnitError, name string, needs int64) *UnitError {
	e.Limit, e.Needs = name, needs
	claim, err := capacity.ClaimHolding(h.memory, needs)
	if err != nil {
		// a step whose budget is no claim-derived limit stops its units with no claim to name: a defect of the step
		return &UnitError{Class: ClassInternal, Reason: model.ReasonInternalFailure,
			Message: fmt.Sprintf("%s stopped at its budget %s: %v", h.id.Name, name, err)}
	}
	e.NeedsClaim = claim
	e.Message += fmt.Sprintf(": it needs %d bytes of %s, which a claim of %d bytes holds", needs, name, claim)
	return e
}

func (h *handle) Shrink(n int64) error {
	h.mu.Lock()
	if n <= 0 || n > h.grown {
		h.mu.Unlock()
		return fmt.Errorf("run: unit %s returns %d bytes with %d grown", h.id.Name, n, h.grown)
	}
	h.grown -= n
	h.mu.Unlock()
	h.exec.emit(UnitCharged{ID: h.id, Bytes: -n})
	return h.mem.Shrink(n)
}

// shrinkAll returns what the unit still holds of its growth when its work has returned (a work that failed or
// panicked between a Grow and its Shrink).
func (h *handle) shrinkAll() error {
	h.mu.Lock()
	n := h.grown
	h.mu.Unlock()
	if n == 0 {
		return nil
	}
	return h.Shrink(n)
}

func (h *handle) Wrote(c Counter, n int64) error {
	if !c.Written() {
		return fmt.Errorf("run: %s counts no write of the run: it belongs in the unit's output", c.Label(""))
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.wrote == nil {
		h.wrote = Counts{}
	}
	h.wrote.Add(c, "", n)
	return nil
}

func (h *handle) Charge(limit capacity.LimitID, n int64) bool {
	h.work[limit] += n
	return h.work[limit] <= h.exec.lim.Value(limit)
}

func (h *handle) LimitHit(limit capacity.LimitID, outcome LimitOutcome) {
	h.exec.emit(LimitHit{ID: h.id, Limit: limit, Outcome: outcome})
}

// Cached reads a settled output from the cache, ignoring -from (it reads what this run's earlier units settled).
// A failure settled under the key is returned as the error.
func (h *handle) Cached(step model.Stage, key Key) (output []byte, ok bool, err error) {
	ent, found, err := h.exec.cache.get(step, key)
	if err != nil {
		return nil, false, &ToolError{Err: err}
	}
	if !found {
		return nil, false, nil
	}
	if ent.failure != nil {
		return nil, false, ent.failure
	}
	if h.subsKept {
		h.exec.cache.settleSub(step, key) // a kept sub-unit's record read here is listed as one settled (cache.subs)
	}
	return ent.output, true, nil
}

// Sub settles one sub-unit through the same cache rules as a unit (O1).
func (h *handle) Sub(id UnitID, key Key, work func() ([]byte, error)) (Result, error) {
	return h.SubReuse(id, key, nil, work)
}

// SubReuse settles one sub-unit like Sub, reusing a cached output only while holds (when set) reports it holds.
func (h *handle) SubReuse(id UnitID, key Key, holds func(output []byte) (bool, error), work func() ([]byte, error)) (Result, error) {
	e := h.exec
	n := h.subs.Add(1)
	defer func() { e.emit(Progress{ID: h.id, Subs: int(n), At: e.opt.Clock.Now()}) }()
	ignore := e.opt.Mode == ModeFromStep && id.Step >= e.opt.From
	if !ignore {
		ent, ok, err := e.cache.get(id.Step, key)
		if err != nil {
			return Result{}, &ToolError{Err: err}
		}
		if ok && ent.failure == nil && holds != nil {
			if ok, err = holds(ent.output); err != nil {
				return Result{}, &ToolError{Err: err}
			}
			if !ok {
				// a blob the cached output names is gone: the base generation's output of the key, when it holds
				base, bok, err := e.cache.getBase(id.Step, key)
				if err != nil {
					return Result{}, &ToolError{Err: err}
				}
				if bok {
					if ok, err = holds(base.output); err != nil {
						return Result{}, &ToolError{Err: err}
					}
					ent = base
				}
			}
		}
		if ok && (ent.failure == nil || e.opt.Mode != ModeRetryFailed) {
			r := Result{ID: id, Key: key, State: StateReused, Output: ent.output}
			if ent.failure != nil {
				r.State, r.Output, r.Err = StateFailed, nil, ent.failure
			} else if h.subsKept {
				e.cache.settleSub(id.Step, key)
			}
			now := e.opt.Clock.Now()
			e.emit(UnitFinished{ID: id, Key: key, State: r.State, Err: r.Err, Start: now, End: now, Held: int64(len(r.Output))})
			return r, nil
		}
	}
	start := e.opt.Clock.Now()
	e.emit(UnitStarted{ID: id, Key: key, Attempt: 1, At: start, Parent: h.id})
	var out []byte
	werr := capacity.Recover(func() error {
		e.inject(id)
		var err error
		out, err = work()
		return err
	})
	r := Result{ID: id, Key: key, State: StateDone, Output: out}
	if werr != nil {
		var te *ToolError
		if errors.As(werr, &te) {
			return Result{}, te
		}
		r = Result{ID: id, Key: key, State: StateFailed, Err: classify(werr)}
	}
	if r.Err == nil || r.Err.Class != ClassTransient {
		// a sub-unit's output is cached for reuse only, except a Publish sub-unit's (a blob the unit settles for the
		// run's publication, store.SettleBlob, which reads it back from the cache: cache_space.go) and a kept one's
		// (listed with the generation once the run ends: an entry the bound evicted first would be lost, subsLost)
		if err := e.cache.put(id.Step, key, r.Output, r.Err, id.Step == model.StagePublish || h.subsKept); err != nil {
			return Result{}, &ToolError{Err: err}
		}
		if r.Err == nil && h.subsKept {
			e.cache.settleSub(id.Step, key) // a kept sub-unit: listed apart (cache.subs)
		}
	}
	e.emit(UnitFinished{ID: id, Key: key, State: r.State, Ran: true, Err: r.Err, Start: start, End: e.opt.Clock.Now(),
		Held: int64(len(r.Output))})
	return r, nil
}

// unit settles unit i of step s. The returned error stops the step (cancellation, cache I/O); a unit failure is
// recorded in the result instead. mem is the step's ledger the unit grows on.
func (e *Executor) unit(ctx context.Context, s Step, i int, results []Result, mem capacity.Memory) (Result, error) {
	spec := s.Units[i]
	deps := make([]Result, len(spec.Deps))
	for j, d := range spec.Deps {
		deps[j] = results[d]
	}
	// began is when the unit's reuse decision began: its key, the cache lookup and its Reuse and Holds checks (the
	// store's Has of each blob they name) are its Check, reported apart from its work (StepReport.Reuse).
	began := e.opt.Clock.Now()
	// settle records a unit that did not run (reused, planned, or failed before it could start).
	settle := func(r Result) Result {
		now := e.opt.Clock.Now()
		e.emit(UnitFinished{ID: r.ID, Key: r.Key, State: r.State, Err: r.Err, Start: now, End: now, Check: now.Sub(began), Peak: heapLive(),
			Held: int64(len(r.Output)), Library: spec.Library})
		return r
	}
	if e.opt.Mode == ModePlan {
		for _, d := range deps {
			if d.State == StatePlanned && d.Output == nil {
				return settle(Result{ID: spec.ID, State: StatePlanned}), nil
			}
		}
	}
	key, err := keyOf(spec, deps)
	if err != nil {
		return settle(Result{ID: spec.ID, State: StateFailed, Err: internal(err)}), nil
	}
	ignore := (e.opt.Mode == ModeFromStep && s.Stage >= e.opt.From) || spec.Rerun
	refused := false // the cache held the unit's output under its key, and a blob it names is gone (ReuseGone)
	if !ignore {
		ent, ok, err := e.cache.get(s.Stage, key)
		if err != nil {
			return Result{ID: spec.ID, Key: key, State: StatePending}, err
		}
		retry := ent.failure != nil && e.opt.Mode == ModeRetryFailed
		var checked [][32]byte // the blobs the Reuse check found stored, when it holds
		if ok && !retry && ent.failure == nil && spec.Reuse != nil {
			c, err := spec.Reuse(ent.output)
			if err != nil {
				return Result{ID: spec.ID, Key: key, State: StatePending}, &ToolError{Err: err}
			}
			ok, refused, checked = c.Verdict == ReuseHolds, c.Verdict == ReuseGone, c.Holds
			if refused {
				// a blob the cached output names is gone (a dropped generation's, swept): the base generation's output
				// of the key, when it holds, replaces it in the cache and is reused instead of running the unit again
				base, bok, err := e.cache.getBase(s.Stage, key)
				if err != nil {
					return Result{ID: spec.ID, Key: key, State: StatePending}, &ToolError{Err: err}
				}
				if bok {
					c, err := spec.Reuse(base.output)
					if err != nil {
						return Result{ID: spec.ID, Key: key, State: StatePending}, &ToolError{Err: err}
					}
					if c.Verdict == ReuseHolds {
						ent, ok, refused, checked = base, true, false, c.Holds
					}
				}
			}
		}
		if ok && !retry {
			r := Result{ID: spec.ID, Key: key, State: StateReused, Output: ent.output}
			if ent.failure != nil {
				r.State, r.Output, r.Err = StateFailed, nil, ent.failure
			}
			held := checked
			if held == nil {
				if held, err = holdsOf(spec, r); err != nil {
					return Result{ID: spec.ID, Key: key, State: StatePending}, &ToolError{Err: err}
				}
			}
			e.cache.settle(s.Stage, key, held)
			return settle(r), nil
		}
	}
	if e.opt.Mode == ModePlan {
		r := Result{ID: spec.ID, Key: key, State: StatePlanned}
		if spec.PlanRuns {
			h := &handle{exec: e, id: spec.ID, work: map[capacity.LimitID]int64{}}
			werr := capacity.Recover(func() error {
				var err error
				r.Output, err = spec.Work(ctx, h, deps)
				return err
			})
			if werr != nil {
				r.Output, r.Err = nil, classify(werr)
			}
		}
		return settle(r), nil
	}
	return e.runUnit(ctx, s, spec, key, deps, mem, e.opt.Clock.Now().Sub(began), refused)
}

// holdsOf is what a settled output names that its reuse reads (Spec.Holds); none for a failure or a unit without it.
func holdsOf(spec Spec, r Result) ([][32]byte, error) {
	if spec.Holds == nil || r.State == StateFailed || r.Output == nil {
		return nil, nil
	}
	h, err := spec.Holds(r.Output)
	if err != nil {
		return nil, fmt.Errorf("%s: the blobs its output names: %w", spec.ID.Name, err)
	}
	return h, nil
}

func keyOf(spec Spec, deps []Result) (k Key, err error) {
	err = capacity.Recover(func() error {
		var kerr error
		k, kerr = spec.Key(deps)
		return kerr
	})
	if err != nil {
		return Key{}, fmt.Errorf("computing the input key: %w", err)
	}
	return k, nil
}

func (e *Executor) runUnit(ctx context.Context, s Step, spec Spec, key Key, deps []Result, mem capacity.Memory, check time.Duration, refused bool) (Result, error) {
	e.mu.Lock()
	e.attempts[s.Stage.String()+"/"+spec.ID.Name]++
	attempt := e.attempts[s.Stage.String()+"/"+spec.ID.Name]
	e.mu.Unlock()
	start := e.opt.Clock.Now()
	// The unit is charged what admission holds for it: its cost, or the step's whole budget when it costs more.
	charged := capacity.Held(e.lim, s.Memory, spec.Cost)
	e.emit(UnitStarted{ID: spec.ID, Key: key, Attempt: attempt, At: start, Charged: charged})
	h := &handle{exec: e, id: spec.ID, work: map[capacity.LimitID]int64{}, mem: mem, memory: s.Memory,
		budget: e.lim.Value(s.Memory), admitted: charged, cost: spec.Cost, stop: spec.StopAtBudget, prof: e.unitProfile(spec.ID, start),
		subsKept: spec.ID.Kind == UnitGeneration || spec.SubsKept}
	var out []byte
	var werr error
	for {
		werr = capacity.Recover(func() error {
			e.inject(spec.ID)
			var err error
			out, err = spec.Work(ctx, h, deps)
			return err
		})
		if err := h.shrinkAll(); err != nil {
			return Result{ID: spec.ID, Key: key, State: StatePending}, &ToolError{Err: err}
		}
		// The ledger asked the unit to yield (every running unit waited to grow and an earlier waiter needs what it
		// held): its growth is given back and its work runs again, from the start. The work is deterministic and
		// keeps nothing of an attempt that did not return (a publication run commits its lines on success), so the
		// unit's result is the one it gives alone: never a stop, whatever the width and the order units ran in.
		if !errors.Is(werr, capacity.ErrYield) || ctx.Err() != nil {
			break
		}
		e.emit(LimitHit{ID: spec.ID, Limit: s.Memory, Outcome: OutcomeYielded})
		h.work = map[capacity.LimitID]int64{} // the attempt's fuse counts: the next attempt counts from none
	}
	r := Result{ID: spec.ID, Key: key, State: StateDone, Output: out, Wrote: h.wrote}
	var te *ToolError
	if errors.As(werr, &te) {
		return Result{ID: spec.ID, Key: key, State: StatePending}, te
	}
	if werr != nil {
		if ctx.Err() != nil {
			e.emit(UnitFinished{ID: spec.ID, Key: key, State: StatePending, Ran: true, Start: start, End: e.opt.Clock.Now(),
				Work: h.work, Charged: charged, Peak: heapLive(), Library: spec.Library})
			return Result{ID: spec.ID, Key: key, State: StatePending}, ctx.Err()
		}
		r = Result{ID: spec.ID, Key: key, State: StateFailed, Err: classify(werr)}
	}
	e.settled(spec.ID, h.prof, e.opt.Clock.Now().Sub(start))
	if r.Err == nil || r.Err.Class != ClassTransient {
		if err := e.cache.put(s.Stage, key, r.Output, r.Err, true); err != nil {
			return r, err
		}
		held, err := holdsOf(spec, r)
		if err != nil {
			return Result{ID: spec.ID, Key: key, State: StatePending}, &ToolError{Err: err}
		}
		e.cache.settle(s.Stage, key, held)
	}
	e.emit(UnitFinished{ID: spec.ID, Key: key, State: r.State, Ran: true, Err: r.Err, Start: start, End: e.opt.Clock.Now(), Check: check,
		Refused: refused, Work: h.work, Charged: charged, Peak: heapLive(), Held: int64(len(r.Output)), Library: spec.Library})
	return r, nil
}

// classify turns a work function's error into a UnitError: its own when it returned one, an internal failure with
// the stack for a panic, and otherwise by the failure's source, never by the errno alone:
//   - transient, never cached: a cancelled context; an error the environment causes and can stop causing, whatever
//     its source (environmental: I/O, space, process resource limits, interrupted or refused calls, the network);
//     anything from the store, its records or the cache (SourceStore: an evicted blob's ENOENT is the store's, not
//     the input's); and an operating-system or network error that names no source (it is no checkout read, the one
//     source that is the input's);
//   - deterministic, cached and never re-run on an unchanged key: reading the checkout (SourceCheckout: EACCES,
//     ENOENT, EISDIR, ELOOP, ENAMETOOLONG and the like fail the same way on the same checkout);
//   - internal, cached until the code changes: any other error no code classified (a defect of the step, never
//     silently tolerated).
func classify(err error) *UnitError {
	var ue *UnitError
	if errors.As(err, &ue) {
		return ue
	}
	var pe *capacity.PanicError
	if errors.As(err, &pe) {
		return &UnitError{Class: ClassInternal, Reason: model.ReasonInternalFailure, Message: pe.Error(), Stack: string(pe.Stack)}
	}
	transient := func(what string) *UnitError {
		return &UnitError{Class: ClassTransient, Reason: model.ReasonInternalFailure, Message: what + ": " + err.Error()}
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		return transient("cancelled")
	}
	var errno syscall.Errno
	if errors.As(err, &errno) && environmental[errno] {
		return transient("environment error")
	}
	var se *SourceError
	if errors.As(err, &se) {
		switch se.Source {
		case SourceCheckout:
			return &UnitError{Class: ClassDeterministic, Reason: model.ReasonInternalFailure, Message: "reading the checkout: " + err.Error()}
		case SourceStore:
			return transient("store error")
		case SourceInvalid:
		}
		return internal(fmt.Errorf("an error marked with source %v: %w", se.Source, err))
	}
	var ne net.Error
	if errors.As(err, &errno) || errors.As(err, &ne) {
		return transient("I/O error of no stated source")
	}
	return internal(fmt.Errorf("unclassified error: %w", err))
}

// environmental are the operating-system errors the environment causes and can stop causing, whichever source raised
// them: I/O and space (EIO, ENOSPC, EDQUOT, EROFS, ESTALE, EBUSY), process resource limits (EMFILE, ENFILE, ENOMEM,
// ENOBUFS), interrupted or retryable calls (EAGAIN, EINTR), and the network (ETIMEDOUT, ECONNRESET, ECONNREFUSED,
// ECONNABORTED, ENETUNREACH, EHOSTUNREACH, EPIPE).
var environmental = map[syscall.Errno]bool{
	syscall.EIO: true, syscall.ENOSPC: true, syscall.EDQUOT: true, syscall.EROFS: true, syscall.ESTALE: true, syscall.EBUSY: true,
	syscall.EMFILE: true, syscall.ENFILE: true, syscall.ENOMEM: true, syscall.ENOBUFS: true,
	syscall.EAGAIN: true, syscall.EINTR: true,
	syscall.ETIMEDOUT: true, syscall.ECONNRESET: true, syscall.ECONNREFUSED: true, syscall.ECONNABORTED: true,
	syscall.ENETUNREACH: true, syscall.EHOSTUNREACH: true, syscall.EPIPE: true,
}

func internal(err error) *UnitError {
	var pe *capacity.PanicError
	if errors.As(err, &pe) {
		return &UnitError{Class: ClassInternal, Reason: model.ReasonInternalFailure, Message: err.Error(), Stack: string(pe.Stack)}
	}
	return &UnitError{Class: ClassInternal, Reason: model.ReasonInternalFailure, Message: err.Error()}
}

// Output reads a settled output of step under key from the cache (a failure is not one).
func (e *Executor) Output(step model.Stage, key Key) (output []byte, ok bool, err error) {
	ent, found, err := e.cache.get(step, key)
	if err != nil {
		return nil, false, &ToolError{Err: err}
	}
	if found && ent.failure == nil {
		return ent.output, true, nil
	}
	return nil, false, nil // a settled failure is no output
}

// inject panics in unit id's work when Options.Panics names it: failure injection, the way a defect would fail it.
func (e *Executor) inject(id UnitID) {
	if e.opt.Panics != nil && e.opt.Panics(id) {
		panic(fmt.Sprintf("injected failure of %s", id.Name))
	}
}
