// Package indexer is the public door to indexing: Compose joins a project's repository checkouts
// into one checkout and its composite commit, and Index runs the index over a checkout and publishes its generation
// into a store, reporting the run's events to a Sink and returning the published pointer, the run report and the
// run's exit class.
package indexer

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"

	"github.com/corbulo-ai/scrinia/held"
	"github.com/corbulo-ai/scrinia/internal/boundary"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/kit/front"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/pipeline"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// Event is one observation of an indexing run (or of a held generation): the one public form of the run's events.
type Event = boundary.Event

// EventKind is which observation an Event is.
type EventKind = boundary.EventKind

// The event kinds; see boundary's constants for the fields each sets.
const (
	EventOpened         = boundary.EventOpened
	EventStepStarted    = boundary.EventStepStarted
	EventStepFinished   = boundary.EventStepFinished
	EventUnitStarted    = boundary.EventUnitStarted
	EventUnitFinished   = boundary.EventUnitFinished
	EventLimitHit       = boundary.EventLimitHit
	EventProgress       = boundary.EventProgress
	EventLedgerRepaired = boundary.EventLedgerRepaired
	EventClosed         = boundary.EventClosed
	EventGraphLoaded    = boundary.EventGraphLoaded
	EventQueryAnswered  = boundary.EventQueryAnswered
	EventQueryProgress  = boundary.EventQueryProgress
	EventNotice         = boundary.EventNotice
	EventStall          = boundary.EventStall
	EventUnitCharged    = boundary.EventUnitCharged
	EventQueryPlaced    = boundary.EventQueryPlaced
)

// Unit names one unit of a run (an event's unit).
type Unit = boundary.Unit

// UnitFailure is a failed unit's failure (an event's failure).
type UnitFailure = boundary.UnitFailure

// GraphLoad is one held generation's load (a graph-loaded event's load).
type GraphLoad = boundary.GraphLoad

// LoadPhase is one load phase's wall time.
type LoadPhase = boundary.LoadPhase

// LoadRows is the time a load was busy building one family's rows.
type LoadRows = boundary.LoadRows

// LoadCount is one count of a load.
type LoadCount = boundary.LoadCount

// Query is one query over a held generation (a query event's query).
type Query = boundary.Query

// Sink receives a run's events, serially and in order.
type Sink = boundary.Sink

// ErrInFlight means another process holds the run's lease: the run is in flight there, and the caller follows it
// (its ledger and, once closed, its report in the run directory) instead of running it.
var ErrInFlight = run.ErrInFlight

// LeaseHeld reports whether a process holds the run lease of the run directory out now: the run is in flight there.
// It takes nothing, so it never makes a starting run see the lease held; the kernel drops a killed run's lease, so a
// run directory whose lease no one holds belongs to no live run process.
func LeaseHeld(out string) (bool, error) { return run.LeaseHeld(out) }

// ErrOtherRun means the run directory belongs to another run identity (project, repository, commit).
var ErrOtherRun = run.ErrOtherRun

// ErrStoreCorrupt means the store holds a blob that is not well formed (truncated, bit-flipped, inconsistent sizes,
// or names that disagree with the generation that states them). A rerun over the same store fails the same way.
var ErrStoreCorrupt = store.ErrCorrupt

// ErrStoreAddress means a stored blob's bytes do not hash to the address they are stored under. A rerun over the
// same store fails the same way.
var ErrStoreAddress = store.ErrAddress

// ErrExplainTarget means an explain target names no file or function of the checkout.
var ErrExplainTarget = lang.ErrExplainTarget

// Exit is a run's class; its value is the process exit status of the indexing commands.
type Exit int

// The exit classes.
const (
	ExitClean       Exit = run.ExitClean       // every unit settled without failure
	ExitToolFailure Exit = run.ExitToolFailure // the run itself failed (ledger, lease, cache or store I/O)
	ExitConfig      Exit = run.ExitConfig      // invalid configuration
	ExitUnitsFailed Exit = run.ExitUnitsFailed // some units failed; the rest is complete and the generation is published
	ExitSystemic    Exit = run.ExitSystemic    // one reason failed a large share of a step, or a repository-wide unit failed
	ExitCancelled   Exit = run.ExitCancelled   // cancelled; the ledger and cache are consistent and a rerun resumes
)

