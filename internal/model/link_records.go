package model

// LinkUnitKind is what a row of a link unit table names.
type LinkUnitKind uint8

// Link unit kinds.
const (
	LinkUnitInvalid  LinkUnitKind = iota // zero value; never stored
	LinkUnitRepo                         // a build unit of the repository (path, configuration, variant)
	LinkUnitLibrary                      // a package outside the repository with known declarations (the standard library)
	LinkUnitMissing                      // a package whose import is unresolved: its symbols are names only
	LinkUnitOpaque                       // the sink of opaque calls
	LinkUnitFallback                     // fallback nodes of indirect calls: Key is a fallback key, the node of its value set
	LinkUnitFailed                       // a repository build unit whose link scan or link unit failed: its declarations are unknown, refs into it are Open (ReasonInternalFailure)
	LinkUnitDispatch                     // dispatch nodes of interface methods and interface type literals: Key is a node key (DispatchNode)
)

// LinkUnits is the unit-import table of a links blob or link record: row 0 is its own unit. A link ref names a unit
// by its row here, so the blob does not depend on the generation's unit numbering.
type LinkUnits struct {
	Path    []StrIx        // import path
	Config  []StrIx        // configuration; NoStr for an external unit
	Variant []StrIx        // variant (prod, test, xtest); NoStr for an external unit
	Dir     []StrIx        // directory of its files; NoStr for an external unit
	Kind    []LinkUnitKind // what the row names
}

// FullRef is a stable endpoint in a link output: a unit row, a declaration's KeyHash in that unit and a sub-index
// whose meaning the edge kind gives (an op of the callable's body, a parameter or result slot; 0 for a node).
type FullRef struct {
	Unit uint32  // row of the output's unit table
	Sub  uint32  // sub-index the edge kind gives meaning to
	Key  KeyHash // declaration key in that unit
}

// LinkRef is a FullRef in a links blob: the key is a row of the blob's own key table (12 bytes a ref).
type LinkRef struct {
	Unit uint32 // row of the blob's unit table
	Sub  uint32 // sub-index the edge kind gives meaning to
	Key  uint32 // row of the blob's key table
}

// CallbackChainOpen is a bit of an EdgeKCallback row's callable end's Sub. That Sub is 0, or for a method a
// registration's names filter selects (catalog.MethodsNames: a framework calling a class's methods by name), 1 + the
// ordinal of the name it is selected by among the filter's names; with this bit set when the class's chain of bases
// was not read to its end (a base outside the record: a library class), where a name no class the record holds
// declares may be the base's.
const CallbackChainOpen uint32 = 1 << 15

// LinkEdges is a table of cross-function edges between link refs of one links blob.
type LinkEdges struct {
	Kind   []EdgeKind   // edge kind
	Src    []LinkRef    // source end
	Dst    []LinkRef    // destination end
	Aux    []uint32     // kind-specific aux: an argument index, Aux* call or field flags
	Prov   []Provenance // evidence
	Reason []Reason     // why an open edge is open; ReasonInvalid when exact
}

// OutputEdges is a table of edges of a link output, with the part of the unit whose body produced each.
type OutputEdges struct {
	Kind   []EdgeKind   // edge kind
	Src    []FullRef    // source end
	Dst    []FullRef    // destination end
	Aux    []uint32     // kind-specific aux, as LinkEdges.Aux
	Prov   []Provenance // evidence
	Reason []Reason     // why an open edge is open; ReasonInvalid when exact
	Part   []uint32     // the unit's body part whose body produced the edge
}

