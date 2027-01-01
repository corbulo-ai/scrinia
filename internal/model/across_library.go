package model

// LibraryEnd is where a hop of a library callee's rule ends.
type LibraryEnd uint8

// Library ends.
const (
	LibraryEndInvalid LibraryEnd = iota // zero value; never stored
	EndResult                           // a result of the call: To is the result slot
	EndMemory                           // the memory an operand points at, written by the callee: To is the operand slot
	EndCallback                         // the callee invokes the function value in operand To (From is the same operand)
	EndCallbackParam                    // parameter Slot of the function invoked in operand To receives the source
	EndCallbackResult                   // result Slot of the function invoked in operand From goes to To: a result slot, an operand written through (LibToMemory), or NoIndex when the library consumes it
	EndMethod                           // the callee calls a method of the value in operand To (link's row names the method); its parameter and result rows carry the same operand
	// EndIndex: the elements (LibPartElem) or keys (LibPartKey) of the index object of result To — the object the
	// library makes in the result's elements or member (an entry pair, the array Promise.all fulfils with, an
	// element's props), which the call's PassIndex row puts there: a part of a part of the result, written one level
	// at a time. With a Member its source is a part of that member of operand From (MemberPart)
	EndIndex
	// EndRead: the callee reads the source for its own use, and it goes nowhere (To is NoIndex): the declared cell a role
	// of the rule names below its operand (an http.Client's Timeout, read by each of its calls), or what the operand points
	// at (the text of a path that C passes by its address), as it is at the call.
	EndRead
)

// PassKind is what a library hop's source contributes.
type PassKind uint8

// Pass kinds.
const (
	PassInvalid      PassKind = iota // zero value; never stored
	PassValue                        // the operand From itself
	PassElement                      // an element of the collection From
	PassKey                          // a key or index of the collection From
	PassBelow                        // what From points at
	PassMade                         // made by the library: From is NoIndex (a write with no input; a result no other row reaches that the rule says is fresh or whose rule is complete)
	PassExternal                     // a value from outside the program, of Source: From is NoIndex
	PassAnyInput                     // some input of the call, the rule does not say which: From is NoIndex
	PassFromPosition                 // any argument at position From or later; an element of a spread one (a candidate)
	PassAbsent                       // no argument: the call passes none at position From (an omitted optional argument, an empty variadic list), so the language's absent value flows; only into a result (EndResult)
	// PassIndex: the index object the library makes in the elements of result To (From is NoIndex): one per call and
	// result slot, the row writing it there (EndResult, LibBelowResult, LibPartElem), or at a member of the result
	// (Member the member's key: an element's props); its own parts are EndIndex rows
	PassIndex
	PassElemElement // an element of an element of the collection From (the fulfilled values of the promises an iterable holds, a pair's members)
	PassElemKey     // a key of an element of the collection From
	// The call-site state rows (catalog.SiteState: a state hook's state, kept per call site across its calls), each with
	// From NoIndex, at a result (EndResult: To the slot, Field the member's key) or a parameter of a function the call
	// invokes (EndCallbackParam). What reaches the state is linked at publication from these rows (memgraph's
	// site-state payloads: what the setter's calls write, wherever the setter value is called), never at a question.
	PassSiteState  // the position holds the site's state: its initial value (the call's other rows) and what the setter's calls write
	PassSiteSetter // the position holds the setter: a function value made by the library whose calls write the site's state
	PassSiteGetter // the position holds a function value made by the library whose calls return the site's state
	PassSiteHook   // the position holds a function value made by the library whose calls call their argument 0 (a selector) with the state and return its result, or, with none, return the state
	PassSiteAction // the position (a reducer's parameter) receives what the setter's calls pass: the reducer's result is the state
)

// SitePass reports whether pass names a call-site state position (PassSiteState … PassSiteAction).
func SitePass(pass PassKind) bool { return pass >= PassSiteState && pass <= PassSiteAction }

// ElemOfElem reports whether pass reads a part of an element of its operand (PassElemElement, PassElemKey): two
// loads, the operand's elements, then their elements or keys.
func ElemOfElem(pass PassKind) bool { return pass == PassElemElement || pass == PassElemKey }

// LibraryFlags are properties of a library hop row. Stored as 32 bits from format 162 on (16 from format 147 on); a
// generation that stored fewer reads zero-extended (store: a narrower bit-set field widens by name).
type LibraryFlags uint32

