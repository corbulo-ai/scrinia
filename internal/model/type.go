package model

// TypeKind is the constructor of a type (primitive D15: a type spelling resolved to a type).
type TypeKind uint8

// Type kinds.
const (
	TypeInvalid      TypeKind = iota // zero value; never stored
	TypeBasic                        // a basic type; Basic and Bits say which
	TypeNamed                        // a named type; Sym is its declaration
	TypePointer                      // pointer to Elem
	TypeSlice                        // slice of Elem
	TypeArray                        // array of Len Elem
	TypeMap                          // map from Key to Elem
	TypeChan                         // channel of Elem; Flags give the direction
	TypeFunc                         // function; Members are its params then results
	TypeStruct                       // anonymous struct; Members are its fields
	TypeInterface                    // anonymous interface; Members are its methods and embedded types
	TypeTuple                        // the multiple results of a call; Members are its slots
	TypeParam                        // a type parameter; Sym is its declaration
	TypeInstance                     // a generic type or function applied to type arguments; Sym is the generic, Members the arguments, Elem the instantiated type
	TypeUnresolved                   // a type that could not be established; Sym names it if a name is known
	TypeUnion                        // a type set (a constraint's terms, a union of value types); Members are its terms
	TypeIntersection                 // the values that belong to every term; Members are its terms
	TypeLiteral                      // the one value Lit of the type Elem (a literal type)
	TypeMeta                         // the run-time object that stands for the type Elem itself (a class object, a type value)
	TypeMemberType                   // the type member Sym declared by the type it names, selected on the type Elem (an indexed access type)
	TypeVariant                      // the values built by the variant Sym (a DeclVariant) of the enum type Elem
)

// BasicKind is the class of a basic type. Widths are in Types.Bits, so the names are language-neutral.
type BasicKind uint8

// Basic kinds.
const (
	BasicInvalid       BasicKind = iota // zero value; the row is not a basic type
	BasicBool                           // boolean
	BasicInt                            // signed integer
	BasicUint                           // unsigned integer
	BasicFloat                          // binary floating point
	BasicComplex                        // complex floating point
	BasicString                         // immutable string
	BasicUnsafePointer                  // an untyped machine pointer
	BasicUntypedInt                     // untyped integer constant
	BasicUntypedFloat                   // untyped floating constant
	BasicUntypedRune                    // untyped character constant
	BasicUntypedString                  // untyped string constant
	BasicUntypedBool                    // untyped boolean constant
	BasicUntypedNil                     // the untyped nil value
	BasicAny                            // any value, unchecked: operations on it are not type checked
	BasicUnknown                        // any value, checked: it must be narrowed before use
	BasicNever                          // no value: an expression of this type does not complete
	BasicVoid                           // no meaningful value: the result of a callable that returns nothing
	BasicUndefined                      // the language's undefined value as a type (the absent value's type is BasicUntypedNil)
	BasicSymbol                         // a unique run-time key value
	BasicBigInt                         // an integer of arbitrary precision
	BasicObject                         // any non-primitive value
)

// TypeFlags are boolean properties of a type.
type TypeFlags uint16

// Type flags.
const (
	TypeChanSend      TypeFlags = 1 << iota // channel can send
	TypeChanRecv                            // channel can receive
	TypeVariadic                            // function whose last param is variadic
	TypeByte                                // the basic type is the byte alias (8-bit unsigned)
	TypeRune                                // the basic type is the rune alias (32-bit signed)
	TypeTilde                               // a union term ~T: every type whose underlying type is T
	TypeNoNil                               // a value of the type is never nil (a struct, an array, a number, a string, a boolean)
	TypeError                               // the language's predeclared error type
	TypeReadOnly                            // a reference or collection through which nothing can be written
	TypeUnconstrained                       // a type parameter whose constraint admits every type (Go: any)
	TypeLocStorage                          // data location: a reference into the contract's persistent storage, an alias of state cells (at most one location flag)
	TypeLocMemory                           // data location: a value in the call's memory; assigning a storage value to it copies
	TypeLocCalldata                         // data location: the read-only data of the incoming call
	// TypeExact: a named type no other type is a subtype of, so a value of it, or a reference to one, is of the
	// type exactly and has the methods its own declarations give it, whatever its underlying type states (a Rust
	// struct, enum or union; a trait object's type is an interface)
	TypeExact
	// TypeNoMethods: a named type that is no interface and has no method, neither on the type nor on a pointer to it
	// (embedded fields promote none), and below which no value may have one (its fields, elements and pointees are
	// of basic types or composites of them): no library calls a method of a value of it, of a reference to one, or
	// of anything below it. A type without the flag may have methods.
	TypeNoMethods
	// TypeNoMembers: a named type whose values have no field or element of their own in place (its underlying type is
	// a number, a string or a boolean; an enumeration of plain names): a value of it is one cell, as a value of the
	// underlying type is. Without the flag a named type that is never nil may be a struct or an array.
	TypeNoMembers
)

// MemberKind is the role of one row of TypeMembers.
type MemberKind uint8

// Type member kinds.
const (
	MemberInvalid            MemberKind = iota // zero value; never stored
	MemberField                                // a struct field
	MemberEmbedded                             // an embedded struct field or interface
	MemberParam                                // a function parameter
	MemberResult                               // a function result
	MemberMethod                               // an interface method; Type is its signature
	MemberTypeArg                              // a type argument of an instance
	MemberSlot                                 // a tuple slot
	MemberTerm                                 // a term of a union or intersection; Type is the term's type, Tilde in the term type's flags
	MemberIndexSignature                       // the members named by a run-time key; Type is a TypeMap from the key type to the member type
	MemberCallSignature                        // the value can be called; Type is the call's TypeFunc
	MemberConstructSignature                   // the value can construct instances; Type is the construction's TypeFunc
)

// MemberFlags are boolean properties of a type member.
type MemberFlags uint8

// Type member flags.
const (
	MemberOptional MemberFlags = 1 << iota // the member may be absent
	MemberReadonly                         // the member cannot be written
)

// Types is a fragment's type table: one row per distinct type the fragment uses (the translator interns them).
// Named types refer to their declaration through Sym.
type Types struct {
	Kind    []TypeKind  // constructor
	Basic   []BasicKind // for TypeBasic: the class; otherwise BasicInvalid
	Bits    []uint16    // for TypeBasic numbers: the width in bits; 0 means platform-dependent width (the host's int)
	Flags   []TypeFlags // flags
	Elem    []TypeIx    // element / pointee / value type; for a named function type its underlying signature; NoType if none
	Key     []TypeIx    // map key type; NoType if none
	Sym     []SymIx     // declaration of a named, parameter, instance or unresolved type; NoSym otherwise
	Len     []int64     // array length; -1 if not an array
	Lit     []LitIx     // for TypeLiteral: its value; NoLit otherwise
	Members []Span      // run of TypeMembers
}

// TypeMembers holds the fields, parameters, results, methods and type arguments of Types rows.
type TypeMembers struct {
	Kind  []MemberKind  // role
	Name  []StrIx       // name; NoStr if unnamed
	Type  []TypeIx      // member type
	Tag   []StrIx       // struct field tag as written; NoStr if none
	Flags []MemberFlags // flags
}