// Aux flags of call edges.
const (
	AuxDefer       uint32 = 1 << iota // the call is deferred
	AuxSpawn                          // the call starts a goroutine
	AuxAlternative                    // one of several declarations of the name under different conditions
	AuxCreation                       // the creation of a function value (a closure, or a function or method used as a value), not a call
	AuxAddress                        // a field row whose op takes the field's address
	AuxContained                      // an owner-escape row from a type containing the target, not from an op
	// AuxThroughPointer marks an owner-escape row whose value reaches reflection through a pointer (a boxed pointer,
	// or, with AuxContained, a target held through a pointer, slice, map or channel element): reflection can set
	// the target's reflectively writable fields. On a construction row with AuxBoxed: the boxed value holds the
	// target through a pointer.
	AuxThroughPointer
	// AuxBound marks a receiver row whose source is a method value, not a call: the receiver value is the reference
	// op's Bound operand, bound when the value is made.
	AuxBound
	// AuxIterate marks a call row from an iteration over a function (an OpIterNext, CallIterate): the range
	// statement calls the ranged function with the loop's yield function.
	AuxIterate
	// AuxYield marks the argument row of such an iteration: its argument is the loop's yield function (the
	// iteration op names it; its parameters are the loop's key and element ops by position).
	AuxYield
	// AuxPart marks a field write row whose source writes a part of the field, below it while it is held in place
	// (spec 2 C7): a field or element write whose base is the field's implicit address (at any depth of implicit
	// addresses), or, with AuxPartCall, a call whose receiver is. The part is the source op's own key; the row is a
	// writer of the field, not a store of its whole value. The implicit address itself has no row.
	AuxPart
	// AuxPartCall marks, with AuxPart, a part row whose source is a call on the field's implicit address: the
	// callee changes the field in place, which only its own facts say.
	AuxPartCall
	// AuxVersionAssumed marks a call row to a library callee typed at another version of its module's major line
	// than the one required, which has a catalogue rule, applied all the same, or is of the language's own library
	// (AuxOwnLibrary): the row is closed so the rule's facts are read, and every library row they yield carries LibVersionAssumed.
	AuxVersionAssumed
	// AuxImplicit marks a call row from an op that is no call op: the language runs the callable for it
	// (an accessor read or write, an iteration step by protocol, an overloaded operator), chosen by its operand's type
	// (TypeSurface.Protocols). The op's value rows are those of a call at it, over the operands ImplicitOperands names.
	AuxImplicit
	// AuxEveryMember marks a field row of a member copy (an OpCopyMembers) whose declaration end is a
	// type, not a field: the copy writes (a write row) or reads (a read row) every member of that type's object, each
	// from or into the same member of the other side, with no field op per member; the op's Except operands name the
	// members it leaves. Link's accessor sets count such a row on every field of the type.
	AuxEveryMember
	// AuxBoxed marks a construction row (EdgeTConstructs) from a conversion to an interface: the boxed value holds
	// the target in place, or, with AuxThroughPointer, through a pointer, a slice, a map or a channel element. The
	// box's receiver (a decoder, reflection) may make a value it reaches through a pointer, never the boxed value.
	AuxBoxed
	// AuxReflectReadOnly marks a containment row (an owner-escape row with AuxContained) whose container holds the
	// target through a field reflection cannot set (a field without DeclReflectWritable that is no embedded field:
	// Go's unexported field, whose read-only mark reflect keeps on every value reached below it): reflection reaching
	// the container reads the target's fields and sets none of them. Unsafe access passes on as on any row.
	AuxReflectReadOnly
	// AuxNarrowed marks a call row of a call of a member named on a value of no established class (a parameter
	// declaring no type) whose classes every caller fixes (link's parameter classes): the row is to the method one of
	// those classes runs for the name, where the call is otherwise open by that name (FallbackNameArity).
	AuxNarrowed
	// AuxUnseen marks an owner-escape row from a call that resolves to nothing: its callee is handed a value of the
	// target or, with AuxThroughPointer, a way to one, and may read or write any field: one it cannot name too, by a
	// store of the whole value where it is generic. The row's reason is why the callee is not known.
	AuxUnseen
	// AuxWholeStored marks an owner-escape row from a reference to a generic callable, or a call of one, that may
	// store a whole value of the type parameter bound to the target (ExportStoresTypeParam): every field is written.
	AuxWholeStored
	// AuxTypeArg marks a containment row (AuxContained) whose container holds the target as a type argument of a
	// generic type (an Option<T>, a Box[T]): in place unless AuxThroughPointer says otherwise, and, which only the
	// generic type's declaration says, perhaps behind a pointer of its own too, so a callee handed the container by
	// value may have a way to the target.
	AuxTypeArg
	// AuxOwnLibrary marks, with AuxVersionAssumed, a call row to a callee of the language's own library: it keeps what
	// its functions do through a major line, so what is known of the version read holds for the one the program has. Of
	// any other library only which function runs is known so.
	AuxOwnLibrary
)

