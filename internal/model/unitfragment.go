package model

// InitStep is one step of a build unit's initialisation.
type InitStep uint8

// Initialisation steps.
const (
	InitInvalid  InitStep = iota // zero value
	InitVariable                 // initialise a package-level variable from its initialiser
	InitFunction                 // run an init function
)

// InitOrder is the order in which a build unit initialises its package-level variables and runs its init
// functions (primitive D14): every variable in dependency order, then every init function in file order.
type InitOrder struct {
	Sym  []SymIx    // the variable or init function
	Kind []InitStep // what the step does
}

// TypeLayouts state what types hold in place (primitive T5): per type, the type keys of the types its values hold
// inside themselves, never what they point to. A row is of a named struct or array type the unit declares, of an
// instantiation its code names, or of a library type one of them holds; rows are sorted by the type's spelling, then
// by its key (types spelled alike are distinct rows). The members are the direct ones: a struct-typed or array-typed field, an embedded struct, and, through an unnamed
// array or struct, that type and what it holds; a named member's own members are its own row's (in the fragment of
// the unit declaring it, or in this one for a library type), so "is a value of A inside a value of B" is closed by
// following rows from B, each bounded by one type's direct members. Reason says a row is not the whole layout: a
// member's type could not be established, or the type is generic and not instantiated (ReasonMissingType); with
// no row, or such a row, a value may be inside.
type TypeLayouts struct {
	Type   []KeyHash // the type's key, as bodies key it (TypeKeys)
	Name   []StrIx   // its spelling
	Reason []Reason  // ReasonInvalid: Inside is every type held in place; else why it is not
	Inside []Span    // its rows of Member and MemberName
	// Member and MemberName are the held types, per row in spelling order, then key order.
	Member     []KeyHash // a held type's key
	MemberName []StrIx   // its spelling
}

// UnitFragment is one build unit's own facts: what no single file holds.
type UnitFragment struct {
	Header  BuildUnitHeader // the build unit
	Init    InitOrder       // its initialisation order
	Layouts TypeLayouts     // what its types hold in place
	Syms    Syms            // the symbols its tables name
	Strings Strings         // string pool
}
