package model

// DeclKind is the kind of a declaration.
type DeclKind uint8

// Declaration kinds. Sub holds the kind-specific sub-kind named in each comment (see DeclSubEnum).
const (
	DeclInvalid   DeclKind = iota // zero value; never stored
	DeclImport                    // D11 binding of a name to another build unit; Sub ImportKind
	DeclTypeDecl                  // D3 named type; Sub TypeDeclKind
	DeclTypeParam                 // D4 generic type parameter; Type is its constraint
	DeclField                     // D5 member storage of a struct type; Sub FieldKind
	DeclCallable                  // D7 function, method or closure; Sub CallableKind
	DeclParam                     // D8 parameter of a callable; Sub ParamKind
	DeclResult                    // D9 result slot of a callable; Sub ResultKind
	DeclVariable                  // D10 package-level variable or constant; Sub VariableKind
	DeclNamespace                 // D2 a named scope inside a build unit (a namespace, an inline module); members name it as their Recv; Sub unused
	DeclVariant                   // D6 a member of an enumeration type (Parent): Value is its constant (an ordinal or a literal); Sub unused
	DeclBase                      // a declared base of a type: Parent is the type declaration (a closure: the interface it is converted to, the closure then an instance of a type of its own whose one member is itself, of the slots its Match states; or, for a base whose type the declaration names by Recv, none: an implementation of the base, whose members name the row as their Parent), Type the base type expression, Order its position among the type's bases of the same kind (for Extends: the language's precedence, most specific first), in row order; anonymous; Sub BaseKind
)

// DeclFlags are boolean properties of a declaration.
type DeclFlags uint32

