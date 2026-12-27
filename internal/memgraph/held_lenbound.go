package memgraph

import (
	"math"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The least length a branch leaves on each side: a branch block whose exit's predicate
// compares a length with an integer constant holds lenTrue (the least length when the condition holds) and lenFalse
// (when it does not), as derive stores them (PredTable LenTrue, LenFalse). A predicate row holds its own: a
// comparison that is a clause of a short circuit (FamPredImplied names the rows a side implies). A side that bounds
// the length from above only, or a branch comparing no length with a constant, holds no value: a numeric predicate
// on it does not hold.
func init() {
	registerAttrs(
		&heldAttr{Name: "lenTrue", Carriers: kinds(KindBlock, KindPred), Num: func(gr *Graph, n uint32) (uint32, bool) {
			return gr.lenBound(n, true)
		}},
		&heldAttr{Name: "lenFalse", Carriers: kinds(KindBlock, KindPred), Num: func(gr *Graph, n uint32) (uint32, bool) {
			return gr.lenBound(n, false)
		}},
	)
}

// lenBound is branch block n's (its root row's) or predicate row n's least length on its true or false side.
func (gr *Graph) lenBound(n uint32, side bool) (uint32, bool) {
	f, r, ok := gr.predRow(n)
	if !ok {
		var blk model.BlockIx
		if f, blk, ok = gr.blockOf(n); !ok || f.d == nil || int(blk) >= len(f.d.Preds.Root) {
			return 0, false
		}
		r = f.d.Preds.Root[blk]
	}
	pt := &f.d.Preds
	if r == model.NoIndex || int(r) >= len(pt.LenTrue) {
		return 0, false
	}
	onTrue, onFalse := pt.LenTrue[r], pt.LenFalse[r]
	if pt.Origin[r] != model.OriginLen && pt.Subject[r] != model.NoIndex && f.libraryLength(pt.Subject[r]) {
		// a length a library call's rule guarantees (a Rust v.len()): derive, which reads no rules, states none
		c, isInt := model.IntLiteral(&f.b.Lits, &f.b.Strings, pt.Lit[r])
		if !isInt {
			return 0, false
		}
		if onTrue, onFalse, ok = model.LengthBounds(pt.Op[r], c); !ok {
			return 0, false
		}
	}
	v := onFalse
	if side {
		v = onTrue
	}
	if v == model.NoBound || v < 0 || v > math.MaxUint32 {
		return 0, false
	}
	return uint32(v), true
}
