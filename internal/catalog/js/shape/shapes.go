package shape

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Each is an element callback (inventory S13): the callback at argument 0 runs before the callee returns, once per
// element of the receiver, with (element, index, receiver) and argument 1 as its this; result, when set, is where
// each callback result goes.
func Each(result *c.Endpoint) *S {
	return Sig(2).Calls(c.Callback{Function: A0, When: c.WhenEach, This: T(c.Pass(A1)),
		Params: []c.Passed{c.Pass(Self.Elem()), c.Made(), c.Pass(Self)}, Results: Ret(result)})
}

// EachOf is Each over the elements of argument at (a static such as Array.from(items, fn) or Object.groupBy):
// the callback is argument fn with (element, index).
func EachOf(n, at, fn uint8, result *c.Endpoint) *S {
	return Sig(n).Calls(c.Callback{Function: c.Arg(fn), When: c.WhenEach, Params: []c.Passed{c.Pass(c.Arg(at).Elem()), c.Made()}, Results: Ret(result)})
}

// EachEntry is a keyed collection's forEach: the callback at argument 0 runs once per entry with (value, key,
// receiver), argument 1 as its this.
func EachEntry() *S {
	return Sig(2).Void().Calls(c.Callback{Function: A0, When: c.WhenEach, This: T(c.Pass(A1)),
		Params: []c.Passed{c.Pass(Self.Elem()), c.Pass(Self.Keys()), c.Pass(Self)}})
}

// Fold is reduce (inventory S14): the callback at argument 0 runs once per element with (accumulator, element,
// index, receiver), each call after the first receiving the previous call's result as the accumulator. The first
// accumulator is argument 1 when it is passed; without it, the first element is (and the callback starts at the
// second), so [x].reduce(f) returns x without calling f. The result is the last callback result, argument 1 for no
// elements, or the only element. With no argument 1 and no elements it throws.
func Fold() *S {
	cb := func(acc c.Endpoint, form c.ArgForm) c.Callback {
		return c.Callback{Function: A0, When: c.WhenEach, Params: []c.Passed{c.Pass(acc), c.Pass(Self.Elem()), c.Made(), c.Pass(Self)},
			Results: Ret(P(R0)), Accumulate: true, If: c.Arity(A1, form)}
	}
	return Sig(2).Calls(cb(A1, c.FormPassed)).Calls(cb(Self.Elem(), c.FormAbsent)).Copy(A1, Self.Elem()).Throws()
}

// Compare is a sort comparator: the callback at argument 0 runs any number of times before the callee returns
// with two elements of the receiver.
func Compare() *S {
	return Sig(1).Calls(c.Callback{Function: A0, When: c.WhenEach, Params: []c.Passed{c.Pass(Self.Elem()), c.Pass(Self.Elem())}})
}

// Elements is a fresh collection whose elements are the elements of each input (slice, concat, Object.values).
func Elements(n uint8, from ...c.Endpoint) *S {
	s := Sig(n).Fresh()
	for _, f := range from {
		s.Into(R0.Elem(), f)
	}
	return s
}

// ReadElem is an element read (inventory S03): result 0 is an element of the receiver, or absent.
func ReadElem(n uint8) *S { return Sig(n).Copy(Self.Elem()).Maybe() }

// Insert writes arguments into the receiver's elements (inventory S04); the result is made by the callee unless the
// member returns the receiver (Alias).
func Insert(n uint8, from ...c.Endpoint) *S { return Sig(n).Into(Self.Elem(), from...) }

// Remove takes an element out of the receiver: it writes the receiver's elements and returns the element, or
// absent.
func Remove(n uint8) *S { return ReadElem(n).Clears(Self.Elem()) }

// Text is a string computed from the receiver and the content arguments (a string method, inventory S06): only the
// arguments whose characters appear in the result are inputs; a position, a count or a pattern is not.
func Text(n uint8, content ...c.Endpoint) *S {
	return Sig(n).Derive(append([]c.Endpoint{Self}, content...)...)
}

// Pure is a value computed from the inputs with no effect (a conversion, a codec, arithmetic: inventory S01, S08).
func Pure(n uint8, from ...c.Endpoint) *S { return Sig(n).Derive(from...) }

// Test is a predicate or a measure: the result is a boolean or number the callee makes from its inputs (an index,
// a length, a comparison); no input reaches it as content.
func Test(n uint8) *S { return Sig(n) }

// Timer schedules the callback at argument cb (inventory S15): it runs after the callee returns (once, or
// repeatedly), receiving the callee's arguments from rest on; the result is the timer's handle.
func Timer(n, cb, rest uint8, when c.When) *S {
	cbk := c.Callback{Function: c.Arg(cb), When: when}
	if rest < n {
		cbk.Rest = P(c.Arg(rest))
	}
	return Sig(n).Variadic().Calls(cbk).Event(c.EventSchedule, c.Arg(cb)).Label(model.LabelSchedule)
}