// Aux flags of argument rows (EdgeVArgParam), ORed with the argument index in the low bits.
const (
	// AuxRestElement marks an argument row whose argument is an element of the parameter's fresh collection (a
	// rest parameter, ParamRest), not its value.
	AuxRestElement uint32 = 1 << 31
	// AuxFromSpread marks the argument row of a parameter at or after a call's first spread argument, whose index
	// k is the row's: the parameter's value is one of the call's arguments at k or later (an element of a spread
	// one) or the undefined value. A candidate (ClosedSet), stored once per parameter, never per argument.
	AuxFromSpread uint32 = 1 << 30
	// ArgIndexMask holds an argument row's argument index: the bits below the argument-row flags.
	ArgIndexMask uint32 = 1<<30 - 1
)

// SubReceiver is the sub-index of a callable's receiver slot (parameters are 0…n-1).
const SubReceiver uint32 = ^uint32(0)

// LinkNames names the declarations of non-repository units that refs point at (by key row), for readers, and the
// repository declarations the catalogue has rules of (a vendored copy of a library: the rules' identity).
type LinkNames struct {
	Unit []uint32 // row of the blob's unit table
	Key  []uint32 // row of the blob's key table
	Recv []StrIx  // receiver type name; NoStr if none
	Name []StrIx  // declared name
	// Overload is the declaration's overload key (Syms.Overload): the identity its catalogue rules are keyed by;
	// NoStr when the name is that identity.
	Overload []StrIx
	Tier     []uint8 // a Tier* constant: what kind of code the external declaration is
}

// LinkPublished are the names a library publishes the declarations under that the blob's refs name by another identity (a
// second copy of a library in the checkout, whose declarations are named by their file's path), one row per declaration.
type LinkPublished struct {
	Unit []uint32 // row of the blob's unit table
	Key  []uint32 // row of the blob's key table
	Name []StrIx  // the published name, written as a callee's key: package, receiver type and name
}

// CoverageSharedIdentity is the coverage line of the copies of a library's files that keep their paths as identity, because
// the checkout has more than one: a generation made before LinkPublished counts them and does not state their names.
const CoverageSharedIdentity = "vendored copies of a stub unit sharing its identity (kept at their checkout paths)"

// Tiers of an external callee: the language's builtins, its standard library, a third-party
// module the index has a stub or catalogue rules for, or neither.
const (
	TierBuiltin  uint8 = iota + 1 // a builtin of the language
	TierStandard                  // its standard library
	TierKnown                     // a third-party module with a stub or catalogue rules
	TierUnknown                   // neither
)

// LinkTable is a links blob (section SecLinks of a KindLinks blob). The outgoing blob of a body part holds every
// edge its bodies produced, sorted by kind then source; an incoming blob holds the edges of one source part whose
// other end is in one target unit, sorted by kind then target. An edit rewrites the blobs of the parts it touches.
type LinkTable struct {
	Units     LinkUnits     // the blob's unit table: row 0 is its own unit
	Keys      []KeyHash     // the declaration keys its refs name
	Edges     LinkEdges     // the edges
	Names     LinkNames     // names of the external declarations its refs name
	Published LinkPublished // the published names of the declarations its refs name by another identity
	Strings   Strings       // the blob's string pool
}

// ScanHead identifies the unit of a link scan.
type ScanHead struct {
	Path    StrIx   // import path
	Config  StrIx   // configuration
	Variant StrIx   // variant
	Dir     StrIx   // directory of its files
	Package StrIx   // package name
	Exports KeyHash // digest of the export rows: changes only with declarations
	Methods KeyHash // digest of the method-set rows: changes only with method sets
}

// MethodShape is a set of signature shapes a method has, computed once from its signature where link reads method
// sets: a framework registering an object's methods by their shape selects with it (MethodFilter), never by name.
type MethodShape uint8

// Method shapes.
const (
	// ShapeArgsReply: exactly two parameters, the second a pointer, each of an exported or predeclared type (through
	// one pointer), and one result of the predeclared error type — net/rpc's served method (net/rpc suitableMethods).
	ShapeArgsReply MethodShape = 1 << iota
	// ShapeTypeParams: the signature names a type parameter (of a generic type's method): an instance of the type has
	// the method with the type arguments in its place, so the method may match an interface method of the same name
	// whatever that method's signature (link's generic postings).
	ShapeTypeParams
)

