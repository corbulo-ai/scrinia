package run

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// UnitKind is the granularity of a unit of work (R7).
type UnitKind uint8

// Unit kinds.
const (
	UnitInvalid    UnitKind = iota // zero value
	UnitRepository                 // the whole checkout (only discover: one walk)
	UnitFile                       // one file
	UnitBuildUnit                  // one build unit under one configuration
	UnitFunction                   // one callable body
	UnitComponent                  // one call-graph component
	UnitPart                       // one part of a build unit's stored body
	UnitGeneration                 // one published generation (its manifest)
)

var unitKindNames = [...]string{"invalid", "repository", "file", "build-unit", "function", "component", "part", "generation"}

func (k UnitKind) String() string { return enumName(unitKindNames[:], int(k), "UnitKind") }

// UnitID identifies a unit in the ledger and the report.
type UnitID struct {
	Step model.Stage // step the unit belongs to
	Kind UnitKind    // granularity
	Name string      // path, import path with configuration, or callable key text
}

// State is where a unit is in its life.
type State uint8

// Unit states (I1).
const (
	StateInvalid State = iota // zero value
	StatePending              // not started (also: a unit that was running when its run was killed)
	StateRunning              // started, not settled
	StateDone                 // ran and stored its output
	StateReused               // its output (or cached failure) was found under its key and not recomputed
	StateFailed               // ran and failed; deterministic and internal failures are cached
	StateSplit                // split into smaller units
	StatePlanned              // -plan: would run
)

var stateNames = [...]string{"invalid", "pending", "running", "done", "reused", "failed", "split", "planned"}

func (s State) String() string { return enumName(stateNames[:], int(s), "State") }

// Class is the class of a unit failure.
type Class uint8

// Failure classes.
const (
	ClassInvalid       Class = iota // zero value
	ClassDeterministic              // caused by the input: the same input fails the same way; never re-run unchanged
	ClassTransient                  // caused by the environment (I/O, space, cancellation); never cached
	ClassInternal                   // a defect of the indexer (panic, broken invariant); cached until the code changes
)

var classNames = [...]string{"invalid", "deterministic", "transient", "internal"}

func (c Class) String() string { return enumName(classNames[:], int(c), "Class") }

func enumName(names []string, i int, typ string) string {
	if i >= 0 && i < len(names) {
		return names[i]
	}
	return fmt.Sprintf("%s(%d)", typ, i)
}

// UnitError is a unit's failure. A work function returns one for every failure it can classify; any other error
// is recorded as internal.
type UnitError struct {
	Class   Class        // failure class
	Reason  model.Reason // typed reason
	Message string       // what happened
	Stack   string       // goroutine stack, for internal failures
	Limit   string       // ReasonBudget: the name of the limit the unit reached (capacity.Limit.Name); empty: none named
	// Needs is, for a unit stopped at its budget (StoppedAtBudget), the bytes its step's budget must hold for the
	// unit to have gone on: what it held (its admitted cost and growth) and the growth it asked for, past the budget;
	// or, stopped because the growth did not fit beside the running units, the budget and that growth (the others held
	// at most the budget less its own). A unit that costs more than the whole budget is admitted at the budget
	// (capacity.Held): its own cost stands for its admitted one, since that is what it holds. NeedsClaim is the smallest claim whose limit holds Needs
	// (capacity.ClaimHolding): what the project's next run claims (codegraph deriveRunMemoryClaim).
	Needs, NeedsClaim int64
}

func (e *UnitError) Error() string {
	return fmt.Sprintf("%s failure (%v): %s", e.Class, e.Reason, e.Message)
}

// StoppedAtBudget reports whether the unit stopped at its step's budget (Spec.StopAtBudget: reason Budget, the limit
// named): one irreducible unit recorded unresolved (its step stores its output Absent), never a defect of the run.
func (e *UnitError) StoppedAtBudget() bool {
	return e != nil && e.Reason == model.ReasonBudget && e.Limit != ""
}

