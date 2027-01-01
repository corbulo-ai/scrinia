package model

// MethodPostings are method postings: one row per method of a concrete named type's
// method set, keyed by the digest of the method's (match key, signature key). A link unit writes the rows of its own
// scan's method sets (its method-posting portion, every Owner the unit itself); a merged range part holds the rows
// of every portion with a key in its range. Rows are sorted by Key, then the type's package and name, then Owner (in
// canonical unit order): an interface's implementers are the types present in the postings of every one of its
// methods, found by a k-way intersection of those runs, plus the types whose method set is Open and present in some
// (possible implementers, Implementers.ImplOpen).
type MethodPostings struct {
	Key      []KeyHash // digest of (match key, signature key)
	Match    []StrIx   // the method's match key (the language's)
	Sig      []KeyHash // the method's signature key
	Owner    []uint32  // the unit whose method sets list the type: a row of Units
	Pkg      []StrIx   // the type's package
	Type     []StrIx   // the type's name, qualified by its local owner
	TypeKey  []KeyHash // the type's key (TypeKeys): the implementer a dispatch candidate is for
	TypeDecl []KeyHash // the type's declaration key (in the Owner unit): the implementer an Implementers row names
	Unit     []uint32  `none:"index"` // the unit of the declaration a call dispatched to the method reaches: a row of Units; NoIndex when unresolved
	Decl     []KeyHash // that declaration's key
	Recv     []StrIx   // that declaration's receiver type name
	Name     []StrIx   // that declaration's name
	Ptr      []uint8   // 1 when the method is only in the type's pointer method set
	Open     []uint8   // 1 when the type's method set may hold methods it does not list (SurfaceOpenMethods)
	Tree     []StrIx   // a generic method's signature pattern (ScanMethodSets.Tree); NoStr for any other row
	Units    LinkUnits // the units the rows name
	Strings  Strings   // the string pool
}

// ValuePostings are value postings: one row per callable whose value is taken (called through a function-typed
// value it may be), keyed by its signature key. A link unit writes the callables its bodies take (its value-posting
// portion); a merged range part holds every portion's rows in its range, each (signature, callable key) once: the
// first in canonical unit order. Rows are sorted by Sig, then Unit in canonical order, then Key. The merged parts
// are the generation's value sets (the manifest's value-posting range table): the rows of one key are the values a
// fallback node reading that key selects from (FallbackReads).
type ValuePostings struct {
	Sig     []KeyHash // the fallback posting key: the value's signature key (FallbackSignature), the key of the values taken in a language of UnitArityCalls (FallbackArity), or the method posting key of the method name it has (FallbackNameArity: its values are FallbackArity's)
	Unit    []uint32  // the callable's unit: a row of Units (repository, failed or library)
	Key     []KeyHash // the callable's key
	Units   LinkUnits // the units the rows name
	Strings Strings   // the string pool
}

// ConstPostingKind is what a constant posting row is.
type ConstPostingKind uint8

// Constant posting kinds.
const (
	ConstPostingInvalid ConstPostingKind = iota // zero value; never stored
	ConstType                                   // the type's own row, from the unit declaring it: Compl says whether every constant of the type is in the generation
	ConstMember                                 // a package-level constant declared with the type
)

// ConstPostings are the members of enumeration types (primitive D6): one row per package-level constant whose
// declared type is a named type of the repository, keyed by the type's key, and one row per named type whose
// underlying type is basic, from the unit declaring it, saying whether its constants are all here — ClosedSet when no
// code outside the repository can name the type, Open (OutsideCode) otherwise: another module may declare more. A
// link unit writes its own rows (its portion); a merged range part holds every portion's rows in its range. Rows
// are sorted by Type, then the type's own row, then Unit in canonical order, then Const.
type ConstPostings struct {
	Type    []KeyHash          // the type's declaration key (without a presence condition)
	Kind    []ConstPostingKind // the type's own row, or a member
	Unit    []uint32           // the declaring unit of the row's declaration: a row of Units
	Const   []KeyHash          // ConstMember: the constant's declaration key; the type's key for ConstType
	Compl   []Completeness     // ConstType: whether the members are all here; Exact for a member
	Reason  []Reason           // why Open
	Units   LinkUnits          // the units the rows name
	Strings Strings            // the string pool
}

