package catalog

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// callPositions is a call's mapping for the test: the receiver is operand 1, argument i operand 3+i, a variadic
// parameter every argument from its index; an operand in invocable can be invoked and is a function value; the last
// such argument is the last function-valued one unless undecided (its form not established at the call).
type callPositions struct {
	types     map[uint32][]Callee // per position the declared parameter types of the function value there
	args      int
	invocable map[uint32]bool
	undecided bool
}

// lastFunc is the last function-valued argument's index, -1 for none.
func (c callPositions) lastFunc() int {
	for k := c.args - 1; k >= 0; k-- {
		if c.invocable[uint32(3+k)] {
			return k
		}
	}
	return -1
}

func (c callPositions) Holds(cond *Condition) (bool, bool) {
	k := int(cond.Subject.Index)
	if trailing(cond.Subject.Index) {
		if c.undecided {
			return false, false
		}
		k = c.lastFunc()
	}
	passed := k >= 0 && k < c.args
	switch cond.Form {
	case FormPassed:
		return passed, true
	case FormAbsent:
		return !passed, true
	case FormFunction:
		return passed && c.invocable[uint32(3+k)], true
	case FormNotFunction:
		return passed && !c.invocable[uint32(3+k)], true
	case FormInvalid:
	}
	return false, false
}

func (c callPositions) Of(e Endpoint, s *Summary) []uint32 {
	switch e.Kind {
	case model.PositionReceiver:
		return []uint32{1}
	case model.PositionArg:
		if trailing(e.Index) {
			if k := c.lastFunc(); k >= 0 && !c.undecided {
				return []uint32{3 + uint32(k)}
			}
			return nil
		}
		if s.Variadic && e.Index+1 == s.Params {
			var out []uint32
			for k := int(e.Index); k < c.args; k++ {
				out = append(out, uint32(3+k))
			}
			return out
		}
		if int(e.Index) < c.args {
			return []uint32{3 + uint32(e.Index)}
		}
	case model.PositionInvalid, model.PositionResult, model.PositionWhole:
	}
	return nil
}
func (c callPositions) Inputs() int                     { return c.args + 1 }
func (c callPositions) Invocable(p uint32, _ bool) bool { return c.invocable[p] }
func (c callPositions) ParamTypes(p uint32) ([]Callee, bool) {
	ts, ok := c.types[p]
	return ts, ok
}
func (c callPositions) Absent(e Endpoint, s *Summary) (uint32, bool) {
	if e.Kind != model.PositionArg || int(e.Index) < c.args || s.Variadic && e.Index+1 == s.Params {
		return 0, false
	}
	return 3 + uint32(e.Index), true
}

func hopText(h Hop) string {
	from := "-"
	if h.From != model.NoIndex {
		from = fmt.Sprint(h.From)
	}
	to := "-"
	if h.To != model.NoIndex {
		to = fmt.Sprint(h.To)
	}
	return fmt.Sprintf("%s %s>%s #%d %s %s", h.End, from, to, h.Slot, h.How, h.Pass)
}

// One conversion gives a rule's hops under either mapping: at a call an endpoint is the operands the call passes
// (a variadic parameter: one row per argument; a callback only for an operand that can be invoked); on a signature
// it is one position.
func TestHopsUnderBothMappings(t *testing.T) {
	a0, a1 := Arg(0), Arg(1)
	s := &Summary{Params: 2, Variadic: true, NResults: 1,
		Flows:     []Flow{{From: a1, To: Res(0), How: HowDerived}, {From: a0, To: Recv(), How: HowCopy}},
		Callbacks: []Callback{{Function: a0, When: WhenNow, Params: []Passed{{Kind: PassMade}}}}}
	text := func(hs []Hop) []string {
		var out []string
		for _, h := range hs {
			out = append(out, hopText(h))
		}
		return out
	}
	// a call with three arguments (the variadic parameter takes two), whose first argument can be invoked
	require.Equal(t, []string{
		"EndResult 4>0 #0 Derived Value",
		"EndResult 5>0 #0 Derived Value",
		"EndMemory 3>1 #0 Copy Value",
		"EndCallback 3>3 #0 Copy Value",
		"EndCallbackParam ->3 #0 Copy Made",
	}, text(Hops(s, callPositions{args: 3, invocable: map[uint32]bool{3: true}})))
	// the same call when the first argument cannot be invoked: no callback rows
	require.Len(t, Hops(s, callPositions{args: 3}), 3)
	// the signature: each parameter one position
	require.Equal(t, []string{
		"EndResult 4>0 #0 Derived Value",
		"EndMemory 3>1 #0 Copy Value",
		"EndCallback 3>3 #0 Copy Value",
		"EndCallbackParam ->3 #0 Copy Made",
	}, text(Hops(s, SignaturePositions{Params: 2})))
}

