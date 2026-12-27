package memgraph

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// calleeMayPanic is the mayPanic value of a library call whose callee's rule states it may panic
// (AcrossFacts.CalleePanics): what the callee raises, not the language at the op, so no bit of model.MayPanic (the
// op's own) but the one above them.
const (
	calleeMayPanic     uint32 = 1 << 16
	calleeMayPanicName        = "CalleeMayPanic"
)

// fnHeldRows appends callable f's held rows: dominators, post-dominators, loop membership (N4), effect operands
// (N3) and the predicate tree (preds.go).
func (gr *Graph) fnHeldRows(out []row, f *fnInfo, clock *famClock) []row {
	nb := uint32(len(f.b.Blocks.Exit))
	clock.mark(FamDom)
	for _, t := range []struct {
		fam  graphaccess.Family
		tree *model.BlockTree
	}{{FamDom, &f.d.Dom}, {FamPostDom, &f.d.PostDom}} {
		for blk, p := range t.tree.Parent {
			if p != model.NoBlock && uint32(p) < nb {
				out = append(out, row{from: f.block(model.BlockIx(blk)), to: f.block(p), fam: t.fam})
			}
		}
	}
	clock.mark(FamEffectOperand)
	out = effectRows(out, f)
	clock.mark(FamLoop)
	il := &f.d.InLoops
	for r, blk := range il.Block {
		if h := il.Head[r]; uint32(blk) < nb && uint32(h) < nb {
			out = append(out, row{from: f.block(blk), to: f.block(h), fam: FamLoop})
		}
	}
	clock.mark(FamInduction)
	out = inductionRows(out, f)
	clock.mark(FamLenOf) // and FamAsLongAs
	out = lenOfRows(out, f)
	clock.mark(FamAccessPath)
	out = accessPathRows(out, f)
	return predTreeRows(out, f, clock)
}

