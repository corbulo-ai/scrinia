package typescript

import (
	"context"
	"errors"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// steps is the language's contribution to one run.
type steps struct {
	lang *Language
	plan *plan
	sum  *summarizer // the run's library summaries (summary.go); nil before the demand list is read
}

// Parse returns the per-file step: each source file parsed with its dialect's grammar inside its own unit, its
// header read and its tree freed. A unit holds the C heap of its parse, estimated per source byte
// (SyntaxTreeBytesPerSourceByte); a file the runtime cannot parse is that unit's recorded failure.
func (s *steps) Parse(files []lang.File, src lang.Source, lim *capacity.Limits) run.Step {
	st := run.Step{Stage: model.StageParse, Memory: capacity.DiscoverMemory}
	perByte := lim.Value(capacity.SyntaxTreeBytesPerSourceByte)
	for _, f := range files {
		st.Units = append(st.Units, run.Spec{
			ID:   run.UnitID{Step: model.StageParse, Kind: run.UnitFile, Name: f.Path},
			Cost: f.Size * (1 + perByte),
			Key: func([]run.Result) (run.Key, error) {
				v := s.lang.Version()
				return run.KeyOf(v[:], []byte(f.Path), f.Content[:]), nil
			},
			Work: func(ctx context.Context, _ run.Unit, _ []run.Result) ([]byte, error) {
				return s.lang.parseFile(ctx, f, src)
			},
			PlanRuns: true,
		})
	}
	return st
}

// parseFile reads one file's header; a manifest has none (resolve reads manifests itself).
func (l *Language) parseFile(ctx context.Context, f lang.File, src lang.Source) ([]byte, error) {
	d, _, ok := dialectOf(f.Path)
	if f.Role != lang.RoleSource || !ok {
		return l.headerBlob(&header{Rows: map[uint16]int64{}})
	}
	b, err := src.Read(f.Path)
	if err != nil {
		return nil, run.Fail(run.ClassTransient, model.ReasonInternalFailure, "%v", err)
	}
	h, err := l.readHeader(ctx, d, b)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		if np := (*noProgramError)(nil); errors.As(err, &np) {
			return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "%s %v", f.Path, np)
		}
		return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "parsing %s: %v", f.Path, err)
	}
	return l.headerBlob(h)
}

// Resolve plans the resolve step: manifests, configurations, module resolution of every file's dependencies, and
// one unit per strongly connected component of each configuration's import graph, in dependency order.
func (s *steps) Resolve(ctx context.Context, files []lang.File, parsed []run.Result, src lang.Source, lim *capacity.Limits) (run.Step, error) {
	if len(parsed) != len(files) {
		return run.Step{}, fmt.Errorf("resolve: %d parse results for %d files", len(parsed), len(files))
	}
	p, err := newPlan(ctx, s.lang, files, parsed, src, lim)
	if err != nil {
		return run.Step{}, err
	}
	s.plan = p
	src = p.librarySource(src)
	st := run.Step{Stage: model.StageResolve, Memory: capacity.ResolveMemory}
	perByte := lim.Value(capacity.SyntaxTreeBytesPerSourceByte)
	for i, u := range p.units {
		st.Units = append(st.Units, run.Spec{
			ID:   run.UnitID{Step: model.StageResolve, Kind: run.UnitBuildUnit, Name: u.name},
			Deps: append([]int(nil), u.deps...),
			// A unit parses its members one at a time (the C heap's peak, SyntaxTreeBytesPerSourceByte per byte of
			// a file) and holds every member's syntax, bindings and declarations until it ends (at most 20.5 heap
			// bytes per source byte measured): the parse estimate per byte of all its
			// members bounds both.
			Cost: u.cost * (1 + perByte),
			Key:  func(deps []run.Result) (run.Key, error) { return p.key(i, deps) },
			Work: func(ctx context.Context, ru run.Unit, deps []run.Result) ([]byte, error) {
				return p.work(ctx, ru, i, src, deps)
			},
		})
	}
	return st, nil
}

// UnitFiles are the paths of resolve unit i's member files (it publishes their facts), in path order.
func (s *steps) UnitFiles(i int) ([]string, error) {
	if s.plan == nil || i < 0 || i >= len(s.plan.units) {
		return nil, fmt.Errorf("unit files of resolve unit %d: no such unit in the resolve plan", i)
	}
	out := make([]string, 0, len(s.plan.units[i].files))
	for _, f := range s.plan.units[i].files {
		out = append(out, s.plan.files[f].Path)
	}
	sort.Strings(out)
	return out, nil
}
