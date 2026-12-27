package derive

import "github.com/corbulo-ai/scrinia/internal/model"

// exitGuards is what every normal exit of body b runs past (model.ExitGuards, spec 8 §11): the guard rows common to
// the guard chains of its reachable ExitReturn blocks, and the call ops whose block dominates each of them (dom's
// preorder intervals). Linear in the body's blocks and ops, plus the exits' chains.
func exitGuards(b *model.Body, dom *model.BlockTree, gt *model.GuardTable, opBlock []int, w *work) model.ExitGuards {
	var exits []int
	for blk, e := range b.Blocks.Exit {
		w.Add(1)
		if e == model.ExitReturn && blk < len(dom.Pre) && dom.Pre[blk] != model.NoIndex {
			exits = append(exits, blk)
		}
	}
	var out model.ExitGuards
	if len(exits) == 0 {
		return out
	}
	// a guard row's count of the exits whose chain holds it
	on := make([]int, len(gt.Branch))
	for _, e := range exits {
		if e >= len(gt.First) {
			continue
		}
		for r := gt.First[e]; r != model.NoIndex; r = gt.Up[r] {
			w.Add(1)
			on[r]++
		}
	}
	for r, n := range on {
		if n == len(exits) {
			out.Guard = append(out.Guard, uint32(r))
		}
	}
	dominates := func(d int) bool {
		if d >= len(dom.Pre) || dom.Pre[d] == model.NoIndex {
			return false
		}
		for _, e := range exits {
			w.Add(1)
			if dom.Pre[d] > dom.Pre[e] || dom.Post[e] > dom.Post[d] {
				return false
			}
		}
		return true
	}
	held := map[int]bool{} // per block: whether it dominates every exit
	for i, k := range b.Ops.Kind {
		w.Add(1)
		if k != model.OpCall && k != model.OpOpaqueCall || i >= len(opBlock) {
			continue
		}
		blk := opBlock[i]
		if sp := b.Blocks.Ops[blk]; uint32(i) < sp.Off || uint32(i) >= sp.Off+sp.N {
			continue // an op in no block
		}
		d, ok := held[blk]
		if !ok {
			d = dominates(blk)
			held[blk] = d
		}
		if d {
			out.Call = append(out.Call, model.OpIx(i))
		}
	}
	return out
}
