package lang

import "github.com/corbulo-ai/scrinia/internal/model"

// LibrarySummary is one library callable's summary: what its held source, read under §2's line, states
// of a call into it. Inputs are numbered as the callee's own positions: model.InputReceiver for the receiver, i for
// parameter i (a variadic parameter is one input: its elements). Every list is sorted and distinct.
type LibrarySummary struct {
	Callable LibraryCallable
	// Sites are the calls the summary holds at (LibrarySites); nil: every call of the callee.
	Sites []LibrarySite `json:",omitempty"`
	// Entries are the repository's types that give code outside the function, as this summary has it (LibraryEntries).
	Entries  []LibraryEntry `json:",omitempty"`
	Params   int            // declared parameters
	Variadic bool           // the last parameter is variadic
	Results  int            // declared results
	// Flows are the inputs reaching a result: HowCopy when unchanged on every path that reaches it, else HowDerived.
	Flows []SummaryFlow
	// Writes are the memory below an input the callee writes, and from what: an input, or model.InputNone (a value the
	// library makes).
	Writes []SummaryWrite
	// Callbacks are the inputs the callee invokes, and what each invocation is handed.
	Callbacks []SummaryCallback
	// Effects are the outside effects followed code reaches (a rule's label), each about an input or InputNone.
	Effects []SummaryEffect
	// Panics: followed code may panic; NoReturn: the callee never returns normally.
	Panics, NoReturn bool
	// State is what the callee declares it does to state; Invalid where its language declares nothing or its code is not read.
	State model.StateEffect `json:",omitempty"`
	// Returns is what must hold for the callee to return (nil: not told, by a summariser that reads no conditions, or where the
	// callee differs by build configuration), and Values what its results are, where every return gives the same expression.
	Returns *SummaryCondition
	Values  []*SummaryValue
	// Besides are what the callee does that no condition tells: what decides its branches of which both sides go on, and what it writes that
	// outlasts the call (LibCondDecides, LibCondStores, LibCondStoresUnder).
	Besides []*SummaryCondition `json:",omitempty"`
	// Stores are the writes to places that outlive the call (opsummary_store.go): the place, the value and what must hold for the run to come
	// to it. StoresRead: they are read, so that none means that the callee writes nothing there.
	Stores     []SummaryStore `json:",omitempty"`
	StoresRead bool           `json:",omitempty"`
	// Read are the library callables whose bodies the summary followed (the callable itself among them); Stops the
	// callees followed code reached and stopped at (a rule, an effect, an unruled standard-library callee); Named the
	// calls in followed bodies it did not follow (§2: handed no repository value, producing nothing returned or
	// written). Each sorted by package, receiver, name.
	Read, Stops, Named []CalleeName
	// Open are why the summary is not complete, each with what it is about ("" when the reason says it all); none: the
	// summary is complete — every followed path ended at a rule, an effect or a closed end.
	Open []SummaryOpen
}

// Complete reports whether no path of the summary is open.
func (s *LibrarySummary) Complete() bool { return len(s.Open) == 0 }

// SummaryFlow is an input reaching a result slot.
type SummaryFlow struct {
	From int32
	To   int32
	How  model.FlowHow
}

// SummaryWrite is memory below input Below written from input From (model.InputNone: a value the library makes).
type SummaryWrite struct {
	Below, From int32
}

// SummaryCallback is one invocation of input Input: a function value (Method nil) or the interface method Method of
// it; Args are which inputs of the callee each parameter of the invoked function is handed (a parameter handed none
// is handed values the library makes); Results are the callee's result slots the invocation's results reach.
type SummaryCallback struct {
	Input   int32
	Method  *CalleeName
	Args    []SummaryArg
	Results []SummaryCallbackResult
	Later   bool // invoked after the callee returns (a go statement, a rule's later invocation)
	// When is what must hold for the invocation (nil: not told, as Returns).
	When *SummaryCondition
}

// SummaryArg is parameter Param of an invoked function handed (a value derived from) input From.
type SummaryArg struct {
	Param, From int32
}

// SummaryCallbackResult is result Result of an invocation reaching the callee's result slot To.
type SummaryCallbackResult struct {
	Result, To int32
}

// SummaryEffect is an outside effect reached by followed code: the rule's label, the role its operand plays, and the
// input it is about (model.InputNone: about no input).
type SummaryEffect struct {
	Label model.LabelKind
	Role  model.EffectRole
	Input int32
}

// SummaryOpen is one reason a summary is open, and what it is about.
type SummaryOpen struct {
	Reason model.Reason
	About  string
}

// CalleeName is a callable's identity: its package's import path, its receiver type's name ("" for a function) and
// its name.
type CalleeName struct {
	Pkg, Recv, Name string
}

// Less orders callee names by package, receiver, name.
func (c CalleeName) Less(o CalleeName) bool {
	if c.Pkg != o.Pkg {
		return c.Pkg < o.Pkg
	}
	if c.Recv != o.Recv {
		return c.Recv < o.Recv
	}
	return c.Name < o.Name
}

// LibraryRules are the catalogue's rules as the summary pass reads them: what the rules state of
// a callee's call, at a version ("" for none); and derive's facts of a body, which the pipeline hands in: a language that
// imported derive would translate everything again on a change of derive.
type LibraryRules interface {
	RulesOf(c CalleeName, version string) []LibraryRule
	// DeriveBodies are derive's facts of body b and of the closures its code makes, in which a direct call of a callee never
	// reports does not come back.
	DeriveBodies(b *model.Body, closures map[SummaryClosure]*model.Body, never func(CalleeName) bool) (*model.Derived, map[SummaryClosure]*model.Derived, error)
}

// LibraryRule is one catalogue rule of a callee, as the summary pass uses it: its value relations (flows to results
// or below inputs, results aliasing an input), its writes, the inputs it invokes, its panics and exits, its effect
// labels and the roles of its operands. HasSummary: the rule states the callee's values (else only labels, roles or
// wiring).
type LibraryRule struct {
	HasSummary bool
	Contract   bool // it states what every implementation of the interface's method does (catalog.Entry.Contract)
	Flows      []RuleFlow
	Writes     []RulePos
	Callbacks  []RuleCallback
	Panics     bool
	NoReturn   bool
	Labels     []model.LabelKind
	Roles      []RuleRole
}

// RulePos is a position of a callee's call a rule names: an argument (LastFunc: the call's last function-valued
// argument), the receiver or a result; Whole when it names the value at the position itself (not memory below it, a
// field or a part of it).
type RulePos struct {
	Kind     model.PositionKind
	Index    uint8
	LastFunc bool
	Whole    bool
}

// RuleFlow is From reaching To (a result; an argument or the receiver: written below it), unchanged when Copy.
type RuleFlow struct {
	From, To RulePos
	Copy     bool
}

// RuleCallback is an input a rule says the callee invokes (the interface method Method of it, or the function value
// itself), with what each parameter is handed (an input, or nil: a value the library makes) and where each result goes
// (a result of the call, or nil).
type RuleCallback struct {
	Function RulePos
	Method   *CalleeName
	Params   []*RulePos
	Results  []*RulePos
	Later    bool
}

// RuleRole is the effect role a rule gives the operand at At.
type RuleRole struct {
	Role model.EffectRole
	At   RulePos
}
