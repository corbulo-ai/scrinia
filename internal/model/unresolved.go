package model

// UnresolvedKind is what kind of name resolved to nothing (primitive U4).
type UnresolvedKind uint8

// Unresolved reference kinds.
const (
	UnresolvedInvalid UnresolvedKind = iota // zero value; never stored
	UnresolvedImport                        // an import path
	UnresolvedPackage                       // a package-qualified name
	UnresolvedType                          // a type name
	UnresolvedMember                        // a field or method selection
	UnresolvedCallee                        // a call target
	UnresolvedLabel                         // a jump label
	// UnresolvedInherited is what a type that code outside the repository uses as a whole (a deployed contract) has from
	// a base that is no code of the repository's own, and that code outside can call: Site is the type's declaration.
	// Sym is the member at the base that declares it and Name its signature, with the reason DeclarationWithoutBody or
	// StubVersion (only its declaration is held) or OutsideCode (a copy of a library in the checkout holds it); or, for a
	// base that was not found, Sym is the base (SymUnknown) and Name the base as written: which members the type has from
	// it is then not known
	UnresolvedInherited
)

// Unresolveds is a fragment's table of references that resolved to nothing.
type Unresolveds struct {
	Kind   []UnresolvedKind // kind
	Name   []StrIx          // the name as written
	Reason []Reason         // why it did not resolve
	Site   []Site           // anchor
	Sym    []SymIx          // the symbol spelled at the site; NoSym if none
	Op     []OpIx           // the op at the site (an OpaqueCall or OpaqueValue); NoOp for a file-level record
	// Sought is, for an import whose path names one place of the checkout by the project's rules (relative, or through a
	// remapping), that path from the checkout's root: no file is there. NoStr where the rules name none or several. For a member a type inherits (UnresolvedInherited),
	// the library and its version that hold the type declaring it, where the checkout names them and does not hold it.
	Sought []StrIx
}
