package catalog

import "github.com/corbulo-ai/scrinia/internal/model"

// PassKind is what a library passes a parameter of a function it invokes.
type PassKind uint8

// Pass kinds. An element or a key of an input is the input's endpoint with that part (From.Elem(), From.Keys()).
const (
	PassInvalid  PassKind = iota // zero value; never in a rule
	PassValue                    // the value at From (computed from it when Derived)
	PassBelow                    // what the input From points at
	PassMade                     // a value the library makes
	PassExternal                 // a value code outside the repository chooses, of Source
	// The call-site state's values the library passes (SiteState): no input reaches them.
	PassSiteSetter // the setter of the call's site state (a store's set)
	PassSiteGetter // a function returning the site's state (a store's get)
	PassSiteState  // the site's state itself (a reducer's current state)
	PassSiteAction // what the setter's calls pass (a reducer's action)
)

// Passed is what an invocation passes one parameter of the invoked function.
type Passed struct {
	Kind    PassKind
	From    *Endpoint         `json:",omitempty"` // the input, for PassValue and PassBelow
	Derived bool              `json:",omitempty"` // computed from From and from values the library makes (filepath.Walk's path)
	Source  model.InputSource `json:",omitempty"` // PassExternal: where the value comes from
	// Body, on a request value passed (PassExternal of InputRequest), is the member of it the request's body is, as
	// the follow names members: a field's name (net/http's Request.Body) or a declared cell's (a framework context's
	// body). A network hop enters it (memgraph's payload family); empty: the body's member is not known.
	Body string `json:",omitempty"`
	// Class is the class of the value passed when the library states it (Express passes a handler its Request and
	// Response): the invoked function's parameter is an instance of it at this invocation, whatever the function's
	// own declaration says (none, in JavaScript). Nil: the rule states none.
	Class *ClassName `json:",omitempty"`
	// Into, on a setter passed (PassSiteSetter), is the memory its calls write their argument 0 into: a cell of an
	// input or of a result of the call (a promise's fulfilled value and rejection, which the executor's resolve and
	// reject settle), not the call's site state. Nil: the setter writes the call's SiteState.
	Into *Endpoint `json:",omitempty"`
}

// SetterInto is a function value the callee makes whose calls write their argument 0 into the memory at e (a
// promise executor's resolve into the promise's fulfilled value, its reject into the promise's rejection).
func SetterInto(e Endpoint) Passed { return Passed{Kind: PassSiteSetter, Into: &e} }

// ClassName is a class by its package and name, as a typed call of its methods names it (Syms.Pkg, Syms.Recv).
type ClassName struct {
	Pkg, Name string
}

// HTTPRequest is the request a net/http handler is passed (by net/http and every router serving net/http handlers):
// the client's, its body the field Request.Body (net/http@go1.25.7 src/net/http/request.go:188 Body io.ReadCloser;
// 1079 readRequest, whose readTransfer sets it from the connection).
func HTTPRequest() Passed {
	return Passed{Kind: PassExternal, Source: model.InputRequest, Body: "Body"}
}

// Pass is the value at input e passed unchanged.
func Pass(e Endpoint) Passed { return Passed{Kind: PassValue, From: &e} }

// PassDerived is a value computed from the value at input e (a substring of it, an entry built from it).
func PassDerived(e Endpoint) Passed { return Passed{Kind: PassValue, From: &e, Derived: true} }

// Made is a value the callee makes itself (an index, a setter, a timestamp): no input reaches it.
func Made() Passed { return Passed{Kind: PassMade} }

// Returned is where one result of an invoked function goes.
type Returned struct {
	To  *Endpoint `json:",omitempty"` // nil: consumed by the library; a result: reaches it; an argument or the receiver: written below it
	How How
	// State, with no To: the result becomes the call's site state (SiteState: a store's initialiser's result), which
	// reaches the state's readers as what its setter's calls write does
	State bool `json:",omitempty"`
}

// When is when, relative to the call, the callee invokes a function and how often.
type When uint8

// When values. A rule that only lists an input under Summary.Invokes states none of them.
const (
	WhenInvalid  When = iota // zero value; never in a rule
	WhenNow                  // before it returns, exactly once
	WhenEach                 // before it returns, any number of times (per element, per comparison)
	WhenMaybe                // before it returns, at most once (a condition of the inputs or the object decides)
	WhenLater                // after it returns, at most once (a timer, a settled promise, a spawned goroutine)
	WhenRepeated             // after it returns, any number of times (a handler, a listener, an interval)
)

// Later reports whether the invocation happens after the callee returns.
func (w When) Later() bool { return w == WhenLater || w == WhenRepeated }