// Declaration flags.
const (
	DeclExported        DeclFlags = 1 << iota // D12 visible outside its build unit
	DeclHasBody                               // a callable with a body (one without is backed by foreign code)
	DeclGeneric                               // has type parameters
	DeclOutside                               // code outside the repository can name it (the language's visibility and package rules)
	DeclReflectWritable                       // a field reflection can set through a pointer to its owner (the language's rule)
	DeclAsync                                 // a callable whose call yields a computation the caller awaits (an async function)
	DeclGenerator                             // a callable whose call yields an iterator (or, with DeclAsync where its language's futures are lazy, a future) that runs its body step by step (OpYield)
	DeclStatic                                // a member of a type that belongs to the type itself, not to its instances (no receiver)
	DeclTypeOnly                              // exists only for type checking: no run-time value (a type-only import or export, a declaration-only name)
	DeclMerged                                // one part of a declaration whose members are the union of its parts (merged declarations)
	DeclReadOnly                              // a field, variable or parameter that cannot be written after initialisation
	DeclVirtual                               // a member a derived type may override (a type's own member: the language marks it overridable)
	DeclAbstract                              // a type that is never instantiated itself: only types derived from it are
	DeclIndexed                               // a field of an event record stored as a searchable log topic
	DeclAnonymous                             // an event record whose log entry carries no topic naming the event
	// DeclNominal marks a type whose subtypes are exactly the types that name it as a declared base (a DeclBase row,
	// directly or through their bases) and whose members a subtype replaces by declaration: a subtype's member for a
	// slot is the one first in its linearisation (C3 over its Extends rows, BaseKind) that declares it, and an
	// implementation's member (a DeclBase row naming its type by Recv, the Parent of its members) replaces the base's
	// member of its name. A call of an overridable member dispatches over those declared subtypes, never over the
	// types whose methods merely match (the language's rule: Rust traits, Solidity contracts and interfaces). Unset
	// where a type is satisfied by its method set alone or the language's type surface states its hierarchy.
	DeclNominal
	DeclExpanded // declared by a macro's expansion or a derive: its site is the invocation's (or the derive attribute's)
	// DeclBodyNotImported marks a callable of library code whose body is in the dependency's source but outside the
	// library slice: declared with its signature, no body; a call reaching it is open
	// (ReasonLibraryBodyNotImported), never an absence.
	DeclBodyNotImported
	// DeclDefault marks a parameter the caller may omit because its declaration gives it a default value (Decls.Value
	// holds the default when it is a literal; DeclaredSignaturesStated).
	DeclDefault
	// DeclSignatureOnly marks a parameter the signature declares that is no position of the callable's type and has
	// no Param op: the body binds it as its own variable from the call's surplus or keyword arguments (Python's
	// *args, keyword-only parameters and **kwargs). No argument row binds it.
	DeclSignatureOnly
	// DeclGeneratedAccess marks a field that code the index does not have may read and write: code a generator writes
	// from the field's type (a Rust derive the front end does not expand into bodies: serde's Deserialize, clap's
	// Parser). The language states it; the field's reader and writer sets are open (ReasonGeneratedCodeAbsent).
	DeclGeneratedAccess
	// DeclNominalMembers marks a class whose fields only the code of the class and of the classes derived from it
	// reads and writes, each access naming the field's declaration: no value of another type reaches them by its
	// shape (a Solidity contract's state variables are its storage; another contract reaches them only through the
	// contract's functions). The language states it; link's accessor sets of its fields are then not open for the
	// class's shape (ReasonUncheckedType), which every other class and interface field is. On a field, the field
	// alone is so reached (a JavaScript #private field, which only its class's body names by its private name).
	DeclNominalMembers
	// DeclNamedUnseen marks a field that code the index does not resolve may name: a C++ template's dependent member
	// access (t.v, T::v, T{.v = 1}) of its name, which only an instantiation resolves, or a pointer to a data member
	// applied anywhere in the program. The language states it on a field its owner's kind leaves reached only by
	// declaration (a C++ aggregate); the field's reader and writer sets are open (ReasonUncheckedType).
	DeclNamedUnseen
	// DeclSynthetic marks a callable the language declares for code the program does not write as a callable: a
	// type's default constructor and the method running its fields' initial values (a Solidity contract's
	// constructor() {} and <init>, which states every state variable's initialiser or zero). Its body is the
	// language's, made of declarations: a reader listing the program's functions (untested functions, function
	// lists, test shapes) leaves it out, as it leaves out a package's or module's initialiser scope
	// (CallablePackageInit), which is synthetic by its kind.
	DeclSynthetic
	// DeclMixesIn marks a nominal type whose bases are mixed in one after another (Ruby's include): its superclass, where it has one,
	// is its last Extends base, and the bases before it are the modules, the one mixed in last first. Its linearisation takes them in
	// from the last to the first, and one that is there already keeps its place; there is no order that the language refuses
	// (LineariseIn), as there is where C3 merges them.
	DeclMixesIn
	// DeclLibraryCalls marks a method that a library calls on an object of its class: the class is derived from a library's that declares the
	// method, or from a base that is not read, which may call any method of it (a stream's _transform). The language's front end states it,
	// as it knows the base. Such a method's callers are not all in the repository (ReasonOutsideCode).
	DeclLibraryCalls
	// DeclLanguageCalls marks a method that the language itself calls by its name, with no call of it written: toJSON, toString and valueOf
	// in JavaScript, __enter__ in Python. Its callers are not all known (ReasonOutsideCode).
	DeclLanguageCalls
	// DeclUnimportedExport marks what a file exports, or passes on of another, that no file of the repository imports, loads or re-exports: whoever loads the file from
	// outside may call it, a build tool by its configuration or a person's script. Whether any does is not known, so it is no entry, and its
	// parameters are no input; its callers in the repository are all named, others may be missing (ReasonOutsideCode).
	DeclUnimportedExport
)

// Decls is a file fragment's declaration table. Containment (primitive edge D Contains) is the Parent column; the
// reverse direction is built at publish.
type Decls struct {
	Kind   []DeclKind  // kind
	Sub    []uint8     // kind-specific sub-kind; its enum is DeclSubEnum(Kind)
	Parent []DeclIx    // enclosing declaration (type of a field, callable of a param); NoDecl at top level
	Name   []StrIx     // declared name; NoStr if anonymous
	Recv   []StrIx     // receiver type name of a method; NoStr otherwise
	Ord    []uint32    // StableKey ordinal
	Key    []KeyHash   // StableKey hash
	Type   []TypeIx    // declared type (field, param, result, variable, alias target, constraint, base); NoType if none
	Order  []uint32    // position among siblings (param, result and field index; a base's among the bases of its kind)
	Site   []Site      // file-relative anchor
	Cond   []CondIx    // the declaration's own presence condition; NoCond if none beyond its file's
	Flags  []DeclFlags // flags
	Value  []LitIx     // a constant's value, or the literal value a variable's declaration initialises it with (DeclaredValuesStated), or the literal a parameter's default is (DeclDefault, DeclaredSignaturesStated); NoLit for every other declaration
	Target []SymIx     // what an import binds: the build unit (SymPackage), or the member for ImportMember and ImportReExport; NoSym for every other declaration
	// Match is, for a member of a nominal type, the keys of the slots it fills as the language states them, one per
	// line: the members of one key replace each other (Java: the name and the erased parameters of each method at the
	// root of a chain it overrides, which a generic base's own parameters do not spell). NoStr: the member's name and
	// parameter types are its one key.
	Match []StrIx
	Prov  []Provenance // evidence
}

