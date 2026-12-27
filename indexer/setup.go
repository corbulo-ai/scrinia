package indexer

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/derive/across"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/link"
	"github.com/corbulo-ai/scrinia/internal/osv"
	"github.com/corbulo-ai/scrinia/internal/pipeline"
	"github.com/corbulo-ai/scrinia/internal/registry"
	"github.com/corbulo-ai/scrinia/internal/store"
	"github.com/corbulo-ai/scrinia/scope"
)

// prepareExit is the exit class of a failed prepare.
func prepareExit(err error) Exit {
	if errors.Is(err, errConfig) {
		return ExitConfig
	}
	return ExitToolFailure
}

// setup is what a run indexes with: its languages (the project's other repositories as providers, the held
// dependencies declared), formats, catalogue, library rules and held dependencies with the OSV report's advisories.
type setup struct {
	langs   []lang.Language
	formats []lang.Format
	cat     *catalog.Catalog
	lib     *across.Library
	held    *pipeline.Libraries
	scope   *scope.Matcher // the run's scope, compiled; nil when the run is given none
	close   func()
}

// prepare loads the languages, formats, catalogue, library rules and held dependencies of a run, stating what it
// loaded through notice: the catalogue's version and size, every ported rule the catalogue kept another over, every
// library rule not applied, the OSV report's advisory count, and every repository of the project that is no provider
// until it is re-indexed. A report that cannot be read, or a held version it lists as malicious, wraps errConfig.
func prepare(ctx context.Context, cfg Config, notice func(string, ...any)) (*setup, error) {
	langs, err := registry.Languages()
	if err != nil {
		return nil, err
	}
	if cfg.Python != "" {
		py, err := registry.PythonLanguages(ctx, cfg.Python)
		if err != nil {
			return nil, err
		}
		langs = append(langs, py...)
	}
	if cfg.ClangCC != "" {
		cl, err := registry.ClangLanguages(ctx, cfg.ClangCC, cfg.ClangCXX, cfg.LLVMConfig, filepath.Join(cfg.Cache, EmittersDir))
		if err != nil {
			return nil, err
		}
		langs = append(langs, cl...)
	}
	if cfg.Java != "" {
		jl, err := registry.JavaLanguages(ctx, cfg.Java, filepath.Join(cfg.Cache, EmittersDir))
		if err != nil {
			return nil, err
		}
		langs = append(langs, jl...)
	}
	if cfg.Ruby != "" {
		rl, err := registry.RubyLanguages(ctx, cfg.Ruby)
		if err != nil {
			return nil, err
		}
		langs = append(langs, rl...)
	}
	pe, err := store.Dir{Root: cfg.Store}.OpenProjectExports(ctx, cfg.Project, cfg.Repository)
	if err != nil {
		return nil, fmt.Errorf("opening the project's other repositories: %w", err)
	}
	for _, st := range pe.Stale {
		notice("project %s: not a provider until it is re-indexed: %s", cfg.Project, st)
	}
	s := &setup{langs: lang.WithProject(langs, pe), held: &pipeline.Libraries{Held: cfg.Libraries}, close: func() {
		if err := pe.Close(); err != nil {
			notice("releasing the project's generations: %v", err)
		}
	}}
	// the library summaries' key reads the checkout's manifests as the library plans read them (summaryInputs)
	if s.held.Manifests, err = PlanManifests(); err != nil {
		s.close()
		return nil, err
	}
	if s.formats, err = registry.Formats(); err != nil {
		s.close()
		return nil, err
	}
	if s.cat, err = registry.Catalogue(); err != nil {
		s.close()
		return nil, err
	}
	rules := 0
	for _, p := range s.cat.Packages() {
		rules += len(p.Entries) + len(p.Tags)
	}
	cv := s.cat.Version()
	notice("catalogue %x: %d packages, %d rules", cv[:6], len(s.cat.Packages()), rules)
	for _, c := range s.cat.Conflicts {
		notice("catalogue: %s %s of %s kept over the ported one (%s)", c.Callee, c.Kind, c.Kept, c.Ported)
	}
	if s.lib, err = registry.Library(s.cat); err != nil {
		s.close()
		return nil, fmt.Errorf("library rules: %w", err)
	}
	if na := s.lib.NotApplied(); len(na) > 0 {
		notice("library: %d rules not applied (each states a form no stored row holds; a call of one is a NotBuilt gap)", len(na))
		for _, r := range na {
			notice("library: not applied: %s: %s", r.What, strings.Join(r.Forms, "; "))
		}
	}
	if cfg.OSVReport != "" {
		if err := s.advisories(cfg.OSVReport, notice); err != nil {
			s.close()
			return nil, fmt.Errorf("%w: OSV report: %w", errConfig, err)
		}
	}
	s.langs = lang.WithLibraries(s.langs, &lang.Libraries{Held: cfg.Libraries, Submodules: cfg.Submodules, Advised: link.AdvisedSymbols(s.held.Advisories, s.langs)})
	if cfg.Scope != nil {
		if s.scope, err = scope.Compile(*cfg.Scope); err != nil {
			s.close()
			return nil, fmt.Errorf("%w: %w", errConfig, err)
		}
		for _, r := range s.scope.NotHonored() {
			notice("scope entry %q (%s) is not honored: %s", r.Entry.Pattern, r.Entry.Kind, r.Why)
		}
	}
	return s, nil
}

// errConfig is wrapped by a setup failure that is the caller's configuration, not the run's (ExitConfig).
var errConfig = errors.New("configuration")

// advisories gives the run the advisories of the OSV report at path: the generation stores every
// advisory where it sits, with the repository's calls that reach it. A held version a malicious-package advisory
// names is refused: such a version is never fetched (libfetch).
func (s *setup) advisories(path string, notice func(string, ...any)) error {
	rep, err := osv.ReadFile(path)
	if err != nil {
		return err
	}
	advs, err := rep.Advisories()
	if err != nil {
		return err
	}
	s.held.Advisories, s.held.OSV = advs, true
	notice("advisories: %d in the OSV report", len(advs))
	return link.MaliciousHeld(s.held.Held, advs, s.langs)
}