// The N4 held attributes: a branch's typed predicate, a return's value origins, a loop header's
// induction direction, a region's kind and flags (switch/select/loop regions, the 4.3 decision), an op's implicit
// panics and a call's never-return kind.
func init() {
	registerAttrs(
		&heldAttr{Name: "pred", Carriers: kinds(KindBlock, KindPred), Vocab: enumVocab(model.PredKindValues()),
			Valid: func(v uint32) bool { return model.PredKind(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				gr.predRows(n, func(pt *model.PredTable, r uint32) { visit(uint32(pt.Kind[r])) })
			}},
		&heldAttr{Name: "predSubject", Carriers: kinds(KindBlock, KindPred), Vocab: enumVocab(model.SubjectOriginValues()),
			Valid: func(v uint32) bool { return model.SubjectOrigin(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				gr.predRows(n, func(pt *model.PredTable, r uint32) {
					if pt.Subject[r] != model.NoIndex {
						visit(uint32(pt.Origin[r]))
					}
				})
			}},
		&heldAttr{Name: "predCovers", Carriers: kinds(KindBlock, KindPred), Vocab: enumVocab(model.AbsentCoverValues()),
			Valid: func(v uint32) bool { return model.AbsentCover(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				gr.predRows(n, func(pt *model.PredTable, r uint32) {
					if r < uint32(len(pt.Covers)) && pt.Covers[r] != model.CoverInvalid {
						visit(uint32(pt.Covers[r]))
					}
				})
			}},
		&heldAttr{Name: "returnOrigin", Carriers: kinds(KindBlock), Vocab: enumVocab(model.ReturnOriginValues()),
			Valid: func(v uint32) bool { return model.ReturnOrigin(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				f, blk, ok := gr.blockOf(n)
				if !ok {
					return
				}
				gr.blockRows(f, blk, tabReturn, func(r uint32) { visit(uint32(f.d.Returns.Origin[r])) })
			}},
		&heldAttr{Name: "induction", Carriers: kinds(KindBlock), Vocab: enumVocab(model.InductionDirValues(), model.InductionInvalid),
			Valid: func(v uint32) bool { return v == uint32(model.InductionInvalid) || model.InductionDir(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				f, blk, ok := gr.blockOf(n)
				if !ok {
					return
				}
				gr.blockRows(f, blk, tabLoop, func(r uint32) { visit(uint32(f.d.Loops.Dir[r])) })
			}},
		// mergeLocal is the local whose versions a derived merge joins (MergeTable.Local), by name. It is apart from
		// local, which an op carries for the local its operand names: a merge naming one under local would be seen by
		// every detector and stored question that reads local, none of which asks about a merge.
		&heldAttr{Name: "mergeLocal", Carriers: kinds(KindValue), Key: func(gr *Graph, n uint32) (string, bool) {
			f, i, isOp := gr.opOf(n)
			if f == nil || isOp {
				return "", false
			}
			m := i - uint32(len(f.b.Ops.Kind))
			if m >= uint32(len(f.d.Merges.Local)) {
				return "", false
			}
			l := uint32(f.d.Merges.Local[m])
			if l >= uint32(len(f.b.Locals.Name)) || f.b.Locals.Name[l] == model.NoStr {
				return "", false
			}
			return f.b.Strings.At(f.b.Locals.Name[l]), true
		}},
		&heldAttr{Name: "region", Carriers: kinds(KindBlock), Vocab: enumVocab(model.RegionKindValues()),
			Valid: func(v uint32) bool { return model.RegionKind(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				gr.regionRows(n, func(rg *model.Regions, r int) { visit(uint32(rg.Kind[r])) })
			}},
		&heldAttr{Name: "regionFlags", Carriers: kinds(KindBlock), Bits: true,
			Vocab: bitVocab(func(v model.RegionFlags) bool { return v.Valid() }),
			Valid: func(v uint32) bool { return uint32(model.RegionFlags(v)) == v && model.RegionFlags(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				gr.regionRows(n, func(rg *model.Regions, r int) { visit(uint32(rg.Flags[r])) })
			}},
		&heldAttr{Name: "mayPanic", Carriers: kinds(KindValue), Bits: true,
			Vocab: func() map[string]uint32 {
				m := bitVocab(func(v model.MayPanic) bool { return v.Valid() })()
				m[calleeMayPanicName] = calleeMayPanic
				return m
			},
			Valid: func(v uint32) bool {
				return v == calleeMayPanic || uint32(model.MayPanic(v)) == v && model.MayPanic(v).Valid()
			},
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				f, i, ok := gr.opOf(n)
				if !ok {
					return
				}
				// the op's own panics, less SendOnClosed on a send the closer run found no close of the channel of
				// (closer_held.go)
				if i < uint32(len(f.b.Ops.Panics)) && f.b.Ops.Panics[i] != 0 {
					p := f.b.Ops.Panics[i]
					if p&model.PanicSendOnClosed != 0 && gr.neverClosed(n) {
						p &^= model.PanicSendOnClosed
					}
					if p != 0 {
						visit(uint32(p))
					}
				}
				// a library call whose callee's rule states it may panic (AcrossFacts.CalleePanics)
				if f.x != nil {
					if _, found := slices.BinarySearch(f.x.CalleePanics.Call, model.OpIx(i)); found {
						visit(calleeMayPanic)
					}
				}
			}},
		&heldAttr{Name: "noReturn", Carriers: kinds(KindValue), Vocab: enumVocab(model.NoReturnKindValues(), model.LeaveInvalid),
			Valid: func(v uint32) bool { return v == uint32(model.LeaveInvalid) || model.NoReturnKind(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				f, i, ok := gr.opOf(n)
				if !ok {
					return
				}
				gr.cutRows(f, i, func(r uint32) { visit(uint32(f.d.Cuts.Kind[r])) })
			}},
		// noReturnOpen: why it is not known whether a call returns. The reason of its cut row of an unknown status
		// (CutTable.Reason on an Invalid row); on a call of a callable whose derived or across facts are absent, where
		// no cut row is held, why they are (absentReason).
		&heldAttr{Name: "noReturnOpen", Carriers: kinds(KindValue), Vocab: enumVocab(model.ReasonValues()),
			Valid: func(v uint32) bool { return model.Reason(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if gr.Kinds[n] == KindValue && gr.Flags[n]&FlagAbsent != 0 {
					f := gr.fns[gr.Owner[n]]
					if i := n - f.off[0]; i < uint32(len(f.b.Ops.Kind)) && f.b.Ops.Kind[i] == model.OpCall {
						visit(uint32(absentOr(gr.absentReason(n))))
					}
					return
				}
				f, i, ok := gr.opOf(n)
				if !ok {
					return
				}
				gr.cutRows(f, i, func(r uint32) {
					if f.d.Cuts.Kind[r] == model.LeaveInvalid {
						visit(uint32(f.d.Cuts.Reason[r]))
					}
				})
			}},
	)
}

// fnAt is the mapped facts of node n's owner callable when it has derived facts.
func (gr *Graph) fnAt(n uint32) (*fnInfo, bool) {
	c := gr.Owner[n]
	if c == model.NoIndex || int(c) >= len(gr.fns) {
		return nil, false
	}
	f := gr.fns[c]
	return f, f != nil && !f.absent && f.d != nil
}

// blockOf is block node n's callable and block index (not the normal exit join, which no table names).
func (gr *Graph) blockOf(n uint32) (*fnInfo, model.BlockIx, bool) {
	if gr.Kinds[n] != KindBlock {
		return nil, 0, false
	}
	f, ok := gr.fnAt(n)
	if !ok {
		return nil, 0, false
	}
	i := n - f.off[1]
	if i >= uint32(len(f.b.Blocks.Exit)) {
		return nil, 0, false
	}
	return f, model.BlockIx(i), true
}

// opOf is value node n's callable and op index (not a merge).
func (gr *Graph) opOf(n uint32) (*fnInfo, uint32, bool) {
	if gr.Kinds[n] != KindValue {
		return nil, 0, false
	}
	f, ok := gr.fnAt(n)
	if !ok {
		return nil, 0, false
	}
	i := n - f.off[0]
	return f, i, i < uint32(len(f.b.Ops.Kind))
}

// iteratesFunction reports whether value node n is the iteration op of a range over a function (a call of the ranged
// value: spec 5 row 25).
func (gr *Graph) iteratesFunction(n uint32) bool {
	f, i, ok := gr.opOf(n)
	return ok && f.b.Ops.IteratesFunction(int(i))
}

// predRows visits every row of branch block n's typed predicate: its root and, through Not/And/Or, every child, each
// once (attr_rows.go holds them in that order); of a predicate node, its own row.
func (gr *Graph) predRows(n uint32, visit func(pt *model.PredTable, r uint32)) {
	if f, r, ok := gr.predRow(n); ok {
		visit(&f.d.Preds, r)
		return
	}
	f, blk, ok := gr.blockOf(n)
	if !ok {
		return
	}
	gr.blockRows(f, blk, tabPred, func(r uint32) { visit(&f.d.Preds, r) })
}

// regionRows visits the regions block n heads.
func (gr *Graph) regionRows(n uint32, visit func(rg *model.Regions, r int)) {
	f, blk, ok := gr.blockOf(n)
	if !ok {
		return
	}
	gr.blockRows(f, blk, tabRegion, func(r uint32) { visit(&f.b.Regions, int(r)) })
}
