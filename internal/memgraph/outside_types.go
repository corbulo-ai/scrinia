package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// outsideTypes are the names of the types outside the repository that the graph has a declaration node of, by key. No
// unit of the generation declares one, so its node has the key alone; the code that uses the type names it, and the key
// is that name's (model.StableKey). A type no code names has none here.
func (gr *Graph) outsideTypes() map[model.KeyHash]string {
	gr.outsideOnce.Do(func() {
		wanted, packages := map[model.KeyHash]bool{}, map[string]bool{}
		for _, d := range gr.decl {
			if d.Unit == model.NoIndex && d.Path != "" && d.Sub == 0 {
				wanted[d.Key], packages[d.Path] = true, true
			}
		}
		names := map[model.KeyHash]string{}
		if len(wanted) > 0 {
			seen := map[[2]string]bool{}
			for _, f := range gr.fns {
				if f == nil || f.b == nil {
					continue
				}
				sy := &f.b.Syms
				for s, k := range sy.Kind {
					if k != model.SymType || sy.Pkg[s] == model.NoStr || sy.Name[s] == model.NoStr || sy.Recv[s] != model.NoStr {
						continue
					}
					at := [2]string{f.b.Strings.At(sy.Pkg[s]), f.b.Strings.At(sy.Name[s])}
					if !packages[at[0]] || seen[at] {
						continue
					}
					seen[at] = true
					if key := (model.StableKey{Package: at[0], Name: at[1]}).Hash(); wanted[key] {
						names[key] = at[0] + "." + at[1]
					}
				}
			}
		}
		gr.outsideNames = names
		gr.lifeGrew(capacity.HeapBytes(names, nil)) // held for the graph's life: a lifetime cache (life_charge.go)
	})
	return gr.outsideNames
}
