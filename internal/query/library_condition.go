package query

import "github.com/corbulo-ai/scrinia/internal/model"

// CallSummary is what one summary of a library's function states of a call of it. A call that several contracts
// run may have several.
type CallSummary struct {
	Callee    string            // the function, by its package, type and name
	Returns   *LibraryCondition // what must hold for it to return; nil: not told, which is not nothing asked
	Callbacks []LibraryCallback
	Decides   *LibraryValue       // what has a part in its branches of which both sides go on; nil: nothing it is handed or reads of the caller's
	Stores    []*LibraryCondition // what it writes that outlasts the call, to the variable or below the input Right (nil: not told where): Left (nil: nothing it is handed or reads of its surroundings), or, of a StoresUnder, what has a part in whether or under which key
	// Writes are the writes it makes to places that outlive the call (model.LibrarySummaryStores). WritesRead: they are read, and none means
	// that it makes none.
	Writes     []LibraryWrite
	WritesRead bool
	Results    map[uint32]*LibraryValue // what it returns, by slot; none for one that is not told
	Absent     string                   // why the generation holds no summary of the call, whose run failed at publication: nothing is told; "" where it does
}

// LibraryCallback is one invocation of what a library's function is handed.
type LibraryCallback struct {
	Input  int32             // the input invoked (InputReceiver, or an argument's position)
	Method string            // the method called on it; "" for a function, called itself
	When   *LibraryCondition // what must hold for it to run; nil: not told
}

// LibraryWrite is one write of a library's function.
type LibraryWrite struct {
	Kind  LibraryWriteKind
	Place *LibraryValue     // of a LibraryWritten
	Value *LibraryValue     // what is stored, or of a LibraryDelegated the address of the code; nil: not told
	When  *LibraryCondition // what must hold for the run to come to it; nil: not told
}

// LibraryWriteKind is what a write says (model.LibraryStoreKind, by name).
type LibraryWriteKind string

// The kinds of a write. Any other is not told either.
var (
	LibraryWritten   = LibraryWriteKind(model.LibStoreWritten.String())
	LibraryDelegated = LibraryWriteKind(model.LibStoreDelegated.String()) // the code at an address runs on the function's own state
)

// LibraryCondition is a stored condition (model.LibrarySummaryConditions) as a tree.
type LibraryCondition struct {
	Kind        LibraryConditionKind
	Parts       []*LibraryCondition // of an AllOf, an AnyOf
	Op          string              // a Test's comparison (Eq, Lt); "" with no Right: the truth of Left
	Left, Right *LibraryValue
	Side        bool // the Test's outcome that lets the run on
}

// LibraryValue is a stored value (model.LibrarySummaryValues) over the inputs of the function.
type LibraryValue struct {
	Kind            LibraryValueKind
	Input           int32  // an Input's
	Pkg, Recv, Name string // the declaration of a Field or a Result
	Text            string // a Literal's
	Of              []*LibraryValue
}

// InheritedFunction is a function of a library, whose code is not in the graph, that a type of the repository gives code outside.
type InheritedFunction struct {
	Type                string       // the type's handle
	Name, Base, Package string       // the function by its signature, and the library's type and package that declare the code that runs
	Library, Version    string       // the copy of the library that code is of
	Effect              string       // what it declares it does to state (model.StateEffect); "" for nothing declared
	Summary             *CallSummary // nil where the conditions were not asked
}

// InputReceiver is the input a method is called on: of a contract's function, the contract.
const InputReceiver = model.InputReceiver

// LibraryConditionKind is what a condition says (model.LibraryConditionKind, by name).
type LibraryConditionKind string

// The kinds of a condition. Any other is not told either.
var (
	LibraryAllOf       = LibraryConditionKind(model.LibCondAllOf.String())       // every part holds; with none: no condition was found
	LibraryAnyOf       = LibraryConditionKind(model.LibCondAnyOf.String())       // some part holds; with none: no way to a normal return was found
	LibraryTest        = LibraryConditionKind(model.LibCondTest.String())        // a comparison, or a truth, has the outcome Side
	LibraryNotRead     = LibraryConditionKind(model.LibCondNotRead.String())     // not told; Left says what may have a part in it
	LibraryDecides     = LibraryConditionKind(model.LibCondDecides.String())     // CallSummary.Decides
	LibraryStoresUnder = LibraryConditionKind(model.LibCondStoresUnder.String()) // CallSummary.Stores
	LibraryStores      = LibraryConditionKind(model.LibCondStores.String())      // CallSummary.Stores
)

// LibraryValueKind is the form of a value (model.LibraryValueKind, by name).
type LibraryValueKind string

// The forms of a value. Any other is not known.
var (
	LibraryInput   = LibraryValueKind(model.LibValueInput.String())
	LibraryField   = LibraryValueKind(model.LibValueField.String())   // of its operand; a variable with none
	LibraryElement = LibraryValueKind(model.LibValueElement.String()) // of operand 0 under operand 1
	LibraryLiteral = LibraryValueKind(model.LibValueLiteral.String())
	LibraryResult  = LibraryValueKind(model.LibValueResult.String()) // of a callee, or of a method of operand 0
	LibraryMade    = LibraryValueKind(model.LibValueMade.String())   // computed from its operands in a form not told
)
