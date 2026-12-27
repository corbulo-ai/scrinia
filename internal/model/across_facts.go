package model

// AcrossFacts are one function's facts of derive across: computed from its own body, its
// derived facts, link's rows of its calls and the catalogue rules of its library callees, never from another
// function's facts. They are stored per body in its part's across blob.
type AcrossFacts struct {
	Head          AcrossHead          // status and work
	Gaps          AcrossGaps          // the calls and opaque ops whose code the index has no facts of
	Partitions    AcrossPartitions    // the memory variables its accesses touch
	MemMerges     AcrossMemMerges     // its memory merges
	MemIn         AcrossMemIn         // the memory merges' inputs
	Hops          AcrossHops          // per read and variable it uses, the nearest memory node
	Prev          AcrossPrev          // per definition and variable it defines, the memory node before it
	Calls         AcrossCalls         // per other-code op, the set of variables written since the other-code node before it, with their nodes
	CallSets      SetTable            // the call sets: tries over CallPairs rows
	CallPairs     AcrossCallPairs     // the (variable, node) members of the call and exit sets
	Exits         AcrossExits         // per exit join, the set of every written variable's node there
	Objects       ObjectTable         // the objects its origins name
	Sets          SetTable            // its interned origin sets
	Origins       AcrossOrigins       // per base operand of an op, the objects the value can be
	Resolve       AcrossResolve       // per indirect call, the kinds of origin of its callee value
	FuncValues    AcrossFuncValues    // per indirect call, the callable values made in the function its callee value can be
	Returns       AcrossReturns       // per return exit and result slot, the objects the returned value can be
	Reads         AcrossReads         // per reading op, how much of the truth its rows are
	Closed        AcrossClosed        // the def→use rows derive per function left Open that the rows close
	Narrow        AcrossNarrow        // the dispatched calls whose receiver is only objects this function creates
	CalleePanics  AcrossCalleePanics  // the library calls whose callee's rule states it may panic
	NoUnwind      AcrossNoUnwind      // the operands whose code, when it runs, raises nothing into the function
	Values        AcrossValueClasses  // the value classes: the ops computing one value in one activation
	Library       AcrossLibrary       // per library call with a rule, the rule's hops at the call
	LibFacts      AcrossLibraryFacts  // per library call with a rule that states facts, the facts at the call
	FactConds     AcrossFactConds     // the conditions of the library facts
	Effects       EffectOperands      // the roles of the operands of effect calls
	Access        EffectAccesses      // which way the effect of a directional label moves data at a call, where a rule decides it
	Events        AcrossEvents        // the concurrency events of its ops: the catalogue's at library calls, the language's own
	Wiring        AcrossWiring        // the wiring items: routers, routes, groups, mounts, middleware, registrations
	WiringMerges  AcrossWiringMerges  // the joins of the registration order
	WiringMergeIn AcrossWiringMergeIn // their inputs
	Strings       Strings             // the string literals of the library facts and the paths of the wiring items
	Paths         AcrossAccessPaths   // per field access, the value it is reached from and the fields on the way
}

// AcrossAccessPaths are, per field or element read, address or write op in op order, the storage it names split at its root:
// the value the chain of field and element reads and addresses below it starts from (Root: a value of the body, op or
// derived; a package variable's address or read, a parameter, a call's result, …) and the steps outward from it, the
// root's own first: a field step by its name, an element step by its key operand (positions[who].amount: root
// positions' base, steps positions, [who], amount). A chain rooted at a local's address states none: the local's
// storage is no value of the body.
type AcrossAccessPaths struct {
	Op     []OpIx   // the field or element read, address or write
	Root   []uint32 `none:"index"` // the value the chain starts from
	Fields []Span   // its run of steps: of Field and Key alike
	Field  []StrIx  // per step, the field's name, in Strings; NoStr for an element step
	Key    []uint32 `none:"index"` // per step, the element step's key operand (a value of the body); NoIndex for a field step
}