// Library flags.
const (
	// LibDeep marks a row whose source is read below the operand (an element, a key, what it points at, or a
	// value computed from a pointer-like operand) and whose cell type itself holds pointer-like cells, or cannot
	// be decided from the body's types: the read access stored at the call covers depth one only.
	LibDeep LibraryFlags = 1 << iota
	// LibFieldPath marks a row whose rule names a field path of an endpoint; Field is the key of the path's text
	// (not yet the field declaration's key: that needs the library's declarations).
	LibFieldPath
	// LibLater marks a callback row whose invocation happens after the call returns (a registered handler).
	LibLater
	// LibToMemory marks a callback result row whose To is an operand slot written through, not a result slot.
	LibToMemory
	// LibFresh marks a row into a result (EndResult, a callback result reaching one) whose rule says the result is a
	// fresh object: the library made it at the call and nothing else holds it. It is the object's identity, not a
	// source of its value: the value's sources are the rows, and a made row (PassMade) exists only where no other
	// row reaches the slot.
	LibFresh
	// LibVersionAssumed marks a row of a rule applied at a version of its library it was not read at: the module
	// requires another version of the same major line than the one the library's declarations were read at (a go
	// directive newer than the standard library read; a module required at another minor version than its type
	// stub). The rule's stated versions are the catalogue rule's (Rule); the required and the read version are
	// the unit record's stub row of the callee's package (store.StubRows).
	LibVersionAssumed
	// LibBelowResult marks a row to a result (EndResult) whose value reaches what the result points at, not the
	// result itself (the variable a returned pointer names: flag.String's default and its command-line value).
	LibBelowResult
	// LibBoundResult marks a row saying result To is a function value bound to result Slot: invoking it acts on that
	// result's object (a context's cancel function: its call writes the context's cancellation cell, stated at the
	// call of the function value, below the function value).
	LibBoundResult
	// LibFieldFrom marks a memory row (EndMemory) whose Field names a declared cell below its source operand, not
	// below the operand it writes through: the call loads the cell under From and writes the value below To
	// (a future's settled value copied into the out argument of Get).
	LibFieldFrom
	// LibPartElem marks a callback result row (EndCallbackResult), or a value, write or external row into a result
	// or an operand (EndResult, EndMemory: PartStore), whose value lands in the elements of its target, not the
	// target itself: an array's elements, a promise's fulfilled value (catalog.PartElem). Its target is below a
	// result (with LibBelowResult) or below an operand (with LibToMemory, or EndMemory); the call writes the target
	// object's element cells (derive across's callbackStores).
	LibPartElem
	// LibPartKey marks a row whose value lands in the keys of its target (catalog.PartKey), as LibPartElem does the
	// elements.
	LibPartKey
	// LibThis marks a callback parameter row (EndCallbackParam) whose source is what the invoked function receives
	// as its receiver (this; catalog.Callback.This), not a parameter: Slot is 0 and names no parameter.
	LibThis
	// LibAccumulated marks a callback parameter row (EndCallbackParam) saying parameter Slot of the function in
	// operand To receives, at each invocation after the first, what the previous invocation returned (its result 0:
	// a fold's accumulator, catalog.Callback.Accumulate): From is that operand. What the first invocation receives
	// is the parameter's other rows.
	LibAccumulated
	// LibAwaited marks a callback result row (EndCallbackResult) whose result the library awaits
	// (catalog.Callback.Awaited): a promise the invoked function returns is not the value that lands, its
	// fulfilled value is; a value that is no promise lands itself.
	LibAwaited
	// LibQueued marks a callback row (EndCallback) whose invocation after the call returns the library queues on the
	// caller's own event loop (catalog.Callback.Queued: a cooperative scheduler on the caller's thread of control): it
	// runs no earlier than the caller's next suspension point — an await, a yield, the end of the running code.
	LibQueued
	// LibDisposer marks a callback result row (EndCallbackResult, To NoIndex) saying result Slot of the function in
	// operand From is a function the library invokes later (an effect's cleanup: catalog.Callback.Disposer): the
	// function values each invoked callable returns there are invoked after the call returns.
	LibDisposer
	// LibRaised marks a callback result row (EndCallbackResult, Slot 0) whose value is what the function in operand
	// From raises — its raises no catch of its own stops, and, with LibAwaited, the rejection of the promise it
	// returns (an async function's: what its body's implicit catch receives) — not a result of it
	// (catalog.Callback.Rejects, Unwinds): To is where the library puts it as a result row's To says (below a
	// result: a promise's rejection cell, a hook result's error; through an operand), or NoIndex: it leaves the call,
	// which raises it to whatever catches the call (a catch, a recover). The write it makes is never definite: the
	// function may raise nothing.
	LibRaised
	// LibRejection marks a row whose declared cell (LibFieldPath, Field) is the one the catalogue holds a rejection
	// reason in (catalog.Cell.Rejection: a promise's): the row writes, reads or passes the rejection of its position,
	// never a value it settles to.
	LibRejection
	// LibSettled marks a row whose read (Read) finds what one write put there and nothing else may have changed since:
	// the read's own variable at the call is that write's, as a Reads row that is Exact says of an op's one read.
	LibSettled
	// LibFieldBoth marks a row whose Field names two cells: the one below its target that it writes, and the one of the same name below
	// its source that the value is loaded from (new Error(text, {cause}): the error's cause is the options' cause, not the options).
	LibFieldBoth
)

