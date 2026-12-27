package shape

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Async is a promise-returning call (inventory S21): result 0 is a new promise whose fulfilled value is computed
// from each input in from and whose rejection reason is an error the callee makes (none of the inputs).
func Async(n uint8, from ...c.Endpoint) *S { return Sig(n).Fresh().DeriveInto(R0.Elem(), from...) }

// AsyncMade is a promise-returning call whose fulfilled value no input reaches: undefined, or a value the callee
// reads from outside (a file's content, a response).
func AsyncMade(n uint8) *S { return Sig(n).Fresh() }

// Then is a promise's then/catch/finally (inventory S16): result 0 is a new promise; the receiver's fulfilled value
// and rejection reason reach the callbacks given (onFulfilled at fulfilled, onRejected at rejected; None when the
// member has none), each run after the callee returns at most once and only when the argument is a function value
// (PerformPromiseThen: a missing or non-callable handler is the identity or a thrower); a callback's result, awaited,
// becomes the new promise's fulfilled value and its throw the new promise's rejection. What no callback handles
// passes through: p.then(f) passes p's rejection on, p.then(undefined, g) its fulfilled value.
func Then(n, fulfilled, rejected uint8) *S {
	s := Sig(n).Fresh().Into(R0.Elem(), Self.Elem()).Into(R0.Rejected(), Self.Rejected())
	handler := func(at uint8, from c.Endpoint) {
		fn := c.Arg(at)
		s.Calls(c.Callback{Function: fn, When: c.WhenLater, Params: []c.Passed{c.Pass(from)}, Results: Ret(P(R0.Elem())), Awaited: true,
			If: c.Arity(fn, c.FormFunction)})
	}
	if fulfilled != none {
		handler(fulfilled, Self.Elem())
	}
	if rejected != none {
		handler(rejected, Self.Rejected())
	}
	return s.Event(c.EventSchedule, c.Arg(firstOf(fulfilled, rejected))).Label(model.LabelSchedule)
}

// Finally runs the callback at argument 0 with no argument after the receiver settles; the new promise settles as
// the receiver did (the callback's value is dropped) unless the callback throws or its promise rejects: that
// rejection replaces.
func Finally() *S {
	r := R0.Rejected()
	return Sig(1).Fresh().Calls(c.Callback{Function: A0, When: c.WhenLater, Awaited: true, Rejects: &r, If: c.Arity(A0, c.FormFunction)}).
		Into(R0.Elem(), Self.Elem()).Into(R0.Rejected(), Self.Rejected()).Event(c.EventSchedule, A0).Label(model.LabelSchedule)
}

const none = 255

// None marks a promise member's absent callback (Then).
const None = none

func firstOf(a, b uint8) uint8 {
	if a != none {
		return a
	}
	return b
}

// Join is what a promise combinator's new promise is made of (Combinator).
type Join uint8

// Joins.
const (
	JoinAll     Join = iota + 1 // all: an array of the fulfilled values, rejects with the first rejection
	JoinSettled                 // allSettled: an array of records of each outcome, never rejects
	JoinRace                    // race: settles as the first input settles
	JoinAny                     // any: the first fulfilled value; rejects with an AggregateError of every rejection
)

// Combinator is Promise.all, allSettled, race or any (inventory S39 and the joins): it waits for the values of the
// iterable at argument 0, each a promise (its fulfilled value A0.Elem().Elem(), its rejection
// A0.Elem().Rejected()) or a plain value (A0.Elem(), taken as fulfilled).
func Combinator(j Join) *S {
	s := Sig(1).Fresh().Event(c.EventJoin, A0).Label(model.LabelJoin)
	values := []c.Endpoint{A0.Elem().Elem(), A0.Elem()}
	switch j {
	case JoinAll:
		s.Into(R0.Elem().Elem(), values...).Into(R0.Rejected(), A0.Elem().Rejected())
	case JoinSettled:
		s.DeriveInto(R0.Elem().Elem(), append(values, A0.Elem().Rejected())...)
	case JoinRace:
		s.Into(R0.Elem(), values...).Into(R0.Rejected(), A0.Elem().Rejected())
	case JoinAny:
		s.Into(R0.Elem(), values...).DeriveInto(R0.Rejected(), A0.Elem().Rejected())
	}
	return s
}

// ErrorFirst is a Node callback API (inventory S20): the callback at argument cb (c.LastFuncIndex: the trailing
// function argument after optional ones; a call without one calls nothing) runs once after the callee returns,
// with (error, ...results): the error is one the callee makes (or absent), each result is what results states
// (c.Made for a value no input reaches, PassDerived for one read or computed from an input).
func ErrorFirst(n, cb uint8, results ...c.Passed) *S {
	return Sig(n).Void().Calls(c.Callback{Function: c.Arg(cb), When: c.WhenLater, Params: append([]c.Passed{c.Made()}, results...)}).
		Event(c.EventSchedule, c.Arg(cb)).Label(model.LabelSchedule)
}