var exitNames = [...]string{"clean", "tool-failure", "config", "units-failed", "systemic", "cancelled"}

func (e Exit) String() string {
	if e >= 0 && int(e) < len(exitNames) {
		return exitNames[e]
	}
	return fmt.Sprintf("Exit(%d)", int(e))
}

// Result is what a run produced.
type Result struct {
	// Pointer is the published generation (a rerun whose manifest is unchanged names the generation already
	// published); nil when the run published nothing (a run stopped by Until, a plan with units to run, or a run
	// that failed before publishing).
	Pointer *held.Pointer
	// Report is the run report; empty when the run never opened.
	Report Report
	// Exit is the run's class.
	Exit Exit
	// Systemic names, per step, the failure reasons that make the run systemic (Exit is ExitSystemic).
	Systemic []string
	// ProjectLink is what the published project manifest holds, as text, with Config.ProjectLink.
	ProjectLink string
}

// Report is a run's report: its text (as written to the run directory's report.txt) and the counts a caller keeps.
type Report struct {
	Text    string
	Outcome string       // completed, cancelled or tool-failure
	Units   int          // units planned, over every step
	Failed  int          // failed units, over every step
	Steps   []StepCounts // per step, in step order
	// Claim is the memory claim the run ran under, ChargedPeak the most claim bytes its running units held at once
	// (what RunClaimFromPeak sizes the next run of the repository from).
	Claim, ChargedPeak int64
	// NeededClaim is the most claim a unit stopped at its step's budget needed (its output is recorded Absent with
	// reason Budget), NeededBy that unit ("<step> <unit>"); 0 and "" when no unit stopped. The repository's next run
	// claims at least NeededClaim, past the claim this run completed under.
	NeededClaim int64
	NeededBy    string
	// BudgetStops are the units stopped at their step's budget, each with the claim it needed, in step order (the
	// report's "stopped at budget" lines); NeededClaim is the most of them.
	BudgetStops []BudgetStop
	// Unread is how many functions were read only in part, and AbsentHeaders the headers not found that are why, sorted
	Unread        int
	AbsentHeaders []string
}

// BudgetStop is a unit stopped at its step's budget: its name ("<step> <unit>") and the smallest claim that holds
// what it needed; Claim 0 for a unit that failed with the stop of a record it reads (that record's unit names the
// need).
type BudgetStop struct {
	Unit  string
	Claim int64
}

// StepCounts are one step's unit counts.
type StepCounts struct {
	Step    string
	Units   int // planned
	Reused  int // found in the cache
	Done    int // ran and stored their output
	Failed  int // failed (cached failures included)
	Split   int // split into smaller units
	Planned int // with ModePlan: would run
}

func reportOf(r run.Report) Report {
	out := Report{Text: r.Text(), Outcome: r.Outcome.String(), Claim: r.Claim, ChargedPeak: r.ChargedPeak,
		NeededClaim: r.NeededClaim, NeededBy: r.NeededBy}
	for _, c := range r.Coverage {
		if strings.HasSuffix(c.Label, " "+front.UnreadFunctions) {
			out.Unread += int(c.N)
		} else if _, name, ok := strings.Cut(c.Label, " "+front.AbsentHeader); ok {
			out.AbsentHeaders = append(out.AbsentHeaders, name)
		}
	}
	for _, s := range r.Steps {
		out.Steps = append(out.Steps, StepCounts{Step: s.Stage.String(), Units: s.Units, Reused: s.Reused, Done: s.Done,
			Failed: s.Failed, Split: s.Split, Planned: s.Planned})
		out.Units += s.Units
		out.Failed += s.Failed
		for _, b := range s.BudgetStops {
			out.BudgetStops = append(out.BudgetStops, BudgetStop{Unit: s.Stage.String() + " " + b.Unit, Claim: b.NeedsClaim})
		}
	}
	return out
}