// PartStore reports whether a library row of end and flags writes the elements or the keys of an object below an
// operand (EndMemory) or below a result (EndResult) with a value relation, a write or an external value of its rule
// (LibPartElem, LibPartKey): Array.prototype.push's argument, Promise.resolve's value, a Map's delete; or a declared
// cell below a result (EndResult, LibBelowResult, LibFieldPath: Promise.reject's rejection, a child context's
// cancellation). Derive across writes those cells at the call, as it does a callback result row's into a part or a
// cell. (A declared cell below an operand is a cell store of its own: derive across's cellAccesses.)
func PartStore(end LibraryEnd, flags LibraryFlags) bool {
	return (end == EndMemory || end == EndResult || end == EndIndex) && flags&(LibPartElem|LibPartKey) != 0 ||
		end == EndResult && flags&LibBelowResult != 0 && flags&LibFieldPath != 0
}

// AcrossLibrary are the hops a library callee's catalogue rule states, stored at the call (primitive E3, the
// catalogue hop): one row per hop of the rule per operand it names (a variadic endpoint: one row per packed
// argument). Operand slots are numbered as AcrossOrigins.Operand: 1 the receiver, 3+i argument i, a packed argument
// past the call's own (PackedSlot). A call whose rule is not
// complete, or that has no rule, also has a gap row (AcrossGaps): the rows of an incomplete rule are known
// candidates, never the whole truth.
type AcrossLibrary struct {
	Call      []OpIx         // the call op
	End       []LibraryEnd   // where the hop ends
	From      []uint32       `none:"index"` // the source's operand slot; NoIndex: no input (made, external, or some input not stated); PassAbsent: the slot the call has no operand at
	To        []uint32       // EndResult: the result slot; EndMemory: the operand slot written through
	Slot      []uint32       // EndCallbackParam, EndCallbackResult: the parameter or result position in the invoked function; 0 otherwise
	How       []FlowHow      // how the value passes (the rule's)
	Pass      []PassKind     // what From contributes
	Source    []InputSource  // PassExternal: where the value comes from; InputInvalid otherwise
	Field     []KeyHash      // the field path of the end the rule names (LibFieldPath); zero otherwise
	Flags     []LibraryFlags // flags
	Framework []FrameworkID  // the rule's catalogue package
	Rule      []uint32       // the rule's number in it
	// Read: for a row reading below its source operand (PassBelow, PassElement, PassKey, PassElemElement, PassElemKey,
	// or a declared cell's load), the Partitions row of the one variable the call's read access of it uses; for a
	// PassIndex row at a member of the result (MemberPart) the variable of that member, which the call writes; for a
	// row invoking a member of its operand (InvokesMember) the variable of the member's load; NoIndex when the row
	// reads nothing below an operand, or its read uses more than one variable (a map's values and keys)
	Read []uint32
	// Base: for a row naming a declared cell more than one level below its operand (a catalogue endpoint's depth),
	// the set of the objects the call's access of the cell is under — the value of the call's last load below the
	// operand, never the operand's own Origins row; for a row reading a part of its operand's elements
	// (PassElemElement, PassElemKey) or of its operand's member (MemberPart) the objects the call's first load (the
	// elements', the member's) gives; NoIndex for any other row (a cell under the operand's own objects is under its
	// Origins row's set)
	Base []SetID
	// Held: for a callback parameter row (EndCallbackParam) whose source is read below its operand (PassElement,
	// PassKey, PassBelow, PassElemElement, PassElemKey, a part of a member: MemberPart), the set of the objects the
	// call's last load of that source gives — what the invoked parameter receives, its objects at the call; NoIndex
	// for any other row, and where the call states no such load (LibDeep two-level rows, a type stating no part)
	Held []SetID
	// Part, on a row from an argument of a call that composes a text (a format, a concatenation, a path or URL
	// join: the operand roles of spec 7 S-7), is the ordinal of that argument among the value parts of the text the
	// call produces, in the order they appear in it; PartTemplate for the format operand, whose own text holds the
	// constant fragments between the value parts (FormatPieces); NoPart when the call composes no text or the
	// argument's place is not stated (an explicit argument index, a format that is no literal of the body, the
	// elements of a slice)
	Part []uint32
	// When, on a row invoking a function the call is handed (EndCallback, EndMethod, and their parameter and result
	// rows), is when and how often the callee invokes it, as the rule states it (catalog.Callback.When); WhenInvalid
	// where the rule lists the input as invoked and states no when, and on every other row
	When []CallbackWhen
	// Member is the key of the name of a member of an operand (catalog.Key("field:"+name)) the row's position is: the
	// call loads that member under the operand by its name first (catalog.Hop.Member, one load per call, operand and
	// member). On a row invoking a function (EndCallback, EndMethod, EndCallbackParam, EndCallbackResult:
	// InvokesMember) it is the member whose value is the function invoked (options.queryFn:
	// catalog.Callback.MemberOf), never the operand itself; on any other row (MemberPart) the member whose elements or
	// keys the row reads or writes, one level at a time — on an EndMemory row the target operand's member, whose part
	// it writes (LibPartElem, LibPartKey: a response's headers); on a PassIndex row the result's member the index
	// object is put in (an element's props); on any other row its source operand's member, whose part it passes
	// (PassElement, PassKey). Zero on every other row. Empty in a generation written before it was stored.
	Member []KeyHash
	// Invoked, on a row invoking a member of its operand (InvokesMember), is the set of the values the call's load of
	// that member under the operand gives — the function values the library invokes; NoIndex on every other row, and on
	// a row whose load the language's members do not key by name (no load is made: what is invoked is not known). Empty
	// in a generation written before it was stored.
	Invoked []SetID
}