// Fail returns a UnitError.
func Fail(class Class, reason model.Reason, format string, args ...any) *UnitError {
	return &UnitError{Class: class, Reason: reason, Message: fmt.Sprintf(format, args...)}
}

// LimitOutcome is what happened when a unit reached a limit (CF4).
type LimitOutcome uint8

// Limit outcomes.
const (
	OutcomeInvalid      LimitOutcome = iota // zero value
	OutcomeSplit                            // the unit was split into smaller units
	OutcomeRecordedOpen                     // the rest of the unit's work was recorded open: unresolved, reason Budget (never a failure)
	OutcomeRanAlone                         // the unit's cost exceeded the whole claim; it ran anyway, alone (S1-4)
	OutcomeFuseDefect                       // a fuse stopped the unit: a defect of the index; the unit fails alone, its outputs Absent
	OutcomeYielded                          // the ledger asked the unit to yield: its growth was given back and its work ran again
)

var outcomeNames = [...]string{"invalid", "split", "recorded-open", "ran-alone", "fuse-defect", "yielded"}

func (o LimitOutcome) String() string { return enumName(outcomeNames[:], int(o), "LimitOutcome") }

// Unit is what a work function sees of its unit.
type Unit interface {
	// ID returns the unit's identity.
	ID() UnitID
	// Charge adds n to the work counted against limit and reports whether the count is still within the limit's
	// value. A spent budget is never a failure: the caller splits or records the rest open and calls LimitHit.
	Charge(limit capacity.LimitID, n int64) bool
	// LimitHit records that the unit reached limit and what the caller did about it.
	LimitHit(limit capacity.LimitID, outcome LimitOutcome)
	// Grow charges n more bytes of its step's memory budget to the unit, for memory its work takes as it goes beyond
	// its admitted cost (capacity.Memory): it waits while n does not fit beside the step's other running units. When
	// every running unit waits, n is charged beyond the budget and the unit is reported ran-alone. The error is ctx's
	// when it ends first, or the run's when the unit has no ledger. Shrink returns bytes Grow charged; what is still
	// charged when the work returns is returned then.
	Grow(ctx context.Context, n int64) error
	Shrink(n int64) error
	// Sub settles a sub-unit of this unit (a function body inside a package unit): its output is reused from the
	// cache when key is known there, and otherwise work computes it and it is stored, with its own ledger record.
	// A sub-unit's failure is its result; the error is a tool failure (cache I/O) that stops the run. A unit's work
	// may settle its sub-units from several goroutines at once (a compiled file's emit record, settled where it is
	// emitted).
	Sub(id UnitID, key Key, work func() ([]byte, error)) (Result, error)
	// SubReuse is Sub whose cached output is reused only while holds reports that it still holds (Spec.Reuse of a
	// sub-unit): an output that depends on more than key (a group recorded unresolved at the run's work budget)
	// is computed again when holds reports false.
	SubReuse(id UnitID, key Key, holds func(output []byte) (bool, error), work func() ([]byte, error)) (Result, error)
	// Cached reads a settled output of step under key from the cache, whatever the mode (a later step reading what
	// an earlier unit of this run settled); ok is false when it is not there.
	Cached(step model.Stage, key Key) (output []byte, ok bool, err error)
	// Wrote records n more of counter c (a Written one: what the work wrote into the store in this run). It is the
	// run report's, carried by the unit's Result, never by its output: an output is a function of the unit's inputs,
	// the same whichever run computes it and whatever the store already held.
	Wrote(c Counter, n int64) error
	// Profile is the unit's profile (Profile): its work marks its phases there (Profile.Phase), and the executor states
	// them, once the unit has run UnitPhaseQuiet, in the ledger and, for a step's slowest units, in the report. Nil
	// for a unit outside a step's run (planning), on which every Profile method records nothing.
	Profile() *Profile
}

// ToolError is a failure of the run itself inside a work function (cache or ledger I/O): it stops the step instead
// of failing the unit.
type ToolError struct{ Err error }

func (e *ToolError) Error() string { return "tool failure: " + e.Err.Error() }

