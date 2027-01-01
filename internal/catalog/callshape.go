package catalog

import (
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// LastFuncIndex is the argument index naming the last argument of a call that is a function value as the call site
// states it (a function or arrow expression, or an expression whose type has a call signature), whatever its
// position: the trailing callback of an API whose callback and the arguments after it are optional (exec(cmd) has
// none; test(name, fn, timeout) has fn). A call with no such argument has nothing at this endpoint, so a callback,
// wiring or flow naming it does not apply; when the call site cannot establish whether an argument is a function
// value (an untyped one), the relation is unresolved for that call.
const LastFuncIndex uint8 = 254

// trailing reports whether an argument index names a position counted from the call's end (LastFunc).
func trailing(i uint8) bool { return i == LastFuncIndex }

// ArgForm is what a call site states of one argument: whether it is passed and whether it is a function value. It
// is the typed condition an overloaded API's relations hang on (a callback form, a one-argument getter form).
type ArgForm uint8

// Argument forms.
const (
	FormInvalid     ArgForm = iota
	FormPassed              // the argument is passed (the call has at least Index+1 arguments)
	FormAbsent              // the argument is not passed
	FormFunction            // the argument is passed and is a function value
	FormNotFunction         // the argument is passed and is not a function value
	FormNotList             // the argument is passed and is no list (an array, a tuple)
	FormList                // the argument is passed and is a list
	FormTrue                // the argument is passed and is written as true
	FormNotTrue             // the argument is not passed, or is written as a constant that is not true
	FormText                // the argument is passed and is a text
	FormSet                 // the member that Subject.Field names is given a value that holds: true, a text that is not empty
	FormNotSet              // that member is not given, or its value does not hold; so is it where the argument is not passed, or is no options object
)

// validCondition checks a condition stated over an argument's form: it names a whole argument inside the signature
// and compares nothing. A condition with no form is not checked here.
func validCondition(c *Condition, params uint8) error {
	if c == nil || c.Form == FormInvalid {
		return nil
	}
	switch {
	case c.Form > FormNotSet:
		return fmt.Errorf("argument form %d is not a form", c.Form)
	case c.Subject.Kind != model.PositionArg || c.Subject.Below || c.Subject.Part != PartWhole:
		return errors.New("an argument-form condition names a whole argument")
	case (c.Subject.Field != "") != (c.Form >= FormSet):
		return errors.New("an argument-form condition names a whole argument, or a member of one that is set or not (FormSet, FormNotSet)")
	case c.Path != "" || c.Measure != "" || c.Operator != "" || c.Literal != "" || c.LiteralKind != "":
		return errors.New("an argument-form condition compares nothing")
	case c.Subject.Index >= params && !trailing(c.Subject.Index):
		return fmt.Errorf("condition argument %d outside %d parameters", c.Subject.Index, params)
	}
	return nil
}

// validParts checks that an endpoint's parts are at most two levels deep (Part, then Inner).
func validParts(e Endpoint) error {
	if e.Part > PartRejected || e.Inner > PartRejected {
		return fmt.Errorf("endpoint %v names a part deeper than two levels", e)
	}
	if e.Inner != PartWhole && e.Part == PartWhole {
		return fmt.Errorf("endpoint %v names an inner part of the whole value", e)
	}
	return nil
}

// validBasis accepts the evidence kinds a catalogue key can rest on.
func validBasis(b model.Basis, p *Package) error {
	switch b {
	case model.BasisInvalid, model.BasisCatalogue, model.BasisConvention, model.BasisNameHeuristic:
		return nil
	case model.BasisDerived:
		if p != nil && p.Kind == PackageSummary { // derived from the library's held source
			return nil
		}
	case model.BasisSyntax, model.BasisResolved, model.BasisTyped, model.BasisLLM:
	}
	return fmt.Errorf("a catalogue rule's basis is catalogue, convention or name heuristic (derived for a library summary), not %s", b)
}

// LastFunc is the last function-valued argument of a call.
func LastFunc() Endpoint { return Endpoint{Kind: model.PositionArg, Index: LastFuncIndex} }

// Arity is the condition "the argument at e has form f" (Condition.Form).
func Arity(e Endpoint, f ArgForm) *Condition { return &Condition{Subject: e, Form: f} }
