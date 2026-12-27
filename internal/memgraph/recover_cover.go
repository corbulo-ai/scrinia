package memgraph

import (
	"sort"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// recoverCover is a value's stored recover cover (derive's Derived.Covers, model.RecoverCoverKind): what the handlers
// of the protected regions around its op and the deferred calls registered on every path before it do to a panic
// raised there — Covered, Partial or Unknown; a value whose op has no row runs under no deferred call or handler that
// may recover (it holds no value). A Typed row (type filters) holds the below run's decision of it (model.BelowRecord
// Typed rows: Covered, Partial), and Typed itself where that decision is Unknown or the generation holds no below
// run: which raises the filters stop is not decided. Where the function's derived facts are absent the cover is not
// known, with their stored reason: a predicate on it is undecided there.
func init() {
	registerAttrs(&heldAttr{Name: "recoverCover", Carriers: kinds(KindValue), Vocab: enumVocab(model.RecoverCoverKindValues()),
		Valid: func(v uint32) bool { return model.RecoverCoverKind(v).Valid() },
		Has:   func(gr *Graph, n uint32) bool { _, _, ok := gr.opDerived(n); return ok },
		Unknown: func(gr *Graph, n uint32) model.Reason {
			if f, _, ok := gr.opDerived(n); ok && f.d.Head.Status != model.DeriveComplete {
				return f.d.Head.Reason
			}
			return model.ReasonInvalid
		},
		Each: func(gr *Graph, n uint32, visit func(uint32)) {
			f, i, ok := gr.opDerived(n)
			if !ok || f.d.Head.Status != model.DeriveComplete {
				return
			}
			c := &f.d.Covers
			k := sort.Search(len(c.Op), func(k int) bool { return uint32(c.Op[k]) >= i })
			if k < len(c.Op) && uint32(c.Op[k]) == i {
				visit(uint32(gr.typedDecision(gr.Owner[n], i, c.Kind[k])))
			}
		}})
}

// typedDecision is the cover of op i of callable c whose stored kind is kind: a Typed one as the below run decided
// it (Covered, Partial), else as stored.
func (gr *Graph) typedDecision(c, i uint32, kind model.RecoverCoverKind) model.RecoverCoverKind {
	r := gr.below.rec
	if kind != model.RecoverCoverTyped || r == nil {
		return kind
	}
	k := sort.Search(len(r.TypedNode), func(k int) bool {
		return r.TypedNode[k] > c || r.TypedNode[k] == c && r.TypedOp[k] >= i
	})
	if k < len(r.TypedNode) && r.TypedNode[k] == c && r.TypedOp[k] == i && r.TypedKind[k] != model.RecoverCoverUnknown {
		return r.TypedKind[k]
	}
	return kind
}

// opDerived is value node n's callable (with its derived record, complete or absent) and op index.
func (gr *Graph) opDerived(n uint32) (*fnInfo, uint32, bool) {
	if gr.Kinds[n] != KindValue {
		return nil, 0, false
	}
	c := gr.Owner[n]
	if c == model.NoIndex || int(c) >= len(gr.fns) || gr.fns[c] == nil || gr.fns[c].d == nil {
		return nil, 0, false
	}
	f := gr.fns[c]
	i := n - f.off[0]
	return f, i, i < uint32(len(f.b.Ops.Kind))
}
