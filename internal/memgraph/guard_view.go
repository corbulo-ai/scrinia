package memgraph

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamGuardOf is a view over the stored guard table (model.GuardTable): the table holds, per block, its nearest
// guard row and, per row, the next one up, which is linear in the body's blocks; the family's edges are that chain
// followed, a block → every branch block deciding it. A block under k conditions has k edges, so the edges of a
// chain of n tests (a switch of n cases, n early returns in a row) number n²/2: they are made for the node a
// question steps and never held.

// FamNearestGuard is a view over the same table: a block → the branch block of its nearest guard alone, so a body has
// at most one such edge per block. The deciding block's own nearest guard is the next one up (derive guards.go: a row's Up is
// the first row of the block it leaves), so following the family from a block gives every guard FamGuardOf gives there.
// A question that needs the guards of many blocks of a body follows this one.
const FamNearestGuard graphaccess.Family = 155

func init() {
	Families = append(Families, FamNearestGuard)
	familyNames[FamNearestGuard] = "nearest-guard"
}

// guardTableCheck checks the guard table of body b before any question follows it: every row names a side of a
// decision of the body, a block's first row is a row, and a row's next one up is an earlier row (the table is
// written in dominator-tree preorder, so following Up ends).
func guardTableCheck(b *model.Body, gt *model.GuardTable) error {
	rows := uint32(len(gt.Branch))
	if len(gt.Succ) != len(gt.Branch) || len(gt.Up) != len(gt.Branch) {
		return fmt.Errorf("the guard table has %d deciding blocks, %d successors and %d next rows", len(gt.Branch), len(gt.Succ), len(gt.Up))
	}
	if len(gt.First) > len(b.Blocks.Exit) {
		return fmt.Errorf("the guard table has first rows of %d blocks, the body %d blocks", len(gt.First), len(b.Blocks.Exit))
	}
	for r := range gt.Branch {
		if k := succKind(b, gt.Branch[r], gt.Succ[r]); !in(sideKinds, k) {
			return fmt.Errorf("guard row %d names successor %d of block %d, of kind %s: no side of a decision", r, gt.Succ[r], gt.Branch[r], k)
		}
		if up := gt.Up[r]; up != model.NoIndex && up >= uint32(r) {
			return fmt.Errorf("guard row %d names row %d as the next one up, which is no earlier row", r, up)
		}
	}
	for blk, first := range gt.First {
		if first != model.NoIndex && first >= rows {
			return fmt.Errorf("block %d's first guard row %d is no row of the table's %d", blk, first, rows)
		}
	}
	return nil
}

// guardEdges calls visit with each edge of fam (FamGuardOf or FamNearestGuard) at block node n, through a table of the
// answer's own. Forward: the rows of n's chain, nearest first (to the deciding block, Aux the successor taken, Kind its
// side); of FamNearestGuard the first alone. Against (reverse): n decides; every block whose chain holds one of n's rows
// (of FamNearestGuard: starts with one), ascending (Aux and Kind that row's).
func (gr *Graph) guardEdges(fam graphaccess.Family, reverse bool, n uint32, visit func(a *Adj, k uint32)) {
	if gr.Kinds[n] != KindBlock {
		return
	}
	c := gr.Owner[n]
	if c == model.NoIndex || !gr.Fn(c) {
		return
	}
	f := gr.fns[c]
	if f.absent || f.d == nil || f.d.Head.Status != model.DeriveComplete {
		return // no derived row is stored: the callable's absent derive status says so
	}
	gt, blk := &f.d.Guards, gr.Local(n)
	v := Adj{rev: reverse}
	add := func(to model.BlockIx, r uint32) {
		v.To, v.Aux = append(v.To, f.block(to)), append(v.Aux, gt.Succ[r])
		v.Kind = append(v.Kind, succKind(f.b, gt.Branch[r], gt.Succ[r]))
	}
	if !reverse {
		if int(blk) >= len(gt.First) {
			return
		}
		for r := gt.First[blk]; r != model.NoIndex; r = gt.Up[r] {
			add(gt.Branch[r], r)
			if fam == FamNearestGuard {
				break
			}
		}
	} else {
		// under[r] is the row of n on row r's chain (r itself included); a row's next one up is an earlier row
		// (guardTableCheck), so one ascending pass settles every chain
		under, some := make([]uint32, len(gt.Branch)), false
		for r, g := range gt.Branch {
			switch up := gt.Up[r]; {
			case uint32(g) == blk:
				under[r], some = uint32(r), true
			case up != model.NoIndex && fam == FamGuardOf:
				under[r] = under[up]
			default:
				under[r] = model.NoIndex
			}
		}
		if !some {
			return
		}
		for b, first := range gt.First {
			if first != model.NoIndex && under[first] != model.NoIndex {
				add(model.BlockIx(b), under[first])
			}
		}
	}
	m := len(v.To)
	v.Fam = make([]graphaccess.Family, m)
	for i := range v.Fam {
		v.Fam[i] = fam
	}
	v.Compl, v.Reason, v.Flag, v.Slot = make([]model.Completeness, m), make([]model.Reason, m), make([]uint8, m), make([]uint32, m)
	for k := range v.To {
		visit(&v, uint32(k))
	}
}
