package memgraph

import (
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamTry is a body's protected regions and recoveries as block → block rows, re-shaped at load from the stored
// region table and derived rows (spec 8 "join"; no fact is computed), numbered in control.go's range 40–49. A
// protected region (model.Regions RegionTry) has exactly one catcher block, its Handler or its Finally, so the catcher
// stands for the region:
//   - a protected block (Blocks.Try names the region) → the catcher of its innermost region, Aux tryHandler or
//     tryFinally;
//   - a catcher → the catcher of its region's Parent, Aux tryParent;
//   - a catcher → its region's head, Aux tryHead;
//   - where the body's derived facts are present, a panic exit with an EdgeCRecover row → the block control resumes
//     in when the deferred call recovers (the row's Aux), Aux tryResumes.
//
// Slot is 1 on a region's rows when the language adds the region (RegionImplicit: an async body's), 0 otherwise.
const FamTry graphaccess.Family = 49

// The try rows' kinds (FamTry's Aux).
const (
	tryHandler uint32 = iota + 1
	tryFinally
	tryParent
	tryHead
	tryResumes
)

func tryAuxes() map[string]uint32 {
	return map[string]uint32{"handler": tryHandler, "finally": tryFinally, "parent": tryParent, "head": tryHead, "resumes": tryResumes}
}

// tryForm names a try row's Aux in an answer (Form).
func tryForm(_ model.EdgeKind, aux uint32) string {
	for n, v := range tryAuxes() {
		if v == aux {
			return n
		}
	}
	return ""
}

// controlForm names a control row's Aux in an answer (Form), by the row's kind: a cleanup's position (last registered
// first), a cut's never-return kind, a control dependence's deciding side; "" where Aux says nothing an answer reads.
func controlForm(k model.EdgeKind, aux uint32) string {
	if k == model.EdgeCCleanup {
		return strconv.FormatUint(uint64(aux), 10)
	}
	if k == model.EdgeCExit {
		return model.NoReturnKind(aux).String()
	}
	if k == model.EdgeCControlDep {
		return model.EdgeKind(aux).String()
	}
	return ""
}

func init() {
	// blockIx: a block's index in its body (0 the entry block); the normal exit join, which no table names, has none
	registerAttrs(&heldAttr{Name: "blockIx", Carriers: kinds(KindBlock), Keys: func(gr *Graph, n uint32, visit func(string)) {
		c := gr.Owner[n]
		if c == model.NoIndex || int(c) >= len(gr.fns) || gr.fns[c] == nil {
			return
		}
		f := gr.fns[c]
		if i := n - f.off[1]; n >= f.off[1] && i < uint32(len(f.b.Blocks.Exit)) {
			visit(strconv.FormatUint(uint64(i), 10))
		}
	}})
	Families = append(Families, FamTry)
	familyNames[FamTry] = "try"
	familyDecls[FamTry] = famDecl{Fanout: PerNode, Pairs: []pair{{KindBlock, KindBlock}}, AuxValues: tryAuxes(), Slot: true,
		SlotMeans: "1 on a region's rows when the language adds the region (RegionImplicit), 0 otherwise", SlotInAnswer: true,
		AuxInAnswer: tryForm}
}

// tryRows appends body b's (facts f) region rows of FamTry; a region or block row naming no block or region of the
// body fails the load.
func tryRows(out []row, f *fnInfo) ([]row, error) {
	b := f.b
	nb := uint32(len(b.Blocks.Exit))
	rg := &b.Regions
	nr := uint32(len(rg.Kind))
	catcher := func(r model.RegionIx) (uint32, uint32, error) {
		if uint32(r) >= nr || rg.Kind[r] != model.RegionTry {
			return 0, 0, fmt.Errorf("names region %d, no protected region of the body", r)
		}
		blk, aux := rg.Handler[r], tryHandler
		if blk == model.NoBlock {
			blk, aux = rg.Finally[r], tryFinally
		}
		if uint32(blk) >= nb {
			return 0, 0, fmt.Errorf("region %d's catcher %d is no block of the body", r, blk)
		}
		return uint32(blk), aux, nil
	}
	implicit := func(r model.RegionIx) uint32 {
		if rg.Flags[r]&model.RegionImplicit != 0 {
			return 1
		}
		return 0
	}
	for blk, r := range b.Blocks.Try {
		if r == model.NoRegion {
			continue
		}
		c, aux, err := catcher(r)
		if err != nil {
			return nil, fmt.Errorf("block %d %w", blk, err)
		}
		out = append(out, row{from: f.block(model.BlockIx(blk)), to: f.block(model.BlockIx(c)), fam: FamTry, aux: aux, slot: implicit(r)})
	}
	for r, k := range rg.Kind {
		if k != model.RegionTry {
			continue
		}
		c, _, err := catcher(model.RegionIx(r))
		if err != nil {
			return nil, err
		}
		if uint32(rg.Head[r]) >= nb {
			return nil, fmt.Errorf("region %d's head %d is no block of the body", r, rg.Head[r])
		}
		out = append(out, row{from: f.block(model.BlockIx(c)), to: f.block(rg.Head[r]), fam: FamTry, aux: tryHead, slot: implicit(model.RegionIx(r))})
		if p := rg.Parent[r]; p != model.NoRegion {
			pc, _, err := catcher(p)
			if err != nil {
				return nil, fmt.Errorf("region %d's parent %w", r, err)
			}
			out = append(out, row{from: f.block(model.BlockIx(c)), to: f.block(model.BlockIx(pc)), fam: FamTry, aux: tryParent, slot: implicit(model.RegionIx(r))})
		}
	}
	return out, nil
}

// resumeRows appends a FamTry row from each panic exit with an EdgeCRecover row to the block control resumes in;
// derived rows naming no block fail the load.
func resumeRows(out []row, f *fnInfo) ([]row, error) {
	nb := uint32(len(f.b.Blocks.Exit))
	e := &f.d.Edges
	seen := map[[2]uint32]bool{}
	for i, k := range e.Kind {
		if k != model.EdgeCRecover || e.From[i] == model.NoIndex {
			continue // the implicit panic source (the callable itself) is no block
		}
		if e.From[i] >= nb || e.Aux[i] >= nb {
			return nil, fmt.Errorf("recover row %d (block %d, resuming in %d) names no block of the body", i, e.From[i], e.Aux[i])
		}
		if key := [2]uint32{e.From[i], e.Aux[i]}; !seen[key] {
			seen[key] = true
			out = append(out, row{from: f.block(model.BlockIx(e.From[i])), to: f.block(model.BlockIx(e.Aux[i])), fam: FamTry, aux: tryResumes})
		}
	}
	return out, nil
}
