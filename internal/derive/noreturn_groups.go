package derive

import "sort"

// noReturnGroups partitions build units into the groups of the never-returns units (a cycle of build
// units is one unit): the strongly connected components of the graph in which unit i points to the units it names,
// imports[i]. Each group is sorted by unit row and the groups are ordered by their first row, so the partition and
// its order depend on the graph alone.
func noReturnGroups(imports [][]int) [][]int {
	groups := Components(imports)
	sort.Slice(groups, func(i, j int) bool { return groups[i][0] < groups[j][0] })
	return groups
}

// Components are the strongly connected components of the graph in which vertex i points to succ[i], each sorted,
// in Tarjan's order: a component comes after every component it points to (callees first). The order depends on
// the graph alone. Tarjan's algorithm, iterative (no recursion depth to bound).
func Components(succ [][]int) [][]int {
	imports := succ
	n := len(imports)
	const unvisited = -1
	index, low := make([]int, n), make([]int, n)
	for i := range index {
		index[i] = unvisited
	}
	onStack := make([]bool, n)
	var groups [][]int
	var members []int
	next := 0
	type frame struct{ v, edge int }
	for root := 0; root < n; root++ {
		if index[root] != unvisited {
			continue
		}
		calls := []frame{{v: root}}
		index[root], low[root] = next, next
		next++
		members = append(members, root)
		onStack[root] = true
		for len(calls) > 0 {
			top := &calls[len(calls)-1]
			v := top.v
			if top.edge < len(imports[v]) {
				w := imports[v][top.edge]
				top.edge++
				switch {
				case index[w] == unvisited:
					index[w], low[w] = next, next
					next++
					members = append(members, w)
					onStack[w] = true
					calls = append(calls, frame{v: w})
				case onStack[w]:
					low[v] = min(low[v], index[w])
				}
				continue
			}
			calls = calls[:len(calls)-1]
			if len(calls) > 0 {
				u := calls[len(calls)-1].v
				low[u] = min(low[u], low[v])
			}
			if low[v] != index[v] {
				continue
			}
			var g []int
			for {
				w := members[len(members)-1]
				members = members[:len(members)-1]
				onStack[w] = false
				g = append(g, w)
				if w == v {
					break
				}
			}
			sort.Ints(g)
			groups = append(groups, g)
		}
	}
	return groups
}