// NodeRequestKind is what a node request asks for.
type NodeRequestKind uint8

// NodeCall is whether some unit calls through a dispatch node (a RequestCalled row; a structural or fallback node
// always is), and whether some unit takes the node's method as a value (a RequestCalled row under the node's taken
// key: a creation row into the node).
type NodeCall uint8

// Node call statuses.
const (
	NodeCallInvalid NodeCall = iota // zero value; never stored
	NodeNotCalled                   // no unit calls through the node
	NodeCalled                      // some unit calls through the node
	NodeTaken                       // some unit calls through the node, and some unit takes its method as a value: its candidates' caller sets are open (ReasonUsedAsValue)
)

// Node request kinds.
const (
	RequestInvalid    NodeRequestKind = iota // zero value; never stored
	RequestInterface                         // a library interface: one node per method, its implementers joined once
	RequestStructural                        // a structural node (a method of an interface type literal)
	RequestFallback                          // a fallback node (an indirect call's): Basis and Arity say which values it lists
	// RequestCalled states that an interface method's node (a repository or a library interface's) is called: some
	// unit calls through it. Only a called node is a caller of its candidates; no node is built for the request.
	// Under the node's taken key (a digest of the node key) it states that some unit takes the method of an
	// interface-method or structural node as a value: its candidates' caller sets are open (ReasonUsedAsValue).
	RequestCalled
	// RequestVirtual asks for the virtual node of an overridable class method: Pkg/Type the receiver's class, Name
	// and Match the method, Target the method the class's method set names for it (Decl, a declaration key).
	RequestVirtual
	// RequestNominal asks for the DispatchInterface node of a nominal interface's member (model.DeclNominal): Class
	// the interface, Target the member, Pkg/Type/Name naming them. Its candidates are, per instance of a type
	// declaring the interface as a base (directly or through bases) and per implementation of it, the member the
	// linearisation or the implementation gives for Target's slot.
	RequestNominal
	// RequestNominalVirtual asks for the DispatchVirtual node of an overridable member Target of nominal class Class
	// (the receiver's): per instance of Class or of a type inheriting from it, the member first in its linearisation
	// for Target's slot.
	RequestNominalVirtual
	// RequestNominalSuper asks for the DispatchVirtual node of a super call in nominal class Class naming Target (the
	// member next after Class in Class's own linearisation): per instance of Class or of a type inheriting from it,
	// the member first after Class in that instance's linearisation (the language's super).
	RequestNominalSuper
)

