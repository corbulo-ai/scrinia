package derive

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// noReturnUnits plans the never-returns units of the Derive step: one per group of build units (noReturnGroups),
// depending on the never-returns units of the groups its members name (imports, rows of units), keyed on its
// members' parts and the exports of the members of other groups they name. It returns the units, and per build unit
// its group (the never-returns unit's index) and its position in the group.
func noReturnUnits(units []store.Unit, imports [][]int, rd store.Reader, base NoReturn, ruled Ruled, v [32]byte) (specs []run.Spec, groupOf, pos []int) {
	baseDigest := append(base.canonical(), ruled.canonical()...)
	groups := noReturnGroups(imports)
	groupOf, pos = make([]int, len(units)), make([]int, len(units))
	for g, ms := range groups {
		for p, u := range ms {
			groupOf[u], pos[u] = g, p
		}
	}
	for g, ms := range groups {
		g, ms := g, ms
		var deps []int
		depAt := map[int]int{} // a group this one depends on → its position in deps
		cost := int64(0)
		names := make([]string, len(ms))
		us := make([]store.Unit, len(ms))
		for p, u := range ms {
			names[p], us[p] = units[u].Name, units[u]
			for _, sz := range units[u].Rec.Parts.Size {
				cost += int64(sz) * 2
			}
			for _, r := range imports[u] {
				if d := groupOf[r]; d != g {
					if _, ok := depAt[d]; !ok {
						depAt[d] = -1
						deps = append(deps, d)
					}
				}
			}
		}
		sort.Ints(deps)
		for j, d := range deps {
			depAt[d] = j
		}
		specs = append(specs, run.Spec{
			ID:   run.UnitID{Step: model.StageDerive, Kind: run.UnitBuildUnit, Name: "noreturn " + strings.Join(names, " + ")},
			Deps: deps,
			Cost: cost,
			Key: func(res []run.Result) (run.Key, error) {
				ks := [][]byte{[]byte("noreturn unit"), v[:], capacity.KeyOf(noReturnLimits...), baseDigest}
				for _, u := range ms {
					ks = append(ks, []byte("member "+units[u].Name))
					for _, a := range units[u].Rec.Parts.Addr {
						ks = append(ks, a[:])
					}
					for _, r := range imports[u] {
						if groupOf[r] == g {
							ks = append(ks, []byte("names member "+units[r].Name))
							continue
						}
						d := res[depAt[groupOf[r]]]
						if d.State == run.StateFailed {
							ks = append(ks, []byte("failed "+d.ID.Name+" "+d.Err.Reason.String()))
							continue
						}
						k, err := exportDigest(d.Output, pos[r])
						if err != nil {
							return run.Key{}, fmt.Errorf("%s: %w", d.ID.Name, err)
						}
						ks = append(ks, k[:])
					}
				}
				return run.KeyOf(ks...), nil
			},
			Work: func(ctx context.Context, ru run.Unit, res []run.Result) ([]byte, error) {
				ims := make([][]imported, len(ms))
				internal := make([][]int, len(ms))
				failed := make([]map[model.KeyHash]model.Reason, len(ms))
				for p, u := range ms {
					failed[p] = map[model.KeyHash]model.Reason{}
					for _, r := range imports[u] {
						if groupOf[r] == g {
							internal[p] = append(internal[p], pos[r])
							continue
						}
						d := res[depAt[groupOf[r]]]
						if d.State == run.StateFailed {
							path, _, _, _ := units[r].Identity()
							failed[p][PkgKey(path)] = d.Err.Reason
							continue
						}
						path, _, _, _ := units[r].Identity()
						im, err := readExport(d.Output, pos[r], PkgKey(path))
						if err != nil {
							return nil, fmt.Errorf("%s: %w", d.ID.Name, err)
						}
						ims[p] = append(ims[p], im)
					}
				}
				return groupPass(ctx, ru, us, rd, base, ruled, ims, internal, failed, v)
			},
		})
	}
	return specs, groupOf, pos
}
