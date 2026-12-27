package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"
)

// factRule is a valid rule of a method M(a, b) (r, err) with one callback of argument 1 passing one made value, and
// four facts: len(r) == len(a)/2 when err == nil; r != nil; len(recv.xs) == len(recv.xs before)+1; the value the
// callback is passed is below len(a).
func factRule() Entry {
	xs := Endpoint{Kind: Recv().Kind, Field: "xs"}
	return Entry{Callee: M("example.com/lib", "T", "M"), Source: "lib source, line 1",
		Summary: &Summary{Params: 2, NResults: 2,
			Callbacks: []Callback{{Function: Arg(1), When: WhenEach, Params: []Passed{{Kind: PassMade}}}},
			Facts: []Fact{
				{Of: Res(0), Measure: MeasureLen, Op: CompareEq, Term: &Term{Of: Arg(0), Measure: MeasureLen, Divide: 2},
					When: []Cond{{Of: Res(1), Measure: MeasureValue, Op: CompareEq, Lit: Literal{Kind: LitNil}}}},
				{Of: Res(0), Measure: MeasureValue, Op: CompareNe, Lit: &Literal{Kind: LitNil}},
				{Of: xs, Measure: MeasureLen, Op: CompareEq, Term: &Term{Of: xs, Measure: MeasureLen, Add: 1, Before: true}},
				{Passed: &PassedAt{Callback: 0, Param: 0}, Measure: MeasureValue, Op: CompareLt, Term: &Term{Of: Arg(0), Measure: MeasureLen}},
			}}}
}

// Each case breaks one rule of a valid fact and names the failure New must report.
func TestFactValidation(t *testing.T) {
	t.Parallel()
	fact := func(e *Entry, i int) *Fact { return &e.Summary.Facts[i] }
	tests := []struct {
		name   string
		mutate func(e *Entry)
		want   string
	}{
		{"of a result outside the signature", func(e *Entry) { fact(e, 0).Of = Res(2) }, "fact 0: result 2 outside 2 results"},
		{"of an argument outside the signature", func(e *Entry) { fact(e, 1).Of = Arg(2) }, "fact 1: argument 2 outside 2 parameters"},
		{"of the receiver of a function", func(e *Entry) { e.Callee.Recv = "" }, "fact 2: the receiver of a function"},
		{"of no position", func(e *Entry) { fact(e, 1).Of = Endpoint{} }, "fact 1: no position of the signature"},
		{"of a passed value and of a position", func(e *Entry) { fact(e, 3).Of = Res(0) },
			"fact 3: of a value a callback passes and of a position of the signature"},
		{"of a value of a callback the summary does not have", func(e *Entry) { fact(e, 3).Passed.Callback = 1 }, "fact 3: callback 1 of 1"},
		{"of a parameter the callback does not pass", func(e *Entry) { fact(e, 3).Passed.Param = 4 },
			"fact 3: parameter 4 of the 1 callback 0 passes"},
		{"an undefined measure", func(e *Entry) { fact(e, 1).Measure = 9 }, "fact 1: undefined measure 9"},
		{"no measure", func(e *Entry) { fact(e, 0).Measure = MeasureInvalid }, "fact 0: undefined measure 0"},
		{"an undefined operator", func(e *Entry) { fact(e, 0).Op = 12 }, "fact 0: undefined operator 12"},
		{"no operator on a literal", func(e *Entry) { fact(e, 1).Op = CompareInvalid }, "fact 1: undefined operator 0"},
		{"neither a literal nor a term", func(e *Entry) { fact(e, 1).Lit = nil }, "fact 1: compares with exactly one of a literal and a term"},
		{"both a literal and a term", func(e *Entry) { fact(e, 0).Lit = &Literal{Kind: LitNumber, Value: "1"} },
			"fact 0: compares with exactly one of a literal and a term"},
		{"a term that is the fact's own position", func(e *Entry) {
			fact(e, 0).Term = &Term{Of: Res(0), Measure: MeasureLen}
		}, "fact 0: its term is the position the fact is of"},
		{"a term outside the signature", func(e *Entry) { fact(e, 0).Term.Of = Arg(6) }, "fact 0 term: argument 6 outside 2 parameters"},
		{"a term with an undefined measure", func(e *Entry) { fact(e, 0).Term.Measure = 0 }, "fact 0 term: undefined measure 0"},
		{"a term divided by a negative number", func(e *Entry) { fact(e, 0).Term.Divide = -2 }, "fact 0 term: divided by -2"},
		{"nil compared by an order", func(e *Entry) { fact(e, 1).Op = CompareLt }, "fact 1: nil is compared with a value, by == or !=, and has no text"},
		{"nil compared with a length", func(e *Entry) { fact(e, 1).Measure = MeasureLen }, "fact 1: nil is compared with a value"},
		{"a number that is no integer", func(e *Entry) { fact(e, 1).Lit = &Literal{Kind: LitNumber, Value: "1.5"} }, `fact 1: number "1.5" is no integer`},
		{"a boolean that is neither true nor false", func(e *Entry) { fact(e, 1).Lit = &Literal{Kind: LitBool, Value: "yes"} },
			"fact 1: a boolean is true or false"},
		{"a string compared with a length", func(e *Entry) {
			fact(e, 1).Measure, fact(e, 1).Lit = MeasureLen, &Literal{Kind: LitString}
		}, "fact 1: a string is compared with a value"},
		{"a literal without a kind", func(e *Entry) { fact(e, 1).Lit = &Literal{} }, "fact 1: a literal without a kind"},
		{"an undefined literal kind", func(e *Entry) { fact(e, 1).Lit = &Literal{Kind: 9} }, "fact 1: undefined literal kind 9"},
		{"a condition outside the signature", func(e *Entry) { fact(e, 0).When[0].Of = Res(5) }, "fact 0 condition 0: result 5 outside 2 results"},
		{"a condition with an undefined operator", func(e *Entry) { fact(e, 0).When[0].Op = 0 }, "fact 0 condition 0: undefined operator 0"},
		{"a condition with an undefined measure", func(e *Entry) { fact(e, 0).When[0].Measure = 7 }, "fact 0 condition 0: undefined measure 7"},
		{"a condition with a malformed literal", func(e *Entry) { fact(e, 0).When[0].Lit = Literal{Kind: LitNumber, Value: "x"} },
			`fact 0 condition 0: number "x" is no integer`},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			_, err := New(&Package{ID: 7, Name: "lib", Entries: []Entry{factRule()}})
			require.NoError(t, err)
			e := factRule()
			tt.mutate(&e)
			_, err = New(&Package{ID: 7, Name: "lib", Entries: []Entry{e}})
			require.ErrorContains(t, err, tt.want)
		})
	}
}

// A rule's facts are part of its content: a changed fact changes the callee's digest; every failing fact of a rule
// is reported.
func TestFactsAreContent(t *testing.T) {
	t.Parallel()
	digest := func(divide int) [16]byte {
		e := factRule()
		e.Summary.Facts[0].Term.Divide = divide
		c, err := New(&Package{ID: 7, Name: "lib", Entries: []Entry{e}})
		require.NoError(t, err)
		return c.Digest(Key("example.com/lib.T#M"))
	}
	require.NotEqual(t, digest(2), digest(4))
	e := factRule()
	e.Summary.Facts[0].Of, e.Summary.Facts[1].Measure = Res(7), 9
	_, err := New(&Package{ID: 7, Name: "lib", Entries: []Entry{e}})
	require.ErrorContains(t, err, "fact 0: result 7 outside 2 results")
	require.ErrorContains(t, err, "fact 1: undefined measure 9")
}
