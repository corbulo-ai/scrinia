package model

// TypeSurface is what a build unit's language says about its types for linking (section SecLink of the unit's
// resolve output): the method sets of the named types it declares and of the foreign named types it mentions, and
// the method sets of the interfaces it declares or dispatches on. Signatures are rows of its own type tables, so
// link compares them across units by a canonical hash of the row, never by the language's own type objects.
type TypeSurface struct {
	Internal uint8 // 1 when no code outside the module can import the unit (Go: package main, internal/)
	// ByName is 1 when the unit's member calls on a value of no established type name the member only (Python's
	// v.close()): its method sets type no such receiver, so link posts the unit's methods by name and links such a
	// call to their fallback node, as in a unit with no surface (namedMethodCall)
	ByName      uint8
	Named       SurfaceTypes   // named types
	Methods     SurfaceMethods // their methods: Value then Pointer spans of each named row
	Protocols   Protocols      // the callables ops marked OpOverloadable run on values of the named types
	Syms        Syms           // symbols the type tables and methods name
	Types       Types          // types of the signatures
	TypeMembers TypeMembers    // members of those types
	Lits        Lits           // constant values the tables need
	Strings     Strings        // string pool
}

// SurfaceFlags are properties of a named type of a TypeSurface.
type SurfaceFlags uint8

// Surface flags.
const (
	SurfaceInterface   SurfaceFlags = 1 << iota // an interface: its method set is what implementers must have
	SurfaceSealed                               // an interface no code outside the repository can implement (the language's rule)
	SurfaceForeign                              // declared outside the repository (the standard library)
	SurfaceInternal                             // declared in a package no outside module can import
	SurfaceClass                                // a class: a method of it may be replaced by a subtype's (EdgeTOverrides), so a call of one dispatches (DispatchVirtual)
	SurfaceStructural                           // an interface satisfied by every type whose method set holds its methods: no declaration and no other member is required (the language's rule)
	SurfaceOpenMethods                          // a type whose method set may hold methods the surface does not list: it embeds a type the language could not establish (Go: an embedded field of an unresolved import)
	// SurfaceMethodsSealed marks an interface whose methods only the repository can declare (the language's rule; Go:
	// every method is an unexported method of its own package): code outside the repository may implement it, by
	// embedding a type that has them, but a call through it runs only repository code. Its implementer set stays
	// open unless SurfaceSealed; its methods' dispatch nodes are closed.
	SurfaceMethodsSealed
)

// SurfaceTypes lists named types: their symbol, flags and method set spans.
type SurfaceTypes struct {
	Sym     []SymIx        // the type's symbol (package, name, local owner)
	Key     []KeyHash      // its declaration's key when the unit declares it (the language's: its symbol's owner need not be a column of the declaration); zero for a foreign type
	Type    []TypeIx       // the named type's own row of Types: its type key is the one bodies give it (TypeKeys)
	Flags   []SurfaceFlags // flags
	Value   []Span         // methods callable on a value (an interface: its methods)
	Pointer []Span         // methods callable on a pointer (empty for an interface)
}

// SurfaceMethods are the rows the spans of SurfaceTypes cover.
type SurfaceMethods struct {
	Name  []StrIx  // method name
	Match []StrIx  // the key two methods match on, computed by the language (Go: the name, or package.name for an unexported one)
	Pkg   []StrIx  // package qualifying an unexported name; NoStr for an exported one
	Sig   []TypeIx // signature without the receiver
	Decl  []SymIx  // the declaring method (a promoted or inherited method names the embedded type's or base's method)
	// Overrides is, on the row of a method the type itself declares, the inherited method it replaces in the type's
	// linearised bases (the language's order, T3); NoSym when it replaces none.
	Overrides []SymIx
}
