package model

// ValueFlowRecord is the generation's value flow, decided over the held generation once
// when it is published and stored as a named record under its manifest address (store.GenValueFlowName). Every value
// a repository op makes and that can be called, dispatched on or sent on (a creation: an allocation, a function value,
// a channel) is followed forward, as a set of creations, over the hops the index stores: an operand's origins, a
// local's definitions, an argument to its parameter and a result to its call, a field or package variable from its
// writes to its reads, a capture from its definitions, an iterator's yield arguments to the loop's targets. The call
// graph grows with the sets: a dispatch call runs the candidates of the types its receiver's creations have (made of,
// or converted to), a call through a function value the callables its callee value's creations make. A value from
// outside the repository (a library result, a parameter of a callable outside code may call, a field outside code
// writes, an op the run does not place) makes what it reaches Open, with that reason: no row the run does not decide
// is closed. Callables and creations are call-layer nodes and rows of their callable's body.
type ValueFlowRecord struct {
	Head ValueFlowHead // its size, or that the run failed
	// the sites, one row per call through a function value, dispatch call, range over a function and channel op of
	// a callable with facts, ascending by callable then op
	SiteFn      []uint32        // the site's callable
	SiteOp      []OpIx          // the site
	SiteKind    []ValueSiteKind // what the site is
	SiteSet     []uint32        `none:"index"` // the creations its watched value can be: a row of Sets; NoIndex when none
	SiteCallees []Span          // the callables it runs: a run of Callee (none for a channel op)
	SiteWhy     []Reason        // ReasonInvalid: the set and the callees are all it can be; else why more may reach it
	// SitePerDecl is 1 for a call through a function value, or a channel op, whose callee value or channel is read
	// from a field on a base whose objects the run does not know (Open, an object not told apart, none): the read
	// takes the field's per-declaration place, every write of the field, not the writes of the object it reads
	// (fields per object); 0 otherwise
	SitePerDecl []uint8
	Callee      []uint32 // callables, ascending within a site's run
	// the creation sets, each stored once (distinct sets: a run of the Member columns, ascending by callable then op)
	Sets     []Span   // a set's members: a run of the Member columns
	MemberFn []uint32 // the creation's callable
	MemberOp []OpIx   // the op making it
	// the callables code outside the repository may call through a value of theirs (a function value of theirs, or an
	// object whose method they are, reaches that code), ascending: their parameters hold what that code passes
	EscapeFn  []uint32 // the callable
	EscapeWhy []Reason // how its value reaches outside code: the reason of the break where it leaves what the run follows (NoPointsTo, OutsideCode, MissingDependency, ...)
	// the channels code outside the repository may hold (a make that reaches it: that code may send on it, receive
	// from it or close it), ascending by callable then op
	ChanEscFn  []uint32 // the make's callable
	ChanEscOp  []OpIx   // the make
	ChanEscWhy []Reason // how it reaches outside code, as EscapeWhy states it for a callable
	// the arguments: per call site and repository callee it runs, per function-valued or object parameter the run
	// follows, the set the argument passes there when closed, or the reason it is open (no set: a question entered
	// through the site is open there); a parameter with no row there is refined by nothing
	ArgFn     []uint32 // the call's callable
	ArgOp     []OpIx   // the call
	ArgCallee []uint32 // the callable it runs there
	ArgPos    []uint32 `none:"index"` // the parameter's position; NoIndex for the receiver
	ArgSet    []uint32 `none:"index"` // its set: a row of Sets; NoIndex when none
	ArgWhy    []Reason // ReasonInvalid: the set is all the argument can be; else why not
	// Strings holds, on an Absent record (Head.Absent set), what failed: its one string
	Strings Strings
}

// ValueFlowHead states the record's size, or that the value-flow run failed.
type ValueFlowHead struct {
	Sites   uint32 // site rows; 0 on an Absent record, whose columns are empty
	Callees uint32 // callee rows
	Sets    uint32 // set rows
	Members uint32 // member rows
	Escapes uint32 // escape rows
	// ChanEscapes is the channel escape rows
	ChanEscapes uint32
	Args        uint32 // argument rows
	// Absent is why the value-flow run failed alone at publication: every site's value is not known;
	// ReasonInvalid when the run succeeded
	Absent Reason
}

// ValueSiteKind is what a value-flow site is.
type ValueSiteKind uint8

// Value-flow site kinds.
const (
	ValueSiteInvalid  ValueSiteKind = iota // zero value; never stored
	ValueSiteCall                          // a call through a function value: its callee value's creations, the callables they make
	ValueSiteDispatch                      // a call through a dispatch node: its receiver's creations, the candidates their types run
	ValueSiteRange                         // a range over a function: its ranged value's creations, the iterators they make
	ValueSiteChannel                       // a send, receive, range over or close of a channel: its channel's creations (the makes)
	ValueSiteInvoked                       // a library call whose rule invokes a value it is handed and keeps it nowhere: the creations handed, the callables they make
)
