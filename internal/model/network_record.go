package model

// MatchForm is how a network client call's request matches a route.
type MatchForm uint8

// Match forms.
const (
	MatchInvalid  MatchForm = iota // zero value; never stored
	MatchConstant                  // the call's path is constant and equal to the route's after normalisation
	MatchTemplate                  // the call's non-constant parts sit at the route's parameter or catch-all segments
	MatchSuffix                    // only a suffix of the call's constant path is the route's path: a name heuristic
	// MatchName: a publication or an invocation by name (a topic, a task, workflow or activity name) whose constant
	// name is the name a subscription or registration receives under, or that its pattern matches (the S4 match,
	// generalised from paths to names)
	MatchName
)

// HostBasis is what says the client call's host is the generation's server.
type HostBasis uint8

// Host bases.
const (
	HostInvalid  HostBasis = iota // zero value; never stored
	HostDeclared                  // configuration or deployment facts name the serving repository
	HostUnknown                   // nothing states the host: the part before the path is not compared
)

// NetworkRecord is the generation's network run: every network client call (an
// effect call with an EffectURL operand) matched to the routes of the generation that may serve it, made once when
// the generation is published, after the wiring run whose routes it reads, and stored as a named record under its
// manifest address (store.GenNetworkName). Every row is a candidate: another program may serve or send the same
// request. Calls and callables are call-layer nodes; ops are rows of their callable's body. A request is matched per
// calling context of the call that sends it: a row's client call is the outermost call site whose argument fixes a
// constant part of the request (a wrapper's caller: api.get("/projects/"+p)), and the call that sends it (the
// wrapper's fetch) is kept beside it; both are the sending call when no call site of its callable fixes one.
//   - a match row: a client call → the route item and its handler callable, with the match form, the host basis and
//     the method the call sends (MethodAny when it is not known: it matched a route of any method);
//   - an unmapped row: a client call with no match row, and why (DynamicName: its path has no constant segment;
//     NoPointsTo: the request object it sends comes from no call its origins reach; ReasonInvalid: no route of the
//     generation serves it).
//
// A publication or an invocation by name (memgraph's PubSubPayloads) has rows of the same columns: a match row of form
// MatchName per function registered under its name (RouteFn the registering call's callable, RouteRow NoIndex: no
// wiring item states the name, Method MethodNone), an unmapped row DynamicName where its name is no constant, and,
// where it names a constant nothing of the generation receives under, an unmapped row of no reason when every
// registration of the program is known, else one of reason OpenDispatch: a registration under that name may sit where
// the program's registrations are not known (a registration under a name no constant states, one whose handler did
// not resolve, a call whose callee did not resolve that is handed a function, code not modelled).
type NetworkRecord struct {
	Head NetworkHead // its size, or that the run failed
	// match rows
	CallFn   []uint32        // the client call's callable
	CallOp   []OpIx          // the client call
	SentFn   []uint32        // the call that sends the request: its callable
	SentOp   []OpIx          // the call that sends the request
	RouteFn  []uint32        // the route's wiring item: its callable
	RouteRow []uint32        // and its row in that callable's AcrossWiring
	Handler  []uint32        // the route's handler callable
	Match    []MatchForm     // how the call matches the route
	Host     []HostBasis     // what says the call's host is this server
	Method   []RequestMethod // the method the call sends
	// unmapped rows
	UnmappedFn     []uint32 // the client call's callable
	UnmappedOp     []OpIx   // the client call
	UnmappedSentFn []uint32 // the call that sends the request: its callable
	UnmappedSentOp []OpIx   // the call that sends the request
	UnmappedReason []Reason // DynamicName: no constant segment; NoPointsTo: the request's making call not reached; OpenDispatch: a registration of its name may sit where the program's registrations are not known; ReasonInvalid: no route serves it
	// Strings holds, on an Absent record (Head.Absent set), what failed: its one string
	Strings Strings
	// Payload are the payload rows of the match rows (appended; a generation without them states no payload hop)
	Payload NetworkPayloads
}