// Index indexes the checkout cfg names (the files src chooses) and publishes its generation as cfg's repository of
// cfg's project in cfg's store, reporting every event of the run to sink. The run resumes from its ledger in
// cfg.Out: a rerun of a cancelled or failed run reuses every unit it settled.
//
// Result.Exit always holds the run's class. The error is nil when the run completed (ExitClean, ExitUnitsFailed
// or ExitSystemic: a generation is published with its failed units recorded); otherwise it says why the run did
// not complete, and Result holds what the run produced before it stopped. ErrInFlight (attach to the process
// running it) and ErrOtherRun are wrapped when the run directory is held or belongs to another run.
func Index(ctx context.Context, cfg Config, src Source, sink Sink) (Result, error) {
	if sink == nil {
		return Result{Exit: ExitConfig}, errors.New("indexer: an event sink is required")
	}
	if err := cfg.Validate(); err != nil {
		return Result{Exit: ExitConfig}, fmt.Errorf("indexer: %w", err)
	}
	lim, err := capacity.Effective(cfg.Claim, cfg.Width)
	if err != nil {
		return Result{Exit: ExitConfig}, fmt.Errorf("indexer: %w", err)
	}
	ser := boundary.RunSink(sink, lim)
	notice := func(format string, args ...any) {
		ser.Deliver(Event{Kind: EventNotice, Text: fmt.Sprintf(format, args...)})
	}
	s, err := prepare(ctx, cfg, notice)
	if err != nil {
		return Result{Exit: prepareExit(err)}, fmt.Errorf("indexer: %w", err)
	}
	defer s.close()
	opt, err := cfg.options(ser)
	if err != nil {
		return Result{Exit: ExitConfig}, fmt.Errorf("indexer: %w", err)
	}
	ex, err := run.Open(cfg.internal(), lim, opt)
	switch {
	case errors.Is(err, run.ErrOtherRun):
		return Result{Exit: ExitConfig}, fmt.Errorf("indexer: %w", err)
	case err != nil:
		return Result{Exit: ExitToolFailure}, fmt.Errorf("indexer: %w", err)
	}
	for _, n := range cfg.CompositionNotes {
		// a fact of how the checkout was made, not of the generation: a run-report line only, never in the manifest
		ex.Coverage(run.CoverageLine{Stage: model.StageDiscover, Label: "composition: " + n, N: 1})
	}
	var res Result
	outcome := run.OutcomeCompleted
	runErr := publish(ctx, cfg, lim, ex, src, s, ser, notice, &res)
	if runErr != nil {
		switch {
		case ctx.Err() != nil:
			outcome = run.OutcomeCancelled
		case errors.Is(runErr, pipeline.ErrDiscoverFailed):
		default:
			outcome = run.OutcomeToolFailure
		}
	}
	ex.RecordRSS(peakRSS())
	report, err := ex.Close(outcome)
	res.Report = reportOf(report)
	if err != nil {
		res.Exit = ExitToolFailure
		return res, fmt.Errorf("indexer: %w", errors.Join(runErr, err))
	}
	res.Exit = Exit(run.ExitCode(report, lim))
	res.Systemic = run.Systemic(report, lim)
	if runErr != nil {
		return res, fmt.Errorf("indexer: %w", runErr)
	}
	return res, nil
}

