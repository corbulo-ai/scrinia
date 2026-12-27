package link

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/run"
	"github.com/corbulo-ai/scrinia/internal/store"
)

// failedMarkers are, per import path, the units that failed in link (their scan or their link unit) and could
// contribute method postings to the sealed interfaces declared in that path: a failed
// link unit marks the paths its scan touches (a type's methods are declared in its touched paths) and the import
// paths of the units declaring under them (modules); a failed scan marks its own module paths and its import
// closure's (its touches are unknown). all lists every failed unit.
type failedMarkers struct {
	byPath map[string][]string
	all    []string
	of     map[string][]string // per module path its own units that failed in link (a structural node's seal)
}

func markersOf(ctx context.Context, rd store.Reader, units []store.Unit, mods *modules, scans, links []run.Result, cat *catalog.Catalog) (*failedMarkers, error) {
	fm := &failedMarkers{byPath: map[string][]string{}, of: map[string][]string{}}
	var imports [][]int
	for i := range units {
		if links[i].State != run.StateFailed {
			continue
		}
		name := units[i].Name
		fm.all = append(fm.all, name)
		for _, own := range mods.of[i] {
			fm.of[own] = append(fm.of[own], name)
		}
		paths := map[string]bool{}
		if scans[i].State != run.StateFailed {
			touches, err := scanTouches(ctx, rd, scans, mods.units, i, cat)
			if err != nil {
				return nil, err
			}
			for _, p := range touches {
				paths[p] = true
				for _, u := range mods.units[p] {
					up, _, _, _ := units[u].Identity()
					paths[up] = true
				}
			}
		} else {
			if imports == nil {
				imports = newUnitIndex(units).imports()
			}
			seen := map[int]bool{i: true}
			stack := []int{i}
			for len(stack) > 0 {
				u := stack[len(stack)-1]
				stack = stack[:len(stack)-1]
				for _, p := range mods.of[u] {
					paths[p] = true
				}
				for _, v := range imports[u] {
					if !seen[v] {
						seen[v] = true
						stack = append(stack, v)
					}
				}
			}
		}
		for _, p := range sortedKeys(paths) {
			fm.byPath[p] = append(fm.byPath[p], name)
		}
	}
	return fm, nil
}