// NetworkPayloads are the data one program sends and another receives (data across processes):
//   - per match row of the network run, the data the request carries to the handler: the sending call's body operand
//     (an EffectData row of the call that sends the request, or, for a request object it is given, of each call that
//     made the request: http.NewRequest's body), and the handler's parameter the request value is passed in, with the
//     member of that value its body is (the catalogue's Passed.Body: net/http's Request.Body field, a framework
//     context's declared body cell). A match row whose request has no body operand has no payload row;
//   - per published message (a call labelled Publish with a topic and data operand) and subscription of its topic
//     (a call with a topic or pattern role, matched by the constant text: a pattern as a glob), the data and the
//     subscription's receiving value: the parameter of the handler it registers (a message passed from outside), or
//     the result of a call receiving the subscription's message (an external message result), with the member of it
//     the payload is (Passed.Body, External.Body). Row is NoIndex. A publication whose topic is no constant has one
//     row with no receiver (Recv NoIndex), Reason DynamicName; one whose constant topic no receiver takes, where
//     the program's registrations are not all known, one per datum no receiver takes, Reason OpenDispatch.
//
// Every row is a candidate: another program may send or receive the same data.
type NetworkPayloads struct {
	Row []uint32 `none:"index"` // the match row; NoIndex for a published message
	Fn  []uint32 // the callable of the op whose operand is the data
	// Op is that op: the sending call, or, for data that is a member of an object the call is given (fetch's
	// init.body), the FieldWrite of that member
	Op   []OpIx
	Slot []uint32 // the data's operand slot of it (Origins.Operand numbering; a FieldWrite's value is slot 2)
	// Recv is the receiving callable: the handler of the match row, the subscription's handler or the callable of
	// its receiving call; NoIndex for a publication whose topic is no constant
	Recv []uint32
	// Param is the position of Recv's parameter the request or message value is passed in, as the registration's
	// rule states it (a value passed from outside); NoIndex when the receiver is a receiving call's result, or no
	// rule states one
	Param []uint32
	// RecvOp is the call op of Recv whose result is the message (a subscription's receiving call) or the request's
	// body (a route handler's call returning it); NoIndex otherwise
	RecvOp []OpIx
	// Member is the key of the member of the receiving value the data is (catalog.Key("field:" + the rule's Body));
	// catalog.Key("whole:") when the receiving value is the data itself (a call returning the body); zero when the
	// rule names the value and not its member
	Member []KeyHash
	// Reason is why the receiver is not stated: DynamicName for a publication whose topic is no constant;
	// OpenDispatch for one whose constant topic no receiver the program states takes, where one it does not state
	// may (an unmapped row OpenDispatch); ReasonInvalid otherwise
	Reason []Reason
	// Written, on a row of a setter a library call makes whose calls write memory (AcrossLibrary.SetterIntoMemory: a
	// promise executor's resolve), is the call's write row (an index into Recv's AcrossLibrary rows, of RecvOp) the
	// data is written by: the memory the call defines on that row's cells receives it. NoIndex on every other row.
	Written []uint32
}

// NetworkHead states the record's size, or that the network run failed.
type NetworkHead struct {
	Rows uint32 // match rows; 0 on an Absent record, whose columns are empty
	// Absent is why the network run failed alone at publication: every answer that needs it is
	// incomplete; ReasonInvalid when the run succeeded
	Absent Reason
	// Lacks is, on a record the run made, the Absent reason of the input record it was made without (the wiring
	// record, else the reach record the wiring and network runs read: its run failed alone at publication):
	// every decision the run reads that input for is a break or an undecided row with this reason, and an answer
	// reading what the record builds carries it. ReasonInvalid: made with every input present (a record stored
	// before the field reads so)
	Lacks Reason
}
