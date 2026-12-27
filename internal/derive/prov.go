package derive

import "github.com/corbulo-ai/scrinia/internal/model"

// derivedFrom is the provenance of a fact derived from the given ops (a derived value at or past nops, a merge, or
// NoIndex, adds nothing): its weakest input basis, at least Typed (the derivation's own rules are typed).
func derivedFrom(b *model.Body, c model.Completeness, vals ...uint32) model.Provenance {
	weakest := model.Prov(model.BasisTyped, model.CompletenessExact)
	for _, v := range vals {
		if v < uint32(len(b.Ops.Prov)) && model.Weaker(b.Ops.Prov[v], weakest) {
			weakest = b.Ops.Prov[v]
		}
	}
	w := weakest.Basis
	if w == model.BasisDerived {
		w = weakest.Weakest
	}
	return model.DerivedProv(w, c)
}