// TestHopsParamsByType: a parameter passed by its declared type gets the hop of its entry at its own position; a
// type no entry names, an injected type (no Pass) and a function value whose types are not known get none.
func TestHopsParamsByType(t *testing.T) {
	q, b := Callee{Pkg: "f", Name: "Query"}, Callee{Pkg: "f", Name: "Json"}
	st := Callee{Pkg: "f", Name: "State"}
	s := &Summary{Params: 1, Callbacks: []Callback{{Function: Arg(0), When: WhenRepeated, ParamsByType: []ByType{
		{Type: q, Pass: &Passed{Kind: PassExternal, Source: model.InputQuery}}, {Type: b, Pass: &Passed{Kind: PassExternal, Source: model.InputBody}},
		{Type: st}}}}}
	slots := func(types map[uint32][]Callee) map[uint32]model.InputSource {
		out := map[uint32]model.InputSource{}
		for _, h := range Hops(s, callPositions{args: 1, invocable: map[uint32]bool{3: true}, types: types}) {
			if h.End == model.EndCallbackParam {
				out[h.Slot] = h.Source
			}
		}
		return out
	}
	require.Equal(t, map[uint32]model.InputSource{0: model.InputBody, 2: model.InputQuery}, slots(map[uint32][]Callee{3: {b, st, q, {}}}))
	require.Equal(t, map[uint32]model.InputSource{1: model.InputBody}, slots(map[uint32][]Callee{3: {{Name: "Other"}, b}}))
	require.Empty(t, slots(nil))
}

// At a call the last function-valued argument and a callback's condition on the call's form are decided by the call
// site (Entry.AtCall): test(name, fn) and test(name, options, fn) invoke fn, the trailing timeout is no function; a
// call with no function argument invokes nothing; a call whose argument forms are not established is undecided.
// A signature (Unstored) still refuses both forms. A value relation naming a part of a value, and a callback whose
// function is a member of an input's member, are left out at a call (dropped: the rule applies without them, not
// complete); one whose function is a member of an input is held, its hops naming the member.
func TestAtCallDecidesTheCallForms(t *testing.T) {
	last := LastFunc()
	e := Entry{Summary: &Summary{Params: 3, Complete: true,
		Callbacks: []Callback{{Function: last, When: WhenLater}, {Function: Arg(0), When: WhenNow, If: Arity(Arg(0), FormFunction)}}},
		Wiring: []Wiring{{Kind: WireRegister, Handler: &last, Entry: model.EntryTest, If: Arity(last, FormPassed)}}}
	require.NotEmpty(t, e.Unstored(), "a signature has no call to decide the forms")
	kept, dropped, refused := e.AtCall()
	require.Empty(t, refused)
	require.Empty(t, dropped)
	require.Same(t, e.Summary, kept)
	ends := func(hs []Hop) []string {
		var out []string
		for _, h := range hs {
			out = append(out, hopText(h))
		}
		return out
	}
	// it(name, fn): fn is argument 1
	require.Equal(t, []string{"EndCallback 4>4 #0 Copy Value"}, ends(Hops(kept, callPositions{args: 2, invocable: map[uint32]bool{4: true}})))
	// it(name, options, fn, timeout): fn is argument 2
	require.Equal(t, []string{"EndCallback 5>5 #0 Copy Value"}, ends(Hops(kept, callPositions{args: 4, invocable: map[uint32]bool{5: true}})))
	// f(fn): argument 0 is a function, so the conditional callback is made too
	require.Equal(t, []string{"EndCallback 3>3 #0 Copy Value", "EndCallback 3>3 #0 Copy Value"},
		ends(Hops(kept, callPositions{args: 1, invocable: map[uint32]bool{3: true}})))
	// no function argument: nothing is invoked, and the registration's condition fails
	require.Empty(t, Hops(kept, callPositions{args: 1}))
	holds, known := Decide(e.Wiring[0].Conditions(), callPositions{args: 1})
	require.True(t, known)
	require.False(t, holds)
	// undecided forms: no hop, and the call is a gap
	undecided := callPositions{args: 2, invocable: map[uint32]bool{4: true}, undecided: true}
	require.Empty(t, Hops(kept, undecided))
	require.True(t, Undecided(SummaryConditions(kept), undecided))
	require.False(t, Undecided(SummaryConditions(kept), callPositions{args: 2, invocable: map[uint32]bool{4: true}}))

	// a part of a member's member and a member's member's function are dropped at a call: the rest applies, not
	// complete; a member's function (render) is held: every hop of it names the member, at the input's position
	p := Entry{Summary: &Summary{Params: 2, NResults: 1, Complete: true,
		Flows: []Flow{{From: Arg(1), To: Res(0).At("props"), How: HowCopy}, {From: Arg(1).Elem(), To: Res(0).At("props.children").Elem(), How: HowCopy}},
		Callbacks: []Callback{{Function: Arg(0), When: WhenRepeated}, {Function: Arg(0).At("render"), When: WhenRepeated, Params: []Passed{Pass(Arg(1))}},
			{Function: Arg(0).At("type.render"), When: WhenRepeated}}}}
	kept, dropped, refused = p.AtCall()
	require.Empty(t, refused)
	require.Len(t, dropped, 2, "the element-wise flow into a member's member and the member's member's callback")
	require.False(t, kept.Complete)
	require.Len(t, kept.Flows, 1)
	require.Len(t, kept.Callbacks, 2)
	require.Len(t, p.Unstored(), 2, "a signature applies none of a rule with a form it cannot hold")
	members := map[string][]string{}
	for _, h := range Hops(kept, callPositions{args: 2}) { // argument 0 is no function value: only the member is invoked
		if h.End == model.EndCallback || h.End == model.EndCallbackParam {
			members[h.Member] = append(members[h.Member], hopText(h))
		}
	}
	require.Equal(t, map[string][]string{"render": {"EndCallback 3>3 #0 Copy Value", "EndCallbackParam 4>3 #0 Copy Value"}}, members)
}