// TypeDeclKind is the Sub of a DeclTypeDecl.
type TypeDeclKind uint8

// Type declaration kinds.
const (
	TypeDeclInvalid   TypeDeclKind = iota // zero value; never stored
	TypeDeclStruct                        // a struct type
	TypeDeclInterface                     // an interface type
	TypeDeclDefined                       // a defined type whose underlying type is not a struct or interface
	TypeDeclAlias                         // an alias; Type is the aliased type
	TypeDeclClass                         // a class: instance and static members, overridable methods, constructors, bases as child DeclBase rows
	TypeDeclEnum                          // an enumeration: its values are child DeclVariant rows
	TypeDeclEvent                         // a record a callable appends to the transaction's log (emit); its fields are the record's parameters
	TypeDeclError                         // a record a callable aborts with (revert): the caller receives it; its fields are the record's parameters
)

// CallableKind is the Sub of a DeclCallable.
type CallableKind uint8

// Callable kinds.
const (
	CallableInvalid         CallableKind = iota // zero value; never stored
	CallableFunction                            // a package-level function
	CallableMethod                              // a method with a receiver
	CallableInterfaceMethod                     // a method declared by an interface (no body)
	CallableClosure                             // a function literal; Parent is the enclosing callable
	CallableInitFunc                            // a package initialisation function the runtime calls
	CallablePackageInit                         // D14 the synthetic scope holding package-level initialisers in order
	CallableConstructor                         // a constructor of the type that is its Parent: runs on a fresh instance (its receiver)
	CallableGetter                              // the read callable of an accessor field (FieldAccessor): runs when the field is read
	CallableSetter                              // the write callable of an accessor field (FieldAccessor): runs when the field is written
	CallableModifier                            // a wrapper of the bodies of the callables that name it: its placeholder statement runs the rest of the wrapped chain
	CallableImplicitGetter                      // a method the language declares for a field, not written: calling it returns the field of its owner and name (keyed by the field's keys or indexes)
	CallableReceive                             // a method the runtime calls when a call to its owner carries a value transfer and no data
	CallableFallback                            // a method the runtime calls when a call to its owner names no member (or carries a value and no receive exists)
)

// BaseKind is the Sub of a DeclBase.
type BaseKind uint8

// Base kinds. A base is declared, never computed: a linearisation is computed from the Extends and Prepends rows in Order (C3
// over the bases in precedence order, most specific first) when a reader asks for it, and is never stored.
const (
	BaseInvalid    BaseKind = iota // zero value; never stored
	BaseExtends                    // a base whose members the type inherits and may override (an extends clause); Order is the language's precedence among the type's Extends bases, most specific first: the order C3 reads the direct bases in (as Python writes them); a language whose syntax lists them most-base first (Solidity's `is A, B`: B is the more specific) emits them reversed
	BaseImplements                 // a declared contract the type satisfies, inheriting no members (an implements clause)
	BaseRequires                   // a declared bound on the type's implementers: implementing the type needs a separate implementation of the base, whose members the type neither inherits nor overrides (Rust's supertrait); a type whose Requires base code outside the repository cannot name is implemented only inside it (sealed); Order is the position among the type's Requires bases; no linearisation reads it
	BaseDefines                    // a block of definitions of the type its Type names, written outside the type's declaration (Parent none, Recv the type's name: C++'s void T::m() {…} in another file); the members it parents are the type's own, exactly as if declared inside it; no linearisation reads it
	BasePrepends                   // a base whose members stand before the type's own (Ruby's prepend): of two of a name the base's is run, and its super call the type's; Order as for Extends, among the type's Prepends bases
)

// ImportKind is the Sub of a DeclImport.
type ImportKind uint8