// AcrossHead is the facts' status and the work they cost.
type AcrossHead struct {
	Status DeriveStatus // Complete, or Absent (Reason, Limit) when the derived facts are absent or its group failed
	Reason Reason       // Absent: why (derive's reason, ReasonBudget, ReasonInternalFailure)
	Limit  uint8        // ReasonBudget: the capacity limit reached
	Work   uint64       // work units the function's derivation charged; ReasonBudget: those its group charged when it stopped
}

// AcrossGaps are the calls and opaque ops of the function whose code the index has no facts of: an open call
// (link's Open row naming its callee), a library callee no catalogue rule describes, an opaque op, an await of a value
// typed a promise and not decided one (UncheckedType: a thenable's then may give its value). An open dispatch node is
// link's row, not a gap.
type AcrossGaps struct {
	Op     []OpIx    // the call, opaque op or await
	Reason []Reason  // why there are no facts of its code
	Callee []KeyHash // the callee's key (link's row's); zero for an opaque op and an await
}

// PartitionKind is what a memory variable is keyed by: the static key of an
// access (a field, an element, map or channel element type, a dereferenced type), or a cross-key or other-code
// variable.
type PartitionKind uint8

// Partition kinds.
const (
	PartitionInvalid      PartitionKind = iota // zero value; never stored
	PartitionField                             // a field's cells: Key is the field's key
	PartitionElem                              // collection elements: Key is the element type's key (no type's in a language of UnitUntypedElems)
	PartitionMapVal                            // map values: Key is the value type's key
	PartitionMapKey                            // map keys: Key is the key type's key
	PartitionDeref                             // whole cells (what a pointer points at, a local's storage, a package variable): Key is the type's key
	PartitionChanElem                          // channel elements: Key is the element type's key
	PartitionPointerStore                      // stores through a pointer of a cell type: Key is the cell type's key; field and element reads use it
	PartitionFieldStore                        // field and element writes of a cell type: Key is the cell type's key; loads use it
	PartitionOtherCode                         // code this function does not see (calls, ops not modelled, synchronisation points): Key is zero
	PartitionPartWrite                         // writes of a cell whose outermost object is not known (through a pointer, a slice or a map): it may sit inside any aggregate; whole reads of aggregates use it; Key is zero
	PartitionWholeWrite                        // writes of a whole aggregate: a pointer may point inside it; field and element reads, loads and whole reads of aggregates use it; Key is zero
)

// PartitionFlavor is which accesses of a key's cells a variable stands for.
type PartitionFlavor uint8

// Partition flavours.
const (
	FlavorInvalid PartitionFlavor = iota // zero value; never stored
	FlavorCell                           // a cell holding no cells below it (and the cross-key and other-code variables)
	FlavorWhole                          // whole aggregates under the key: written by a whole write, read by a part read below it
	FlavorPart                           // parts of aggregates under the key: written by a part write, read by a whole read
)

// MemNodeKind is what a memory node is: the entry, a definition at an op, or a merge.
type MemNodeKind uint8

// Memory node kinds.
const (
	MemInvalid MemNodeKind = iota // zero value; never stored
	MemEntry                      // the state at entry: no definition of this function reaches
	MemDef                        // a definition at an op: Ref is the op
	MemMerge                      // a memory merge: Ref is its MemMerges row
)

// AcrossPartitions are the memory variables of the function's accesses, in first-use order.
type AcrossPartitions struct {
	Kind   []PartitionKind   // what the variable is keyed by
	Key    []KeyHash         // its key (the field or type key its kind names; zero for other code)
	Flavor []PartitionFlavor // which accesses it stands for
	Owner  []uint32          `none:"index"` // the object of a private variable; NoIndex for the shared variable
}

// AcrossMemMerges are the memory merges (pruned memory SSA over the variables): per row its block, its variable and
// its inputs.
type AcrossMemMerges struct {
	Block     []BlockIx     // the block the merge is placed at; NoBlock for a merge at the exit join (AcrossExits)
	Partition []uint32      // Partitions row
	In        []Span        // its run of MemIn, one per predecessor
	Other     []MemNodeKind // the other-code node at its block's start: the block's other-code merge, else the node reaching it
	OtherRef  []uint32      // that node's MemDef op or MemMerges row; 0 for MemEntry
}

