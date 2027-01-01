package golang

import (
	"context"
	"fmt"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// steps is Go's contribution to one run.
type steps struct {
	lang *Language
	plan *plan
	sumState
}

// Parse returns the per-file step reading each Go source file's package clause, imports and build facts.
func (s *steps) Parse(files []lang.File, src lang.Source, lim *capacity.Limits) run.Step {
	st := run.Step{Stage: model.StageParse, Memory: capacity.DiscoverMemory}
	for _, f := range files {
		st.Units = append(st.Units, run.Spec{
			ID:   run.UnitID{Step: model.StageParse, Kind: run.UnitFile, Name: f.Path},
			Cost: f.Size,
			Key: func([]run.Result) (run.Key, error) {
				v := s.lang.Version()
				// The header's file-name constraint depends on the platforms the standard-library artifact knows.
				goos, goarch := nameConstraint(f.Path, s.lang.env().knownOS, s.lang.env().knownArch)
				return run.KeyOf(v[:], []byte(f.Path), f.Content[:], []byte(goos+"/"+goarch)), nil
			},
			Work: func(ctx context.Context, _ run.Unit, _ []run.Result) ([]byte, error) {
				var h header
				if f.Role == lang.RoleSource && hasGoExt(f.Path) {
					src, err := src.Read(f.Path)
					if err != nil {
						return nil, run.Fail(run.ClassTransient, model.ReasonInternalFailure, "%v", err)
					}
					h = readHeader(f.Path, src, s.lang.env())
				}
				return s.lang.headerBlob(&h)
			},
			PlanRuns: true,
		})
	}
	return st
}

func hasGoExt(p string) bool { return len(p) > 3 && p[len(p)-3:] == ".go" }

// Resolve plans the resolve step: modules, build units under their configurations, and the import graph.
func (s *steps) Resolve(ctx context.Context, files []lang.File, parsed []run.Result, src lang.Source, lim *capacity.Limits) (run.Step, error) {
	if len(parsed) != len(files) {
		return run.Step{}, fmt.Errorf("resolve: %d parse results for %d files", len(parsed), len(files))
	}
	checkout := newCheckoutLibraries(s.lang.checkout)
	// a vendor list the run's scope withheld with its tree still says which modules the tree holds
	manifests := append([]lang.File(nil), files...)
	for _, list := range checkout.lists {
		manifests = append(manifests, lang.File{Path: list, Role: lang.RoleManifest})
	}
	mods, err := readModules(manifests, src)
	if err != nil {
		return run.Step{}, err
	}
	p := &plan{lang: s.lang, lim: lim, files: files, headers: make([]header, len(files)), mods: mods,
		generated: map[int]generatedInput{}, ctx: ctx, libMods: map[string]*module{}, libDirs: map[string]bool{}, libFiles: map[string]heldFile{}, checkout: checkout, libUses: map[int]*fileUses{},
		libNeeds: map[string]map[string]bool{}, linkNeeds: map[string]map[string]bool{}, libPlanned: map[string][]int{}, libQueued: map[int]bool{}}
	if s.lang.libs != nil && !s.lang.libs.Valid() {
		return run.Step{}, fmt.Errorf("resolve: the held directory %q is not a clean absolute path", s.lang.libs.Held)
	}
	for _, f := range files {
		if isLibraryPath(f.Path) {
			return run.Step{}, fmt.Errorf("resolve: checkout file %s is under the library slices' reserved path %s", f.Path, libraryPrefix)
		}
	}
	src = librarySource{Source: src, files: p.libFiles} // held dependencies' declarations (library.go)
	p.files = append([]lang.File(nil), files...)
	p.src = src
	for i, r := range parsed {
		if r.State == run.StateFailed {
			p.headers[i] = header{ParseError: r.Err.Message}
			continue
		}
		h, err := viewHeader(r.Output)
		if err != nil {
			return run.Step{}, fmt.Errorf("decoding header of %s: %w", files[i].Path, err)
		}
		p.headers[i] = *h
	}
	p.build()
	if p.err != nil {
		return run.Step{}, p.err
	}
	p.findGenerated()
	p.findApplications()
	s.plan = p
	st := run.Step{Stage: model.StageResolve, Memory: capacity.ResolveMemory}
	perByte := lim.Value(capacity.ResolveBytesPerSourceByte)
	for i, u := range p.units {
		st.Units = append(st.Units, run.Spec{
			ID:   run.UnitID{Step: model.StageResolve, Kind: run.UnitBuildUnit, Name: unitName(u)},
			Deps: depIndices(u),
			Cost: u.cost * perByte,
			Key:  func(deps []run.Result) (run.Key, error) { return p.key(i, deps) },
			Work: func(ctx context.Context, ru run.Unit, deps []run.Result) ([]byte, error) {
				return p.check(ctx, ru, i, src, deps)
			},
		})
	}
	return st, nil
}

// unitName names a resolve unit: its import path, its directory when another directory declares that path too, its
// configuration and variant.
func unitName(u *unit) string {
	name := u.label() + " [" + u.config.String()
	if u.variant != variantProd {
		name += "," + variantNames[u.variant]
	}
	return name + "]"
}

// label is the unit's package as run unit names spell it: the import path, with the directory when the path is
// shared.
func (u *unit) label() string {
	if u.shared {
		return u.importPath + " (" + u.dir + ")"
	}
	return u.importPath
}

// depIndices are the unit's dependencies; Spec.Deps must be in the same order the key and the importer read them.
func depIndices(u *unit) []int { return append([]int(nil), u.deps...) }

// UnitFiles are the paths of the files resolve unit i owns (it publishes their facts), in path order.
func (s *steps) UnitFiles(i int) ([]string, error) {
	if s.plan == nil || i < 0 || i >= len(s.plan.units) {
		return nil, fmt.Errorf("unit files of resolve unit %d: no such unit in the resolve plan", i)
	}
	out := make([]string, 0, len(s.plan.units[i].owned))
	for _, f := range s.plan.units[i].owned {
		out = append(out, s.plan.files[f].Path)
	}
	sort.Strings(out)
	return out, nil
}
