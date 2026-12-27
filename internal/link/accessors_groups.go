package link

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/store"
)

// accessorGroups are the accessor groups: the units of one import path, and
// paths whose units import each other (a test variant importing an importer of its package) together, as the
// strongly connected components of the path import graph. A group's dependencies are the groups importing it: a
// containment row comes from a declaration naming the held type, so its container's group imports the held type's
// and runs first. Groups are in dependency order (importers first); members in units order.
func accessorGroups(units []store.Unit) (groups, deps [][]int) {
	imports := newUnitIndex(units).imports()
	pathOf := make([]int, len(units))
	var paths []string
	at := map[string]int{}
	for i := range units {
		p, _, _, _ := units[i].Identity()
		if _, ok := at[p]; !ok {
			at[p] = len(paths)
			paths = append(paths, p)
		}
		pathOf[i] = at[p]
	}
	// importedBy[q] are the paths importing path q (edges importer → imported).
	edges := make([]map[int]bool, len(paths))
	for i := range edges {
		edges[i] = map[int]bool{}
	}
	for i := range units {
		for _, j := range imports[i] {
			if pathOf[j] != pathOf[i] {
				edges[pathOf[i]][pathOf[j]] = true
			}
		}
	}
	comp := sccs(len(paths), func(p int) []int {
		out := make([]int, 0, len(edges[p]))
		for q := range edges[p] {
			out = append(out, q)
		}
		sort.Ints(out)
		return out
	})
	// sccs numbers components in reverse topological order of the edges (imported first); groups run importers
	// first, so number them the other way round.
	nc := 0
	for _, c := range comp {
		nc = max(nc, c+1)
	}
	groups = make([][]int, nc)
	for i := range units {
		g := nc - 1 - comp[pathOf[i]]
		groups[g] = append(groups[g], i)
	}
	depSet := make([]map[int]bool, nc)
	for g := range depSet {
		depSet[g] = map[int]bool{}
	}
	for p := range paths {
		for q := range edges[p] {
			gp, gq := nc-1-comp[p], nc-1-comp[q]
			if gp != gq {
				depSet[gq][gp] = true // q's group waits for its importer p's
			}
		}
	}
	deps = make([][]int, nc)
	for g := range depSet {
		for d := range depSet[g] {
			deps[g] = append(deps[g], d)
		}
		sort.Ints(deps[g])
	}
	return groups, deps
}

// sccs numbers the strongly connected components of a graph of n vertices (Tarjan's algorithm, iterative), in
// reverse topological order: every edge leads to a component numbered no higher.
func sccs(n int, succ func(int) []int) []int {
	index, low, comp := make([]int, n), make([]int, n), make([]int, n)
	for i := range index {
		index[i], comp[i] = -1, -1
	}
	onStack := make([]bool, n)
	var stack []int
	next, nc := 0, 0
	type frame struct {
		v    int
		succ []int
		i    int
	}
	for root := 0; root < n; root++ {
		if index[root] >= 0 {
			continue
		}
		calls := []frame{{v: root, succ: succ(root)}}
		index[root], low[root] = next, next
		next++
		stack, onStack[root] = append(stack, root), true
		for len(calls) > 0 {
			f := &calls[len(calls)-1]
			if f.i < len(f.succ) {
				w := f.succ[f.i]
				f.i++
				switch {
				case index[w] < 0:
					index[w], low[w] = next, next
					next++
					stack, onStack[w] = append(stack, w), true
					calls = append(calls, frame{v: w, succ: succ(w)})
				case onStack[w]:
					low[f.v] = min(low[f.v], index[w])
				}
				continue
			}
			v := f.v
			calls = calls[:len(calls)-1]
			if len(calls) > 0 {
				p := calls[len(calls)-1].v
				low[p] = min(low[p], low[v])
			}
			if low[v] == index[v] {
				for {
					w := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					onStack[w], comp[w] = false, nc
					if w == v {
						break
					}
				}
				nc++
			}
		}
	}
	return comp
}