// Source is where a failure arose. The class of an operating-system error depends on it, never on the errno alone
// (classify): the same errno is the input's when reading the checkout and the environment's when reading the store.
type Source uint8

// Failure sources.
const (
	SourceInvalid  Source = iota // zero value
	SourceCheckout               // reading the repository's own files: the same checkout fails the same way
	SourceStore                  // the blob store, its named records, the run cache: the environment's, never the input's
)

var sourceNames = [...]string{"invalid", "checkout", "store"}

func (s Source) String() string { return enumName(sourceNames[:], int(s), "Source") }

// SourceError is a failure marked with its source by the boundary that raised it (the checkout's reader, the
// store), so classify reads the source from the error instead of guessing it from an errno later.
type SourceError struct {
	Source Source
	Err    error
}

func (e *SourceError) Error() string { return e.Err.Error() }

func (e *SourceError) Unwrap() error { return e.Err }

// FromSource marks err (when not nil) as arising at source; an error already marked keeps its first source, the
// boundary nearest to where it arose.
func FromSource(source Source, err error) error {
	var se *SourceError
	if err == nil || errors.As(err, &se) {
		return err
	}
	return &SourceError{Source: source, Err: err}
}

// Result is a settled unit.
type Result struct {
	ID     UnitID     // the unit
	Key    Key        // its input key
	State  State      // Done, Reused, Failed or Planned
	Output []byte     // stored output; nil for a failed or planned unit
	Err    *UnitError // the failure of a failed unit (also when reused from the cache)
	// Wrote is what a unit that ran (Done) wrote in this run (Unit.Wrote); never stored, nil for a unit that did not run
	Wrote Counts
}

// Spec is one unit of a step's plan.
type Spec struct {
	ID   UnitID // identity
	Deps []int  // indices of units of the same step this one waits for
	Cost int64  // estimated resident bytes while it runs (scheduling only)
	// Key computes the unit's input key once its dependencies have settled (their outputs are inputs).
	Key func(deps []Result) (Key, error)
	// Work computes the unit's output.
	Work func(ctx context.Context, u Unit, deps []Result) ([]byte, error)
	// PlanRuns marks a cheap, pure unit whose work runs in ModePlan (output kept in memory, nothing written), so
	// the plan can predict the steps after it.
	PlanRuns bool
	// Rerun runs the work even when the cache holds the key (an -explain target: its work re-reads its own
	// sub-units, which are reused).
	Rerun bool
	// StopAtBudget marks a unit that never holds more than its step's whole budget: a Grow that would take it past
	// the budget stops it, irreducible at this claim, with a Budget failure naming the limit (Unit.Grow), which its step
	// records unresolved (a publication run's Absent record). A unit without it whose growth passes the budget runs
	// alone over it: one whose output must not depend on the claim (a derive across group).
	StopAtBudget bool
	// Reuse, when set, decides whether a cached output still holds outside the cache (a publication whose blobs
	// must still be in the store, a catalogue rule it read outside its key); a check that does not hold runs the work
	// again, and one whose blob is gone (ReuseGone) is counted refused (UnitFinished.Refused).
	Reuse func(output []byte) (ReuseCheck, error)
	// Holds, when set, lists the stored blobs a settled output names beyond its own bytes that a later run's reuse of
	// it reads (a link scan's scan, a link unit's portions: Reuse checks them). The generation's unit-output table
	// keeps them through retention with the output (Executor.EachOutput), so a sweep never leaves an output whose
	// key still matches unusable.
	Holds func(output []byte) ([][32]byte, error)
	// Library marks a unit whose input is a held library's code alone (a library build unit: its declarations read
	// from a dependency's source). A deterministic or internal failure of it is a defect of reading that library: the
	// unit fails alone exactly as any unit (its failure is cached, published in the failure table and its facts are
	// absent), and the report records it unresolved and names it instead of counting a failed unit of the run, so
	// a defect in a library declaration never fails the run. A transient failure is a failure as for any unit.
	Library bool
	// SubsKept marks a unit whose key holds every file it reads (a front kit's program unit: one changed file changes
	// it), so it runs again on nearly every change and its reuse is its sub-units' (a file's emit, declarations and
	// bodies). Their outputs are kept as a whole-generation unit's are: pinned while the run writes, and listed with
	// a main-line generation (Executor.EachSubOutput), so a later run whose cache lacks them (an evicted cache,
	// another node, a pull request head) reads them from its base instead of redoing every file.
	SubsKept bool
}