// Callback is one invocation the callee makes of an input: which input, when, how, and what it passes and receives.
// It states more than an Invokes entry for the same input, which says only that the input is invoked.
type Callback struct {
	Function Endpoint // the input invoked: an argument or the receiver
	Method   *Callee  `json:",omitempty"` // nil: Function is a function value, called itself; set: the interface method called on it
	Optional bool     `json:",omitempty"` // with Method: called only where the operand's type has it (a type assertion in the library)
	// Match, with Method, is the method's slot in a nominal language (lang/java: its name and erased parameter
	// types, "run()"): the method called is the one the operand's class and its subtypes run in that slot, as a call
	// of Method through the operand's static type dispatches (link nominalCallback). Empty: the method by its name in
	// the operand's method set.
	Match string `json:",omitempty"`
	When  When
	// This, for a function value (no Method), is what the callee passes as the invoked function's receiver (this);
	// nil: none.
	This   *Passed  `json:",omitempty"`
	Params []Passed `json:",omitempty"` // one per parameter of the invoked function, in order (a method's receiver is never listed)
	// ParamsByType is what the invocation passes a parameter of the invoked function by the parameter's declared
	// type, in whatever position it is (a framework that decides what a registered handler receives from each
	// parameter's type: an extractor). A parameter whose type no entry names is passed nothing the rule states.
	ParamsByType []ByType `json:",omitempty"`
	// Rest, when set, is what the invoked function receives after Params: an argument endpoint means the callee's own
	// arguments from that index on, in order (a timer's extra arguments); an endpoint's elements mean those elements
	// in order (apply).
	Rest *Endpoint `json:",omitempty"`
	// Results are one per result of the invoked function. After the call returns (When.Later) a result reaches no
	// result of the call itself, only a part of one (a promise's fulfilled value), memory below an input, or nothing.
	Results []Returned `json:",omitempty"`
	// Awaited: the callee waits for the invoked function's result as a promise: its fulfilled value, not the promise,
	// goes where Results say, and its rejection to Rejects, else to the rejected part of the first result's To.
	Awaited bool `json:",omitempty"`
	// Rejects is where what the invoked function raises goes — with Awaited, its awaited result's rejection too —
	// when the callee catches it there: an awaited invocation's default is the rejected part of the first result's To
	// (Raises makes it explicit), which finally replaces (its callback's value is dropped and its rejection replaces
	// the new promise's settlement); a query's fetcher puts it in the hook result's error; a promise's executor's throw
	// rejects the promise it makes.
	Rejects *Endpoint `json:",omitempty"`
	// Unwinds says what the invoked function raises leaves the call: the call raises it, as a raise unwinds through
	// any caller (a sort's comparison that panics, a forEach callback that throws). Raises sets it — a rule never
	// states it — on an invocation before the call returns that is not awaited and names no Rejects, unless the callee
	// stops every raise inside it (Entry.Catches). An invocation after the call returns raises into the code that
	// runs it then (a dispatcher, an event loop): no row states it.
	Unwinds bool `json:",omitempty"`
	// Disposer: the invoked function's result is a function the callee calls later (an effect's cleanup).
	Disposer bool `json:",omitempty"`
	// Accumulate: each invocation after the first receives the previous invocation's result as its parameter 0 (a
	// fold's accumulator); Params[0] is then what the first invocation receives.
	Accumulate bool `json:",omitempty"`
	// If, when set, is the condition over the call's arguments under which the callee makes this invocation (a form
	// of an overloaded API); it is not made otherwise.
	If *Condition `json:",omitempty"`
	// Queued, with When later or repeated: the callee queues the invocation on the caller's own event loop (a
	// cooperative scheduler on the caller's thread: a timer, a promise reaction, a task), so it runs no earlier than
	// the caller's next suspension point (model.LibQueued); unset, it may run at once on another thread.
	Queued bool `json:",omitempty"`
}

// Raises is entry e's summary with where each invocation's raise goes made explicit (the row form model.LibRaised,
// catalog.Hops): an awaited invocation naming no Rejects whose first result goes into the fulfilled value of a position
// (PartElem, one level deep) raises into that position's rejection (a then's callback: its throw rejects the new
// promise); an invocation before the call returns that is neither awaited nor names Rejects Unwinds unless e stops
// every raise inside its call (Entry.Catches). An awaited invocation with no such result raises into the callee,
// which consumes it (assert.rejects). The summary itself when nothing changes; never written in place.
func Raises(e *Entry) *Summary {
	s := e.Summary
	if s == nil || len(s.Callbacks) == 0 {
		return s
	}
	out := *s
	out.Callbacks = append([]Callback(nil), s.Callbacks...)
	changed := false
	for i := range out.Callbacks {
		cb := &out.Callbacks[i]
		switch {
		case cb.Rejects != nil:
		case cb.Awaited:
			if len(cb.Results) == 0 || cb.Results[0].To == nil {
				continue
			}
			if to := *cb.Results[0].To; to.Part == PartElem && to.Inner == PartWhole {
				to.Part = PartRejected
				cb.Rejects, changed = &to, true
			}
		case !cb.When.Later() && !e.Catches:
			cb.Unwinds, changed = true, true
		}
	}
	if !changed {
		return s
	}
	return &out
}

// External says a value comes from outside the program: To (a result, or the memory below an argument or the
// receiver) holds a value of Source.
type External struct {
	To     Endpoint
	Source model.InputSource
	// Body, on a message value from outside (InputMessage), is the member of it the message's payload is, as Passed.Body
	// names a request's body: a payload hop enters it (memgraph's payload family).
	Body string `json:",omitempty"`
}

// ByType is what an invocation passes a parameter whose declared type is Type: the type's identity (its package,
// owner and name; generic arguments aside), and Pass, what the parameter receives. Pass nil: the framework injects
// a value the program registered elsewhere (the router's state, a provider); dependency injection is not built, so
// no row states it and the parameter's origins stay open.
type ByType struct {
	Type Callee
	Pass *Passed `json:",omitempty"`
}

// ByTypeOf is the entry of cb.ParamsByType naming type t; ok false when none does.
func (cb *Callback) ByTypeOf(t Callee) (ByType, bool) {
	for _, b := range cb.ParamsByType {
		if b.Type == t {
			return b, true
		}
	}
	return ByType{}, false
}
