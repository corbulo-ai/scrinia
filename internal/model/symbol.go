package model

// SymKind is the kind of declaration a symbolic reference names.
type SymKind uint8

// Symbol kinds.
const (
	SymInvalid  SymKind = iota // zero value; never stored
	SymPackage                 // a build unit
	SymType                    // a named type or type parameter
	SymFunction                // a package-level function or a closure
	SymMethod                  // a method (concrete or interface)
	SymField                   // a struct field
	SymGlobal                  // a package-level variable
	SymConstant                // a constant
	SymUnknown                 // a member of an unresolved package or type: its kind (function, type, variable) is unknown
)

// Syms is a fragment's symbol table: every reference to a declaration outside the fragment's own rows, by name.
// Link resolves each row to a Ref; one that resolves to nothing is recorded in Unresolveds.
type Syms struct {
	Kind []SymKind // kind of the target
	Pkg  []StrIx   // import path of the target's build unit
	Name []StrIx   // target name; NoStr for a target with none (a SymPackage: the build unit alone)
	Recv []StrIx   // receiver or owning type name for methods and fields; NoStr otherwise
	Ord  []uint32  // StableKey ordinal of the target (closures, several init functions)
	// Match is, for a method of an anonymous interface, the key two methods match on, computed by the language as for
	// declared methods (Go: the name, or package.name for an unexported one); for a library's nominal method
	// (SymNominal), the slots it fills (Decls.Match); NoStr otherwise. Such a method's Recv is
	// NoStr, or the one alias that names the literal (Go: `type KVStore = interface{...}`), so a rule can name it; a
	// call of it is the structural node's either way.
	Match []StrIx
	// Seal is, for a sealed method of an anonymous interface (SymSealed), the import path of the package whose types
	// alone can declare a method matching it (Go: the method's own package); NoStr otherwise. A failure of a unit of
	// another package cannot remove a candidate of its structural node.
	Seal []StrIx
	// Overload is the target's overload key, as the language states it on its callable declarations: the identity a
	// catalogue rule of the declaration is keyed by, which tells apart declarations of one owner and name (Solidity:
	// the name with its parameters' canonical types, max(uint256,uint256)); NoStr when the name alone is that
	// identity (a language without overloading, any non-callable target).
	Overload []StrIx
	Flags    []SymFlags // properties of the target the language states
}

// SymFlags are properties of a symbol's target, stated by the language.
type SymFlags uint8

// Symbol flags.
const (
	// SymSealed marks a method of an anonymous interface that no code outside the repository can declare (the
	// language's rule; Go: an unexported method of the translated package), so the concrete methods matching it
	// are all repository code.
	SymSealed SymFlags = 1 << iota
	// SymOverload marks a symbol that names one overload of its name: the declaration whose StableKey ordinal is the
	// symbol's Ord (the language chose it among declarations of one owner and name), never the others.
	SymOverload
	// SymAttribute marks a member that is an attribute written on a markup element (a JSX element's prop: <T wrap="wrap">):
	// a name the element's component or the markup language defines, set to the value written beside it.
	SymAttribute
	// SymModule marks a global that is a module object of the repository (Python: a module bound by an import, or
	// named by its dotted path where a catalogue rule reads a module path): the symbol's Name is the module's
	// qualified name, and a member of the object is the module's global of that name (Name + "." + member).
	SymModule
	// SymImported marks a global read through a binding the reading module imports (an ES module import): the module
	// cannot write it, so what it holds is what the exporting module put there.
	SymImported
	// SymNominal marks a method of a library's nominal type that a subtype may replace (Java: an interface's method,
	// a class's method no final closes), Match the slots it fills (as Decls.Match states a declared member's): a call
	// through it dispatches over the type's subtypes.
	SymNominal
	// SymStatic marks a member the language chose by the static type it is called on, which has no subtypes: the member
	// named runs, though its type is one whose subtypes may replace it (Rust: a trait's default method, called on a
	// value of a known type whose impl does not write it).
	SymStatic
)
