// Package across is derive across: per function group of a body part (a callable
// and its closures, the grouping of derive per function), from each body, its derived facts, link's rows of its
// calls and the catalogue rules of its library callees, it stores the function's across facts (model.AcrossFacts).
// It never reads another function's facts: a call is joined to its callee by link's rows and by the readers.
//
// The facts, one representation each: a value's possible objects (origins); memory variables keyed by field, element
// or type, with memory nodes placed like derive's merges, so a read's hops are the writes reaching it; a library
// callee's hops from its catalogue rule; events, held locks and wiring items; and a gap at every call or opaque op
// whose code the index has no facts of. Every loop charges the group's work counter; a group passing the work fuse
// (AcrossWork, fixed, never derived from the claim) is a defect of the index recorded unresolved alone, its bodies'
// facts Absent (reason Budget).
package across