// ReuseVerdict is what a Spec's Reuse decided of a cached output.
type ReuseVerdict uint8

// Reuse verdicts.
const (
	ReuseHolds ReuseVerdict = iota // the output holds: the unit is reused
	ReuseGone                      // a blob the output names is gone from the store (swept): the unit runs again, refused
	ReuseStale                     // an input read outside the key changed (a catalogue rule, a record of another generation): the unit runs again
)

// ReuseCheck is what a Spec's Reuse found: its verdict and, when it holds, the blobs it found stored that the output
// names (its Spec.Holds, so a check that already looked them up is not repeated; nil leaves them to Spec.Holds).
type ReuseCheck struct {
	Verdict ReuseVerdict
	Holds   [][32]byte
}

// Held is a check that holds, having found holds stored.
func Held(holds [][32]byte) ReuseCheck { return ReuseCheck{Verdict: ReuseHolds, Holds: holds} }

// GoneUnless is a check of stored blobs: it holds when ok, else a blob is gone.
func GoneUnless(ok bool, holds [][32]byte) ReuseCheck {
	if ok {
		return Held(holds)
	}
	return ReuseCheck{Verdict: ReuseGone}
}

// StaleUnless is a check of an input outside the key: it holds when ok, else the input changed.
func StaleUnless(ok bool) ReuseCheck {
	if ok {
		return ReuseCheck{Verdict: ReuseHolds}
	}
	return ReuseCheck{Verdict: ReuseStale}
}

// Step is the plan of one step.
type Step struct {
	Stage model.Stage // which step
	// Phase names the step within its stage when the stage runs several (Link: scan, units, merge, nodes,
	// accessors, calls), so its events and log lines tell them apart; "" for a stage's only step.
	Phase  string
	Memory capacity.LimitID // the memory budget its units hold
	Units  []Spec           // its units
}

// Mode selects how a run treats cached results (O2).
type Mode uint8

// Modes.
const (
	ModeInvalid     Mode = iota // zero value
	ModeRun                     // run or resume: reuse every cached output and failure
	ModeRetryFailed             // as ModeRun, but re-run units whose cached result is a failure
	ModeFromStep                // as ModeRun, but ignore the cache of Options.From and every later step
	ModePlan                    // compute keys and report what would be reused or run; write nothing
	ModeExplain                 // run the given steps and use the cache, without a lease or a ledger (-explain)
)

// Clock supplies time to the run; the caller provides it (index packages read no clock).
type Clock interface {
	Now() time.Time
}

// Options are the run's mode, sinks and clock.
type Options struct {
	Mode  Mode        // how the cache is treated
	From  model.Stage // first step whose cache is ignored, for ModeFromStep
	Until model.Stage // last step run: nothing is published, ledger and report are kept; zero runs every step
	Sinks []Sink      // observers, called serially
	// Panics, when set (tests and the failure-injection build of the command), names the units whose work panics
	// before it starts: a unit it names fails alone, as a defect would fail it.
	Panics func(UnitID) bool
	// Yields, when set (tests), names the units whose next Grow the ledger answers with a yield (capacity.ErrYield),
	// as it does when every running unit waits and an earlier waiter needs their growth: the executor gives the
	// unit's growth back and runs its work again (yield injection). It is asked at every Grow.
	Yields func(UnitID) bool
	// Stops, when set (tests), names the units that stop at their step's budget (Spec.StopAtBudget) at their next
	// Grow, as at a claim too small for what they hold (budget-stop injection): the stop is the ledger's own
	// (transient Budget, never cached), so the next run of the same input runs the unit again.
	Stops func(UnitID) bool
	Clock Clock // required
}
