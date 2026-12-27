package memgraph

import "github.com/corbulo-ai/scrinia/internal/model"

// A block with no dom row, or no postdom row, has none for one of several reasons the row's absence does not tell
// apart: the stored tree says it has none (its root; a child of the virtual exit), the block is outside the tree
// (BlockTree.Pre is NoIndex), the block is the reader's exit join, which no table names, or the callable's derived
// facts are absent. noDominator and noPostDominator state which, read from the stored trees' Parent and Pre columns;
// a block that has the row carries neither.

// The values of noDominator and noPostDominator.
const (
	noTreeEntry       = "Entry"       // noDominator: the dominator tree's root, the body's entry block
	noTreeEnds        = "Ends"        // noPostDominator: a child of the virtual exit (derive postIdoms): no block of the body is on every path from it
	noTreeNeverLeaves = "NeverLeaves" // noPostDominator: reached, and outside the post-dominator tree: no path from it leaves the body
	noTreeUnreachable = "Unreachable" // outside the dominator tree: no path from the entry reaches it
	noTreeExitJoin    = "ExitJoin"    // the exit join, which the stored trees do not name
	noTreeNotStored   = "NotStored"   // the callable's derived or across facts are absent, or a stored tree has no row of the block
)

// noTreeParent is why block node n has no row of a stored tree, where the reason is the same for both trees: the
// callable's facts are absent, n is the exit join, or no path from the entry reaches n. Otherwise f and blk are n's
// callable and block index, and ok.
func (gr *Graph) noTreeParent(n uint32) (why string, f *fnInfo, blk uint32, ok bool) {
	if gr.Kinds[n] != KindBlock {
		return "", nil, 0, false
	}
	c := gr.Owner[n]
	if c == model.NoIndex || int(c) >= len(gr.fns) || gr.fns[c] == nil {
		return "", nil, 0, false
	}
	f = gr.fns[c]
	if f.absent || f.d == nil {
		return noTreeNotStored, nil, 0, false
	}
	blk = n - f.off[1]
	switch {
	case blk >= uint32(len(f.b.Blocks.Exit)):
		return noTreeExitJoin, nil, 0, false
	case blk >= uint32(len(f.d.Dom.Pre)) || blk >= uint32(len(f.d.PostDom.Pre)):
		return noTreeNotStored, nil, 0, false
	case f.d.Dom.Pre[blk] == model.NoIndex:
		return noTreeUnreachable, nil, 0, false
	}
	return "", f, blk, true
}

func init() {
	registerAttrs(
		&heldAttr{Name: "noDominator", Carriers: kinds(KindBlock), Key: func(gr *Graph, n uint32) (string, bool) {
			why, f, blk, ok := gr.noTreeParent(n)
			if !ok {
				return why, why != ""
			}
			return noTreeEntry, f.d.Dom.Parent[blk] == model.NoBlock
		}},
		&heldAttr{Name: "noPostDominator", Carriers: kinds(KindBlock), Key: func(gr *Graph, n uint32) (string, bool) {
			why, f, blk, ok := gr.noTreeParent(n)
			switch {
			case !ok:
				return why, why != ""
			case f.d.PostDom.Pre[blk] == model.NoIndex:
				return noTreeNeverLeaves, true
			}
			return noTreeEnds, f.d.PostDom.Parent[blk] == model.NoBlock
		}},
	)
}