// ScanExports are a unit's declarations as link resolves names to them.
type ScanExports struct {
	Recv    []StrIx    // receiver or owner key text; the parent callable's name for a closure
	Name    []StrIx    // declared name
	Ord     []uint32   // StableKey ordinal
	Key     []KeyHash  // declaration key
	Kind    []DeclKind // declaration kind
	Sub     []uint8    // kind-specific sub-kind
	Params  []uint32   // parameters of a callable
	Results []uint32   // results of a callable
	Flags   []uint32   // Export* flags
}

// Callable flags (link scans, unit directories, the call layer).
const (
	CallableTestFile     uint8 = 1 << iota // declared in a test file
	CallableMain                           // main.main
	CallableInit                           // an init function or a package's initialisation scope
	CallableTest                           // a Test, Benchmark, Fuzz or Example function of a test file
	CallableOutside                        // can be named outside the repository (exported in an importable package)
	CallableValueTaken                     // its value is taken somewhere (a function value, method value or closure)
	CallableNode                           // a call-layer node standing for a dispatch node: its callers call through it; its callees are its candidate set, stored once
	CallableMacroApplied                   // it carries a macro the index does not expand (AttributeMacro: a Rust proc-macro attribute), which may register or call it: its caller set is open (ReasonUnexpandedMacro)
)

// ScanCallables are a unit's callables with bodies.
type ScanCallables struct {
	Key   []KeyHash // declaration key
	Name  []StrIx   // callable name, unique in the unit
	File  []uint32  // file ordinal in the unit
	Row   []uint32  // row of its file's Callables table
	Part  []uint32  // body part holding it
	Line  []uint32  // line of its declaration
	Flags []uint8   // Callable* flags
}

// ScanValues are the callables a unit's fallback nodes may list, by fallback posting key (ValuePostings.Sig), named
// by their symbol: the callables whose value it takes, and, in a language of UnitArityCalls, its methods by name
// (FallbackNameArity: a member call on a value of no established type may run a method of that name).
type ScanValues struct {
	Sig    []KeyHash // the fallback posting key
	Pkg    []StrIx   // import path of the callable
	Recv   []StrIx   // its receiver type name; NoStr for a function
	Name   []StrIx   // its name
	Ord    []uint32  // its StableKey ordinal
	Method []uint8   // 1: a method posted by its name, its value not taken (no ValuesTaken row); 0: a value taken
}

// ScanRefs are what a unit's links depend on beyond itself: the packages its link resolves names in (its touches),
// interfaces it dispatches on, the fallback nodes of its indirect calls.
type ScanRefs struct {
	Touches  []StrIx   // the unit's own import path and the package of every symbol its bodies and declarations name, sorted: link refuses a lookup in a repository package outside them
	IfacePkg []StrIx   // per method value its type's import path
	Iface    []StrIx   // per method value its type's name
	CallSig  []KeyHash // the fallback node keys of its indirect calls, sorted
	// MemberPkg, MemberType and MemberName are the members link may resolve through a named type's method set
	// (import path, owner-qualified type name, member name), sorted: a super call's member on its class's extends
	// base, a method call's member on its receiver type. Such a member may be inherited from a package the unit names
	// nothing of (a base of another module's base); link touches the packages declaring it there too
	MemberPkg  []StrIx
	MemberType []StrIx // per MemberPkg row the type's owner-qualified name
	MemberName []StrIx // per MemberPkg row the member's name
	// OperandCalleePkg, OperandCalleeRecv and OperandCalleeName are the callees of the unit's calls with an operand
	// (receiver, argument or packed element, through its conversions to an interface and its pointers) of a named
	// type of another package, one row per (callee, operand type), sorted; OperandPkg and OperandType are that type
	// (import path, owner-qualified name). A catalogue rule of the callee may have the library call a method on the
	// operand (a callback, a wiring's named method), which link resolves through the type's method set in the package
	// declaring the method, one the unit may name nothing of (an embedded interface's): its touches are completed
	// from these rows and the catalogue (link.scanTouches).
	OperandCalleePkg  []StrIx
	OperandCalleeRecv []StrIx // per OperandCalleePkg row the callee's receiver type name; the empty string for a function
	OperandCalleeName []StrIx // per OperandCalleePkg row the callee's catalogue name
	OperandPkg        []StrIx // per OperandCalleePkg row the operand type's import path
	OperandType       []StrIx // per OperandCalleePkg row the operand type's owner-qualified name
}

