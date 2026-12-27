package derive

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// loops finds natural loops (a back edge to a block dominating its source), flags loop-carried and irreducible
// merges, and recognises induction variables: a header merge m = Merge(init, m ± c) with a constant c, tested by
// the header's (or its body's first) Branch. The blocks inside each loop are LoopsOf's.
func loops(b *model.Body, g *graph, dom *model.BlockTree, s *ssa, p *predBuilder, w *work) (t model.LoopTable) {
	heads := map[int][]int{} // header → back-edge sources
	var order []int
	for _, v := range g.rpo {
		for _, h := range g.flow[v] {
			if g.rpoNum[h] > g.rpoNum[v] {
				continue
			}
			if dominates(dom, h, v) {
				if _, ok := heads[h]; !ok {
					order = append(order, h)
				}
				heads[h] = append(heads[h], v)
			}
		}
	}
	// An input over a back edge (the merge block dominates the input's source) is loop-carried. A strongly connected
	// component is irreducible when one of its retreating edges (in reverse postorder) enters a block that does not
	// dominate the edge's source; every merge input arriving from inside such a component at a block that does not
	// dominate the source is flagged irreducible (DFS-independent: each entry of the cycle is flagged).
	comp := sccs(g, w)
	irr := map[int]bool{}
	for _, u := range g.rpo {
		for _, v := range g.flow[u] {
			w.Add(1)
			if g.rpoNum[u] >= g.rpoNum[v] && !dominates(dom, v, u) {
				irr[comp[v]] = true
			}
		}
	}
	for m, blk := range s.merges.Block {
		sp := s.merges.In[m]
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			from, v := int(s.in.From[k]), int(blk)
			switch {
			case s.in.From[k] == model.NoBlock: // the entry merge's value on entry: from the call, no loop
			case g.rpoNum[from] >= g.rpoNum[v] && dominates(dom, v, from):
				s.merges.Flags[m] |= model.MergeLoopCarried
			case comp[from] == comp[v] && irr[comp[v]] && !dominates(dom, v, from):
				s.merges.Flags[m] |= model.MergeIrreducible
			}
		}
	}
	for _, h := range order {
		row := len(t.Head)
		t.Head = append(t.Head, model.BlockIx(h))
		t.Merge, t.Init, t.Step = append(t.Merge, model.NoIndex), append(t.Init, model.NoIndex), append(t.Step, model.NoOp)
		t.Delta, t.Test, t.Dir = append(t.Delta, model.NoLit), append(t.Test, model.NoBlock), append(t.Dir, model.InductionInvalid)
		induction(b, s, p, h, heads[h], &t, row)
	}
	return t
}

// induction records the loop's induction variable: a loop-carried header merge m = Merge(init, m ± literal) over
// the loop's single back edge. When several qualify, the one the header's comparison tests is chosen, else the
// first in merge order.
func induction(b *model.Body, s *ssa, p *predBuilder, h int, back []int, t *model.LoopTable, row int) {
	if len(back) != 1 {
		return
	}
	chosen := false
	for m, blk := range s.merges.Block {
		if int(blk) != h || s.merges.Flags[m]&model.MergeLoopCarried == 0 {
			continue
		}
		mv := s.nops + uint32(m)
		init, step, entries := model.NoIndex, model.NoIndex, 0
		sp := s.merges.In[m]
		for k := sp.Off; k < sp.Off+sp.N; k++ {
			if int(s.in.From[k]) == back[0] {
				step = s.in.Value[k]
				continue
			}
			init, entries = s.in.Value[k], entries+1
		}
		if entries != 1 {
			continue // several entering values: no single initial value
		}
		if init == model.NoIndex || step == model.NoIndex || step >= s.nops || b.Ops.Kind[step] != model.OpOperator {
			continue
		}
		k := model.OperatorKind(b.Ops.Sub[step])
		x, y := uint32(b.Ops.A[step]), uint32(b.Ops.B[step])
		if (k != model.OperatorAdd && k != model.OperatorSub) || y >= s.nops || b.Ops.Kind[y] != model.OpLiteral {
			continue
		}
		if d, ok := p.reachingDef(x); !ok || d != mv {
			continue
		}
		tested := false
		if r := p.t.Root[h]; r != model.NoIndex && p.t.Kind[r] == model.PredCompare {
			d, ok := p.reachingDef(p.t.Subject[r])
			tested = ok && d == mv
		}
		if chosen && !tested {
			continue
		}
		t.Merge[row], t.Init[row], t.Step[row], t.Delta[row] = mv, init, model.OpIx(step), model.LitIx(b.Ops.A[y])
		t.Dir[row], t.Test[row] = model.InductionUp, model.NoBlock
		if k == model.OperatorSub {
			t.Dir[row] = model.InductionDown
		}
		if tested {
			t.Test[row] = model.BlockIx(h)
			return
		}
		chosen = true
	}
}

