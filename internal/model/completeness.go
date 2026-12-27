package model

// Completeness states how much of the truth a fact covers.
type Completeness uint8

// Completeness values.
const (
	CompletenessInvalid   Completeness = iota // zero value; never stored
	CompletenessExact                         // the fact is exactly the behaviour: one target, proven
	CompletenessClosedSet                     // the true answer is one of the stored candidates, and all are stored
	CompletenessOpen                          // the stored candidates may miss the true answer
)