// AcrossMemIn are memory merge inputs: the predecessor and the memory node reaching the merge from it.
type AcrossMemIn struct {
	From []BlockIx     // the predecessor block
	Kind []MemNodeKind // the kind of memory node reaching the merge from it
	Ref  []uint32      // MemDef: the op; MemMerge: the MemMerges row; 0 for MemEntry
}

// AcrossHops are a read's memory rows: per reading op, per variable it uses, the nearest memory node reaching it. Its
// own variable comes first and is always stored; a variable it also uses (a container, a cross-key or other-code
// variable) only when its node is not the entry. A memory node is (op, variable): no op defines one variable twice.
// A row is definite when its node is a write whose base origin set is the read's, that set is one object standing
// for one run-time object, the key is not element-like, and both are cells or both are aggregates;
// otherwise it is possible.
type AcrossHops struct {
	Use       []OpIx        // the reading op
	Partition []uint32      // Partitions row
	Kind      []MemNodeKind // the node reaching the read
	Ref       []uint32      // MemDef: the op; MemMerge: the MemMerges row; 0 for MemEntry
	Definite  []uint8       // 1 when the row is definite, 0 when it is possible
	Given     []uint8       // on an OtherCode row, how the read's base is exposed there only because it was given (GivenOnly, GivenOthers); 0 otherwise
	ByNode    []uint32      // the rows in (Kind, Ref, Partition) order: the reads a memory node reaches are a run
}

// AcrossPrev are a definition's memory rows: per defining op (a write, an other-code op), per variable it defines,
// the memory node reaching it before it; per write, the other-code node reaching it when it is not the entry (its
// position among other code), and per whole or part write the other flavour's node of its key reaching it when that
// is not the entry (both Order rows). An other-code op's call rows are its call set (AcrossCalls).
type AcrossPrev struct {
	Def       []OpIx        // the defining op
	Partition []uint32      // Partitions row
	Kind      []MemNodeKind // the node before it
	Ref       []uint32      // MemDef: the op; MemMerge: the MemMerges row; 0 for MemEntry
	Strong    []uint8       // 1 on a write's own-variable row when the write replaces its cell: its base set is one single object and its key is not element-like
	// Order is 1 on a row that only places the op on the variable's chain, the op defining no such variable: a
	// write's position among other code, the other flavour's node of a whole or part write's key. Nothing the op
	// stores is in such a row's node. Empty in a generation written before it was stored.
	Order  []uint8
	ByNode []uint32 // the rows in (Kind, Ref, Partition) order: the definitions a memory node comes before are a run
}

// AcrossCalls are the call rows (spec 3 A1): per other-code op (in op order) whose call set is not empty, the set of
// (variable, node) pairs it sees: each variable a write defined since the other-code node before the op on some path,
// with the variable's node at the op (the write, or the merge after it). Calls that see the same writes name one set.
type AcrossCalls struct {
	Op  []OpIx  // the other-code op
	Set []SetID // its CallSets set
}

// AcrossExits are the exit rows (spec 3 A3): per exit join (Block NoBlock: the join of the reachable return exits,
// the recovered-return block's included, each taken after its cleanup op), the CallSets set of (variable, node) pairs there: every shared variable
// whose node is not the entry, the other-code variable, and the variables of each private object a returned value
// may be. A variable the exits reach with different nodes maps to its merge at the join: a MemMerges row with Block
// NoBlock whose inputs come From each exit block.
type AcrossExits struct {
	Block []BlockIx // NoBlock: the normal exit join
	Set   []SetID   // its CallSets set
}

// AcrossCallPairs are the members of the call and exit sets, each (variable, node) once.
type AcrossCallPairs struct {
	Partition []uint32      // the variable: a Partitions row
	Kind      []MemNodeKind // its node at the calls whose set holds the pair: MemDef or MemMerge
	Ref       []uint32      // MemDef: the write op; MemMerge: the MemMerges row
	ByNode    []uint32      // the rows in (Kind, Ref, Partition) order: the pairs naming one node are a run
}

// ObjectKind is how an object enters the function: created here,
// given by a caller, given by a callee, read from state, or an aggregate held in place inside another object.
type ObjectKind uint8