// Cancel stops a scheduled callback or a pending operation (clearTimeout, abort).
func Cancel(n uint8) *S { return Sig(n).Void().Label(model.LabelCancel) }

// Listener registers the callback at argument cb under the event named by argument event (a W8 registration): it
// runs after the callee returns, any number of times (once with once), with what the event's publisher passes.
// The result is undefined unless the member returns its receiver (Alias).
func Listener(n, event, cb uint8, when c.When) *S {
	e, h := c.Arg(event), c.Arg(cb)
	return Sig(n).Void().Calls(c.Callback{Function: h, When: when}).Wire(c.Wiring{Kind: c.WireRegister, Path: &e, Handler: &h})
}

// Convert says the value or memory at to is a conversion of each input (a string made by the value's own toString,
// a number by ToNumber): Transformed, never a copy of the stored object.
func (s *S) Convert(to c.Endpoint, from ...c.Endpoint) *S { return s.flows(to, c.HowTransformed, from) }

// Publish sends the arguments after the event name (argument 0) to the event's listeners or the channel (W10).
func Publish(n uint8) *S { return Sig(n).Variadic().Label(model.LabelPublish) }

// Exit never returns: the process ends (no finally block runs).
func Exit(n uint8) *S { return Sig(n).Void().Exit(model.LeaveProcessExit) }

// Log writes its arguments to a log (the console): no value relation.
func Log(n uint8) *S { return Sig(n).Variadic().Void().Label(model.LabelLog) }

// External says the value at to (a result, a part of one, or memory below an input) comes from outside the
// program, of source src: the call is where such a value enters.
func (s *S) External(to c.Endpoint, src model.InputSource) *S {
	s.e.Summary.Externals = append(s.e.Summary.Externals, c.External{To: to, Source: src})
	return s
}

// Role says the input at e is what role names to the call's effect (the path a file operation acts on).
func (s *S) Role(role model.EffectRole, e c.Endpoint) *S {
	s.e.Roles = append(s.e.Roles, c.OperandRole{Role: role, At: e})
	return s
}

// RoleIf is Role under conditions on the call's form (catalog.OperandRole.If).
func (s *S) RoleIf(role model.EffectRole, e c.Endpoint, when ...c.Condition) *S {
	s.e.Roles = append(s.e.Roles, c.OperandRole{Role: role, At: e, If: when})
	return s
}

// LabelIfText says the call carries label where the operand at e is written with the literal text at the call
// (catalog.TextLabel): the event name a listener registration is given.
func (s *S) LabelIfText(label model.LabelKind, e c.Endpoint, text string) *S {
	s.e.TextLabels = append(s.e.TextLabels, c.TextLabel{Label: label, At: e, Text: text})
	return s
}

// MemberRole says member field of the object at e is what role names to the call's effect (an axios config's url).
func (s *S) MemberRole(role model.EffectRole, e c.Endpoint, field string) *S {
	e.Field = field
	s.e.Roles = append(s.e.Roles, c.OperandRole{Role: role, At: e})
	return s
}

// Method says the request the call sends has method m (axios.get: GET).
func (s *S) Method(m model.RequestMethod) *S {
	s.e.Roles = append(s.e.Roles, c.OperandRole{Role: model.EffectMethod, Method: m})
	return s
}

// CalledMember says, in a rule for every member of a type, that role is the name of the member the call calls (a
// proxy's member invokes, by its name, what is registered under it).
func (s *S) CalledMember(role model.EffectRole) *S {
	s.e.Roles = append(s.e.Roles, c.OperandRole{Role: role, Member: true})
	return s
}

// Complete says the rule lists every operand that has a role (catalog.Entry.RolesComplete), the last role's input
// being the variadic parameter when variadic is set (RolesVariadic).
func (s *S) Complete(variadic bool) *S {
	s.e.RolesComplete, s.e.RolesVariadic = true, variadic
	return s
}

// MethodMember says the request's method is member field of the object at e, and m when the object or the member
// is not given (fetch's init.method, GET by default).
func (s *S) MethodMember(e c.Endpoint, field string, m model.RequestMethod) *S {
	e.Field = field
	s.e.Roles = append(s.e.Roles, c.OperandRole{Role: model.EffectMethod, At: e, Method: m})
	return s
}

// Handler is a request handler a server calls later, for every request, with (request, response): the request is
// from outside the program (model.InputRequest), as the Go catalogue passes a registered net/http handler its
// *http.Request. fn is the argument the handler is, or, with cond, the argument when cond holds.
func Handler(fn c.Endpoint, cond *c.Condition) c.Callback {
	return c.Callback{Function: fn, When: c.WhenRepeated, If: cond,
		Params: []c.Passed{{Kind: c.PassExternal, Source: model.InputRequest}, c.Made()}}
}
