package model

// RecoverCoverKind is what a body's deferred calls and protected regions do to a panic raised at one of its ops: the
// strongest cover among the handlers of the regions protecting the op's block and the deferred calls registered on
// every path before the op (the call's block dominates the op's, or the op follows it in its block).
type RecoverCoverKind uint8

// Recover cover kinds.
const (
	RecoverCoverInvalid RecoverCoverKind = iota // zero value; never stored (an op under no such deferred call has no row)
	RecoverCoverCovered                         // a deferred callee or a handler stops every panic: a recover of its own on every path through it, no panic of its own
	RecoverCoverPartial                         // the deferred callees and handlers are known, and one recovers on some paths only or passes a panic on
	RecoverCoverUnknown                         // a deferred callee is not known (a function value, a method through an interface, a callable of a unit whose facts failed)
	// RecoverCoverTyped: the handlers around the op that may stop a raise stop it by its class: a raise of a class one
	// of the row's filter types names, or of a subclass of one, is stopped (the handler resumes on every path), a raise
	// of any other class passes on (the handler raises the caught value again). Which it is depends on the classes
	// raised at the op, which the generation's below run decides (model.BelowRecord's Typed rows).
	RecoverCoverTyped
)

// RecoverCovers are a body's ops a panic at which a deferred call of the body or the handler of a protected region
// around it may stop, in op order: one row per op under at least one deferred call or handler that may recover; an
// op with no row runs under none (derive's recover facts, read with the never-returns view of the named callees it
// defers).
type RecoverCovers struct {
	Op   []OpIx             // the op
	Kind []RecoverCoverKind // the strongest cover over it
	// Filters is, per row, its run of FilterTypes: the classes the handlers of a RecoverCoverTyped row stop, the
	// type each of their type tests asserts (the body's types); empty for every other kind
	Filters     []Span
	FilterTypes []TypeIx // the filters' classes, rows of the body's types
}
