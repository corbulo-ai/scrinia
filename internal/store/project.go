package store

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// ProjectManifestRecord is one project manifest (the KindProjectManifest blob's one
// section): the project's repositories, each at the generation the manifest pins, and the module map merged from
// those generations' module tables. It is content-addressed; its number is its pointer's
// (<store>/<project>/project/<n>.ptr), never stored in it.
type ProjectManifestRecord struct {
	Head  ProjectHead
	Repos ProjectRepoTable
	// Modules is the module map: one row per (ecosystem, name) some repository module of a pinned generation
	// declares, with its provider or its ambiguity.
	Modules ProjectModuleTable
	// Providers are the declaring repository module rows, each module's a run (ProjectModuleTable.ProvFirst,
	// ProvCount).
	Providers    ProjectProviderTable
	Requirements ProjectRequirementTable
	Strings      model.Strings
}

// ProjectHead identifies the project and the versions that wrote its manifest.
type ProjectHead struct {
	Project model.StrIx
	Format  uint16 // FormatVersion that wrote it
	Model   uint32 // model.ModelVersion
}

// ProjectRepoTable has one row per repository of the project, sorted by name: the generation the manifest pins
// (the repository's latest when the manifest was built). A row number is the repository row other tables name.
type ProjectRepoTable struct {
	Repository []model.StrIx
	Commit     []model.StrIx
	Generation []uint32 // the generation's number (its pointer's)
	Manifest   []Addr   // the generation's manifest
}

// ProjectModuleTable is the module map, sorted by ecosystem then name. A module is Exact with its Provider when
// the repository modules declaring it are all of one repository; when two or more repositories declare it, it is
// Open with ReasonProviderAmbiguous and Provider is model.NoIndex: ambiguity is a stored state, never a choice.
type ProjectModuleTable struct {
	Ecosystem []model.StrIx // the ecosystem the language declares ("go", "npm", …)
	Name      []model.StrIx // the module path or package name
	Provider  []uint32      `none:"index"` // repository row of the provider; model.NoIndex when ambiguous
	ProvFirst []uint32      // the module's first row of Providers
	ProvCount []uint32      // its declaring rows: one per declaring manifest, at least one
	Compl     []model.Completeness
	Reason    []model.Reason // why Open
}

// ProjectProviderTable lists every repository module row that declares a module of the map, by module, then
// repository, then row.
type ProjectProviderTable struct {
	Repo   []uint32 // repository row
	Module []uint32 // the row of that repository's generation's Modules (its manifest path is there)
}

// ProjectRequirementTable lists the project requirements, by requiring repository then requirement row: every
// requirement of a pinned generation whose target (the module the build takes code from, by ecosystem and name) is
// a module of the map that another repository of the project declares. The target's provider, or its ambiguity,
// is the module row's.
type ProjectRequirementTable struct {
	Repo        []uint32            // the requiring repository's row
	Requirement []uint32            // the row of that repository's generation's Requirements (from, site, lock)
	Module      []uint32            // the target's row of the module map
	Requested   []model.StrIx       // the requested version as written; NoStr when none
	Form        []model.RequireForm // how Requested is written
}

// projectModuleKey is a module of the map.
type projectModuleKey struct{ ecosystem, name string }

// BuildProject builds the manifest of project from the latest generation of every repository the store holds for
// it. It holds a reader lease on each generation while it reads it. A repository whose latest generation another
// format or model version wrote fails the build (ErrNeedsReindex), and so does a project with no repository
// (ErrNotFound).
func (d Dir) BuildProject(ctx context.Context, project string) (_ *ProjectManifestRecord, err error) {
	repos, err := d.Repositories(project)
	if err != nil {
		return nil, err
	}
	if len(repos) == 0 {
		return nil, fmt.Errorf("%w: project %s has no published repository in the store", ErrNotFound, project)
	}
	gens := make([]*Generation, 0, len(repos))
	defer func() {
		for _, g := range gens {
			err = errors.Join(err, g.Close())
		}
	}()
	for _, r := range repos {
		g, err := d.OpenReader(ctx, project, r, 0)
		if err != nil {
			return nil, fmt.Errorf("repository %s: %w", r, err)
		}
		gens = append(gens, g)
	}
	return projectOf(project, gens)
}