// InvocationEnd reports whether end is a row of a function the callee invokes: the invocation (EndCallback,
// EndMethod) or one of its parameters or results.
func InvocationEnd(end LibraryEnd) bool {
	return end == EndCallback || end == EndMethod || end == EndCallbackParam || end == EndCallbackResult
}

// InvokesMember reports whether library row n invokes a function value that is a member of its operand (Member).
func (l *AcrossLibrary) InvokesMember(n int) bool {
	return n < len(l.Member) && l.Member[n] != (KeyHash{}) && InvocationEnd(l.End[n])
}

// MemberPart reports whether library row n reads or writes a part of a member of an operand or of a result (Member
// on a row invoking nothing).
func (l *AcrossLibrary) MemberPart(n int) bool {
	return n < len(l.Member) && l.Member[n] != (KeyHash{}) && !InvocationEnd(l.End[n])
}

// setterCell are the flags naming the memory a setter's row writes (SetterIntoMemory).
func setterCell() LibraryFlags { return LibFieldPath | LibPartElem | LibPartKey }

// SetterIntoMemory reports whether library row n passes an invoked function a setter the library makes whose calls
// write their argument 0 into memory the call names (catalog Passed.Into: a promise executor's resolve and reject),
// not the call's site state: an EndCallbackParam row of PassSiteSetter naming a cell (its field path or declared cell,
// or its part). Its writes are the call's rows SetterWrite matches.
func (l *AcrossLibrary) SetterIntoMemory(n int) bool {
	return l.End[n] == EndCallbackParam && l.Pass[n] == PassSiteSetter && l.Flags[n]&setterCell() != 0
}

// SetterWrite reports whether row w of the same call is a write of the memory setter row n (SetterIntoMemory) names:
// an EndMemory row of PassSiteState (no input: what the setter's calls pass) naming the same cell.
func (l *AcrossLibrary) SetterWrite(n, w int) bool {
	return l.Call[w] == l.Call[n] && l.End[w] == EndMemory && l.Pass[w] == PassSiteState && l.From[w] == NoIndex &&
		l.Field[w] == l.Field[n] && l.Flags[w]&setterCell() == l.Flags[n]&setterCell()
}

// InvokedSet is the set of the function values a member row n invokes (Invoked); ok false when the row invokes no
// member or its load is not stated.
func (l *AcrossLibrary) InvokedSet(n int) (SetID, bool) {
	if !l.InvokesMember(n) || n >= len(l.Invoked) || l.Invoked[n] == SetID(NoIndex) {
		return 0, false
	}
	return l.Invoked[n], true
}

// CallbackWhen is when, relative to the call, a library callee invokes a function it is handed, and how often.
type CallbackWhen uint8

