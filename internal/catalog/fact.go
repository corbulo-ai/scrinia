package catalog

import (
	"fmt"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Measure is what of a position a fact or condition compares.
type Measure uint8

// Measures.
const (
	MeasureInvalid Measure = iota // zero value; never in a rule
	MeasureValue                  // the value itself
	MeasureLen                    // its length
	MeasureCap                    // its capacity
)

// Comparison is a comparison operator.
type Comparison uint8

// Comparisons.
const (
	CompareInvalid Comparison = iota // zero value; never in a rule
	CompareEq                        // ==
	CompareNe                        // !=
	CompareLt                        // <
	CompareLe                        // <=
	CompareGt                        // >
	CompareGe                        // >=
)

// LitKind is the kind of a literal a fact or condition compares with.
type LitKind uint8

// Literal kinds.
const (
	LitInvalid LitKind = iota // zero value; never in a rule
	LitNil                    // nil (Value is empty)
	LitNumber                 // an integer, in decimal
	LitString                 // a string (Value is its text)
	LitBool                   // true or false
)

// Literal is a constant a fact or condition compares with.
type Literal struct {
	Kind  LitKind
	Value string `json:",omitempty"`
}

// Term is the right side of a fact that compares two positions: the measure of Of, divided by Divide when set
// (integer division), plus Add. Before says the value is the one Of held when the call began (the length of a slice
// before the callee appended to it); otherwise it is the value when the call returns.
type Term struct {
	Of      Endpoint
	Measure Measure
	Divide  int  `json:",omitempty"`
	Add     int  `json:",omitempty"`
	Before  bool `json:",omitempty"`
}

// Cond is a condition a fact holds under: a result, an argument or the receiver compared with a literal
// (the error result is nil; an argument is not empty).
type Cond struct {
	Of      Endpoint
	Measure Measure
	Op      Comparison
	Lit     Literal
}

// PassedAt names a value an invocation passes: parameter Param of the function callback Callback of the summary
// invokes (indexes of Summary.Callbacks and of its Params).
type PassedAt struct {
	Callback uint8
	Param    uint8
}

// Fact is what the library's source establishes of a position when the call returns normally, besides where its
// value comes from: its value, length or capacity compared with a literal or with a term over another position,
// under the conditions When (none: on every normal return). Of is a result, an argument or the receiver (its value
// after the call, or with a field or Below the memory below it); or, with Passed set and Of left zero, the fact is
// of a value the library passes a function it invokes (the indexes a sort passes its less function), holding at
// every such invocation. A fact is a guarantee: the absence of one says nothing.
type Fact struct {
	Of      Endpoint
	Passed  *PassedAt `json:",omitempty"`
	Measure Measure
	Op      Comparison
	Lit     *Literal `json:",omitempty"`
	Term    *Term    `json:",omitempty"`
	When    []Cond   `json:",omitempty"`
}

// validateFacts checks the summary's facts against its own signature shape; fail reports one failure. A fact names
// a position of the signature (or a value a callback of the summary passes), a known measure and operator, exactly
// one right side — a well-formed literal or a term over a position of the signature other than the fact's own
// (unless the term is the position's value before the call) — and well-formed conditions.
func (e *Entry) validateFacts(fail func(format string, args ...any)) {
	s := e.Summary
	position := func(what string, x Endpoint) {
		if err := validParts(x); err != nil {
			fail("%s: %w", what, err)
		}
		switch {
		case x.Kind == model.PositionArg && x.Index >= s.Params:
			fail("%s: argument %d outside %d parameters", what, x.Index, s.Params)
		case x.Kind == model.PositionResult && x.Index >= s.NResults:
			fail("%s: result %d outside %d results", what, x.Index, s.NResults)
		case x.Kind == model.PositionReceiver && e.Callee.Recv == "":
			fail("%s: the receiver of a function", what)
		case x.Kind != model.PositionArg && x.Kind != model.PositionResult && x.Kind != model.PositionReceiver:
			fail("%s: no position of the signature", what)
		}
	}
	measure := func(what string, m Measure) {
		if m < MeasureValue || m > MeasureCap {
			fail("%s: undefined measure %d", what, m)
		}
	}
	compared := func(what string, m Measure, op Comparison, l Literal) {
		if op < CompareEq || op > CompareGe {
			fail("%s: undefined operator %d", what, op)
		}
		switch l.Kind {
		case LitNil:
			if l.Value != "" || m != MeasureValue || op != CompareEq && op != CompareNe {
				fail("%s: nil is compared with a value, by == or !=, and has no text", what)
			}
		case LitNumber:
			if _, err := strconv.ParseInt(l.Value, 10, 64); err != nil {
				fail("%s: number %q is no integer", what, l.Value)
			}
		case LitBool:
			if l.Value != "true" && l.Value != "false" || m != MeasureValue || op != CompareEq && op != CompareNe {
				fail("%s: a boolean is true or false, compared with a value by == or !=", what)
			}
		case LitString:
			if m != MeasureValue {
				fail("%s: a string is compared with a value", what)
			}
		case LitInvalid:
			fail("%s: a literal without a kind", what)
		default:
			fail("%s: undefined literal kind %d", what, l.Kind)
		}
	}
	for i, f := range s.Facts {
		w := fmt.Sprintf("fact %d", i)
		if p := f.Passed; p != nil {
			if f.Of != (Endpoint{}) {
				fail("%s: of a value a callback passes and of a position of the signature", w)
			}
			if int(p.Callback) >= len(s.Callbacks) {
				fail("%s: callback %d of %d", w, p.Callback, len(s.Callbacks))
			} else if int(p.Param) >= len(s.Callbacks[p.Callback].Params) {
				fail("%s: parameter %d of the %d callback %d passes", w, p.Param, len(s.Callbacks[p.Callback].Params), p.Callback)
			}
		} else {
			position(w, f.Of)
		}
		measure(w, f.Measure)
		switch {
		case (f.Lit == nil) == (f.Term == nil):
			fail("%s: compares with exactly one of a literal and a term", w)
			if f.Op < CompareEq || f.Op > CompareGe {
				fail("%s: undefined operator %d", w, f.Op)
			}
		case f.Lit != nil:
			compared(w, f.Measure, f.Op, *f.Lit)
		default:
			t := f.Term
			if f.Op < CompareEq || f.Op > CompareGe {
				fail("%s: undefined operator %d", w, f.Op)
			}
			position(w+" term", t.Of)
			measure(w+" term", t.Measure)
			if t.Divide < 0 {
				fail("%s term: divided by %d", w, t.Divide)
			}
			if f.Passed == nil && t.Of == f.Of && t.Measure == f.Measure && !t.Before {
				fail("%s: its term is the position the fact is of", w)
			}
		}
		for j, k := range f.When {
			wk := fmt.Sprintf("%s condition %d", w, j)
			position(wk, k.Of)
			measure(wk, k.Measure)
			compared(wk, k.Measure, k.Op, k.Lit)
		}
	}
}