// A callback's result written below a result of the call keeps that endpoint: the row is flagged LibBelowResult (a
// Later invocation cannot give the call's own value, only what it points at), with the declared cell's key when one
// is named; a result into the call's own result stays a result row; a result written through an argument's field
// keeps the field's key. The row below a result is no result row: the fresh result keeps its made row.
func TestHopsCallbackResultKeepsItsMemory(t *testing.T) {
	below := Res(0)
	below.Below = true
	cell := CellOf(Res(0), "example.com/m.Box#value")
	s := &Summary{Params: 3, NResults: 1, Results: []Result{{Slot: 0, Fresh: true}}, Callbacks: []Callback{
		{Function: Arg(0), When: WhenLater, Results: []Returned{{To: &below, How: HowCopy}}},
		{Function: Arg(1), When: WhenLater, Results: []Returned{{To: &cell, How: HowCopy}}},
		{Function: Arg(2), When: WhenNow, Results: []Returned{{To: ptr(Arg(0).At("current")), How: HowCopy}}},
	}}
	hops := Hops(s, callPositions{args: 3, invocable: map[uint32]bool{3: true, 4: true, 5: true}})
	var got []string
	for _, h := range hops {
		if h.End == model.EndCallbackResult || h.End == model.EndResult {
			got = append(got, fmt.Sprintf("%s %s flags=%s field=%v depth=%d", hopText(h), h.End, h.Flags, h.Field != model.KeyHash{}, h.Depth))
		}
	}
	require.Equal(t, []string{
		"EndCallbackResult 3>0 #0 Copy Value EndCallbackResult flags=Later|BelowResult field=false depth=0",
		"EndCallbackResult 4>0 #0 Copy Value EndCallbackResult flags=FieldPath|Later|BelowResult field=true depth=1",
		"EndCallbackResult 5>3 #0 Copy Value EndCallbackResult flags=FieldPath|ToMemory field=true depth=1",
		"EndResult ->0 #0 Transformed Made EndResult flags=Fresh field=false depth=0",
	}, got)
	k, _ := FieldKey(cell, Endpoint{})
	require.Equal(t, k, hops[3].Field, "the declared cell's key")
}

func ptr(e Endpoint) *Endpoint { return &e }