// Callback timings. Now, Each and Maybe run on the caller's thread before the call returns; Later and Repeated after
// it returns (a timer, a spawned goroutine, a registered handler).
const (
	WhenInvalid  CallbackWhen = iota // no timing: the row invokes nothing, or the rule lists the input as invoked and states no when
	WhenNow                          // before the call returns, exactly once
	WhenEach                         // before the call returns, any number of times (per element, per comparison)
	WhenMaybe                        // before the call returns, at most once
	WhenLater                        // after the call returns, at most once
	WhenRepeated                     // after the call returns, any number of times
)

// Before reports whether the invocation runs before the call returns, on the caller's thread.
func (w CallbackWhen) Before() bool { return w == WhenNow || w == WhenEach || w == WhenMaybe }

// After reports whether the invocation runs after the call returns.
func (w CallbackWhen) After() bool { return w == WhenLater || w == WhenRepeated }

// The values of AcrossLibrary.Part that are no ordinal.
const (
	NoPart       = NoIndex     // the argument's place in the text is not stated
	PartTemplate = NoIndex - 1 // the operand is the format whose text holds the constant fragments
)

// FactMeasure is what of a position a library fact compares.
type FactMeasure uint8

// Fact measures.
const (
	FactMeasureInvalid FactMeasure = iota // zero value; never stored
	FactValue                             // the value itself
	FactLen                               // its length
	FactCap                               // its capacity
)

// FactOp is a library fact's comparison.
type FactOp uint8

// Fact comparisons.
const (
	FactOpInvalid FactOp = iota // zero value; never stored
	FactEq                      // ==
	FactNe                      // !=
	FactLt                      // <
	FactLe                      // <=
	FactGt                      // >
	FactGe                      // >=
)

// FactLit is the kind of the literal a library fact or condition compares with.
type FactLit uint8

// Fact literal kinds.
const (
	FactLitInvalid FactLit = iota // zero value: no literal (the fact compares with a term, FromSlot)
	FactLitNil                    // nil
	FactLitNumber                 // an integer: Lit
	FactLitString                 // a string: LitText
	FactLitBool                   // a boolean: Lit is 0 or 1
)

// AcrossLibraryFacts are what a library callee's rule says its source establishes at the call, besides where
// values come from (primitive V28): per call and fact one row — position End/Slot (a result slot, or an operand
// slot whose value or memory the fact is of), its measure, compared with a literal or with a term over another
// position of the call (FromEnd/FromSlot, its measure, divided, added to; Before: its value when the call began) —
// holding when every condition row of When holds (none: on every normal return). A fact of a value the library
// passes a function it invokes (EndCallbackParam) holds at every such invocation. A fact is a guarantee: the absence
// of a row says nothing. Strings holds the string literals.
type AcrossLibraryFacts struct {
	Call        []OpIx        // the call op
	End         []LibraryEnd  // EndResult: Slot is a result slot; EndMemory: an operand slot; EndCallbackParam: the operand invoked, the value it is passed at Param
	Slot        []uint32      // the position the fact is of
	Param       []uint32      // EndCallbackParam: the parameter of the function invoked in operand Slot; 0 otherwise
	Field       []KeyHash     // the field path below the position the rule names; zero for none
	Measure     []FactMeasure // what of it is compared
	Op          []FactOp      // the comparison
	LitKind     []FactLit     // the literal's kind; FactLitInvalid when the right side is a term
	Lit         []int64       // a number or boolean literal
	LitText     []StrIx       // a string literal; NoStr otherwise
	FromEnd     []LibraryEnd  // a term's position: a result slot or an operand slot; LibraryEndInvalid for a literal
	FromSlot    []uint32      `none:"index"` // the term's slot; NoIndex for a literal
	FromField   []KeyHash     // the term's field path; zero for none
	FromMeasure []FactMeasure // the term's measure
	Divide      []int32       // the term is divided by it when not 0
	Add         []int32       // and this is added
	Before      []uint8       // 1: the term's value when the call began
	When        []Span        // the conditions the fact holds under: a run of Conds rows
	Framework   []FrameworkID // the rule's catalogue package
	Rule        []uint32      // the rule's number in it
}

// AcrossFactConds are the conditions of library facts: a result or operand of the call compared with a literal.
type AcrossFactConds struct {
	End     []LibraryEnd  // EndResult: Slot is a result slot; EndMemory: an operand slot
	Slot    []uint32      // the position compared
	Measure []FactMeasure // what of it is compared
	Op      []FactOp      // the comparison
	LitKind []FactLit     // the literal's kind
	Lit     []int64       // a number or boolean literal
	LitText []StrIx       // a string literal; NoStr otherwise
}
