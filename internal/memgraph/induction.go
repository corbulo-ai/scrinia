package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The loop-induction families, each a row of one body's stored loop facts (model.LoopTable, derive/loops.go):
//   - FamInduction: a loop header → its induction variable's merge (LoopTable.Merge: the loop-carried merge stepped
//     by a constant add or subtract on the back edge, Dir its direction).
//   - FamInductionStep: a loop header → the op that steps its induction variable on the back edge (LoopTable.Step:
//     the merge plus or minus the constant Delta).
//   - FamInductionBound: a loop header → the value its own test compares the induction variable with (LoopTable.Test
//     is the header: the header's predicate is a comparison of the merge, PredTable.Other the bound); none when the
//     header's test does not compare the merge or compares it with a constant.
//   - FamInductionStart: a loop header → the value its induction variable holds entering the loop (LoopTable.Init:
//     the merge's one input that is not the back edge's). It is the value stored, never the statement storing it: a
//     literal for i := 0, a use of n for i = n.
//   - FamInductionTest: a loop header → the predicate that compares its induction variable (LoopTable.Test is the
//     header: the header's root predicate row); none when no test compares it. Only in a body whose derive facts
//     are complete, where the predicate rows are nodes (preds.go predTreeRows).
const (
	FamInduction graphaccess.Family = 140 + iota
	FamInductionStep
	FamInductionBound
)

// The range 140–149 is full (graph.go famCount): the two families joined after it start the next one.
const (
	FamInductionStart graphaccess.Family = 150 + iota
	FamInductionTest
)

func init() {
	Families = append(Families, FamInduction, FamInductionStep, FamInductionBound)
	familyNames[FamInduction] = "induction"
	familyNames[FamInductionStep] = "induction-step"
	familyNames[FamInductionBound] = "induction-bound"
	familyDecls[FamInduction] = famDecl{Fanout: Bounded(1), Pairs: []pair{{KindBlock, KindValue}}}
	familyDecls[FamInductionStep] = famDecl{Fanout: Bounded(1), Pairs: []pair{{KindBlock, KindValue}}}
	familyDecls[FamInductionBound] = famDecl{Fanout: Bounded(1), Pairs: []pair{{KindBlock, KindValue}}}
	Families = append(Families, FamInductionStart, FamInductionTest)
	familyNames[FamInductionStart] = "induction-start"
	familyNames[FamInductionTest] = "induction-test"
	familyDecls[FamInductionStart] = famDecl{Fanout: Bounded(1), Pairs: []pair{{KindBlock, KindValue}}}
	familyDecls[FamInductionTest] = famDecl{Fanout: Bounded(1), Pairs: []pair{{KindBlock, KindPred}}}
}

// inductionRows appends callable f's FamInduction, FamInductionStep, FamInductionBound, FamInductionStart and
// FamInductionTest rows.
func inductionRows(out []row, f *fnInfo) []row {
	lt, pt := &f.d.Loops, &f.d.Preds
	nb := uint32(len(f.b.Blocks.Exit))
	preds := f.d.Head.Status == model.DeriveComplete
	for r, h := range lt.Head {
		if uint32(h) >= nb || lt.Merge[r] == model.NoIndex {
			continue
		}
		out = append(out, row{from: f.block(h), to: f.value(lt.Merge[r]), fam: FamInduction})
		if lt.Init[r] != model.NoIndex {
			out = append(out, row{from: f.block(h), to: f.value(lt.Init[r]), fam: FamInductionStart})
		}
		if lt.Step[r] != model.NoOp {
			out = append(out, row{from: f.block(h), to: f.value(uint32(lt.Step[r])), fam: FamInductionStep})
		}
		if lt.Test[r] != h || int(h) >= len(pt.Root) {
			continue
		}
		p := pt.Root[h]
		if p == model.NoIndex || pt.Kind[p] != model.PredCompare {
			continue
		}
		if preds {
			out = append(out, row{from: f.block(h), to: f.predNode(p), fam: FamInductionTest})
		}
		if pt.Other[p] != model.NoIndex {
			out = append(out, row{from: f.block(h), to: f.value(pt.Other[p]), fam: FamInductionBound})
		}
	}
	return out
}
