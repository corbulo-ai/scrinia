package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamChecks is a Branch block → each field read its condition checks: per row of the block's predicate tree (its root
// and the rows below it) whose subject is a field read, that read (PredTable.Read, stored by derive). The read's link
// row names the field, so "the branch checks field K" is the read's field-read row from K.
const FamChecks graphaccess.Family = 143

func init() {
	Families = append(Families, FamChecks)
	familyNames[FamChecks] = "checks"
	familyDecls[FamChecks] = famDecl{Fanout: PerNode, Pairs: []pair{{KindBlock, KindValue}}}
}

// checksRows appends callable f's FamChecks rows.
func checksRows(out []row, f *fnInfo) []row {
	pt := &f.d.Preds
	if len(pt.Read) != len(pt.Kind) {
		return out // a generation written before the field reads were stored
	}
	nb := len(f.b.Blocks.Exit)
	for blk, root := range pt.Root {
		if root == model.NoIndex || blk >= nb || f.b.Blocks.Exit[blk] != model.ExitBranch {
			continue
		}
		todo := []uint32{root}
		for len(todo) > 0 {
			r := todo[len(todo)-1]
			todo = todo[:len(todo)-1]
			if v := pt.Read[r]; v != model.NoIndex && v < f.n[0] {
				out = append(out, row{from: f.block(model.BlockIx(blk)), to: f.value(v), fam: FamChecks})
			}
			sp := pt.Children[r]
			todo = append(todo, pt.Child[sp.Off:sp.Off+sp.N]...)
		}
	}
	return out
}