// publish runs the pipeline under the store's writer lease and, once a generation is published, reports it: the
// part of Index between opening the run and closing it.
func publish(ctx context.Context, cfg Config, lim *capacity.Limits, ex *run.Executor, src Source, s *setup,
	ser *boundary.Serial, notice func(string, ...any), res *Result) (err error) {
	dir := store.Dir{Root: cfg.Store}
	if err := dir.Sweep(cfg.Project); err != nil {
		return err
	}
	pins, err := dir.OpenPins(cfg.Project)
	if err != nil {
		return err
	}
	defer func() {
		if cerr := pins.Close(); cerr != nil {
			notice("releasing the writer lease: %v", cerr)
		}
	}()
	dir.Pins = pins
	pub := &store.Publication{Source: dir, Project: cfg.Project, Repository: cfg.Repository, Commit: cfg.Commit,
		Base: cmp.Or(cfg.BaseRepository, cfg.Repository)}
	watch := watchStalls(ctx, cfg, ser, notice)
	ptr, err := pipeline.RunLibraries(ctx, ex, src.files(cfg.Checkout), s.scope, s.langs, s.formats, s.cat, s.lib, lim, pub, s.held)
	if err == nil && ptr != nil {
		p := boundary.PointerOf(*ptr)
		res.Pointer = &p
		// as a stall line, which every reader of the events shows: nothing else is said while the files are deleted
		still := func(format string, args ...any) {
			ser.Deliver(Event{Kind: EventStall, Text: fmt.Sprintf(format, args...)})
		}
		res.ProjectLink, err = afterPublish(ctx, cfg, ex, dir, *ptr, still)
	}
	return errors.Join(err, watch())
}

// Explain writes the translation of target (a file, or file:function) of the checkout to w: it settles only the
// target unit's dependency closure, against the run's cache, with no ledger, and publishes nothing (a scratch store
// under cfg.Scratch holds what the explanation links against, and is removed). cfg.Mode is ModeRun, and Until and
// ProjectLink are unset. The run's setup statements reach sink as notices. An unknown target wraps
// ErrExplainTarget.
func Explain(ctx context.Context, cfg Config, src Source, target string, w io.Writer, sink Sink) (Exit, error) {
	switch {
	case sink == nil:
		return ExitConfig, errors.New("indexer: an event sink is required")
	case target == "":
		return ExitConfig, errors.New("indexer: explain needs a target")
	case cfg.Mode != ModeRun:
		return ExitConfig, errors.New("indexer: explain runs in ModeRun only")
	case cfg.Until != "":
		return ExitConfig, errors.New("indexer: until runs part of an indexing run; explain publishes the checkout to a scratch store and cannot stop early")
	case cfg.ProjectLink:
		return ExitConfig, errors.New("indexer: project link publishes the project manifest; explain publishes nothing")
	}
	if err := cfg.Validate(); err != nil {
		return ExitConfig, fmt.Errorf("indexer: %w", err)
	}
	lim, err := capacity.Effective(cfg.Claim, cfg.Width)
	if err != nil {
		return ExitConfig, fmt.Errorf("indexer: %w", err)
	}
	ser := boundary.RunSink(sink, lim)
	s, err := prepare(ctx, cfg, func(format string, args ...any) {
		ser.Deliver(Event{Kind: EventNotice, Text: fmt.Sprintf(format, args...)})
	})
	if err != nil {
		return prepareExit(err), fmt.Errorf("indexer: %w", err)
	}
	defer s.close()
	ex, err := run.Open(cfg.internal(), lim, run.Options{Mode: run.ModeExplain, Clock: clock(cfg.Now)})
	if err != nil {
		return ExitToolFailure, fmt.Errorf("indexer: %w", err)
	}
	scratch := filepath.Join(cfg.Scratch, "explain-store")
	sdir := store.Dir{Root: scratch}
	pins, err := sdir.OpenPins(cfg.Project)
	if err == nil {
		sdir.Pins = pins
		links := &store.Publication{Source: sdir, Project: cfg.Project, Repository: cfg.Repository, Commit: cfg.Commit}
		_, err = pipeline.Run(ctx, ex, src.files(cfg.Checkout), s.scope, s.langs, s.formats, s.cat, s.lib, lim,
			&pipeline.Explain{Target: target, Out: w, Links: links}, nil)
		err = errors.Join(err, pins.Close())
	}
	if rerr := os.RemoveAll(scratch); rerr != nil && err == nil {
		err = rerr
	}
	if _, cerr := ex.Close(run.OutcomeCompleted); cerr != nil && err == nil {
		err = cerr
	}
	switch {
	case err == nil:
		return ExitClean, nil
	case errors.Is(err, lang.ErrExplainTarget):
		return ExitConfig, fmt.Errorf("indexer: %w", err)
	}
	return ExitToolFailure, fmt.Errorf("indexer: %w", err)
}