// sccs numbers the strongly connected components of the reachable blocks (Tarjan's algorithm, iterative);
// unreachable blocks get -1.
func sccs(g *graph, w *work) []int { return components(g.flow, g.rpo, w) }

// components numbers the strongly connected components of the blocks reachable from roots over succ (Tarjan's
// algorithm, iterative): a component is numbered after every component it reaches, so a block reaches only blocks
// of its own component or of a lower number. Blocks no root reaches get -1.
func components(succ [][]int, roots []int, w Charge) []int {
	n := len(succ)
	index, low, comp := make([]int, n), make([]int, n), make([]int, n)
	for i := range index {
		index[i], comp[i] = -1, -1
	}
	onStack := make([]bool, n)
	var stack []int
	next, ncomp := 0, 0
	type frame struct{ v, i int }
	for _, root := range roots {
		if index[root] >= 0 {
			continue
		}
		call := []frame{{root, 0}}
		index[root], low[root] = next, next
		next++
		stack, onStack[root] = append(stack, root), true
		for len(call) > 0 {
			f := &call[len(call)-1]
			if f.i < len(succ[f.v]) {
				u := succ[f.v][f.i]
				f.i++
				w.Add(1)
				switch {
				case index[u] < 0:
					index[u], low[u] = next, next
					next++
					stack, onStack[u] = append(stack, u), true
					call = append(call, frame{u, 0})
				case onStack[u]:
					low[f.v] = min(low[f.v], index[u])
				}
				continue
			}
			v := f.v
			call = call[:len(call)-1]
			if len(call) > 0 {
				p := call[len(call)-1].v
				low[p] = min(low[p], low[v])
			}
			if low[v] == index[v] {
				for {
					x := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					onStack[x], comp[x] = false, ncomp
					if x == v {
						break
					}
				}
				ncomp++
			}
		}
	}
	return comp
}

// LoopsOf are the natural loops each block is in (model.LoopMembers): for each loop header (heads, as
// model.LoopTable.Head lists them), the header and the reachable blocks that reach a back edge into it (an edge from
// a block the header dominates, dom being the body's dominator tree) without passing through the header.
func LoopsOf(f Flow, dom *model.BlockTree, heads []model.BlockIx, w Charge) model.LoopMembers {
	of := make([][]model.BlockIx, len(f.Succ))
	for _, hb := range heads {
		h := int(hb)
		var stack []int
		for _, q := range f.Pred[h] {
			if dominates(dom, h, q) {
				stack = append(stack, q)
			}
		}
		seen := map[int]bool{h: true}
		of[h] = append(of[h], hb)
		for len(stack) > 0 {
			x := stack[len(stack)-1]
			stack = stack[:len(stack)-1]
			if seen[x] {
				continue
			}
			seen[x] = true
			of[x] = append(of[x], hb)
			for _, q := range f.Pred[x] {
				w.Add(1)
				if f.RPONum[q] >= 0 && !seen[q] {
					stack = append(stack, q)
				}
			}
		}
	}
	var m model.LoopMembers
	for b, hs := range of {
		slices.Sort(hs)
		for _, h := range slices.Compact(hs) {
			m.Block, m.Head = append(m.Block, model.BlockIx(b)), append(m.Head, h)
		}
	}
	return m
}
