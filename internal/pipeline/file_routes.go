package pipeline

import (
	"path"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// project is a repository module's manifest as file routes read it: its directory, its ecosystem and the identities
// it requires (ecosystem:name, the name the manifest requires a module under).
type project struct {
	dir, ecosystem string
	requires       map[string]bool
}

// fileRoutes computes the routed files once, from the units' file paths and their projects' requirements (module rows): a file belongs to the project of the nearest manifest of the rule's ecosystem whose directory holds
// it (npm's nearest package.json); its path is read relative to that directory, and a rule applies only where that
// project requires the rule's dependency ("npm:next"). A file under no such manifest, or whose manifest is not read
// (Open), has no route: the dependency is not known, so no route is claimed.
func fileRoutes(cat *catalog.Catalog, recs []store.Unit, modules []*model.ModuleFacts) catalog.UnitFileRoutes {
	out := make(catalog.UnitFileRoutes, len(recs))
	if cat == nil || len(cat.Files()) == 0 {
		return out
	}
	projects := &projectIndex{}
	byManifest := map[string]*project{}
	for _, mf := range modules {
		str := func(x model.StrIx) string {
			if x == model.NoStr {
				return ""
			}
			return mf.Strings.At(x)
		}
		ms, rq := &mf.Modules, &mf.Requirements
		for m := range ms.Kind {
			if ms.Kind[m] != model.ModuleRepository || ms.Manifest[m] == model.NoStr {
				continue
			}
			man := str(ms.Manifest[m])
			p := &project{dir: path.Dir(man), ecosystem: str(ms.Ecosystem[m]), requires: map[string]bool{}}
			if ms.Compl[m] != model.CompletenessExact {
				p.requires = nil // its manifest is not read: what it requires is not known
			}
			projects.add(p)
			byManifest[man] = p
		}
		for r := range rq.From {
			from, to := rq.From[r], rq.To[r]
			if int(from) >= len(ms.Kind) || int(to) >= len(ms.Kind) || ms.Manifest[from] == model.NoStr {
				continue
			}
			p := byManifest[str(ms.Manifest[from])]
			if p == nil || p.requires == nil {
				continue
			}
			name := str(ms.Name[to])
			if as := str(rq.AsName[r]); as != "" {
				name = as // the name the manifest requires it under (an npm alias): what the code imports
			}
			p.requires[str(ms.Ecosystem[to])+":"+name] = true
		}
	}
	for u := range recs {
		r := &recs[u].Rec
		for f, p := range r.Files.Path {
			file := r.Strings.At(p)
			var routes []catalog.FileRoute
			for _, rule := range cat.Files() {
				eco, _, _ := strings.Cut(rule.Requires, ":")
				pr := projects.nearest(file, eco)
				if pr == nil || !pr.requires[rule.Requires] {
					continue // no project of the rule's ecosystem holds it, or its project does not depend on the framework
				}
				rel := file
				if pr.dir != "." {
					rel = strings.TrimPrefix(file, pr.dir+"/")
				}
				if route, ok := rule.Route(rel); ok {
					routes = append(routes, catalog.FileRoute{Rule: rule, Path: route})
				}
			}
			if len(routes) > 0 {
				if out[u] == nil {
					out[u] = map[uint32][]catalog.FileRoute{}
				}
				out[u][uint32(f)] = routes
			}
		}
	}
	return out
}

// projectIndex holds the repository modules' projects by (ecosystem, directory), so a file's nearest project is
// found by the directories holding it (its path's prefixes), never by visiting every project.
type projectIndex struct {
	byDir map[[2]string]*project // (ecosystem, directory) → its project: the first added; at the root, the last
	steps int64                  // directories nearest looked up (work, never time)
}

func (x *projectIndex) add(p *project) {
	if x.byDir == nil {
		x.byDir = map[[2]string]*project{}
	}
	k := [2]string{p.ecosystem, p.dir}
	if _, ok := x.byDir[k]; !ok || p.dir == "." {
		x.byDir[k] = p
	}
}

// nearest is the project of ecosystem eco whose directory holds rel most closely; nil when none does. A directory
// holds rel when rel continues it with a "/": each "/" of rel ends one, deepest last; the root's holds every file.
func (x *projectIndex) nearest(rel, eco string) *project {
	for i := len(rel) - 1; i >= 0; i-- {
		if rel[i] != '/' {
			continue
		}
		x.steps++
		if p := x.byDir[[2]string{eco, rel[:i]}]; p != nil && rel[:i] != "." {
			return p
		}
	}
	x.steps++
	return x.byDir[[2]string{eco, "."}]
}
