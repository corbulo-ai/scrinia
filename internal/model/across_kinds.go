package model

// FlowHow is how a value reaches an output: unchanged, computed from it, or through code with no summary.
type FlowHow uint8

// Flow kinds, ordered: a flow through several steps takes the largest (Copy < Derived < Transformed).
const (
	HowInvalid     FlowHow = iota // zero value; never stored
	HowCopy                       // unchanged: def→use, a memory read, a transparent conversion
	HowDerived                    // computed from it: arithmetic, formatting, an element of it
	HowTransformed                // through code the index has no summary of (Open)
)

// EventKind is a concurrency or resource event on an object: the catalogue's events and the language's channel and
// goroutine statements.
type EventKind uint8

// Event kinds.
const (
	EventInvalid         EventKind = iota // zero value; never stored
	EventLockAcquire                      // take a lock
	EventLockRelease                      // release it
	EventRLockAcquire                     // take a read lock
	EventRLockRelease                     // release it
	EventGroupAdd                         // a wait group's counter is raised
	EventGroupDone                        // a wait group's counter is lowered
	EventJoin                             // wait for a group, an errgroup, a done signal
	EventSpawn                            // a callee runs a callback on a new goroutine (errgroup.Go)
	EventOnce                             // run a callback at most once, later callers waiting for it
	EventSchedule                         // run a callback later on another goroutine (time.AfterFunc)
	EventAcquire                          // obtain a resource that must be released (a semaphore)
	EventRelease                          // give it back
	EventTxBegin                          // begin a transaction
	EventTxEnd                            // end a transaction: commit or roll it back (EventTxCommit, EventTxRollback where a rule says which)
	EventSend                             // send on a channel object
	EventReceive                          // receive from a channel object
	EventRangeReceive                     // range over a channel object: receives until it is closed
	EventClose                            // close a channel object: it precedes the receives that observe it
	EventSpawnStmt                        // a spawn statement starts its call concurrently, on a new thread of control
	EventLockTryAcquire                   // try to take a lock: held only where the call returned true
	EventRLockTryAcquire                  // try to take a read lock: held only where the call returned true
	EventNotModelled                      // a synchroniser the catalogue does not model acts on the object (atomics, sync.Map, Cond): Open, ReasonSyncNotModelled
	EventTxCommit                         // commit a transaction: its writes persist
	EventTxRollback                       // roll it back: its writes are undone
)

// EventResult is the operand of an event row acting on the object its call makes (a Begin's transaction, its result
// 0): no operand of the call, the call's own value.
const EventResult uint32 = NoIndex - 1

// AcrossEvents are the concurrency events of a function's ops, one row per event an op is, in op
// order: at a live library call, each event its callee's rules state (the catalogue's catalog.Event, the object its
// endpoint names: Operand the call's operand slot, Field the member of it); and the language's own events: a channel
// send, receive and close (Operand 0: the channel), a range over a channel (EventRangeReceive on the loop's
// IterNext, Operand 0) and a spawn statement (EventSpawnStmt on the call, no object: Operand NoIndex). A deferred
// call's events are its callee's: they run where the call runs (at the exits its cleanup rows name). Which object an
// operand is, across functions, is the generation's sync run's (model.SyncRecord); the rows only name the operand.
type AcrossEvents struct {
	Op        []OpIx        // the op
	Kind      []EventKind   // the event
	Operand   []uint32      `none:"index"` // the object's operand slot (a call's: 1 the receiver, 3+i argument i, EventResult the object it makes; another op's: 0 for A); NoIndex for none
	Field     []StrIx       // the member of the operand the event acts on; NoStr: the operand itself
	Framework []FrameworkID // the catalogue package of the rule stating the event; 0 for the language's own
	Rule      []uint32      `none:"index"` // its number in it; NoIndex for the language's own
	// Below, for an event on what its operand points at (a guard's drop gives back the lock the guard points at: the
	// rule's endpoint is below the operand), is the objects the call's read below the operand gives; NoIndex for an
	// event on the operand itself. A generation written before the column has none: every row is on its operand.
	Below []SetID
}

// WiringItemKind is what one wiring item registers (the catalogue's wiring kinds).
type WiringItemKind uint8