// TestHopsRestArguments: a timer's extra arguments (Callback.Rest an argument) reach the invoked function's
// parameters after its Params, one each in order (none when the call passes none); an argument's elements (apply)
// reach each further parameter the function value's type declares, as elements, and none when its type is not known.
// Both forms are applied at a call (no refusal); an argument's keys are no form a row holds.
func TestHopsRestArguments(t *testing.T) {
	rest, elems := Arg(2), Arg(1).Elem()
	timer := &Summary{Params: 3, Variadic: true, Callbacks: []Callback{{Function: Arg(0), When: WhenLater, Rest: &rest}}}
	apply := &Summary{Params: 2, Callbacks: []Callback{{Function: Arg(0), When: WhenNow, Params: []Passed{Made()}, Rest: &elems}}}
	params := func(s *Summary, pos callPositions) []string {
		var out []string
		for _, h := range Hops(s, pos) {
			if h.End == model.EndCallbackParam {
				out = append(out, hopText(h))
			}
		}
		return out
	}
	fn := map[uint32]bool{3: true}
	// setTimeout(f, 0, a, b): a to f's parameter 0, b to its parameter 1
	require.Equal(t, []string{"EndCallbackParam 5>3 #0 Copy Value", "EndCallbackParam 6>3 #1 Copy Value"},
		params(timer, callPositions{args: 4, invocable: fn}))
	require.Empty(t, params(timer, callPositions{args: 2, invocable: fn}), "setTimeout(f, 0) passes f nothing")
	// apply(f, xs) to a function of three parameters: made into parameter 0, an element of xs into 1 and 2
	require.Equal(t, []string{"EndCallbackParam ->3 #0 Copy Made", "EndCallbackParam 4>3 #1 Copy Element", "EndCallbackParam 4>3 #2 Copy Element"},
		params(apply, callPositions{args: 2, invocable: fn, types: map[uint32][]Callee{3: {{}, {}, {}}}}))
	require.Equal(t, []string{"EndCallbackParam ->3 #0 Copy Made"}, params(apply, callPositions{args: 2, invocable: fn}))
	for _, s := range []*Summary{timer, apply} {
		_, _, refused := (&Entry{Summary: s}).AtCall()
		require.Empty(t, refused)
	}
	keys := Arg(1).Keys()
	_, _, refused := (&Entry{Summary: &Summary{Params: 2, Callbacks: []Callback{{Function: Arg(0), When: WhenNow, Rest: &keys}}}}).AtCall()
	require.NotEmpty(t, refused)
}

// A part of a part or of a member is held one level at a time: into a part of a result's elements or member,
// one PassIndex hop per result slot puts the index object the call makes there (in the elements: LibPartElem; at a
// member: Member its name) and an EndIndex hop per source writes its part; from a part of an input's elements
// PassElemElement or PassElemKey; from a part of an input's member PassElement or PassKey naming the member; into a
// part of an input's member an EndMemory hop naming the target's member.
func TestHopsPartsOneLevelAtATime(t *testing.T) {
	type hop struct {
		End    model.LibraryEnd
		From   uint32
		To     uint32
		Pass   model.PassKind
		Flags  model.LibraryFlags
		Member string
	}
	of := func(s *Summary) []hop {
		var out []hop
		for _, h := range Hops(s, callPositions{args: 2}) {
			out = append(out, hop{h.End, h.From, h.To, h.Pass, h.Flags, h.Member})
		}
		return out
	}
	entries := &Summary{Params: 1, NResults: 1, Flows: []Flow{{From: Recv().Elem(), To: Res(0).Elem().Elem(), How: HowCopy},
		{From: Recv().Keys(), To: Res(0).Elem().Elem(), How: HowCopy}}}
	require.Equal(t, []hop{
		{model.EndResult, model.NoIndex, 0, model.PassIndex, model.LibPartElem | model.LibBelowResult, ""},
		{model.EndIndex, 1, 0, model.PassElement, model.LibPartElem, ""},
		{model.EndIndex, 1, 0, model.PassKey, model.LibPartElem, ""},
	}, of(entries), "one index object in the result's elements, both parts into its elements")

	flat := &Summary{Params: 1, NResults: 1, Flows: []Flow{{From: Recv().Elem().Elem(), To: Res(0).Elem(), How: HowCopy},
		{From: Arg(0).Elem().Keys(), To: Res(0), How: HowCopy}}}
	require.Equal(t, []hop{
		{model.EndResult, 1, 0, model.PassElemElement, model.LibPartElem | model.LibBelowResult, ""},
		{model.EndResult, 3, 0, model.PassElemKey, 0, ""},
	}, of(flat))

	clone := &Summary{Params: 2, NResults: 1, Flows: []Flow{{From: Arg(0).At("props").Elem(), To: Res(0).At("props").Elem(), How: HowCopy},
		{From: Arg(1).Keys(), To: Res(0).At("props").Keys(), How: HowCopy}}}
	require.Equal(t, []hop{
		{model.EndResult, model.NoIndex, 0, model.PassIndex, model.LibBelowResult, "props"},
		{model.EndIndex, 3, 0, model.PassElement, model.LibPartElem, "props"},
		{model.EndIndex, 4, 0, model.PassKey, model.LibPartKey, ""},
	}, of(clone), "the index object at the result's member; a source member's part is loaded through its member")

	headers := &Summary{Params: 2, NResults: 1, Flows: []Flow{{From: Arg(1), To: Recv().At("headers").Elem(), How: HowCopy},
		{From: Recv().At("headers").Elem(), To: Res(0), How: HowCopy}}}
	require.Equal(t, []hop{
		{model.EndMemory, 4, 1, model.PassValue, model.LibPartElem, "headers"},
		{model.EndResult, 1, 0, model.PassElement, 0, "headers"},
	}, of(headers))
}
