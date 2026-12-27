package model

// AboutOverridden is what an open summary (LibrarySummaryOpen About) at a call says where a type that makes the call runs the
// repository's own function in place of the library's, whose other summaries at the call hold for the other types.
const AboutOverridden = "a type that makes this call runs the repository's own function in its place"

// LibraryCallRecord is the generation's library summaries at the repository's calls: one summary
// row per library callable the run summarised from its held source — what reaches a result (flows), what is written
// below an input and from what (writes), which input is invoked and with what (callbacks), which outside effects
// followed code reaches and about which input (effects), may panic / never returns, the callables it read and named,
// complete or the reasons it is open — and one site row per repository call op into such a callable, referencing its
// summary, with the call's argument specialisation (which call operand is which input of the callee). Inputs are
// numbered by the callee's own positions: InputReceiver for the receiver, i for parameter i. Summary rows are sorted
// by (Module, Version, Pkg, Recv, Name); site rows by (Unit, Callable, Op, Summary); every child row names its row.
type LibraryCallRecord struct {
	Head LibraryCallHead // its size, or that the run failed
	// summaries
	Module, Version, Pkg, Recv, Name []StrIx // the callee's library version and identity (Recv NoStr for a function)
	// LibUnit is the callee's declaring unit in the generation (origin library), NoIndex when the generation holds no
	// unit of its package; Callee its declaration's key there (zero with NoIndex)
	LibUnit []uint32
	Callee  []KeyHash             // its declaration key in LibUnit
	Params  []uint32              // declared parameters (a variadic one counted once)
	Results []uint32              // declared results
	Flags   []LibrarySummaryFlags // complete, panics, never returns, variadic, ruled, conflict, stores read
	Flows   LibrarySummaryFlows   // inputs reaching a result
	Writes  LibrarySummaryWrites  // memory below an input written, and from what
	// Callbacks are the inputs invoked; CallbackArgs what each invocation hands a parameter of the invoked function,
	// CallbackResults the callee's result slots an invocation's results reach
	Callbacks       LibrarySummaryCallbacks       // the inputs invoked
	CallbackArgs    LibrarySummaryCallbackArgs    // what an invocation hands each parameter
	CallbackResults LibrarySummaryCallbackResults // the result slots an invocation's results reach
	Effects         LibrarySummaryEffects         // outside effects reached
	Calls           LibrarySummaryCalls           // the callables read (followed) and named (not followed)
	Open            LibrarySummaryOpen            // why an open summary is open, one row per (reason, about)
	Conditions      LibrarySummaryConditions      // what must hold for the callee to return, and for each invocation of an input
	Stores          LibrarySummaryStores          // what the callee writes to state that outlives the call
	Values          LibrarySummaryValues          // the values those conditions test, what the results are, and what is written where
	// sites
	SiteUnit     []uint32        // the calling callable's unit (origin repository)
	SiteCallable []KeyHash       // the calling callable
	SiteOp       []OpIx          // the call op
	SiteSummary  []uint32        // the summary row
	Args         LibraryCallArgs // the sites' argument specialisation
	Entries      LibraryEntries  // the library functions the repository's types give code outside
	Strings      Strings         // the record's strings; on an Absent record, what failed
}

// LibraryCallHead states the record's size, or that the run failed.
type LibraryCallHead struct {
	Summaries uint32 // summary rows
	Sites     uint32 // site rows
	Absent    Reason // why the run failed alone at publication; ReasonInvalid when it succeeded
}

// LibrarySummaryFlags are properties of one library summary.
type LibrarySummaryFlags uint8

// Library summary flags.
const (
	LibSumComplete LibrarySummaryFlags = 1 << iota // every followed path ended at a rule, an effect or a closed end
	LibSumPanics                                   // followed code may panic
	LibSumNoReturn                                 // the callee never returns normally
	LibSumVariadic                                 // its last parameter is variadic
	LibSumRuled                                    // a catalogue rule states the callee: the rule applies at its calls, the summary is only compared
	LibSumConflict                                 // the rule and the complete summary disagree on what reaches a result (listed for review; the rule wins)
	LibSumStores                                   // its Stores are read: without a row it writes nothing that outlives the call
)

// InputReceiver numbers a call's receiver among its inputs.
const InputReceiver int32 = -1

// InputNone is no input of the call: a value the library makes.
const InputNone int32 = -2

// LibrarySummaryFlows are the inputs reaching a result.
type LibrarySummaryFlows struct {
	Summary []uint32  // the summary row
	From    []int32   // the input
	To      []uint32  // the result slot
	How     []FlowHow // HowCopy when unchanged on every path, else HowDerived
}

// LibrarySummaryWrites are the memory below an input the callee writes.
type LibrarySummaryWrites struct {
	Summary []uint32 // the summary row
	Below   []int32  // the input written below
	From    []int32  // what is written: an input, or InputNone
}

// LibrarySummaryCallbacks are the invocations of inputs.
type LibrarySummaryCallbacks struct {
	Summary    []uint32 // the summary row
	Input      []int32  // the input invoked
	MethodPkg  []StrIx  // the interface method called on it: its interface's package; NoStr: a function value, called itself
	MethodRecv []StrIx  // its interface's name (NoStr for an unnamed interface or a function value)
	MethodName []StrIx  // its name; NoStr for a function value
	Later      []uint8  // 1: invoked after the callee returns (a go statement, a rule's later invocation); 0: before
}

// LibrarySummaryCallbackArgs are what an invocation hands each parameter of the invoked function.
type LibrarySummaryCallbackArgs struct {
	Callback []uint32 // the callback row
	Param    []uint32 // the invoked function's parameter
	From     []int32  // an input of the callee, or InputNone
}