// projectOf merges the generations (one per repository, sorted by repository) into the project manifest.
func projectOf(project string, gens []*Generation) (*ProjectManifestRecord, error) {
	pm := &ProjectManifestRecord{}
	in := model.NewInterner(&pm.Strings)
	pm.Head = ProjectHead{Project: in.Intern(project), Format: FormatVersion, Model: model.ModelVersion}
	type provider struct{ repo, row uint32 }
	declared := map[projectModuleKey][]provider{}
	for ri, g := range gens {
		repo, err := u32(ri, "repositories")
		if err != nil {
			return nil, err
		}
		gen, err := u32(g.Pointer.Generation, "generation number")
		if err != nil {
			return nil, err
		}
		ma, err := ParseAddr(g.Pointer.Manifest)
		if err != nil {
			return nil, err
		}
		r := &pm.Repos
		r.Repository, r.Commit = append(r.Repository, in.Intern(g.Pointer.Repository)), append(r.Commit, in.Intern(g.Pointer.Commit))
		r.Generation, r.Manifest = append(r.Generation, gen), append(r.Manifest, ma)
		m := &g.Manifest
		for i, k := range m.Modules.Kind {
			// A repository module without a name (an npm package.json with no "name", a manifest that does not
			// parse) declares nothing another repository can require: it provides no module.
			if k != model.ModuleRepository || m.Modules.Name[i] == model.NoStr {
				continue
			}
			key := projectModuleKey{optAt(&m.Strings, m.Modules.Ecosystem[i]), m.Strings.At(m.Modules.Name[i])}
			row, err := u32(i, "module rows")
			if err != nil {
				return nil, err
			}
			declared[key] = append(declared[key], provider{repo, row})
		}
	}
	keys := make([]projectModuleKey, 0, len(declared))
	for k := range declared {
		keys = append(keys, k)
	}
	sort.Slice(keys, func(i, j int) bool {
		if keys[i].ecosystem != keys[j].ecosystem {
			return keys[i].ecosystem < keys[j].ecosystem
		}
		return keys[i].name < keys[j].name
	})
	rowOf := make(map[projectModuleKey]uint32, len(keys))
	for mi, k := range keys {
		ps := declared[k]
		sort.Slice(ps, func(i, j int) bool {
			if ps[i].repo != ps[j].repo {
				return ps[i].repo < ps[j].repo
			}
			return ps[i].row < ps[j].row
		})
		row, err := u32(mi, "project modules")
		if err != nil {
			return nil, err
		}
		first, err := u32(len(pm.Providers.Repo), "project providers")
		if err != nil {
			return nil, err
		}
		count, err := u32(len(ps), "providers of a module")
		if err != nil {
			return nil, err
		}
		rowOf[k] = row
		mt := &pm.Modules
		mt.Ecosystem, mt.Name = append(mt.Ecosystem, in.Intern(k.ecosystem)), append(mt.Name, in.Intern(k.name))
		mt.ProvFirst, mt.ProvCount = append(mt.ProvFirst, first), append(mt.ProvCount, count)
		if ps[0].repo == ps[len(ps)-1].repo {
			mt.Provider, mt.Compl, mt.Reason = append(mt.Provider, ps[0].repo), append(mt.Compl, model.CompletenessExact), append(mt.Reason, model.ReasonInvalid)
		} else {
			mt.Provider, mt.Compl, mt.Reason = append(mt.Provider, model.NoIndex), append(mt.Compl, model.CompletenessOpen), append(mt.Reason, model.ReasonProviderAmbiguous)
		}
		for _, p := range ps {
			pm.Providers.Repo, pm.Providers.Module = append(pm.Providers.Repo, p.repo), append(pm.Providers.Module, p.row)
		}
	}
	for ri, g := range gens {
		m := &g.Manifest
		q := &m.Requirements
		for i, to := range q.To {
			if int(to) >= len(m.Modules.Kind) {
				return nil, corrupt("repository %s: requirement %d names module row %d of %d", g.Pointer.Repository, i, to, len(m.Modules.Kind))
			}
			// A requirement satisfied inside the checkout (a workspace member, a replace to a module of the
			// checkout) takes no code from another repository.
			if m.Modules.Kind[to] != model.ModuleDependency || m.Modules.Name[to] == model.NoStr {
				continue
			}
			key := projectModuleKey{optAt(&m.Strings, m.Modules.Ecosystem[to]), m.Strings.At(m.Modules.Name[to])}
			mrow, ok := rowOf[key]
			if !ok {
				continue // no repository of the project declares it: a dependency from outside the project
			}
			other := false
			for _, p := range declared[key] {
				other = other || int(p.repo) != ri
			}
			if !other {
				continue
			}
			repo, err := u32(ri, "repositories")
			if err != nil {
				return nil, err
			}
			req, err := u32(i, "requirement rows")
			if err != nil {
				return nil, err
			}
			requested := model.NoStr
			if q.Requested[i] != model.NoStr {
				requested = in.Intern(m.Strings.At(q.Requested[i]))
			}
			t := &pm.Requirements
			t.Repo, t.Requirement, t.Module = append(t.Repo, repo), append(t.Requirement, req), append(t.Module, mrow)
			t.Requested, t.Form = append(t.Requested, requested), append(t.Form, q.Form[i])
		}
	}
	return pm, checkProject(pm)
}