// Object kinds.
const (
	ObjInvalid  ObjectKind = iota // zero value; never stored
	ObjAlloc                      // created by an allocation op (a composite literal, new, make, a channel, an aggregate constant, a fresh conversion, an append's new array): Op is the op
	ObjStorage                    // the storage of a local that is a cell (address taken, captured, or of aggregate type): Op is the local's declaring op
	ObjClosure                    // the closure an OpClosure creates: Op is the op
	ObjFunction                   // a function as a value: Op is the first op naming it in its form (a function, or a method expression)
	ObjGlobal                     // a package variable's storage: Op is the first op naming it
	ObjParam                      // what a parameter or the receiver points to: Op is its OpParam
	ObjCapture                    // a captured variable's cell, or what a by-value capture points to: Op is its OpCaptureIn
	ObjResult                     // what a call's result, or a value another code hands this function at an op, points to: Op is the call, the OpExtract of its slot, the OpCatch receiving a caught value, or the OpAwait / OpYield receiving a settled or resumed value
	ObjRead                       // what a pointer-like read of a cell gives that this function did not write: Op is the first read with its base object, key and memory nodes
	ObjInterior                   // an aggregate held in place, or a field's or element's address: Op is the first op reaching it from its parent by its key
	ObjBound                      // a method value: the method bound to its receiver when the value is made; Op is its OpFuncRef
	ObjUnbound                    // a method read as a value with no receiver bound (FuncRefUnbound); Op is its OpFuncRef
)

// ObjectFlags describe an object; they only grow while the function is analysed.
type ObjectFlags uint8

// Object flags.
const (
	ObjSingle  ObjectFlags = 1 << iota // the object stands for one run-time object per activation
	ObjGiven                           // its cells may hold what this function did not write
	ObjExposed                         // other code may reach it: it was ever given to a call, an op not modelled, a channel, a package variable, a closure or an exposed or given object
	ObjPrivate                         // created here, never exposed and never one of several members of an access's base: its cells are variables of its own (Partitions.Owner)
	ObjFresh                           // a call's result its library rule says is fresh (catalog.Result.Fresh): made at the call, so no object the function names before it is the same; its cells still hold what the library wrote
	ObjCopied                          // a copy of it (an aggregate held in place) was handed to other code or stored into an object other code may read: what its cells point to is reachable from there, its own cells are not (no address of it was handed on by the copy)
)

// ObjectInit is what an object's cells hold when it enters the function, before any write of this function, decided from the op creating it.
type ObjectInit uint8

// Object inits.
const (
	ObjectInitInvalid ObjectInit = iota // zero value; never stored
	InitGiven                           // not created here: its cells hold what other code put there
	InitZero                            // created with every cell zero (a cell no write of its op states is zero)
	InitWritten                         // created with every cell written by its op or the ops building it, or with no cell
	InitOperand                         // created as a copy of its op's operand A (an aggregate boxed into an interface)
	InitParent                          // an aggregate held in place: its cells are its parents' cells
)

// ObjectTable is the objects one function's origins name, each once. An object is named by the op through which it
// enters the function.
type ObjectTable struct {
	Kind    []ObjectKind    // how it enters
	Op      []OpIx          // the op naming it (see ObjectKind)
	Flags   []ObjectFlags   // what it stands for
	Init    []ObjectInit    // what its cells hold when it enters
	Parent  []SetID         // ObjInterior, ObjRead: the origin set of the base it is reached from; NoIndex for any other kind
	KeyKind []PartitionKind // ObjInterior, ObjRead: the kind of the key it is reached from its parents by; PartitionInvalid otherwise
	Key     []KeyHash       // ObjInterior, ObjRead: that key (a field's, element's, dereference's), as its variables name it; zero otherwise
	// Type is the type key of what the object is, where the function's stored facts say it (TypeWhy ReasonInvalid):
	// what a creation makes, what a parameter, capture or result of pointer type points at (a collection, function or
	// named value: its own type), the type a state read's cell holds or points at, an aggregate held in place. The
	// zero key with TypeWhy ReasonMissingType when they do not: what an interface holds, a type parameter, a type
	// that could not be established.
	Type    []KeyHash
	TypeWhy []Reason // ReasonInvalid: Type is known; else why it is not
}

