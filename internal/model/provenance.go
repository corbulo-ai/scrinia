package model

// Provenance is the per-fact evidence record carried by every op, block, edge, declaration, label and wiring row.
//
// Weakest is set only on derived facts: it is the weakest Basis among the facts the derivation read, so a fact
// derived from a name heuristic or a model classification still says so. For every other Basis it is
// BasisInvalid.
//
// Why says why an Open fact may miss the truth (a member resting on a declared type the runtime does not check:
// ReasonUncheckedType; an untyped receiver: ReasonMissingType). It is ReasonInvalid on every Exact or ClosedSet
// fact. An Open op, block exit or declaration carries one, except where its reason is recorded elsewhere (an op
// standing for a not-modeled record, operand A an Opaques row whose Reason says why), on a derived fact, and on the
// ops and blocks of a body whose builder allowed it (BodyBuilder.AllowOpenWithoutReason: the Go translation, which
// emits Open facts without a reason).
type Provenance struct {
	Basis   Basis        // evidence this fact rests on
	Weakest Basis        // for BasisDerived: weakest basis among the inputs; otherwise BasisInvalid
	Compl   Completeness // how much of the truth the fact covers
	Why     Reason       // for CompletenessOpen: why the fact may miss the truth; otherwise ReasonInvalid
}

// Prov returns a non-derived Provenance without a reason: for an Exact or ClosedSet fact (an Open fact takes
// one with Why set, except in a body that allows Open without a reason).
func Prov(b Basis, c Completeness) Provenance {
	return Provenance{Basis: b, Weakest: BasisInvalid, Compl: c}
}

// Explained reports whether p is not Open or says why it is.
func (p Provenance) Explained() bool {
	return p.Compl != CompletenessOpen || p.Why != ReasonInvalid
}

// DerivedProv returns the Provenance of a fact computed from inputs whose weakest basis is weakest.
func DerivedProv(weakest Basis, c Completeness) Provenance {
	return Provenance{Basis: BasisDerived, Weakest: weakest, Compl: c}
}

// Weaker reports whether a is weaker evidence than b. Derived counts as its own weakest input.
func Weaker(a, b Provenance) bool {
	return a.effective() > b.effective()
}

func (p Provenance) effective() Basis {
	if p.Basis == BasisDerived {
		return p.Weakest
	}
	return p.Basis
}

// ProvOpen returns the Provenance of a non-derived Open fact resting on basis b, which may miss the truth because
// of why.
func ProvOpen(b Basis, why Reason) Provenance {
	return Provenance{Basis: b, Weakest: BasisInvalid, Compl: CompletenessOpen, Why: why}
}