// NodeRequests are node requests: the dispatch nodes with no declaring unit that a link unit's calls or method sets
// name (library interfaces, structural and fallback nodes), and the interface-method nodes its calls go through
// (RequestCalled). A link unit writes its own (its node-request portion): every library interface its method sets
// list, whether called or not (the caller sets of its implementers' methods depend on it), the structural and
// fallback nodes it calls through, and the called interface-method nodes; a merged range part holds each request
// key once, the first portion's in canonical unit order. Rows are sorted by Key. A repository interface's nodes are
// not requested: its declaring unit's nodes unit computes them.
type NodeRequests struct {
	Key        []KeyHash         // a library interface: digest of its package and name; a structural node: its key; a fallback node: its fallback key; a called node: its node key
	Kind       []NodeRequestKind // what is requested
	Pkg        []StrIx           // the library interface's package; NoStr otherwise
	Type       []StrIx           // the library interface's name; NoStr otherwise
	Name       []StrIx           // a structural node's method name; a fallback node of basis FallbackNameArity: the member's name; NoStr otherwise
	Match      []StrIx           // a structural node's match key; NoStr otherwise
	Sig        []KeyHash         // a structural node's signature key; zero otherwise
	Compl      []Completeness    // a structural node's completeness as its call sites state it (closed only when the language states the method sealed)
	Reason     []Reason          // why that set is open
	Seal       []StrIx           // a closed structural node's sealing package (Syms.Seal): only a failure of one of its units opens the node; NoStr otherwise
	Methods    []Span            // a library interface's methods: a run of the M columns
	MName      []StrIx           // per interface method its name
	MMatch     []StrIx           // its match key
	MSig       []KeyHash         // its signature key
	MTree      []StrIx           // its signature tree (ScanMethodSets.Tree)
	Structural []uint8           // a library interface: 1 when its language satisfies it by method set (SurfaceStructural); 0 otherwise
	Class      []KeyHash         // a virtual or nominal node's class (interface) declaration key; zero otherwise
	Target     []KeyHash         // a virtual or nominal node's target method declaration key; zero otherwise
	Basis      []FallbackBasis   // a fallback node's basis; FallbackInvalid otherwise
	Arity      []uint32          // a fallback node of basis FallbackArity or FallbackNameArity: the call's argument count; 0 otherwise
	Strings    Strings           // the string pool
}

// NodePortion is a set of dispatch nodes with their candidates: a declaring unit's node portion (the nodes of the
// methods of every repository interface it declares, written by its nodes unit) or a node range part (the nodes of
// the requests in one key range of the merged node requests). Nodes are sorted by Key. Its candidate sub-portions
// list, per repository unit with candidates, those candidates by callable key: the unit's calls unit reads its own
// to write the node → candidate caller rows and the caller sets an open interface opens, never the rest. A fallback
// node has no candidate and no sub-portion row: Reads lists the value-posting keys its rule selects from.
type NodePortion struct {
	Units        LinkUnits          // the units the candidates name
	Nodes        DispatchNode       // the nodes, sorted by key
	Called       []NodeCall         // per node whether some unit calls through it, and whether some unit takes its method as a value
	Candidates   DispatchCandidates // their candidate sets, each stored once
	Lookups      OutputLookups      // the catalogue keys the candidates' rules were looked up under, with their digests
	CandRecv     []StrIx            // per candidate its declaration's receiver name
	CandName     []StrIx            // per candidate its declaration's name
	SubUnit      []uint32           // the repository units with candidates, rows of Units in canonical unit order
	SubSpan      []Span             // per such unit its run of the Sub columns
	SubKey       []KeyHash          // per sub-portion row a candidate callable's key, sorted within its unit's run
	SubNode      []uint32           // its node's row of Nodes
	Implementers Implementers       // the contracts satisfied by method set the portion's interface nodes are of, with their implementers
	Reads        FallbackReads      // the value-posting keys the portion's fallback nodes read
	Strings      Strings            // the string pool
}

// Implementers are the contracts a language satisfies by method set (SurfaceStructural interfaces), each with its
// implementer types once and its subtype set's completeness (F4'): stored where the implementer sets are
// computed (the nodes step), beside the nodes of the contract's methods. A contract with no method has no node and no
// implementer row: every type satisfies it (ReasonByShape).
type Implementers struct {
	Unit     []uint32  // the contract's declaring unit: a row of the portion's Units
	Decl     []KeyHash // the contract's declaration key
	Reason   []Reason  // why its subtype set is open (OutsideCode, ByShape, InternalFailure); ReasonInvalid: closed
	Impl     []Span    // its implementers: a run of the Impl columns
	ImplUnit []uint32  // an implementer type's declaring unit: a row of Units
	ImplDecl []KeyHash // its declaration key
	ImplType []KeyHash // its type key (TypeKeys)
	ImplPtr  []uint8   // 1: only a pointer to it implements the contract
	// ImplOpen 1: the type may implement the contract — its method set holds some of the contract's methods and may
	// hold the others (SurfaceOpenMethods); the contract's Reason is then never closed
	ImplOpen []uint8
}

