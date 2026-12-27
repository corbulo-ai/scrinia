package model

// SyncRecord is the generation's sync run (the closer run folded in), decided over the
// held generation once when it is published and stored as a named record under its manifest address
// (store.GenSyncName). Callables are call-layer nodes, ops rows of their callable's body; an object (a Root row) is
// the op making it, or the field or package variable it is read from, named by its link declaration key.
//
// The closer (the Send columns): a send's channel and every close's channel are followed back to their origins (the
// channels made, and the fields and package variables they are read from); a send whose origins one close's origins
// share may meet a closed channel (Closed 1); a send none does, whose origins are all known, whose channel no close
// of an unknown channel of its element type and no call into code the index has no facts of may receive, meets none
// (Closed 0, Why ReasonInvalid: SendOnClosed is not one of its panics); any other send's closer is not known
// (Closed 0, Why the reason).
//
// The objects (the Ev columns): per event row of every function with facts (AcrossFacts.Events), the objects its
// operand may be, by the same follow: its roots (the op making the object, or the field or package variable it is
// read from) with their grain, and EvWhy ReasonInvalid when the roots are all of them (decided), else why not.
//
// The held locks (the Held and Entry columns): per access of shared state (a field, package variable or element
// read or write, a removal) the locks every path from the function's entry to it holds — taken by a lock event of a
// decided object and not given back on the way, or held at the function's entry — and per function the locks held
// at its entry: those every stored call of it holds at the call, mapped by the argument and receiver binding (a lock
// of the object passed as the receiver or an argument is the callee's parameter's lock). A function entered any
// other way (an entry, an open caller set, a spawn, a deferred call, a function value, a library's callback) holds
// none at entry. A lock whose object the binding does not decide is not held (a must answer: dropping is sound).
//
// The queue points (the Queue and Point columns): per library call that queues a later invocation on the caller's
// event loop (a Library row flagged LibQueued whose timing is after the call returns), the points where the loop may
// run it: the event loop gets control back no earlier than the running task's next suspension, so the points are each
// suspension op (an await, a yield) a path of control from the call reaches — through the rest of its function and,
// at its exits, on through each stored caller's continuation after the call (a plain call, or a library call invoking
// it before it returns), and their callers in turn — past a suspension too (the loop may not run it there yet). An
// exit is a point itself where the path goes no further: no stored call returns into its function, or the function's
// caller set is open (code no stored row names may call it; the exit precedes the suspension wherever it is).
type SyncRecord struct {
	Head   SyncHead // its size, or that the run failed
	SendFn []uint32 // the send's callable
	SendOp []OpIx   // the send
	Closed []uint8  // 1: a close of a channel the send's channel may be is reachable
	Why    []Reason // with Closed 0: why the closer is not known; ReasonInvalid when no close is
	// the event rows' objects
	EvFn    []uint32 // the event's callable
	EvRow   []uint32 // its row in the callable's AcrossFacts.Events
	EvRoots []Span   // its roots: a run of the Root columns
	EvWhy   []Reason // ReasonInvalid: the roots are every object the operand may be; else why they are not known to be
	// the roots, one row per root of an event row
	RootFn    []uint32       `none:"index"` // the callable of the op making the object; NoIndex for a declaration
	RootOp    []OpIx         // the op making it
	RootUnit  []uint32       `none:"index"` // a declaration's link unit (NoIndex outside the repository)
	RootExt   []LinkUnitKind // its unit's kind
	RootPath  []StrIx        // its path (Strings)
	RootKey   []KeyHash      // its key
	RootSub   []uint32       // its sub-key
	RootGrain []SyncGrain    // whether it is one object or every object of a declaration
	// the held locks at accesses, one row per access holding one at least
	HeldFn    []uint32 // the access's callable
	HeldOp    []OpIx   // the access
	HeldItems []Span   // its held locks: a run of the Item columns
	// the locks held at each function's entry, one row per function holding one at least
	EntryFn    []uint32 // the callable
	EntryItems []Span   // its held locks: a run of the Item columns
	// the held locks, one row per lock of an access or an entry
	ItemRoot    []uint32     `none:"index"` // the lock's object: a Root row; NoIndex when its event's roots are not one
	ItemAnchor  []SyncAnchor // what the lock is reached from
	ItemPos     []uint32     // AnchorParam: the parameter's position (NoIndex the receiver); AnchorObject: the object's row in the function's ObjectTable; else NoIndex
	ItemKey     []KeyHash    // the field the lock is of its anchor (a mutex field of the receiver); zero: the anchor itself
	ItemSame    []SyncSame   // at an access: whether the access is of the lock's anchor's object; SameInvalid on an entry's row
	ItemShared  []uint8      // 1: a read lock (shared with other readers)
	ItemTakenFn []uint32     // the lock event taking it: its callable (the least of the events the paths pass)
	ItemTakenOp []OpIx       // and its op
	// the queueing library calls, one row per call with one point at least
	QueueFn     []uint32 // the call's callable
	QueueOp     []OpIx   // the call
	QueuePoints []Span   // its points: a run of the Point columns
	// the points, one row per point of a queueing call
	PointFn   []uint32  // the point's callable
	PointOp   []OpIx    // a suspension op; NoOp for an exit
	PointExit []BlockIx // an exit block; NoBlock for a suspension op
	// Strings holds the declarations' paths; on an Absent record (Head.Absent set), what failed: its one string
	Strings Strings
}