// LinkScan is one unit's link scan (section SecLinkScan of a portion blob its scan unit's output names): read by
// the link units touching the unit and by the later link-stage steps.
type LinkScan struct {
	Head        ScanHead        // the unit's identity and digests
	Exports     ScanExports     // its declarations
	Callables   ScanCallables   // its callables with bodies
	ExportNames ScanExportNames // the names its files' modules export its callables under (AttributeExport)
	Values      ScanValues      // the callables whose value it takes
	Refs        ScanRefs        // what its links name beyond itself
	Methods     ScanMethodSets  // its named types' method sets
	Protocols   ScanProtocols   // the callables ops marked OpOverloadable run on values of those types
	Strings     Strings         // the scan's string pool
}

// ScanExportNames are a unit's callables by the names its modules export them under, one row per (callable, name):
// the callable (its ScanCallables row) and one export name ("default" for a default export).
type ScanExportNames struct {
	Callable []uint32 // ScanCallables row
	Name     []StrIx  // the export name
}

// ScanProtocols are the protocol rows of the named types of ScanMethodSets (TypeSurface.Protocols), in
// surface order: per row the type (its ScanMethodSets row), the op kind and sub-kind it implements, the member an
// accessor applies to (its name; NoStr for every member), a conversion's target type key, and the callable that runs
// (its declaration's import path, receiver, name and ordinal: a getter and a setter share a name).
type ScanProtocols struct {
	Type     []uint32  // ScanMethodSets row of the type
	Op       []OpKind  // the op kind implemented
	Sub      []uint8   // its sub-kind; 0 when the kind has none
	Member   []StrIx   // the accessor's member name; NoStr for every member
	To       []KeyHash // OpConvert: the target type's key; zero otherwise
	DeclPkg  []StrIx   // the callable's import path
	DeclRecv []StrIx   // its receiver type name
	DeclName []StrIx   // its name
	DeclOrd  []uint32  // its ordinal among declarations of that receiver and name
}

// ScanMethodSets are the method sets of the named types a unit's type surface lists (its own types and the
// library types its code mentions), in surface order, a type listed twice under one name kept once: per type its
// value and pointer methods, each by (match key, signature key) with the declaration a call dispatched to it
// reaches, a key listed twice in one set kept once.
type ScanMethodSets struct {
	Pkg        []StrIx        // the type's import path
	Name       []StrIx        // its name, qualified by its local owner ("f.pair")
	Flags      []SurfaceFlags // interface, sealed, foreign
	TypeKey    []KeyHash      // its type key (TypeKeys), the key derive across names what a creation creates by
	Decl       []KeyHash      // its declaration key (a library type's: its external key)
	ValueFirst []uint32       // first method row of its value method set
	ValueCount []uint32       // rows of its value method set
	PtrFirst   []uint32       // first method row of its pointer method set
	PtrCount   []uint32       // rows of its pointer method set
	// BasePkg is a class's extends base's import path (NoStr for none): its method sets hold what the unit's surface
	// reached of the chain, and a member they lack is read on through the base's
	BasePkg []StrIx
	// BaseName is the extends base's owner-qualified name (NoStr for none)
	BaseName []StrIx
	Match    []StrIx       // per method row its match key
	Sig      []KeyHash     // its signature key
	Shape    []MethodShape // per method row the shapes its signature has (a framework that finds methods by their shape)
	// Tree is per method row its signature tree (link's sigTree): written out on an interface's method, a pattern on
	// a method whose signature names a type parameter (ShapeTypeParams), NoStr on any other
	Tree     []StrIx
	DeclPkg  []StrIx // import path of the declaration a call dispatched to it reaches
	DeclRecv []StrIx // that declaration's receiver type name
	DeclName []StrIx // that declaration's name
	// ByType is the type rows in (Pkg, Name) order, written once by the scan unit: a link unit finds a type's row
	// in another unit's scan by search (link's memberPackages), never by reading every row
	ByType []uint32
}