// HierarchyKind is what a hierarchy posting row states.
type HierarchyKind uint8

// Hierarchy posting kinds.
const (
	HierarchyInvalid  HierarchyKind = iota // zero value; never stored
	HierarchyContract                      // a declared class or contract (Key) and its subtype set's completeness (Reason; ReasonInvalid: closed); NoBody 1 when a nominal type is never instantiated itself (an interface, an abstract type)
	HierarchySub                           // a type (Sub) inheriting from Key: an EdgeTInherits row ordered by its base
	HierarchyMethod                        // a method (Sub = Key) its class (Owner) declares; NoBody 1 when it has no body
	HierarchyOverride                      // a method (Sub) of class Owner overriding Key: an EdgeTOverrides row ordered by the method it replaces
	HierarchyComputed                      // Key zero: a class (Sub) whose base is computed at run time, which may inherit from any class; Key a class: its value is taken (Reason UsedAsValue, Sub zero), so a class computed from it may inherit from it; Key a method: code replaces it at run time (Reason DynamicCode, Sub zero: a write below its class's value, X.prototype.m = f)
	// HierarchyBase is a declared base (Sub) of nominal type Key (model.DeclNominal), at position Order among Key's
	// bases (its Extends rows in the language's precedence, then its Implements rows): the input of Key's
	// linearisation (C3). Reason states why the base's own bases and members are not known (a base outside the
	// repository, or one whose type could not be established); ReasonInvalid otherwise.
	HierarchyBase
	// HierarchyMember is a member (Key) of nominal type or implementation Owner and the match key it is found by in
	// any type's slots (Sub: a digest of its name and parameter types, data locations aside; of its name only for an
	// implementation's member, which replaces the base member of its name). NoBody 1 when it has no body.
	HierarchyMember
	// HierarchySlot is a member (Sub) that nominal type or implementation Owner declares under a slot (Key: a digest
	// of Owner and the member's match key, HierarchyMember's Sub). NoBody 1 when it has no body.
	HierarchySlot
	// HierarchyImpl is an implementation (Sub: the key of the DeclBase row naming its type by Recv) of nominal type
	// Key: its instances run, per member of Key, the member whose Parent is that row with the member's name, else
	// Key's own (a default body).
	HierarchyImpl
	// HierarchyHidden is a unit (Unit) whose files hold code that may declare types, methods or implementations the
	// index does not see (a file-level not-modelled record leaving model.LayerDecl open: an unexpanded macro, a syntax
	// gap; Key and Sub zero), with its reason: any nominal or class type that code of Unit's language can name may have
	// subtypes or implementations there, so no nominal or virtual node of such a type is closed, and a type of Unit's
	// package may have methods there, so no node of an interface sealed to that package is closed. Code of another
	// language declares none (a C file no Java subtype), nor code of another package a method of the package's types.
	HierarchyHidden
	// HierarchyBefore is a base as HierarchyBase states one, whose members stand before Key's own (BasePrepends): in Key's linearisation it and
	// its own bases come first, and Key after them.
	HierarchyBefore
)