// LibrarySummaryCallbackResults are the callee's result slots an invocation's results reach.
type LibrarySummaryCallbackResults struct {
	Callback []uint32 // the callback row
	To       []uint32 // the callee's result slot
}

// LibrarySummaryEffects are the outside effects followed code reaches.
type LibrarySummaryEffects struct {
	Summary []uint32     // the summary row
	Label   []LabelKind  // the rule's label
	Role    []EffectRole // the role of the operand the effect is about; EffectRoleInvalid when none
	Input   []int32      // the input it is about; InputNone
}

// LibrarySummaryCalls are the library callables a summary read or named.
type LibrarySummaryCalls struct {
	Summary []uint32                 // the summary row
	Pkg     []StrIx                  // the callable's package
	Recv    []StrIx                  // its receiver type's name; NoStr for a function
	Name    []StrIx                  // its name
	Kind    []LibrarySummaryCallKind // read, stopped at, or named
}

// LibrarySummaryCallKind is how a summary's walk met a callable.
type LibrarySummaryCallKind uint8

// Library summary call kinds.
const (
	LibSumCallInvalid LibrarySummaryCallKind = iota // zero value; never stored
	LibSumCallRead                                  // followed: its body read
	LibSumCallStop                                  // reached and stopped at: its rule, an effect, an unruled standard-library callee
	LibSumCallNamed                                 // named, not followed: handed no repository value, producing nothing returned or written
)

// LibrarySummaryOpen are why an open summary is open.
type LibrarySummaryOpen struct {
	Summary []uint32 // the summary row
	Reason  []Reason // a reason
	About   []StrIx  // what it is about; NoStr when the reason says it all
}

// LibrarySummaryConditions are the conditions a summary states: one tree for the callee's normal return and one
// for each callback row, a parent before its children, which are in order. A return or a callback without a row is not told:
// a callee that asks nothing has an AllOf without children. Beside the return's tree, rows of their own without parent or callback say
// what the callee does that no condition tells (LibCondDecides, LibCondStores, LibCondStoresUnder).
type LibrarySummaryConditions struct {
	Summary  []uint32               // the summary row
	Callback []uint32               `none:"index"` // the callback row the tree is of; NoIndex: a store's, or the callee's normal return
	Store    []uint32               `none:"index"` // the store row the tree is of; NoIndex otherwise
	Parent   []uint32               `none:"index"` // the condition row it is a part of; NoIndex for a tree's root
	Kind     []LibraryConditionKind // what it says
	Op       []OperatorKind         // a Test's comparison; OperatorInvalid: the truth of Left
	Left     []uint32               `none:"index"` // the value row a Test tests; of a NotRead, what may have a part in it (NoIndex: nothing the callee is handed or reads)
	Right    []uint32               `none:"index"` // the value row a Test compares with; NoIndex for a truth
	Side     []uint8                // 1: the Test's outcome that lets the run on is true; 0: false
}

// LibrarySummaryStores are the writes a callee makes to places that outlive the call: of the object its code
// runs on, of a variable of the program, or of what it was handed. LibrarySummaryWrites says which input is written below
// which; this to which place, what, and what must hold for the run to come to it (Conditions.Store). They are read where the source says
// which code each call runs (LibSumStores says that they are).
type LibrarySummaryStores struct {
	Summary []uint32           // the summary row
	Kind    []LibraryStoreKind // what it says
	Place   []uint32           `none:"index"` // of a Written, the value row that is the place; NoIndex otherwise
	Value   []uint32           `none:"index"` // the value row stored there, or of a Delegated the address of the code; NoIndex where it is not told
}

// LibrarySummaryValues are values as expressions over the callee's inputs, a value before its operands.
type LibrarySummaryValues struct {
	Summary []uint32           // the summary row
	Returns []uint32           `none:"index"` // the callee's result slot whose value it is, where every return gives it; NoIndex otherwise
	Parent  []uint32           `none:"index"` // the value row it is an operand of; NoIndex for a whole expression
	Slot    []uint32           // which operand of Parent it is
	Kind    []LibraryValueKind // its form
	Input   []int32            // an Input's; InputNone otherwise
	Pkg     []StrIx            // a Field's or a Result's declaration: its package; NoStr otherwise
	Recv    []StrIx            // its type's name; NoStr when none
	Name    []StrIx            // its name; NoStr for the result of an input called itself
	Result  []uint32           // which result of the call a Result is
	Text    []StrIx            // a Literal's text; NoStr otherwise
}

// LibraryEntries are the library functions code outside can call on a deployed type of the repository (Solidity:
// transferOwnership of a contract that inherits Ownable): one row per type and function, whose summary says what it does and
// asks, or why that is not known. A line of the type that calls it has a site too: what a type offers and what a line does are two
// facts, over one summary. Three have none: a function the repository overrides (the code that runs is its own), the getter of a public variable (it only reads), and
// any function of a type declared in a test file. A row without a summary says that the type may have others, and why: a base it inherits from is not held.
type LibraryEntries struct {
	Unit    []uint32      // the type's unit
	Type    []KeyHash     // the type's declaration there
	Summary []uint32      `none:"index"` // the summary row; NoIndex: functions that are not known
	Effect  []StateEffect // what the function declares it does to state; StateEffectInvalid without a summary, where its code is not read, or where its language declares nothing
	Reason  []Reason      // why they are not known; ReasonInvalid with a summary
}

// LibraryCallArgs are a site's argument specialisation: which operand of the call op is which input of the callee.
type LibraryCallArgs struct {
	Site  []uint32 // the site row
	Slot  []uint32 // the call op's operand slot (1 the receiver, 3+i argument i: Body.CallOperand)
	Input []int32  // the callee's input it is
}