// OutputNames name the external declarations of a link output's call rows.
type OutputNames struct {
	Unit []uint32  // row of the output's unit table
	Key  []KeyHash // declaration key
	Recv []StrIx   // receiver type name; NoStr if none
	Name []StrIx   // declared name
	// Overload is the declaration's overload key (Syms.Overload); NoStr when the name is that identity.
	Overload []StrIx
	Tier     []uint8 // Tier*
}

// IndexKeys are posting-list keys with their kind (callee, member, global, type).
type IndexKeys struct {
	Key  []KeyHash // posting key
	Kind []uint8   // Index* key kind
}

// Index key kinds.
const (
	IndexCallee uint8 = iota + 1 // a callable called
	IndexMember                  // a field read or written
	IndexGlobal                  // a package variable read or written
)

// UnitDecls are a unit's declarations by KeyHash with the callable row of each callable (NoIndex otherwise).
type UnitDecls struct {
	Key      []KeyHash // declaration key, sorted
	File     []uint32  // file ordinal in the unit
	Decl     []uint32  // row of its file's Decls
	Callable []uint32  `none:"index"` // unit-wide callable index; NoIndex for another declaration
}

// UnitPostings are a unit's posting lists: key → (callable row, op), sorted by key and kind.
type UnitPostings struct {
	Key      []KeyHash // posting key, sorted
	Kind     []uint8   // Index* key kind
	Callable []uint32  // unit-wide index of the callable holding the op
	Op       []uint32  // the op in that callable's body
}

// DirCallables are a part's callables sorted by name, with their unit-wide index (the call layer's row).
type DirCallables struct {
	Index  []uint32  // unit-wide callable index (the call layer's row)
	Key    []KeyHash // declaration key
	Name   []StrIx   // callable name, sorted
	File   []uint32  // file ordinal in the unit
	Row    []uint32  // row of its file's Callables table
	Line   []uint32  // line of its declaration
	Flags  []uint8   // Callable* flags
	Parent []uint32  `none:"index"` // directory row of the enclosing callable of a closure; NoIndex at top level
}

// OutputLabels are the catalogue labels of a unit's ops: effect kinds, test roles, events.
type OutputLabels struct {
	Callable  []KeyHash      // the op's callable
	Op        []uint32       // the labelled op in that callable's body
	Kind      []LabelKind    // label kind
	Framework []FrameworkID  // the rule's catalogue package
	Rule      []uint32       // the rule's row in its catalogue package
	Compl     []Completeness // Open when the call's callee identity is open (a name only, another stub version)
}

// OutputLookups are the catalogue keys a unit looked up, with the digest of the rules each named (zero: a miss),
// sorted by key: the unit is redone when one of them changes.
type OutputLookups struct {
	Key    []KeyHash // catalogue key looked up, sorted
	Digest []KeyHash // digest of the rules it named; zero for a miss
}

// OutputTags are the struct field tags of the unit's types under keys a catalogue tag rule names.
type OutputTags struct {
	Type      []KeyHash     // the struct's type declaration
	Field     []KeyHash     // the field declaration
	Key       []StrIx       // tag key
	Value     []StrIx       // a name the tag binds: its value up to the first comma; a default (TagDefault): its whole value
	Framework []FrameworkID // the tag rule's catalogue package
	Rule      []uint32      // the rule's row in that package
	Role      []TagRole     // what the tag says of the field (the rule's)
}

// LinkOutputTables are a link unit's variable tables (section SecLinkTables of its portion blob; the unit's output
// is a fixed head naming the blob): its unit table (row 0 its own), call rows, the dispatch nodes they refer to (no
// candidates), the names of the external declarations they reach, its callables, its catalogue lookups, labels, tags.
type LinkOutputTables struct {
	Labels    OutputLabels  // the catalogue labels of its ops
	Lookups   OutputLookups // the catalogue keys it looked up, with their rules' digests
	Tags      OutputTags    // its struct field tags under catalogue tag keys
	Units     LinkUnits     // its unit table: row 0 is its own unit
	Calls     OutputEdges   // its call rows, for the call layer
	Nodes     DispatchNode  // the dispatch nodes its calls refer to (no candidates: the nodes units compute them once)
	Names     OutputNames   // the names of the external declarations its rows reach
	Callables ScanCallables // its callables with bodies
	Strings   Strings       // the tables' string pool
}
