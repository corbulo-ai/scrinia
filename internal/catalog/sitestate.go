package catalog

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// SiteState is state a callee keeps per call site and component instance (a framework's state hook): it survives
// across calls of that site. Init reaches it on the first call, Value reads it, and calling the function at Setter
// writes the setter's argument 0 into it, or, when that argument is a function, calls it with the current value
// and writes its result. It is not a Cell: a Cell is content of one library object, a SiteState belongs to a call
// site.
type SiteState struct {
	// Init is the initial value (nil: the absent value); with Lazy, a function there is called once and its result
	// is the initial value.
	Init *Endpoint `json:",omitempty"`
	Lazy bool      `json:",omitempty"`
	// InitArgs are what the callee passes to the function at Init when it calls it (a store's set and get).
	InitArgs []Passed `json:",omitempty"`
	// Value is where the current value is read: a result or a field of one. With Hook, Value is a function whose
	// call calls its argument 0 (a selector) with the current value and returns that selector's result.
	Value Endpoint
	Hook  bool `json:",omitempty"`
	// Getter: Value is a function whose call returns the current value (a vanilla store's getState).
	Getter bool `json:",omitempty"`
	// Setter is the function writing the state (a result or a field of one); nil when it is written through Value's
	// fields (a ref's current) or only by InitSetter.
	Setter *Endpoint `json:",omitempty"`
	// InitSetter: InitArgs[0] is a setter of the state, which merges the members of its argument (or of a function
	// argument's result, called with the current value) into the current value (a store's set).
	InitSetter bool `json:",omitempty"`
	// Reducer, when set: a call of the Setter calls the reducer with (current value, the setter's argument 0) and
	// writes its result.
	Reducer *Endpoint `json:",omitempty"`
	// If, when set, is the condition over the call's arguments under which the callee keeps this state.
	If *Condition `json:",omitempty"`
}

// condition is the form of the call under which st's state is kept: its If, or, for a lazy initial value with none,
// that the initial value is a function (a value that is no function is the initial value itself: the rule's flow).
func (st *SiteState) condition() *Condition {
	if st.If == nil && st.Lazy && st.Init != nil {
		return Arity(*st.Init, FormFunction)
	}
	return st.If
}

// siteCallbacks are the invocations summary s's site states make, each under its site state's condition: a lazy
// initial value's function, called once with InitArgs, its result the state (into Value when the value is read
// there, else the site's state: Returned.State); a reducer, called on each setter call with (the state, what the
// setter's call passes), its result the state read at Value.
func siteCallbacks(s *Summary) []Callback {
	var out []Callback
	for i := range s.SiteStates {
		st := &s.SiteStates[i]
		if st.Lazy && st.Init != nil {
			ret := Returned{How: HowCopy, State: true}
			if !st.Hook && !st.Getter {
				v := st.Value
				ret = Returned{To: &v, How: HowCopy}
			}
			out = append(out, Callback{Function: *st.Init, When: WhenMaybe, Params: st.InitArgs, Results: []Returned{ret}, If: st.condition()})
		}
		if st.Reducer != nil {
			v := st.Value
			out = append(out, Callback{Function: *st.Reducer, When: WhenRepeated, If: st.If,
				Params: []Passed{{Kind: PassSiteState}, {Kind: PassSiteAction}}, Results: []Returned{{To: &v, How: HowCopy}}})
		}
	}
	return out
}

// siteHops are the hops of summary s's site states whose condition holds at pos: per state one hop at its Value (a
// result or a member of one) saying the state is read there (PassSiteState), or that a function value the library
// makes is there whose calls read it (PassSiteHook, PassSiteGetter); per setter one hop at its position saying a
// function value the library makes is there whose calls write the state (PassSiteSetter). What the setter's calls
// write is linked at publication (memgraph's site-state payloads), from these rows and the setter's calls wherever
// the value goes.
func siteHops(s *Summary, pos Positions) []Hop {
	var out []Hop
	at := func(e Endpoint, pass model.PassKind) {
		field, flags := FieldKey(e, Endpoint{})
		out = append(out, Hop{End: model.EndResult, From: model.NoIndex, To: uint32(e.Index), How: model.HowCopy, Pass: pass,
			Field: field, Flags: flags, Depth: FieldDepth(e, Endpoint{})})
	}
	for i := range s.SiteStates {
		st := &s.SiteStates[i]
		if c := st.If; c != nil {
			if holds, known := pos.Holds(c); !holds || !known {
				continue
			}
		}
		switch {
		case st.Hook:
			at(st.Value, model.PassSiteHook)
		case st.Getter:
			at(st.Value, model.PassSiteGetter)
		default:
			at(st.Value, model.PassSiteState)
		}
		if st.Setter != nil {
			at(*st.Setter, model.PassSiteSetter)
		}
	}
	return out
}

// validSiteStates checks the summary's site states: the initial value and the reducer are inputs, the value and
// the setter are results (or fields of one), each inside the signature (in), what the initialiser is passed is well
// formed (passed), an InitSetter names its initialiser's first argument, and a condition is an argument form.
func validSiteStates(s *Summary, in func(string, Endpoint), passed func(string, Passed), fail func(string, ...any)) {
	for i, st := range s.SiteStates {
		w := fmt.Sprintf("site state %d", i)
		input := func(what string, e *Endpoint) {
			if e == nil {
				return
			}
			if e.Kind == model.PositionResult {
				fail("%s: its %s is an input, not result %d", w, what, e.Index)
			}
			in(w+" "+what, *e)
		}
		result := func(what string, e *Endpoint) {
			if e == nil {
				return
			}
			if e.Kind != model.PositionResult {
				fail("%s: its %s is a result of the call", w, what)
			}
			in(w+" "+what, *e)
		}
		input("initial value", st.Init)
		input("reducer", st.Reducer)
		result("value", &st.Value)
		result("setter", st.Setter)
		for j, p := range st.InitArgs {
			passed(fmt.Sprintf("%s initialiser argument %d", w, j), p)
		}
		if st.Lazy && st.Init == nil {
			fail("%s: a lazy initial value names the function", w)
		}
		if st.InitSetter && (st.Init == nil || len(st.InitArgs) == 0 || st.InitArgs[0].Kind != PassSiteSetter) {
			fail("%s: an InitSetter's Init function receives the setter (PassSiteSetter) as its first argument", w)
		}
		for j, p := range st.InitArgs {
			if p.Kind == PassSiteState || p.Kind == PassSiteAction {
				fail("%s initialiser argument %d: the state and the setter's argument are a reducer's, never the initialiser's", w, j)
			}
		}
		if st.Hook && st.Getter {
			fail("%s: its value is a selector hook or a getter, not both", w)
		}
		if err := validCondition(st.If, s.Params); err != nil {
			fail("%s: %w", w, err)
		}
	}
}
