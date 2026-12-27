package model

// AcrossValueClasses are one function's value classes: the ops that compute the same run-time value
// in one activation of the function, by value numbering after the memory nodes exist. Two ops are one value when
// they have the same kind and sub-kind, the same constant, symbol, callee or key, and operands that are one value
// (sorted for a commutative operator); a read of memory also needs the same memory node at every variable it uses
// (nothing wrote between), and a call is never one value with another unless its library rule is deterministic. Nor
// is the length of a dynamic array in storage, which grows and shrinks in place (UnitStorageInPlace), one value with another.
// Only numbers with at least two members are stored: per class in order of its first member its run of Member,
// each run in op order. Every class is exact: its members compute one value wherever all of them have run.
//
// The plain uses of locals (no cell) are never members: the def→use rows already join a use to its definition, and a
// class of one definition and its uses would copy them. The identity of each use that is no member and
// has one exact definition is stored beside the classes: its definition's class when the definition is a
// member, the identity of its own definition when the definition is such a use itself, else the definition (an op,
// or ops + a MergeTable row). A use with no exact definition has no row: it is its own value.
type AcrossValueClasses struct {
	Members  []Span   // per class its run of Member
	Member   []OpIx   // the ops of the class
	Uses     []OpIx   // the uses with a stored identity, in op order
	UseClass []uint32 // per use: its class (an index of Members), or NoIndex
	UseRep   []uint32 // per use without a class: the derived value its identity is; NoIndex otherwise
}