// HierarchyPostings are hierarchy postings: the type relation rows a link unit writes, ordered by
// the declaration they lead to — a base's subclasses, a method's overrides — with each declared contract's subtype
// set completeness and each class method's own row. A link unit writes its own (its portion); a merged range part
// holds every portion's rows in its range. Rows are sorted by Key, then Kind, then Unit in canonical order, then Sub.
// A virtual node's candidates are read from them generation-wide (the subclasses of a class are in any unit).
type HierarchyPostings struct {
	Key     []KeyHash       // the base, contract or replaced method's declaration key; zero for a HierarchyComputed row of a computed base
	Kind    []HierarchyKind // what the row states
	Unit    []uint32        // the unit declaring Sub (HierarchyContract: Key): a row of Units
	Sub     []KeyHash       // the subtype or method; Key for HierarchyContract
	Owner   []KeyHash       // HierarchyMethod, HierarchyOverride, HierarchySlot: the class declaring Sub; HierarchyMember: the type declaring Key; zero otherwise
	NoBody  []uint8         // HierarchyMethod, HierarchyOverride, HierarchySlot: 1 when Sub has no body (abstract); HierarchyMember: when Key has none; HierarchyContract: 1 when the nominal type Key is never instantiated itself
	Hides   []uint8         // HierarchyOverride: 1 when Sub's class (Owner) declares Key's member without one of Key's kind (an accessor half): Sub replaces nothing, and an instance of Owner runs no code where Key would run (ReasonAccessorHalfHidden); 0 otherwise
	Reason  []Reason        // HierarchyContract: why the subtype set is open; HierarchyBase, HierarchyBefore: as it states; HierarchySub, HierarchyImpl: why the language does not establish the relation (its base row is Open); ReasonInvalid otherwise
	Order   []uint32        // HierarchyBase, HierarchyBefore: the base's position among Key's bases; HierarchyContract: 1 where its bases are mixed in (DeclMixesIn); 0 otherwise
	TypeKey []KeyHash       // HierarchyContract of a class: the class's type key (TypeKeys), the implementer a virtual node's candidate is for; zero otherwise (a contract's row: no instance is of it alone)
	Units   LinkUnits       // the units the rows name
	Strings Strings         // the string pool
}

// ValuesTaken are the repository callables a link unit takes as values (called through a function-typed value they
// may be), by the unit declaring them: rows sorted by Target in canonical unit order, then Key. A value taken
// writes no links row, so the incoming directory lists the taking unit for these rows too; the target's calls unit
// reads its rows and opens those callables' caller sets (UsedAsValue).
type ValuesTaken struct {
	Target  []uint32  // the callable's unit: a row of Units
	Key     []KeyHash // the callable's key
	Units   LinkUnits // the units the rows name
	Strings Strings   // the string pool
}

// PortionDigests are a link unit's portions' cumulative row digests, one column per merged structure (method postings,
// value postings, node requests, index keys), each one entry longer than its rows: entry i is the lane-wise sum
// (64-bit lanes, modulo 2^64) of the canonical digests of rows [0, i). The digest of rows [lo, hi) of a range is
// entry hi minus entry lo, read without reading a row: a merge range's key holds it, so planning reads two entries per
// portion and range, and a reused portion's rows are never re-read.
type PortionDigests struct {
	Methods   []KeyHash // of the method postings
	Values    []KeyHash // of the value postings
	Requests  []KeyHash // of the node requests
	Index     []KeyHash // of the index keys
	Hierarchy []KeyHash // of the hierarchy postings
	Layouts   []KeyHash // of the layout postings
	Consts    []KeyHash // of the constant postings
}

// LayoutPostings are what types hold in place, by type key (primitive T5; the unit fragments' TypeLayouts as a
// posting): one row per (type, member), a member being a type the type's values hold inside themselves, directly. A
// type that holds none has one row with the zero Member. Reason is the type's (the same on each of its rows):
// ReasonInvalid when its rows are every type it holds in place, else why they are not (a member's type could not be
// established; a generic type not instantiated). A link unit writes its unit's rows (its layout portion); a merged
// range part holds every portion's rows in its range, each (type, member) once: the first in canonical unit order.
// Rows are sorted by Type, then Member. Whether a value of A may be inside a value of B is closed by lookups of B's
// rows, then its members', each bounded by one type's direct members; a type with no row may hold anything.
type LayoutPostings struct {
	Type   []KeyHash // the type's key, as bodies key it
	Member []KeyHash // a type it holds in place; the zero key on the one row of a type that holds none
	Reason []Reason  // why the type's rows are not its whole layout; ReasonInvalid when they are
}
