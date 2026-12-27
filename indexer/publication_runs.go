package indexer

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"

	"github.com/corbulo-ai/scrinia/held"

	"github.com/corbulo-ai/scrinia/internal/boundary"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/config"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/pipeline"
	"github.com/corbulo-ai/scrinia/internal/registry"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// PublicationRuns runs the publication's record units (pipeline.PublicationRuns: the call layer, value flow, below,
// reach, wiring, similarity, network, sync and persisted data) on generation n of cfg's repository (0: the latest),
// as published, and stores each record this build's code names that the generation lacks: a generation published
// before a unit's code changed gets that code's records without re-indexing its checkout. A unit whose record is
// stored is reused.
//
// cfg names the store, project, repository, the run directory (Out), cache, scratch, claim, width, cache and scratch
// bounds and a clock; its Checkout, Commit, Mode, Until, Scope and libraries are not read (the run's commit is the
// generation's). The run is an ordinary run of Out: its ledger and report hold each Publish unit with its phases
// and Result.Exit is its class. Result.Pointer is the generation the records were stored
// on.
func PublicationRuns(ctx context.Context, cfg Config, n int, sink Sink) (Result, error) {
	if sink == nil {
		return Result{Exit: ExitConfig}, errors.New("indexer: an event sink is required")
	}
	if cfg.Now == nil {
		return Result{Exit: ExitConfig}, errors.New("indexer: a clock (Now) is required")
	}
	lim, err := capacity.Effective(cfg.Claim, cfg.Width)
	if err != nil {
		return Result{Exit: ExitConfig}, fmt.Errorf("indexer: %w", err)
	}
	dir := store.Dir{Root: cfg.Store}
	// the reader lease keeps the generation against retention while its records are made
	g, err := dir.OpenReader(ctx, cfg.Project, cfg.Repository, n)
	if err != nil {
		return Result{Exit: readExit(err)}, fmt.Errorf("indexer: generation %d of %s/%s: %w", n, cfg.Project, cfg.Repository, err)
	}
	p := g.Pointer
	ic := cfg.internal()
	ic.Commit = p.Commit
	if err := validRecordRun(ic); err != nil {
		return Result{Exit: ExitConfig}, errors.Join(fmt.Errorf("indexer: %w", err), g.Close())
	}
	formats, err := registry.Formats()
	if err != nil {
		return Result{Exit: ExitToolFailure}, errors.Join(fmt.Errorf("indexer: %w", err), g.Close())
	}
	cat, err := registry.Catalogue()
	if err != nil {
		return Result{Exit: ExitToolFailure}, errors.Join(fmt.Errorf("indexer: %w", err), g.Close())
	}
	ser := boundary.RunSink(sink, lim)
	ex, err := run.Open(ic, lim, run.Options{Mode: run.ModeRun, Clock: clock(cfg.Now), Sinks: []run.Sink{ser}})
	switch {
	case errors.Is(err, run.ErrOtherRun):
		return Result{Exit: ExitConfig}, errors.Join(fmt.Errorf("indexer: %w", err), g.Close())
	case err != nil:
		return Result{Exit: ExitToolFailure}, errors.Join(fmt.Errorf("indexer: %w", err), g.Close())
	}
	res := Result{Pointer: ptrOf(p)}
	outcome := run.OutcomeCompleted
	runErr := publicationRuns(ctx, cfg, dir, ex, p, lim, formats, cat, ser)
	if runErr != nil {
		outcome = run.OutcomeToolFailure
		if ctx.Err() != nil {
			outcome = run.OutcomeCancelled
		}
	}
	ex.RecordRSS(peakRSS())
	report, err := ex.Close(outcome)
	res.Report = reportOf(report)
	if err = errors.Join(err, g.Close()); err != nil {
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

// publicationRuns runs the record units under the project's writer lease and states their coverage lines in the
// run's report.
func publicationRuns(ctx context.Context, cfg Config, dir store.Dir, ex *run.Executor, p store.Pointer, lim *capacity.Limits,
	formats []lang.Format, cat *catalog.Catalog, ser *boundary.Serial) (err error) {
	pins, err := dir.OpenPins(cfg.Project)
	if err != nil {
		return err
	}
	defer func() { err = errors.Join(err, pins.Close()) }()
	dir.Pins = pins
	notice := func(format string, args ...any) {
		ser.Deliver(Event{Kind: EventNotice, Text: fmt.Sprintf(format, args...)})
	}
	watch := watchStalls(ctx, cfg, ser, notice)
	lines, err := pipeline.PublicationRuns(ctx, ex, dir, p, lim, formats, cat)
	for _, l := range lines {
		ex.Coverage(l)
	}
	return errors.Join(err, watch())
}

// validRecordRun reports what a record run lacks: the run directory, cache, scratch and store (absolute and clean),
// the project and repository, a claim the index supports, a width, and the cache and scratch bounds. It reads no
// checkout.
func validRecordRun(c config.Config) error {
	var errs []error
	for name, p := range map[string]string{"out": c.Out, "cache": c.Cache, "scratch": c.Scratch, "store": c.Store} {
		if p == "" || !filepath.IsAbs(p) || filepath.Clean(p) != p {
			errs = append(errs, fmt.Errorf("%s %q must be a clean absolute path", name, p))
		}
	}
	if c.Project == "" || c.Repository == "" {
		errs = append(errs, errors.New("project and repository are required"))
	}
	if c.Claim < capacity.MinClaimBytes() {
		errs = append(errs, fmt.Errorf("claim %d is below the smallest supported claim %d", c.Claim, capacity.MinClaimBytes()))
	}
	if c.Width <= 0 || c.CacheBound <= 0 || c.ScratchBound <= 0 {
		errs = append(errs, errors.New("width, cache-bound and scratch-bound must be positive"))
	}
	return errors.Join(errs...)
}

// readExit is the exit class of a generation that cannot be opened: one the store does not hold, or one another
// version wrote (it needs a re-index), is the operator's to fix.
func readExit(err error) Exit {
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrNeedsReindex) {
		return ExitConfig
	}
	return ExitToolFailure
}

// ptrOf is the public form of a store pointer.
func ptrOf(p store.Pointer) *held.Pointer {
	hp := boundary.PointerOf(p)
	return &hp
}