// SetID is an origin set's row in its record's SetTable.
type SetID uint32

// SetTable holds a record's origin sets as hash-consed big-endian Patricia tries over Objects rows: a node is a leaf
// (one Objects row) or a branch (the bits its keys share above its branching bit, and its two sides: keys with that
// bit clear, then set). Equal subtrees are one node, so a set is its root and the same set is always the same
// structure; nodes come before the branches holding them. There is no size limit. A set with a reason is Open (the
// value passed through an op that is not modelled; Reason says why; it has no root). The empty set and an Open set
// are distinct rows.
type SetTable struct {
	Key    []uint32 // per node: a leaf's Objects row; a branch's shared bits
	Bit    []uint32 // per node: a branch's branching bit; 0 for a leaf
	Left   []uint32 `none:"index"` // per node: a branch's side with the bit clear; NoIndex for a leaf
	Right  []uint32 `none:"index"` // per node: a branch's side with the bit set; NoIndex for a leaf
	Root   []uint32 `none:"index"` // per set: its root node; NoIndex when it has no members
	Reason []Reason // per set: ReasonInvalid when it is exactly its members; otherwise why it is Open
}

// AcrossOrigins are the origins of the values ops reach memory or other code through, in op order: the base of
// every access (operand 0 of a place access: the local's or package variable's storage), a call's callee value,
// receiver and arguments that may hold a pointer, a channel op's channel, a closure's captured locals, the operands an
// op may run code of their own for, and the own value of an op that is itself an object (OperandSelf). BySet is the second order: the rows by (Set, Op, Operand), so the accesses and calls that may receive an
// object are the runs of the sets containing it.
type AcrossOrigins struct {
	Op      []OpIx          // the op
	Operand []uint32        // which operand: 0, 1, 2 for A, B, C; 3+i for Extra[i]; OperandSelf for the op's own value
	Set     []SetID         // the objects the operand's value can be (for a place: the storage it names)
	Before  []ExposureState // how those objects stood before the op (for a call's operand: at the hand-over)
	Copy    []uint8         // 1 when the operand is a copy of an aggregate read in place: Set is the object the value was read from, and no address of it is handed on
	BySet   []uint32        // the rows in (Set, Op, Operand) order
}

// OperandSelf is the Origins operand of a row for an op that is itself an object: an aggregate read (its cell's
// object), a field's, element's, local's or package variable's address, an append, a fresh conversion.
const OperandSelf uint32 = NoIndex

// AcrossReturns are the origins of the values the function returns, per reachable return exit (in block order) and
// result slot whose value may hold a pointer or is an aggregate held in place: what a caller's result object given
// by this function can be.
type AcrossReturns struct {
	Block  []BlockIx       // the block whose exit returns
	Slot   []uint32        // the result slot
	Set    []SetID         // the objects the returned value can be
	Before []ExposureState // how those objects stood at the return
}

// Values of AcrossHops.Given: the read's base holds no object this function exposed before the read.
const (
	GivenOnly   uint8 = 1 // no op of this function handed on a given object before the read
	GivenOthers uint8 = 2 // ops handed given objects on before the read, but none handed on or stored the base's own object (one object given by a caller or a callee)
)

// ExposureState is how the objects of an origin set stood before an op: for a call's
// operand, what this function had already let other code reach when it hands them on.
type ExposureState uint8

// Exposure states.
const (
	ExposureInvalid ExposureState = iota // zero value; never stored
	ExposureNone                         // every member was created here and none was exposed before the op
	ExposureGiven                        // no member was exposed by this function before the op; some member was given by a caller or a callee
	ExposureHere                         // some member was exposed by this function before the op, read from state or a package variable, or the set is Open
)

// AcrossReads are, per reading op in op order, how much of the truth its memory rows are: Exact when
// its own row is a definite write and every other variable it uses reaches it and the write through the same node;
// Open when its base's origin set is Open (Reason); otherwise a closed set of candidates, the entry included.
type AcrossReads struct {
	Op     []OpIx         // the reading op
	Compl  []Completeness // Exact, ClosedSet or Open
	Reason []Reason       // Open: the base set's reason; ReasonInvalid otherwise
	Hops   []Span         // its run of Hops
}

