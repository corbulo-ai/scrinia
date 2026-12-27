package catalog

import "slices"

// A result contract's NilNever says a result is never absent, and it is said of booleans, counts, status numbers and
// an operand handed back too. A fact (Fact) is what a reader of a call may rely on, compared with a literal. NeverNil
// turns the first into the second only where that is what the contract means: the one result of the callee, made by
// the call itself. Not stated as a fact:
//   - a result that is not Fresh: a boolean or a number (which may be 0), or an operand returned, which may be nil;
//   - a contract about a cell of the result (Result.Cell), not the result;
//   - a result beside others: one of them may be an error the result is nil with, so such a rule states its facts
//     itself, under their conditions;
//   - a result whose value a fact of the rule already compares.
//
// In a language whose interface holds a value, the fact is of the interface itself: it is not nil, and says nothing of
// the pointer held.

// NeverNil is package p with the facts its result contracts state added to its rules. p is not written.
func NeverNil(p *Package) *Package {
	out := *p
	out.Entries = slices.Clone(p.Entries)
	for i, e := range out.Entries {
		out.Entries[i] = e.WithNeverNil()
	}
	return &out
}

// WithNeverNil is rule e with the fact its result contract states, where it states one (NeverNil). e's summary is
// not written.
func (e Entry) WithNeverNil() Entry {
	if e.Summary.neverNil() {
		s := *e.Summary
		s.Facts = append(slices.Clone(s.Facts), NotNil(0))
		e.Summary = &s
	}
	return e
}

// NotNil is the fact that result slot is not nil, under the conditions when (none: on every normal return).
func NotNil(slot uint8, when ...Cond) Fact {
	return Fact{Of: Res(slot), Measure: MeasureValue, Op: CompareNe, Lit: &Literal{Kind: LitNil}, When: when}
}

// NoError is the condition that result slot, the callee's error, is nil.
func NoError(slot uint8) Cond {
	return Cond{Of: Res(slot), Measure: MeasureValue, Op: CompareEq, Lit: Literal{Kind: LitNil}}
}

// neverNil reports whether the summary's one result is stated made by the call and never nil, and no fact compares it.
func (s *Summary) neverNil() bool {
	if s == nil || s.NResults != 1 {
		return false
	}
	made := slices.ContainsFunc(s.Results, func(r Result) bool {
		return r.Slot == 0 && r.Fresh && r.Nil == NilNever && r.Cell == ""
	})
	return made && !slices.ContainsFunc(s.Facts, func(f Fact) bool {
		return f.Passed == nil && f.Of == Res(0) && f.Measure == MeasureValue
	})
}

// OfInterface is rule e of an interface's method: what the library's own implementation returns is made at the call,
// and another implementation (the program's, a test's) may return nil.
func OfInterface(e Entry) Entry {
	s := *e.Summary
	s.Results = slices.Clone(s.Results)
	for i := range s.Results {
		s.Results[i].Nil = NilUnknown
	}
	e.Summary = &s
	return e
}
