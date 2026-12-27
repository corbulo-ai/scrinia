package indexer

import (
	"context"
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/boundary"
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/pipeline"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/libfetch"
)

// PlanLibraries runs the start of the run cfg names — discover, every language's parse step and the planning of its
// resolve step — and returns the dependency versions the repository's own code imports, as those plans looked for
// them in cfg.Libraries: each with the hash its lock states and whether it is held. A version only a held library
// imports is not returned. No resolve unit runs and nothing is published. It is what a fetch is planned from
// (libfetch.Plan): the caller fetches the versions that are not held and indexes. Index never fetches.
//
// The run directory is cfg.Out, the same as Index's: the parse units settled here are in its ledger and the cache,
// and the Index of the same checkout that follows reuses every one. cfg is an Index configuration with ModeRun and
// no From or Until.
func PlanLibraries(ctx context.Context, cfg Config, src Source, sink Sink) ([]libfetch.Planned, Exit, error) {
	return PlanLibrariesOf(ctx, cfg, src, sink, nil)
}

// PlanLibrariesOf is PlanLibraries of the languages with a library ecosystem among ecosystems (nil: every
// language): the versions they import, those of a language's other ecosystems too. A language's plan reads the held versions of its own ecosystems alone: a fetch round re-plans only the
// ecosystems the round before added versions of, and the other languages' plans stand.
func PlanLibrariesOf(ctx context.Context, cfg Config, src Source, sink Sink, ecosystems map[string]bool) ([]libfetch.Planned, Exit, error) {
	switch {
	case sink == nil:
		return nil, ExitConfig, errors.New("indexer: an event sink is required")
	case cfg.Mode != ModeRun || cfg.From != "" || cfg.Until != "":
		return nil, ExitConfig, errors.New("indexer: a library plan is the start of a plain run: no mode, from or until")
	}
	if err := cfg.Validate(); err != nil {
		return nil, ExitConfig, fmt.Errorf("indexer: %w", err)
	}
	lim, err := capacity.Effective(cfg.Claim, cfg.Width)
	if err != nil {
		return nil, ExitConfig, fmt.Errorf("indexer: %w", err)
	}
	ser := boundary.RunSink(sink, lim)
	s, err := prepare(ctx, cfg, func(format string, args ...any) {
		ser.Deliver(Event{Kind: EventNotice, Text: fmt.Sprintf(format, args...)})
	})
	if err != nil {
		return nil, prepareExit(err), fmt.Errorf("indexer: %w", err)
	}
	defer s.close()
	opt, err := cfg.options(ser)
	if err != nil {
		return nil, ExitConfig, fmt.Errorf("indexer: %w", err)
	}
	opt.Until = model.StageParse // the plan runs no step after it
	ex, err := run.Open(cfg.internal(), lim, opt)
	switch {
	case errors.Is(err, run.ErrOtherRun):
		return nil, ExitConfig, fmt.Errorf("indexer: %w", err)
	case err != nil:
		return nil, ExitToolFailure, fmt.Errorf("indexer: %w", err)
	}
	planned, planErr := pipeline.PlanLibraries(ctx, ex, src.files(cfg.Checkout), s.scope, s.langs, s.formats, lim, ecosystems)
	outcome := run.OutcomeCompleted
	switch {
	case planErr == nil:
	case ctx.Err() != nil:
		outcome = run.OutcomeCancelled
	case errors.Is(planErr, pipeline.ErrDiscoverFailed):
	default:
		outcome = run.OutcomeToolFailure
	}
	if _, err := ex.Close(outcome); err != nil {
		return nil, ExitToolFailure, fmt.Errorf("indexer: %w", errors.Join(planErr, err))
	}
	if planErr != nil {
		exit := ExitToolFailure
		if ctx.Err() != nil {
			exit = ExitCancelled
		}
		return nil, exit, fmt.Errorf("indexer: %w", planErr)
	}
	out := make([]libfetch.Planned, len(planned))
	for i, p := range planned {
		out[i] = libfetch.Planned{Dependency: libfetch.Dependency{Ecosystem: p.Ecosystem, Module: p.Module, Version: p.Version},
			Hash: p.Hash, Held: p.Held, URL: p.URL, Registry: p.Registry, NotFetchable: p.NotFetchable}
	}
	return out, ExitClean, nil
}