// checkProject reports a project manifest whose columns disagree or name rows they do not have.
func checkProject(pm *ProjectManifestRecord) error {
	nr := len(pm.Repos.Repository)
	if len(pm.Repos.Commit) != nr || len(pm.Repos.Generation) != nr || len(pm.Repos.Manifest) != nr {
		return corrupt("project manifest: its repository columns differ in length")
	}
	mt := &pm.Modules
	nm := len(mt.Name)
	if len(mt.Ecosystem) != nm || len(mt.Provider) != nm || len(mt.ProvFirst) != nm || len(mt.ProvCount) != nm ||
		len(mt.Compl) != nm || len(mt.Reason) != nm {
		return corrupt("project manifest: its module columns differ in length")
	}
	np := len(pm.Providers.Repo)
	if len(pm.Providers.Module) != np {
		return corrupt("project manifest: its provider columns differ in length")
	}
	for _, r := range pm.Providers.Repo {
		if int(r) >= nr {
			return corrupt("project manifest: a provider names repository %d of %d", r, nr)
		}
	}
	for i := range mt.Name {
		if mt.ProvCount[i] == 0 || uint64(mt.ProvFirst[i])+uint64(mt.ProvCount[i]) > uint64(np) {
			return corrupt("project manifest: module %d's providers are outside the provider table", i)
		}
		switch {
		case mt.Compl[i] == model.CompletenessExact && mt.Reason[i] == model.ReasonInvalid && int(mt.Provider[i]) < nr:
		case mt.Compl[i] == model.CompletenessOpen && mt.Reason[i] == model.ReasonProviderAmbiguous && mt.Provider[i] == model.NoIndex:
		default:
			return corrupt("project manifest: module %d is neither provided (exact, a repository) nor ambiguous", i)
		}
	}
	t := &pm.Requirements
	n := len(t.Repo)
	if len(t.Requirement) != n || len(t.Module) != n || len(t.Requested) != n || len(t.Form) != n {
		return corrupt("project manifest: its requirement columns differ in length")
	}
	for i := range t.Repo {
		if int(t.Repo[i]) >= nr || int(t.Module[i]) >= nm {
			return corrupt("project manifest: requirement %d names a repository or module it does not have", i)
		}
	}
	return nil
}

// Repositories lists the repositories the store holds generations of for project, sorted by name.
func (d Dir) Repositories(project string) ([]string, error) {
	entries, err := os.ReadDir(filepath.Join(d.Root, project, "gen"))
	if errors.Is(err, fs.ErrNotExist) {
		return nil, nil
	}
	if err != nil {
		return nil, fmt.Errorf("listing repositories: %w", err)
	}
	var out []string
	for _, e := range entries {
		if e.IsDir() {
			out = append(out, e.Name())
		}
	}
	sort.Strings(out)
	return out, nil
}

// PutProject stores pm as a KindProjectManifest blob and returns its address (the writer's lease pins it until its
// pointer is published).
func (d Dir) PutProject(ctx context.Context, project string, pm *ProjectManifestRecord) (Addr, error) {
	if err := checkProject(pm); err != nil {
		return Addr{}, err
	}
	b := NewBuilder(KindProjectManifest, NewStamps(0))
	if err := b.Add(SecProjectManifest, 0, 0, pm); err != nil {
		return Addr{}, err
	}
	b.AddNames()
	data, err := b.Bytes()
	if err != nil {
		return Addr{}, err
	}
	a := AddrOf(data)
	return a, d.Put(ctx, project, a, bytes.NewReader(data))
}
