package model

// Protocols lists, per named type of a TypeSurface, the callable an OpOverloadable op runs when its operand has
// that type (primitive T9, sub-row T9.2): operator methods, accessors, conversion, iteration and dereference protocols. The key
// is (Type, Op, Sub, Member, To); the language writes one row per method the type declares or inherits, so the
// table is bounded by declared methods.
type Protocols struct {
	Type   []SymIx  // the named type
	Op     []OpKind // the op kind the protocol implements
	Sub    []uint8  // the op's sub-kind (its schema's Sub enum); 0 when the kind has none
	Member []SymIx  // FieldRead/FieldWrite of one member (an accessor): the member; NoSym for every member
	To     []TypeIx // OpConvert: the type converted to; NoType otherwise
	Method []SymIx  // the callable that runs
	// Overrides is, on the row of an accessor the type itself declares, the inherited accessor of the same member
	// and kind it replaces (its nearest base's, as the language states it for accessors); NoSym for
	// none and on every other row.
	Overrides []SymIx
	// Hides is, on the row of an accessor the type itself declares, the inherited accessor of the same member and the
	// other kind that the type's member hides without declaring one of that kind (the nearest base's of that kind):
	// an instance of the type runs no code there. NoSym for none and on every other row.
	Hides []SymIx
}
