package derive

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Catcher is the block a raise in a protected region's range goes to first (the region's Handler, else its
// Finally), the region's head, and the blocks in the range (protected by the region or by one nested in it), in
// ascending order. Placement gives a catcher, per variable the range defines, its entry merge (PlaceMerges).
type Catcher struct {
	Block, Head int
	Range       []int
}

// catchersOf is, per block of n, the catchers (indices into cs, ascending) whose range holds it: a reader asking
// which ranges hold a block reads its own list, never every catcher's range. Each range entry charges w.
func catchersOf(cs []Catcher, n int, w Charge) [][]int {
	out := make([][]int, n)
	for c := range cs {
		for _, v := range cs[c].Range {
			w.Add(1)
			out[v] = append(out[v], c)
		}
	}
	return out
}

// catcherDef is a reachable catcher with what its entry merges take: the variables its range defines (in variable
// order) and, per variable, the definitions in the range in block and op order.
type catcherDef struct {
	block, head int
	vars        []int
	defs        map[int][]rangeDef
}

// rangeDef is one definition in a range: its block and value.
type rangeDef struct {
	block int
	value uint32
}

func catcherDefs(f Flow, defs [][]Access, w Charge) []catcherDef {
	var out []catcherDef
	for _, c := range f.Catchers {
		if f.RPONum[c.Block] < 0 {
			continue
		}
		cd := catcherDef{block: c.Block, head: c.Head, defs: map[int][]rangeDef{}}
		for _, v := range c.Range {
			for _, a := range defs[v] {
				w.Add(1)
				if _, ok := cd.defs[a.Var]; !ok {
					cd.vars = append(cd.vars, a.Var)
				}
				cd.defs[a.Var] = append(cd.defs[a.Var], rangeDef{block: v, value: a.Value})
			}
		}
		sort.Ints(cd.vars)
		out = append(out, cd)
	}
	return out
}

// InBlock is the block input k of merge m comes from: its block's predecessor (Flow.Pred order), or for a merge at
// a catcher the block of the definition (or the head, for the value reaching it). The last input of a merge at the
// entry block comes from the call, no block: model.NoBlock.
func (p *Placement) InBlock(f Flow, m, k int) int {
	if p.From[m] != nil {
		return p.From[m][k]
	}
	if preds := f.Pred[p.Block[m]]; k < len(preds) {
		return preds[k]
	}
	return int(model.NoBlock)
}
