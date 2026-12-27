package model

// BelowRecord is the generation's below run (a pruning fact stored at publication): per call-layer node
// what can run at or below it over call rows that are no spawn — the keys (a field's, a package variable's, a
// collection's or a channel's declaration) some write at or below it writes, by any route, and the members of that
// set that are not known (Unknown, Flags) with their reasons. A question decides whether a call may write a read's
// key, or is Open, from the record of the call's targets in one hop, and names the writers by descending only into
// callees whose set holds the key. It is stored once when the generation is published (a named record under its
// manifest address, store.GenBelowName). Every per-node column has one entry per call-layer node (CallLayer
// numbering). A key set is stored as the condensation it is the union over: per component its own keys and
// the components it calls directly, never a set flattened from everything below it, so the record is as large as
// the call layer and its writes; a reader asks whether a component at or below a node's holds a key.
type BelowRecord struct {
	Head BelowHead // its size, or that the run failed
	// Unknown is why what runs at or below the node is not known (no facts, an open dispatch, an opaque op, a store
	// through no known pointer, an absent aggregate portion); ReasonInvalid when it is known
	Unknown []Reason
	Flags   []uint8 // Below* flags: what at or below the node synchronises, writes library memory, or is reached by a spawn
	// Set is the node's component of the call layer's condensation (its call rows that are no spawn and the closed
	// calls through a function value), a row of Sets, Below and ReadAnyOwn; components are numbered bottom-up: every
	// component a component calls is numbered below it
	Set     []uint32
	Sets    []Span   // per component its run of Members: the keys its own nodes' writes write
	Members []uint32 // rows of Keys, ascending within a component's run
	// Below is per component its run of BelowComp: the components its nodes call directly (each numbered below it)
	Below     []Span
	BelowComp []uint32 // components, each numbered below the component naming it
	// Keys are the key declarations' node ids (memgraph.NodeID): one row per key some set holds, ascending by the publication load's node
	Keys Strings
	// Read is the node's component over the calls a forward memory follow enters (memgraph bindCallees), a row of
	// ReadSets and ReadBelow, numbered bottom-up as Set's. Its read-below set, the union of the own keys of every
	// component at or below it, holds the memory-variable keys of every access at or below the node and the key steps
	// of their objects: every key a read below may take a written cell of (a superset of the reads: writes and object
	// steps are kept, so a follow that skips a callee whose set lacks its cell's key skips nothing it would read)
	Read          []uint32
	ReadSets      []Span   // per Read component its own run of ReadMembers
	ReadBelow     []Span   // per Read component its run of ReadBelowComp: the components it calls directly
	ReadBelowComp []uint32 // Read components, each numbered below the component naming it
	// ReadAnyOwn is per component of Set its own run of ReadMembers: the read-below keys over every call at or below a
	// node that is no spawn (the union over the Set components at or below it, by Below), the set a call none of
	// whose operands hands a cell on is decided by (a by-value aggregate holding a reference hands the objects it
	// refers to by no origin row)
	ReadAnyOwn  []Span
	ReadMembers []uint32 // rows of ReadKeys, ascending within a run
	// ReadKeys are the read-below keys, "<partition kind>:<key hex>", one row per key some set holds
	ReadKeys Strings
	// Escapes is, per node, its run of EscObj and EscWhy: the callable's objects an object handed in through which
	// can reach code with no facts at or below it (an across gap call, an opaque call)
	Escapes []Span
	// EscObj are the escaping objects (a parameter, the receiver, a capture: the callable's Objects rows), ascending
	// within a node's run
	EscObj []uint32
	// EscWhy is per EscObj row the least reason of the code with no facts it reaches
	EscWhy []Reason
	// Kept is, per node, its run of KeptObj: the callable's parameter, receiver and capture objects that an object
	// handed in through them may stay reachable by other code after the call returns (stored into memory, captured,
	// sent, returned, handed to code with no facts, to a library callee, through a dispatch or to a spawn, or to a
	// callee's object that is kept), the callee escape summary's handed half
	Kept    []Span
	KeptObj []uint32 // the kept objects (Objects rows), ascending within a node's run
	// Held is, per node, its run of HeldObj: the callable's parameter, receiver and capture objects a library-written
	// cell carried in through them is read in it only where the memory follow reaches (spec 8 §5.1 (b), (d): no row
	// hands the object on but accesses of it and arguments into callees the follow enters, and every read and op of
	// the callable is modelled), the summary's held half the follow reads entering a callee with such a cell
	Held    []Span
	HeldObj []uint32 // the held objects (Objects rows), ascending within a node's run
	// Fresh is, per node, its run of FreshSlot: the result slots every returned value of which is an object the
	// callable makes (an allocation, a local's storage, a fresh result of a callee of its own) and keeps from other
	// code (no op of it lets the object stay reachable after it returns), the summary's returned half: a caller's
	// result object of such a slot is no object any code named before the call, and none holds it after
	Fresh     []Span
	FreshSlot []uint32 // the fresh result slots, ascending within a node's run
	// Runs is, per node, its run of RunSlot, RunWhen, RunEvent, RunOutside and RunWhy: the callable's run summary
	// (a repository function that runs a function value it is handed after it returns, as a library spawn
	// does): per parameter, each way the callable runs a function value handed in through it after it returns — on
	// a new goroutine or thread (EventSpawn: a go statement, a spawning library call), or later on another goroutine,
	// a timer or the event loop (EventSchedule: a channel hand-off a receiver runs, a timer library call) — once
	// (WhenLater) or any number of times (WhenRepeated), by repository code or by library code (RunOutside);
	// derived from the callable's own body and its callees' summaries, through captures, hand-overs to callees and
	// channel hand-offs. A parameter some call hands a function value whose run is not decided (stored into memory,
	// returned, handed to code with no facts or through an open dispatch) has one row of WhenInvalid and
	// EventInvalid, RunWhy saying why. A run before the callable returns is no row: the stored calls state it. The
	// rows of a node are in (slot, when, event, outside, why) order, each once.
	Runs       []Span
	RunSlot    []uint32       // the parameter, as a call's operand slot (3+i: parameter i)
	RunWhen    []CallbackWhen // WhenLater or WhenRepeated; WhenInvalid on an open row
	RunEvent   []EventKind    // EventSpawn or EventSchedule; EventInvalid on an open row
	RunOutside []uint8        // 1 where library code invokes the function value (a library rule's callback), 0 where repository code calls it
	RunWhy     []Reason       // why an open row's run is not decided; ReasonInvalid on every other row
	// Detail is, on an Absent record (Head.Absent set), what failed: one string; empty otherwise
	Detail Strings
	// TypedNode, TypedOp, TypedKind and TypedReason decide the ops a type filter covers (derive's RecoverCoverTyped
	// rows), in (node, op) order: the call-layer node of the op's callable, the op, and what the filters do to every
	// raise at it — Covered when the class of each raise at or below the op (a raise exit's value, over the call
	// rows that are no spawn) is a filter's class or a subclass of one by the stored inherits rows, Partial when one
	// is a class of fully known ancestry no filter names, Unknown when what is raised there is not all known
	// (TypedReason: a raised value or a filter of no known class, an ancestry not all known, code with no facts, an
	// open dispatch, an op that raises by the language's own failure)
	TypedNode   []uint32
	TypedOp     []uint32           // the op, in its callable's body
	TypedKind   []RecoverCoverKind // Covered, Partial or Unknown
	TypedReason []Reason           // why an Unknown row is unknown; ReasonInvalid otherwise
	// ChanElems are the elements nodes of the channels declarations hold (the nodes link's VChanSend and VChanRecv
	// rows name): their node ids (memgraph.NodeID), one row each, ascending by the publication load's node. Per row,
	// the channel alias decision: a channel a declaration holds is also sent on and received from through every
	// copy of it (a local, a parameter, a result, a capture, another declaration), which the channel origins of each
	// send and receive name (memgraph chanAliases)
	ChanElems Strings
	// ChanOpen is per ChanElems row why the sends and receives of its channels are not all known: some send or receive
	// may use one of them and no stored row says so (its channel's origins are open), or code without facts is
	// handed one; ReasonInvalid when every send and receive is a link row, a ChanRecvs row or a ChanSends row
	ChanOpen []Reason
	// ChanRecvs is per ChanElems row its run of ChanRecvNode and ChanRecvOp: the receives no link row names whose
	// channel's origins share one of its channels' (a receive through a copy), in (node, op) order
	ChanRecvs    []Span
	ChanRecvNode []uint32 // the call-layer node of the receive's callable
	ChanRecvOp   []uint32 // the receive op, in its callable's body
	// ChanSends is per ChanElems row its run of ChanSendNode and ChanSendOp: the sends no link row names whose
	// channel's origins share one of its channels' (a send through a copy: a sender of those channels' elements, as
	// a send through the declaration is), in (node, op) order
	ChanSends    []Span
	ChanSendNode []uint32 // the call-layer node of the send's callable
	ChanSendOp   []uint32 // the send op, in its callable's body
	// ValueNode and ValueOp are the calls through a function value resolved across functions (memgraph's
	// FlagIndirect) whose callee set the below run closed (memgraph belowrun_values.go: the callee query from the
	// call, with no break, ends only at function values of callables with facts), in (node, op) order: what runs below
	// such a call is what runs at or below its callees, as for a call row. A call not listed keeps its open dispatch
	ValueNode []uint32 // the call-layer node of the call's callable
	ValueOp   []uint32 // the call op, in its callable's body
	// ValueCalls is per ValueNode row its run of ValueCallee
	ValueCalls  []Span
	ValueCallee []uint32 // the call-layer nodes of a call's callees, ascending within its run
	// SkipNode, SkipOp, SkipKind, SkipRef, SpawnKind and SpawnRef are the def-use edges of the callables' other-code
	// chains, in (node, op) order: from the other-code memory node defined at op SkipOp of callable SkipNode (a
	// call-layer node) to the previous point on that chain that may write a read's key (a MemDef's op, a MemMerges row,
	// or the entry, by kind and ref), past the points that give nothing for the key by any route (memgraph
	// defuse.go): SkipKind and SkipRef for a key no callable a spawn reaches writes (past synchronising calls too),
	// SpawnKind and SpawnRef for one it does. One row per other-code definition one of whose ends is not its stored
	// Prev row's node; a definition with no row has that node as both. Empty in a generation written before they
	// were stored
	SkipNode  []uint32
	SkipOp    []uint32      // the other-code definition's op, in SkipNode's body
	SkipKind  []MemNodeKind // the end for a key no spawned callable writes: its kind
	SkipRef   []uint32      // its MemDef's op or MemMerges row (0 for the entry)
	SpawnKind []MemNodeKind // the end for a key a spawned callable writes: its kind
	SpawnRef  []uint32      // its MemDef's op or MemMerges row (0 for the entry)
}

// BelowHead states the record's size, or that the below run failed. How long the run took is a run-report line,
// never stored.
type BelowHead struct {
	Nodes uint32 // call-layer nodes; 0 on an Absent record, whose columns are empty
	// LibSpawned is 1 when a library memory write runs in a callable a spawn reaches
	LibSpawned uint8
	// Absent is why the below run failed alone at publication: the generation has no below facts and
	// every answer that needs them is incomplete; ReasonInvalid when the run succeeded
	Absent Reason
}

// The BelowRecord.Flags bits.
const (
	BelowSyncs    uint8 = 1 << iota // something at or below the node synchronises (a catalogued lock, join, acquire, atomic or channel receive)
	BelowSpawned                    // a spawn reaches the node
	BelowLibWrite                   // a library memory write runs at or below the node
	// BelowWritesShared: a write of a variable several objects share runs at or below the node (any write of
	// memory but a parameter's spill, a local's definition, a creation's of the object it makes, and a call's, whose
	// callees' own flags state theirs): a read no declaration key names (an element of a collection no declaration
	// holds) may be of a cell it writes
	BelowWritesShared
)
