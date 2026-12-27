package solidity

import (
	"context"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// steps is the language's contribution to one run.
type steps struct {
	lang    *Language
	plan    *plan
	records lang.Records
	sum     summaries // what the library summaries of the run share
}

// RecordFormat is the format hardhat-deploy's records are in: a deployment record holds the contract's ABI, so the file is
// the language's, and what it says of the deployment is read by that format's rules (abiFragment).
func (s *steps) RecordFormat() string { return "json" }

// ReadRecords sets the rules the records are read by.
func (s *steps) ReadRecords(r lang.Records) { s.records = r }

// Parse returns the per-file step: each source file parsed inside its own unit, its header read and its tree
// freed. A unit holds the C heap of its parse, estimated per source byte (SyntaxTreeBytesPerSourceByte); a file the
// runtime cannot parse is that unit's recorded failure; a configuration file has no header (resolve reads it).
func (s *steps) Parse(files []lang.File, src lang.Source, lim *capacity.Limits) run.Step {
	st := run.Step{Stage: model.StageParse, Memory: capacity.DiscoverMemory}
	perByte := lim.Value(capacity.SyntaxTreeBytesPerSourceByte)
	for _, f := range files {
		st.Units = append(st.Units, run.Spec{
			ID:   run.UnitID{Step: model.StageParse, Kind: run.UnitFile, Name: f.Path},
			Cost: f.Size * (1 + perByte),
			Key: func([]run.Result) (run.Key, error) {
				v := s.lang.Version()
				return run.KeyOf(v[:], []byte(f.Path), f.Content[:], []byte{uint8(f.Role)}), nil
			},
			Work: func(ctx context.Context, _ run.Unit, _ []run.Result) ([]byte, error) {
				return s.lang.parseFile(ctx, f, src)
			},
			PlanRuns: true,
		})
	}
	return st
}

// parseFile reads one source file's header; a manifest has an empty one.
func (l *Language) parseFile(ctx context.Context, f lang.File, src lang.Source) ([]byte, error) {
	if f.Role != lang.RoleSource {
		return l.headerBlob(newHeader())
	}
	b, err := src.Read(f.Path)
	if err != nil {
		return nil, run.Fail(run.ClassTransient, model.ReasonInternalFailure, "%v", err)
	}
	if abiPath(f.Path) != abiNone {
		doc, err := readABI(f.Path, b)
		if err != nil {
			return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "reading ABI %s: %v", f.Path, err)
		}
		h := newHeader()
		h.ABI = &abiHead{Name: doc.name, Source: doc.source}
		return l.headerBlob(h)
	}
	h, err := l.readHeader(ctx, b)
	if err != nil {
		if ctx.Err() != nil {
			return nil, ctx.Err()
		}
		return nil, run.Fail(run.ClassDeterministic, model.ReasonParseRecovery, "parsing %s: %v", f.Path, err)
	}
	return l.headerBlob(h)
}

// Resolve plans the resolve step: the projects and their configuration, every import resolved, one unit per
// strongly connected component of the import graph, in dependency order.
func (s *steps) Resolve(ctx context.Context, files []lang.File, parsed []run.Result, src lang.Source, lim *capacity.Limits) (run.Step, error) {
	if len(parsed) != len(files) {
		return run.Step{}, fmt.Errorf("resolve: %d parse results for %d files", len(parsed), len(files))
	}
	p, err := newPlan(ctx, s.lang, files, parsed, src, s.records, lim)
	if err != nil {
		return run.Step{}, err
	}
	s.plan = p
	st := run.Step{Stage: model.StageResolve, Memory: capacity.ResolveMemory}
	perByte := lim.Value(capacity.SyntaxTreeBytesPerSourceByte)
	for i, u := range p.units {
		st.Units = append(st.Units, run.Spec{
			ID:   run.UnitID{Step: model.StageResolve, Kind: run.UnitBuildUnit, Name: u.name},
			Deps: append([]int(nil), u.deps...),
			// A unit reads its owned members' headers and contents one at a time: the parse estimate per byte of all
			// its members bounds it.
			Cost: u.cost * (1 + perByte),
			Key:  func([]run.Result) (run.Key, error) { return p.key(i), nil },
			Work: func(ctx context.Context, ru run.Unit, _ []run.Result) ([]byte, error) {
				return p.work(ctx, ru, i, src)
			},
		})
	}
	return st, nil
}

// UnitFiles are the checkout paths of the files resolve unit i publishes: its members, in path order.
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
