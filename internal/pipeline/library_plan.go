package pipeline

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/discover"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/scope"
)

// PlanLibraries is the start of a run, up to the planning of each language's resolve step: discover, every
// language's parse step, and the plan of its resolve step, of which no unit runs. It returns the dependency versions
// those plans looked for in the run's held directory (lang.LibraryPlanner), held or not, in language order. Nothing
// is resolved and nothing is published. The parse units it settles are in the run's ledger and cache: the run of the
// same checkout that follows reuses every one.
//
// This is what a fetch is planned from: the versions the repository's own code imports and does not
// hold are known here, before any resolve unit needs them. What a held library imports is not among them.
//
// With ecosystems, only the languages with a library ecosystem (lang.LibraryPlanner) among them are planned: a
// language's plan reads the held versions of its own ecosystems alone, so after a fetch round only the plans of the languages
// of the ecosystems the round added to can change. A planned language's versions are returned whatever their ecosystem: one
// with two may need a version of the other for what it now reads (a held submodule's contract inherits from an npm
// package's). nil plans every language.
func PlanLibraries(ctx context.Context, exec *run.Executor, src discover.FileSource, sc *scope.Matcher, langs []lang.Language,
	formats []lang.Format, lim *capacity.Limits, ecosystems map[string]bool) ([]lang.PlannedLibrary, error) {
	listing, err := discover.Scan(ctx, src, langs, formats, sc, lim)
	if err != nil {
		return nil, err
	}
	res, err := exec.Step(ctx, listing.Step())
	if err != nil {
		return nil, err
	}
	if res[0].Err != nil {
		return nil, fmt.Errorf("%w: %s", ErrDiscoverFailed, res[0].Err.Message)
	}
	if res[0].Output == nil {
		return nil, fmt.Errorf("planning libraries: the discover step was %s, not run", res[0].State)
	}
	census, err := discover.Decode(res[0].Output)
	if err != nil {
		return nil, err
	}
	var out []lang.PlannedLibrary
	for _, lg := range langs {
		files := census.Files(lg.ID())
		if len(files) == 0 {
			continue
		}
		files = append(files, census.Along(lg)...)
		steps := lang.WithCheckoutLibraries(lg, lang.CheckoutLibraryFiles(lg, census.ThirdParty(lg.ID()), census.ToolVendored(lg.ID()))).Steps()
		planner, ok := steps.(lang.LibraryPlanner)
		if !ok {
			continue // the language reads no held library: nothing of it is parsed for the plan
		}
		ecos := planner.LibraryEcosystems()
		if ecosystems != nil && !slices.ContainsFunc(ecos, func(eco string) bool { return ecosystems[eco] }) {
			continue // nothing of its ecosystems was added since its last plan: that plan stands
		}
		parsed, err := exec.Step(ctx, steps.Parse(files, src, lim))
		if err != nil {
			return nil, err
		}
		if planned(parsed) {
			return nil, fmt.Errorf("planning libraries: %s's parse step was planned, not run", lg.Name())
		}
		if err := exec.Planning(model.StageResolve, ResolvePlanPhase(lg), func() error {
			_, err := steps.Resolve(ctx, files, parsed, src, lim)
			return err
		}); err != nil {
			return nil, fmt.Errorf("%s: planning resolve: %w", lg.Name(), err)
		}
		libs, err := planner.PlannedLibraries(ctx)
		if err != nil {
			return nil, fmt.Errorf("%s: planning libraries: %w", lg.Name(), err)
		}
		for _, l := range libs {
			if !slices.Contains(ecos, l.Ecosystem) {
				return nil, fmt.Errorf("%s: planning libraries: %s %s is of none of the language's ecosystems (%s)", lg.Name(), l.Ecosystem, l.Module, strings.Join(ecos, ", "))
			}
			out = append(out, l)
		}
	}
	return out, nil
}

// ResolvePlanPhase is the phase a language's resolve plan is recorded under (run.Executor.Planning), in a run and in a
// library plan alike: "plan <language>".
func ResolvePlanPhase(lg lang.Language) string { return "plan " + lg.Name() }
