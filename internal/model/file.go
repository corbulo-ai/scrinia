package model

// CodeClass classifies a file (primitive D17).
type CodeClass uint8

// Code classes.
const (
	CodeClassInvalid   CodeClass = iota // zero value; never stored
	CodeClassSource                     // production source
	CodeClassTest                       // test source
	CodeClassGenerated                  // generated source (a generated-file header or a generator's output)
	CodeClassVendored                   // a copy of third-party source inside the checkout
	CodeClassDocs                       // documentation
	CodeClassConfig                     // configuration and manifests
	CodeClassTooling                    // build and development tooling
)

// FileSkip is why a file of the census is not indexed (or that it is): a census row's reason, kept in the
// generation's file table so every file of the checkout answers file(path).
type FileSkip uint8

// File skip reasons.
const (
	SkipInvalid            FileSkip = iota // zero value; never stored
	SkipIndexed                            // indexed by its language or format (its unit may still have failed)
	SkipNoLanguage                         // no language or format claims it
	SkipIgnoredByTool                      // its language's build tool ignores it
	SkipSymlink                            // a symbolic link; links are not followed
	SkipNotRegular                         // a device, socket or pipe
	SkipVCSMetadata                        // a version-control metadata directory, counted once and not descended
	SkipMissing                            // listed by the file source but absent
	SkipUnreadable                         // could not be read
	SkipNotLanguageContent                 // its language claims its path, but its content is none of the language's (a JSON file at an ABI path that holds no ABI)
	SkipScopeThirdParty                    // the run's scope names it third-party code: library code, not read as the repository's
	SkipScopeBuildOutput                   // the run's scope names it build output of source that is present
	SkipScopeNotCode                       // the run's scope names it not code (documentation, samples, fixtures, assets)
	SkipMinified                           // minified or bundled code (a minifier's or bundler's output, by content, name or mark): library code, read where the repository's code uses it
)

// FileScope is what the run's scope says a file is (the scope an index run is given states, per repository, what
// each tree that is not hand-written production source is).
type FileScope uint8

// File scopes.
const (
	FileScopeInvalid     FileScope = iota // zero value: the generation records no scope decision for the file
	FileScopeNone                         // no entry of the scope names the file: the repository's own source by default
	FileScopeThirdParty                   // a copy of code written elsewhere
	FileScopeBuildOutput                  // built from the repository's own source, which is present
	FileScopeGenerated                    // the repository's own generated code
	FileScopeTest                         // test code
	FileScopeNotCode                      // documentation, samples, fixtures, assets
	FileScopeTooling                      // the repository's own scripts and build tooling
)

// ScopeOrigin is who stated a scope entry.
type ScopeOrigin uint8

// Scope origins.
const (
	ScopeOriginInvalid   ScopeOrigin = iota // zero value; never stored
	ScopeOriginDetection                    // analyzer detection stated the tree and its kind
	ScopeOriginDefault                      // a default whose kind an ecosystem's tools settle
	ScopeOriginDerived                      // derived from a stored ignore pattern that carries no kind
)

// ScopeRefusal is whether a scope entry decides files, and why not when it does not.
type ScopeRefusal uint8

// Scope refusals.
const (
	ScopeRefusalInvalid             ScopeRefusal = iota // zero value; never stored
	ScopeRefusalNone                                    // the entry is honored
	ScopeRefusalFirstPartyDirectory                     // its pattern is nothing but a first-party source directory name
	ScopeRefusalComponentRoot                           // its pattern would exclude a component's root (build output or not code; earlier generations also third-party)
)

// FileHeader describes one source file (primitive D1).
type FileHeader struct {
	Path      StrIx          // path relative to the repository root
	Package   StrIx          // name the file's package clause declares
	Lang      LanguageID     // language of the file
	Dialect   DialectID      // dialect of the language the file is written in; 0 when the language has one
	Semantics UnitSemantics  // value semantics of the file's language that language-neutral code decides on
	Access    DeclaredAccess // what the fragment states of its declarations' visibility (Visibilities)
	Values    DeclaredValues // what the fragment states of its variables' and constants' values (Decls.Value)
	// Signatures is what the fragment states of its callables' signatures beyond their parameters' positions and
	// types: doc comments, defaults, the parameters no position binds, keyword arguments' names
	Signatures DeclaredSignatures
	// Expansions is what the fragment states of the ops its macro expansions produced (Body.Expansions)
	Expansions DeclaredExpansions
	// Discards is what the fragment states of the values its program discards by name (Body.Discards)
	Discards DeclaredDiscards
	// Abstracts is what the fragment states of which of its types are abstract (DeclAbstract)
	Abstracts DeclaredAbstracts
	Class     CodeClass // classification by the language's own rules
	Hints     PathHints // path conventions observed (basis Convention); never decide Class
	Cond      CondIx    // presence condition of the whole file (build constraint, file-name suffix); NoCond if none
	Size      uint32    // length in bytes
	NonBlank  uint32    // lines holding anything but white space (the line count is len(LineStarts))
	Content   Hash      // SHA-256 of the file's bytes
}

