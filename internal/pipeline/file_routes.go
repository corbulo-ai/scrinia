package pipeline

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// fileRoutes computes the routed files once, from the units' file paths and their projects' requirements (module rows:
// catalog.Projects).
func fileRoutes(cat *catalog.Catalog, recs []store.Unit, modules []*model.ModuleFacts) catalog.UnitFileRoutes {
	out := make(catalog.UnitFileRoutes, len(recs))
	if cat == nil || len(cat.Files()) == 0 {
		return out
	}
	projects := &catalog.Projects{}
	for _, mf := range modules {
		projects.Add(&mf.Modules, &mf.Requirements, &mf.Strings)
	}
	for u := range recs {
		r := &recs[u].Rec
		for f, p := range r.Files.Path {
			if routes := projects.Routes(cat.Files(), r.Strings.At(p)); len(routes) > 0 {
				if out[u] == nil {
					out[u] = map[uint32][]catalog.FileRoute{}
				}
				out[u][uint32(f)] = routes
			}
		}
	}
	return out
}
