package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The predicate tree (Derived.Preds), held as nodes and edges so a question reads a condition's structure: one
// KindPred node per stored row, its form the held attribute pred, a comparison's operator predOp and constant lit.
//
//   - FamPred: a Branch block → its predicate's root row (slot 0); a short-circuit Merge value (&&, ||) → its
//     predicate's root row (slot 0), whether or not a branch tests it; a Not, And or Or row → each child row, slot its
//     position (an And's left operand 0, its right 1). Rows are shared where conditions share a prefix, so the
//     family is a DAG, never a copy per branch.
//
//   - FamPredOperand: a row → the value it tests (slot 0, its Subject) and the value it compares with (slot 1, its
//     Other). A comparison with a constant holds the constant as lit, no value: the row names none.
//
//   - FamPredImplied: a Branch block → each row whose value its condition implies on a side, the root included: the
//     true side implies an And's children true, the false side an Or's children false, a Not its child the other way.
//     Slot 2×branch side + row side (1 true, 0 false): 3 the row holds on the true side, 2 it fails there, 1 it holds
//     on the false side, 0 it fails there. A condition `a && len(p) == 1` leaves the length comparison true on its
//     true side (slot 3), though its root is the And (a chained short circuit, the length check its second clause).
//
// FamGuardSubject (derived.go) stays the flattened reading: a block → every value its rows test.
const (
	FamPred graphaccess.Family = 45 + iota
	FamPredOperand
	FamPredImplied
)

func init() {
	Families = append(Families, FamPred, FamPredOperand, FamPredImplied)
	familyNames[FamPred] = "pred"
	familyNames[FamPredOperand] = "pred-operand"
	familyNames[FamPredImplied] = "pred-implied"
	familyDecls[FamPred] = famDecl{Fanout: PerNode, Pairs: []pair{{KindBlock, KindPred}, {KindValue, KindPred}, {KindPred, KindPred}}, Slot: true,
		SlotMeans: "the child's position among a Not/And/Or row's operands; 0 from a block or a short-circuit value to its root", SlotInAnswer: true}
	familyDecls[FamPredOperand] = famDecl{Fanout: PerNode, Pairs: []pair{{KindPred, KindValue}}, Slot: true,
		SlotMeans: "0 the value the row tests, 1 the value it compares with", SlotInAnswer: true}
	familyDecls[FamPredImplied] = famDecl{Fanout: PerSite, Pairs: []pair{{KindBlock, KindPred}}, Slot: true,
		SlotMeans:    "2×the branch's side + the row's value there (1 true, 0 false): 3 holds on the true side, 2 fails there, 1 holds on the false side, 0 fails there",
		SlotInAnswer: true}
}

// impliedRows appends the FamPredImplied rows of branch block from, whose predicate root is root: per side of the
// branch, every row whose value that side implies (an And's children true, an Or's children false, a Not's child the
// other way), each once.
func impliedRows(out []row, f *fnInfo, from, root uint32) []row {
	pt := &f.d.Preds
	for branch := uint32(0); branch <= 1; branch++ {
		seen := map[[2]uint32]bool{}
		var walk func(r, val uint32)
		walk = func(r, val uint32) {
			if r >= uint32(len(pt.Kind)) || seen[[2]uint32{r, val}] {
				return
			}
			seen[[2]uint32{r, val}] = true
			out = append(out, row{from: from, to: f.predNode(r), fam: FamPredImplied, slot: 2*branch + val})
			sp := pt.Children[r]
			kids := pt.Child[sp.Off : sp.Off+sp.N]
			switch {
			case pt.Kind[r] == model.PredAnd && val == 1, pt.Kind[r] == model.PredOr && val == 0:
				for _, c := range kids {
					walk(c, val)
				}
			case pt.Kind[r] == model.PredNot:
				for _, c := range kids {
					walk(c, 1-val)
				}
			}
		}
		walk(root, branch)
	}
	return out
}

// predNode is callable f's node of predicate row r.
func (f *fnInfo) predNode(r uint32) uint32 { return f.off[10] + r }

// predTreeRows appends callable f's FamPred and FamPredOperand rows (a body whose derive facts are complete: its
// rows are its KindPred nodes, load_map.go).
func predTreeRows(out []row, f *fnInfo, clock *famClock) []row {
	pt := &f.d.Preds
	if f.d.Head.Status != model.DeriveComplete || len(pt.Kind) == 0 {
		return out
	}
	clock.mark(FamPred)
	nb := len(f.b.Blocks.Exit)
	for blk, root := range pt.Root {
		if root != model.NoIndex && blk < nb && root < uint32(len(pt.Kind)) {
			out = append(out, row{from: f.block(model.BlockIx(blk)), to: f.predNode(root), fam: FamPred})
		}
	}
	for r, v := range pt.Merge {
		if v != model.NoIndex && v < f.n[0] {
			out = append(out, row{from: f.value(v), to: f.predNode(uint32(r)), fam: FamPred})
		}
	}
	for r := range pt.Kind {
		sp := pt.Children[r]
		for k, c := range pt.Child[sp.Off : sp.Off+sp.N] {
			out = append(out, row{from: f.predNode(uint32(r)), to: f.predNode(c), fam: FamPred, slot: uint32(k)})
		}
	}
	clock.mark(FamPredImplied)
	for blk, root := range pt.Root {
		if root != model.NoIndex && blk < nb && root < uint32(len(pt.Kind)) && f.b.Blocks.Exit[blk] == model.ExitBranch {
			out = impliedRows(out, f, f.block(model.BlockIx(blk)), root)
		}
	}
	clock.mark(FamChecks)
	out = checksRows(out, f)
	clock.mark(FamPredOperand)
	for r := range pt.Kind {
		for slot, v := range []uint32{pt.Subject[r], pt.Other[r]} {
			if v != model.NoIndex && v < f.n[0] {
				out = append(out, row{from: f.predNode(uint32(r)), to: f.value(v), fam: FamPredOperand, slot: uint32(slot)})
			}
		}
	}
	return out
}

// predRow is predicate node n's callable and row.
func (gr *Graph) predRow(n uint32) (*fnInfo, uint32, bool) {
	if gr.Kinds[n] != KindPred {
		return nil, 0, false
	}
	f, ok := gr.fnAt(n)
	if !ok {
		return nil, 0, false
	}
	r := n - f.off[10]
	return f, r, r < f.n[10]
}

// The held attributes of a predicate row of its own (the block's pred, predSubject and predCovers read every row of
// its tree, a row node its own: held_n4.go predRows): predOp, a comparison's operator; lit, the constant it compares
// with (the literal's exact text, as a value's lit).
func init() {
	registerAttrs(
		&heldAttr{Name: "predOp", Carriers: kinds(KindPred), Vocab: enumVocab(model.OperatorKindValues()),
			Valid: func(v uint32) bool { return model.OperatorKind(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if f, r, ok := gr.predRow(n); ok && f.d.Preds.Op[r] != model.OperatorInvalid {
					visit(uint32(f.d.Preds.Op[r]))
				}
			}},
	)
}

// predLit is the text of the constant predicate node n compares with, if it is one and compares with one.
func (gr *Graph) predLit(n uint32) (string, bool) {
	f, r, ok := gr.predRow(n)
	if !ok {
		return "", false
	}
	l := f.d.Preds.Lit[r]
	if l == model.NoLit || int(l) >= len(f.b.Lits.Kind) {
		return "", false
	}
	return litText(&f.b.Lits, &f.b.Strings, l)
}