// UnitSemantics are properties of a language's values, and of what its fragments state, that language-neutral
// derivation and reading need, stated by the language for every file it translates (no language is named here).
type UnitSemantics uint16

// Unit semantics.
const (
	UnitUndefined         UnitSemantics = 1 << iota // the language has an undefined value distinct from nil: a nil test does not exclude it
	UnitUntypedElems                                // a collection's elements are one store per object, whatever element type an expression gives the collection (one array may be read through another element type): element memory is not keyed by the element type
	UnitReferenceObjects                            // every object is reached through a reference: no value holds cells in place, so an assignment or an argument never copies an object's cells, whatever type the body gives the value (a type parameter, an unresolved type)
	UnitNamedMembers                                // an object's member is its name, whatever type declares it (structural typing: one object is read and written through several types): field memory is keyed by the member's name
	UnitArityCalls                                  // a function value may be called with more or fewer arguments than it declares (a parameter with no argument is undefined) and is accepted where another function type is declared: a call through a value states only how many arguments it passes, which selects no value (fallback basis FallbackArity), and a call of a member of a value of no established type only the member name besides (FallbackNameArity)
	UnitInheritedMembers                            // an object's member that no write made its own is read from the object's prototype (put there by other code: a class's methods, the language's base object's): a member read of an object the function made, in the state its creation left, is a value other code put there, never the zero value
	UnitRaiseUndoesWrites                           // an exceptional exit (a Panic exit, a may-panic op raising, a call that raises) leaves the call frame and undoes every write to persistent state the frame and its callees made; no handler inside the frame stops it: only the state written on a path that returns persists
	UnitImportsStated                               // the file's fragment states every import declaration the file makes (a DeclImport row each: an import, a use, an include): a fragment with none states that the file imports nothing; unset, which units a file imports is not recorded
	UnitEventLoop                                   // the language's code runs from one event loop per thread: every function a library invokes after the call returns is queued on the caller's loop, running no earlier than the caller's next suspension point (model.LibQueued on its rows)
	UnitIndexedMaps                                 // a map's entries are stored and read as its elements (x[k] indexes a map as it does a list: OpElemWrite StoreIndex, OpElemRead ElemIndex, whatever type the body gives x): a map's values are its element cells, never map-value cells
	UnitSettableStated                              // the file states which fields code of another package can set, by name or by reflection (DeclReflectWritable): a field without the flag is written by its own package's code only, or with the whole object
	// UnitStorageInPlace: a field's value that is a collection or a struct is held in place in the object (Solidity's
	// storage: a state variable's mapping entries, array elements and struct members are parts of the variable), so a
	// write below a field read (positions[who].amount = n) writes a part of that field (link: an AuxPart row)
	UnitStorageInPlace
	UnitPlainKeys // selecting an element by a key runs no code of the program, whatever the type of the key (Go compares and hashes a key itself): in a language without it, a key whose type is not a plain one may run a method of its own (a hash, a comparison, a conversion to text)
	// UnitInheritedStated: the file's fragment states what each of its types that code outside uses as a whole has from
	// bases that are no code of the repository's own (UnresolvedInherited rows): a type with none has every such member there
	UnitInheritedStated
	UnitTurnsStated  // every body of the file states which interfaces' values it makes another interface's (Body.InterfaceTurns): unset, that is not recorded
	UnitPrintsStated // every body of the file states which methods its calls that print or encode run of what they are given (Body.Prints): unset, that is not recorded
)

// DialectID identifies a dialect of a language (a typed or untyped variant, a declaration-only file, a markup
// variant). Its values are declared by the language packages, never here.
type DialectID uint8

// BuildUnitHeader describes one build unit (primitive D2): for Go, one package.
type BuildUnitHeader struct {
	Path StrIx      // import path
	Name StrIx      // package name
	Lang LanguageID // language of the unit
}