// AcrossClosed are the def→use rows derive per function left Open whose use the memory rows close (a read here
// that is not Open): the use, the reason it was Open, and its run of Hops. One row per (use, reason), in use order.
type AcrossClosed struct {
	Use  []OpIx         // the use op derive per function left Open
	Was  []DefUseReason // the reason it was Open
	Hops []Span         // its run of Hops
}

// AcrossNarrow are the calls through a dispatch node whose receiver's origins are closed and only objects this
// function creates or the storage of its locals: the call's candidates are narrowed to those objects'
// types. Per call in op order its run of Type: the distinct type keys, in byte order.
type AcrossNarrow struct {
	Op    []OpIx    // the call
	Types []Span    // its run of Type
	Type  []KeyHash // the type key of what a creation site creates or a local's storage holds
}

// AcrossCalleePanics are the live library calls whose callee's catalogue rule states it may panic (a summary's
// Panics: Option::unwrap, slice indexing through Index::index), in op order, one row per call with the first rule
// stating it: the call may raise what the callee raises, where the op's own MayPanic marks only what the language
// raises at it.
type AcrossCalleePanics struct {
	Call      []OpIx        // the call
	Framework []FrameworkID // the catalogue package of the rule stating it
	Rule      []uint32      // its number in it
}

// AcrossNoUnwind are the operands of the function whose code, when it runs, raises nothing into the function, in
// (Op, Slot) order: a library call's operand whose function or method the call invokes (an AcrossLibrary EndCallback
// or EndMethod row) and whose raise the call's rule does not let leave the call (no EndCallbackResult row with
// LibRaised from it: the library runs it after the call returns, stops it — catalog's Entry.Catches —, or puts it
// in a declared cell), at Slot its operand slot; and a value made by Op every use of which is such an operand (read
// for a function value: a link row with AuxCreation from Op), at Slot NoIndex. A function value used anywhere else may be called while the function runs, its raise
// unwinding through that call. A spawn's raise stays in its goroutine by the call row's own AuxSpawn, not here.
type AcrossNoUnwind struct {
	Op   []OpIx   // the library call, or the op making the function value
	Slot []uint32 `none:"index"` // the library call's operand slot; NoIndex for a function value
}

// ResolveKinds are the kinds of origin of an indirect call's callee value: whether some origin is a
// callable value made in the function (each one an AcrossFuncValues row), and how every other origin reaches it.
type ResolveKinds uint16

// Resolve kinds.
const (
	ResolveLocal   ResolveKinds = 1 << iota // a callable value made in the function: a closure, a function or method expression, a bound or unbound method value
	ResolveLibrary                          // the result of a call of a library callee
	ResolveParam                            // a parameter or the receiver, or what one points to
	ResolveCapture                          // a captured variable, or a read of a captured cell
	ResolveStorage                          // a read of a cell of the function's own (a local's storage, an object made here) that other code may have changed
	ResolveResult                           // the result of a call of a repository callee, or of another indirect call
	ResolveField                            // a field read
	ResolveGlobal                           // a package variable, or a read of one
	ResolveElement                          // an element, map value or channel element read
)

// AcrossResolve is, per live indirect call (a call or a range over a function whose callee value is no function
// reference or closure) in op order, the kinds of origin of its callee value. An Open origin set, or a member no hop
// continues (an object made here that is no callable value), is Open with Reason; the kinds still name every other
// member.
type AcrossResolve struct {
	Call   []OpIx         // the call or iteration op
	Kinds  []ResolveKinds // the kinds of its callee value's origins
	Reason []Reason       // ReasonInvalid: the kinds are every origin; otherwise why some origin is not known
}

// AcrossFuncValues are the indirect calls' rows to the callable values made in the function that their callee value
// can be (ResolveLocal), in (call, made) order: one row per call and value. Publication joins each to link's creation
// row of Made, which names the callable.
type AcrossFuncValues struct {
	Call []OpIx // the call or iteration op
	Made []OpIx // the op making the value: an OpClosure, or an OpFuncRef of a function, method expression, bound or unbound method value
}