// Import kinds.
const (
	ImportInvalid     ImportKind = iota // zero value; never stored
	ImportPlain                         // binds the unit's own name
	ImportAlias                         // binds an alias
	ImportDot                           // merges the unit's exported names into the file scope
	ImportBlank                         // imports for side effects only
	ImportForeign                       // imports foreign code (a C binding); its members are opaque
	ImportMember                        // binds one member of a unit under Name: Target is the member's symbol, whose Pkg is the unit
	ImportReExport                      // binds one member of a unit under Name and exports it from this unit: Target is the member's symbol
	ImportReExportAll                   // exports every exported member of the unit Target from this unit
)

// FieldKind is the Sub of a DeclField.
type FieldKind uint8

// Field kinds.
const (
	FieldInvalid  FieldKind = iota // zero value; never stored
	FieldNamed                     // a named field
	FieldEmbedded                  // an embedded field whose members are promoted and never overridden (a base whose members the type may override is a DeclBase)
	FieldAccessor                  // a member whose read and write run callables (child CallableGetter and CallableSetter rows), not storage
)

// ParamKind is the Sub of a DeclParam.
type ParamKind uint8

// Parameter kinds.
const (
	ParamInvalid     ParamKind = iota // zero value; never stored
	ParamPositional                   // an ordinary parameter
	ParamVariadic                     // the final parameter that packs the remaining arguments
	ParamReceiver                     // a method receiver
	ParamOptional                     // a parameter the caller may omit; its default is evaluated by ops, never stored on the declaration
	ParamRest                         // the final parameter that receives a fresh collection of the arguments from its position on; the callee packs them
	ParamKeywordOnly                  // a parameter only a keyword argument naming it binds (Python's parameters after * or *args); DeclDefault says whether the caller may omit it
	ParamKeywordRest                  // the parameter that receives a fresh mapping of the keyword arguments no other parameter's name matches (Python's **kwargs)
)

// DeclaredSignatures is what a file's fragment states of its callables' signatures beyond their parameters'
// positions and declared types (FileHeader.Signatures).
type DeclaredSignatures uint8

// Declared signatures.
const (
	DeclaredSignaturesInvalid DeclaredSignatures = iota // zero value; never stored: a fragment that holds it was written before the model stated it: which parameters have defaults, the doc comments of languages other than Go and Rust, the parameters no position binds and keyword arguments' names are not recorded
	// DeclaredSignaturesStated: every callable's doc comment the language writes (a comment the language's
	// documentation convention attaches to the declaration) is its AttributeDoc row; every parameter with a default
	// is DeclDefault, its default's literal in Decls.Value when the default is one; every parameter the signature
	// declares has a DeclParam row (one no position binds: DeclSignatureOnly); every keyword argument of a call
	// names its keyword in CallArgs.Name
	DeclaredSignaturesStated
)

// ResultKind is the Sub of a DeclResult.
type ResultKind uint8

// Result slot kinds.
const (
	ResultInvalid   ResultKind = iota // zero value; never stored
	ResultUnnamed                     // an unnamed result
	ResultNamed                       // a named result, a variable of the callable
	ResultTypeGuard                   // a type predicate: the callable returns a boolean whose true value proves that the parameter named Name (the receiver when Name is "this") holds Type; Type is that proven type, the run-time result is the boolean the callable's own type states
	ResultAssertion                   // an assertion signature: the callable returns only when the parameter named Name (the receiver when Name is "this") holds Type, or is truthy when Type is NoType; the run-time result is the void the callable's own type states
)

// DeclaredValues is what a file's fragment states of its variables' and constants' values (FileHeader.Values).
type DeclaredValues uint8

// Declared values.
const (
	DeclaredValuesInvalid DeclaredValues = iota // zero value; never stored: a fragment that holds it was written before the model stated it, and which value a variable's declaration gives it is not recorded (a constant's Value may still be stated)
	// DeclaredValuesStated: every variable and constant outside every callable whose declaration gives it one literal
	// value has it in Decls.Value (a constant's value, a variable's initialiser that is a literal or a constant
	// expression, folded as the language folds constants); one with NoLit has no initialiser, or one that is no literal
	DeclaredValuesStated
)

// VariableKind is the Sub of a DeclVariable.
type VariableKind uint8

// Variable kinds.
const (
	VariableInvalid  VariableKind = iota // zero value; never stored
	VariableGlobal                       // a variable of a build unit or namespace, outside every callable
	VariableConstant                     // a constant
)