// SyncHead states the record's size, or that the sync run failed.
type SyncHead struct {
	Sends   uint32 // send rows; 0 on an Absent record, whose columns are empty
	Events  uint32 // event rows
	Roots   uint32 // root rows
	Held    uint32 // held rows
	Entries uint32 // entry rows
	Items   uint32 // item rows
	// Absent is why the sync run failed alone at publication: every send keeps SendOnClosed with the
	// closer not known, no event's object is known and no lock is held; ReasonInvalid when the run succeeded
	Absent Reason
	Queues uint32 // queue rows
	Points uint32 // point rows
	// Lacks is, on a record the run made, the Absent reason of the input record it was made without (the reach record:
	// its run failed alone at publication): every decision the run reads that input for is a break or an
	// undecided row with this reason, and an answer reading what the record builds carries it. ReasonInvalid: made
	// with every input present (a record stored before the field reads so)
	Lacks Reason
}

// SyncGrain is how much of what it names a root is.
type SyncGrain uint8

// Root grains.
const (
	GrainInvalid     SyncGrain = iota // zero value; never stored
	GrainInstance                     // one object: an op making it, a package variable (one storage)
	GrainDeclaration                  // every object a field declaration holds: the instances are not told apart
)

// SyncAnchor is what a held lock is reached from, in the function holding it.
type SyncAnchor uint8

// Lock anchors.
const (
	AnchorInvalid SyncAnchor = iota // zero value; never stored
	AnchorGlobal                    // a package variable: the lock is one object wherever it is held
	AnchorParam                     // what a parameter or the receiver points to (ItemPos its position)
	AnchorObject                    // an object of the function (ItemPos its ObjectTable row)
)

// SyncSame is whether an access's object is the one a held lock is reached from.
type SyncSame uint8

// Same-object answers.
const (
	SameInvalid    SyncSame = iota // zero value: an entry's row
	SameYes                        // the access's base is the lock's anchor's object (or the lock is a package variable's)
	SameNo                         // it is another object
	SameNotDecided                 // the function's facts do not tell: the instance is not decided
	// SameOwned: the access's object is reached from the lock's owner (what its anchor names) through a member path
	// the stored facts state, every step known: a chain of field, element and map-value reads; a made object stored
	// into such a member by a write dominating the access; or a parameter every complete, plain caller passes such an
	// object for (memgraph sync_owned.go). An element is a wildcard step: r.held[k1] and r.held[k2] are both r's.
	SameOwned
)