// Wiring item kinds.
const (
	ItemInvalid      WiringItemKind = iota // zero value; never stored
	ItemRouter                             // the call constructs a router (its result is a fresh router object)
	ItemRoute                              // a route: Method and Path on the router, served by Handler
	ItemGroup                              // a sub-router group under Path (chi Route); no Path: a group
	ItemWith                               // a sub-router with the middleware in Handler
	ItemMount                              // the router or handler in Handler served under the prefix Path
	ItemUse                                // the middleware in Handler appended to the router
	ItemServe                              // the handler in Handler served as a root (http.ListenAndServe)
	ItemRegister                           // the callable in Handler registered under the constant Path (a keyed registry)
	ItemConfigBind                         // a configuration key (Path) bound to a field or value
	ItemRequestParam                       // a request value of Source read under the constant name in Path (none: the whole value): parameter SubParam of the callable Callable receives it (a parameter decorator's)
	ItemMatch                              // a matcher added to the route or sub-router Router is: Method is a method it accepts
	ItemPass                               // a call that is no wiring call hands the router in Router to other code as operand RouterOperand: a callee's registrations on it continue here
	// ItemTableRow: a member write a catalogue table rule types: the callable Handler is listed under
	// the key Path in the table row object Router; with no Handler, Path is the table's name. A row is never an entry
	// by itself: a registration naming the table (AcrossWiring.Table) is.
	ItemTableRow
	// ItemDelegate: a delegating call (Solidity's delegatecall or callcode, in Solidity or inline assembly): the code at
	// the address the Handler operand holds runs on the calling instance's own storage, with the call's data. In a
	// proxy (a fallback forwarding every call its contract does not declare) it is the forwarding to the
	// implementation; Handler's origins are where the address comes from (a storage cell, a parameter, a call's
	// result), and the implementation is the trajectory of that value. Router is none: the instance is the
	// function's own.
	ItemDelegate
	// ItemCatch: an error element (Express's four-parameter handler): the function in Handler, registered
	// on the router as a use or in a route's chain (Scope), runs only when an earlier element hands on an error or
	// raises; it is neither a route's handler nor a middleware every request passes. Path is a use's prefix.
	ItemCatch
	// ItemProvide: a value provided under a key (catalogue W6: a context's provider, an injectable class, a module's
	// providers): the key is the value of operand KeySlot of op KeyOp (an object, a declaration, a constant text),
	// the value provided operand HandlerSlot of HandlerOp (Handler its origins; none: what it provides is not
	// followed). With KeyedObject the item is a library object that provides when invoked (a context's Provider
	// read): it states no value; a call invoking it provides. With KeyedInvoked it is a library call invoking a value
	// (operand KeySlot of KeyOp) that is no function the call names: if that value is a provider object, the call
	// provides what the rows do not state.
	ItemProvide
	// ItemInject: a value provided under a key read (catalogue W7): the key as ItemProvide's, or with KeyedByType the
	// declared types of the constructor parameters of the class Callable is; the value lands in the call's result
	// (SubKind Result), or in parameter SubParam of the callable Callable (SubKind CallbackParam: a decorated
	// parameter, a consumer's function). With KeyedFallback the injection takes its rule's own value when nothing
	// provides its key.
	ItemInject
	// ItemPrefix: the router in Router has its own prefix Path (catalogue WirePrefix with a Handler: NestJS's
	// setGlobalPrefix): where the router is a root (served, or mounted by nothing), its routes' paths join under Path,
	// not under "/". No Path: a prefix that is no constant where it is given. The item joins no path of its own.
	ItemPrefix
	// ItemNamedCode: the code of a compiled contract taken by the text in Path, as the tool reads it (Foundry's
	// vm.getCode: "Vault.sol:Vault"). The source it was compiled from is in no import of the file. No Path, and the item
	// Open (DynamicName): the text is no constant at the call.
	ItemNamedCode
)

// KeyedForm are the flags of a keyed wiring item (ItemProvide, ItemInject).
type KeyedForm uint8

// Keyed forms.
const (
	KeyedFallback KeyedForm = 1 << iota // an injection whose rule gives its own value when nothing provides its key
	KeyedByType                         // an injection under the declared types of a class's constructor parameters
	KeyedObject                         // a provider object: a library value whose invocation provides (no value here)
	KeyedInvoked                        // a library call invoking a value no item names (its key operand): a provider object it may be provides there
)
