package derive

import "github.com/corbulo-ai/scrinia/internal/model"

// guardEdge returns, for every block, the conditional edge (deciding block, successor) that enters it when that
// edge dominates it (the block's only predecessor decides between several distinct successors), else (-1, 0).
func guardEdge(b *model.Body, g *graph) (from, succ []int) {
	from, succ = make([]int, g.n), make([]int, g.n)
	for i := range from {
		from[i] = -1
	}
	for v := 0; v < g.n; v++ {
		if g.rpoNum[v] < 0 || len(g.succ[v]) < 2 {
			continue
		}
		if k := b.Blocks.Exit[v]; k != model.ExitBranch && k != model.ExitSelect {
			continue
		}
		count := map[int]int{}
		for _, t := range g.succ[v] {
			count[t]++
		}
		for k, t := range g.succ[v] {
			// The entry block is also entered from the call, so no edge guards it.
			if count[t] == 1 && len(g.pred[t]) == 1 && t != v && t != 0 {
				from[t], succ[t] = v, k
			}
		}
	}
	return from, succ
}

// guards builds the guard table: in dominator-tree preorder, a block entered by a dominating conditional edge
// gets a new row whose Up is its immediate dominator's nearest row; any other block inherits its dominator's.
func guards(b *model.Body, g *graph, idom []int, dom *model.BlockTree, w *work) model.GuardTable {
	from, succ := guardEdge(b, g)
	t := model.GuardTable{First: make([]uint32, g.n)}
	for i := range t.First {
		t.First[i] = model.NoIndex
	}
	order := make([]int, 0, g.n)
	for v := 0; v < g.n; v++ {
		if dom.Pre[v] != model.NoIndex {
			order = append(order, v)
		}
	}
	byPre := make([]int, len(order))
	for _, v := range order {
		byPre[dom.Pre[v]] = v
	}
	for _, v := range byPre {
		w.Add(1)
		up := model.NoIndex
		if v != 0 && idom[v] >= 0 {
			up = t.First[idom[v]]
		}
		if from[v] < 0 {
			t.First[v] = up
			continue
		}
		t.First[v] = uint32(len(t.Branch))
		t.Branch = append(t.Branch, model.BlockIx(from[v]))
		t.Succ = append(t.Succ, uint32(succ[v]))
		t.Up = append(t.Up, up)
	}
	return t
}

// controlDeps lists control dependence (Ferrante, Ottenstein, Warren): for each edge a→b, every block from b up
// the post-dominator tree to (not including) a's immediate post-dominator depends on a's decision k.
func controlDeps(g *graph, ipdom []int, w *work) (from, to, k []uint32) {
	for a := 0; a < g.n; a++ {
		if g.rpoNum[a] < 0 || len(g.succ[a]) < 2 {
			continue
		}
		stop := ipdom[a]
		for i, s := range g.succ[a] {
			for x := s; x >= 0 && x != stop && x != g.n && !w.Over(); x = ipdom[x] {
				w.Add(1)
				from, to, k = append(from, uint32(a)), append(to, uint32(x)), append(k, uint32(i))
				if ipdom[x] == x {
					break
				}
			}
		}
	}
	return from, to, k
}
