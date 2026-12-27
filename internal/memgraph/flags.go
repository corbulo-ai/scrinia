package memgraph

// Flag is a node flag.
type Flag uint64

// Node flags: the one declaration of every flag, one bit each (flags_test.go holds them to that). A flag is set
// on the node kinds its comment names; a new flag takes the next bit here, never a chain from another file.
const (
	FlagZeroIn       Flag = 1 << iota // a merge with a path in that has no definition (its In row is NoIndex)
	FlagGap                           // a call or opaque op with an across gap row (no facts of its callee's code)
	FlagLibMade                       // a library call with a result row that has no input (made, external or unstated)
	FlagAbsent                        // a value of a callable whose derived or across facts are absent
	FlagCellRead                      // a value with memory rows (Across.Hops): a read of a cell
	FlagEntryRead                     // such a read one of whose rows reaches the function's entry state
	FlagOpenDispatch                  // a call whose call row names a dispatch node with an open candidate set
	FlagGlobal                        // a declaration node that is a package variable (its link rows are VGlobal*)
	FlagOutside                       // a declaration node (or its elements) outside the repository
	// FlagWritersOpen marks a declaration node whose field's or package variable's writer set is open (link's
	// accessor sets): code outside the stored writer rows can write it, so the values it holds are candidates
	// from outside too (step 2.5, ticket 1.18).
	FlagWritersOpen
	// FlagPartCallBound holds of a declaration node whose every part-call field write (a link VFieldWrite row
	// with AuxPartCall) delivers a part-call write (memdecl.go partCallWrites): what each such call's callee wrote
	// below the field is followed, so the state_at_call break "a call changes the field in place" does not fire
	// there (spec 8 §1.1 B). It is never set on the graph: a node predicate naming it decides it when it asks.
	FlagPartCallBound
	FlagLibConst      // a literal folded from a declaration outside the repository
	FlagDeferred      // a recover op in a callable a deferred call runs
	FlagConfigKey     // a configuration read with a constant key: a call a bind item names, or a read a key-read row names
	FlagConfigDynamic // a call a configuration bind item names with a key that is no constant
	FlagRecoverOpen   // a callable's exit block a deferred call through an open dispatch may recover a raise at
	// FlagIndirect marks the value of an indirect call some origin of whose callee value comes from
	// outside its function (derive across's AcrossResolve: a kind other than local, or Open): which callables it
	// calls is the callee query's, resolved per question (indirect.go); its fallback node states what could arrive
	// when that query breaks.
	FlagIndirect
	// FlagCalledIndirectly marks a callable an indirect call calls, its parameters and its result slots (the reach run's
	// ReachRecord.Indirect): its callers are not all stored rows, so a sub-query, which steps no question's indirect
	// edges, breaks there.
	FlagCalledIndirectly
	// FlagReadersClosed marks a declaration node whose field's or package variable's reader set is closed (link's
	// FieldAccessorSets ReadersCompl ClosedSet). A declaration with no row of FieldAccessorSets has neither mark. On a
	// channel's elements node, with FlagWritersClosed: every receive and every send of its channels is known (the below
	// run's channel alias decision, belowrun_chan.go).
	FlagReadersClosed
	// FlagLibBelow marks each value of a library call taking a result slot whose rule row passes what an operand
	// points at (AcrossLibrary EndResult, PassBelow: a load of a cell): the result is the cell's content, which no
	// derived row relates to its writers (the call's memory rows are not a cell read the binder relates; origins
	// breaks there).
	FlagLibBelow
	// FlagLibWriteHeld marks the source operand's value of a library call's memory write (AcrossLibrary EndMemory)
	// whose written object never leaves the calling function by its stored rows: R5's rows and the memory rows reach
	// every read of what the call writes, so reach's break "stored into a cell a library call writes" does not fire
	// there (spec 8 §5.1, libheld.go).
	FlagLibWriteHeld
	// FlagHeldInPlace marks the value of an op creating an object (an Objects row of kind ObjAlloc) whose value IS
	// that object, held in place — an aggregate (a struct or array literal, a zero aggregate, a slice copied into an
	// array, an aggregate boxed into an interface) — never its address or a reference to it. Only there is what the
	// object holds what the creation's value holds: the "made" rules of origins and reach follow it (spec 8 §8;
	// columns.go heldInPlace).
	FlagHeldInPlace
	// FlagWritersClosed marks a declaration node whose field's or package variable's writer set is closed (link's
	// accessor sets, WritersCompl Exact or ClosedSet): its declaration rows are every writer (spec 8 §2.1a C). On a
	// channel's elements node: see FlagReadersClosed.
	FlagWritersClosed
	// FlagImplicitCall marks the value of an op the language runs a callable for (a call row marked
	// model.AuxImplicit: an accessor read or write, an iteration step by protocol): its results come
	// back to the op itself, as a call's do (argrows.go).
	FlagImplicitCall
	// FlagMapMiss marks the value of a map lookup (an ElemRead of access ElemMapIndex or ElemMapIndexOk): a missing
	// key yields the zero value, an origin of the read whatever its cell's writers are.
	FlagMapMiss
	// FlagBodilessCandidate marks a call that may dispatch to a candidate without a body (a method promoted from an
	// embedded interface field, held_types.go bodilessFlags): the call is open (FlagOpenDispatch set with it) whatever
	// its receiver's origins, as the call layer holds no callable to enter for that candidate.
	FlagBodilessCandidate
	// FlagNoValue marks a value node that never holds a value: its op yields none (Ops.Type NoType, or a tuple of no
	// results: a call of a function with no results), or it is a call that never returns, or an Extract of such a
	// call's results. A call never returns when derive's cut table states it (an Exact row of a kind that leaves: a
	// process or goroutine exit, a panic, or a mix), or when every call row of the call names a dispatch node with no
	// candidate at all, so whatever the receiver holds runs no callee. A question that finds no stored hop from such a
	// node reports no index defect: there is no value to trace.
	FlagNoValue
	// FlagLibAbsent marks the value of a library call taking a result slot (the call, or its Extract of that slot)
	// a rule row says may hold the absent value of an argument the call does not pass (AcrossLibrary PassAbsent: an
	// omitted optional argument, an empty variadic list).
	FlagLibAbsent
	// FlagDynamicName marks a wiring item whose path is no constant where it is given (AcrossWiring Reason
	// DynamicName): the route's path is not stated, which routes and guards break on (dynamic_name).
	FlagDynamicName
	// FlagConstant marks a declaration node that is a package-level constant of the repository (constants.go): its
	// uses are the literals folded from it (FamConstantOf).
	FlagConstant
	// FlagConstOutside marks such a constant code outside the repository may name (its declaration's DeclOutside).
	FlagConstOutside
	// FlagReadOnly marks a package variable's declaration node that cannot be written after its initialisation (a
	// const binding: DeclReadOnly, variables.go) and whose value is a literal (declValues): no call writes it or any
	// member of it, so what a read of it holds is its initialisation alone, never the state a call leaves. A read-only
	// binding holding an object is not marked: the object's contents stay writable. A constant (FlagConstant) always is:
	// it is a value, not a place (Rust Reference, "Constant items": a use of one is a new copy of it).
	FlagReadOnly
	// FlagAwaitPromise marks the value of an await whose operand is typed a promise: it reads the promise's fulfilled
	// value (derive across's awaitReads), which is what it gives, never the promise itself.
	FlagAwaitPromise
	// FlagAwaitRead marks such an await whose operand is decided a promise (no gap row of it): what it gives is
	// what its read finds (its lib-load rows, awaitLoadRows), and the reach query follows no operand into it.
	FlagAwaitRead
	// FlagThenable marks the value of an await that reads no promise's fulfilled value and may call a then
	// (model.OpOverloadable: its operand is not proven a value no then runs on): what it settles to is not followed,
	// origins breaks there (the operand itself a candidate).
	FlagThenable
	// FlagCallsBackOpen marks a result of a call open (FlagOpenDispatch) only for what its library callee calls back,
	// where that does not open the result: the callee is one function its rule states whole, it calls a method of an
	// operand whose implementers are not all known (errgroup.WithContext(ctx) calls ctx.Done()), and the rule says the
	// result is made by the callee or is an operand (callsBackFlags). What else runs, and what the method returns or
	// writes, stays open.
	FlagCallsBackOpen
	// FlagAbsentCandidate marks a call that may dispatch to a function of a unit whose link facts are absent (a unit that
	// failed, held_types.go bodilessFlags): the call layer holds no callable for it, so no answer enters it, and the call
	// is open (FlagOpenDispatch set with it) whatever its dispatch node states.
	FlagAbsentCandidate
	// FlagInputOutside marks a parameter of the constructor of an abstract type whose own code gives it to none: what it is given is written
	// by the types that derive from it (model.ArgBaseConstructor), and where none here gives it, by one outside (base_inputs.go).
	FlagInputOutside
	// FlagInputUnrecorded marks a parameter of a base type's constructor in a generation from before each argument was told by the base it is
	// written for: its rows are bound by position and may be another base's, or missing (base_inputs.go).
	FlagInputUnrecorded
	// FlagGivenOutside marks a value given to the constructor of a base type whose code the graph does not hold (a library's): what is done
	// with it there no row says (base_inputs.go).
	FlagGivenOutside
	// flagLimit is the bit after the last flag: no flag; flags_test.go checks the table covers every bit below it
	// and that it still fits the type.
	flagLimit
)
