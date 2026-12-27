package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The fact is stated where the call makes its one result and the contract says never nil, and nowhere else.
func TestNeverNilStatesAFactOnlyOfAMadeResult(t *testing.T) {
	t.Parallel()
	recv, conditional := Recv(), NotNil(0, NoError(1))
	made := Result{Fresh: true, Nil: NilNever}
	for _, tc := range []struct {
		name string
		s    *Summary
		want []Fact
	}{
		{"made by the call", &Summary{NResults: 1, Results: []Result{made}}, []Fact{NotNil(0)}},
		{"beside a fact of its length", &Summary{NResults: 1, Results: []Result{made}, Facts: []Fact{{Of: Res(0), Measure: MeasureLen, Op: CompareEq, Lit: &Literal{Kind: LitNumber, Value: "3"}}}},
			[]Fact{{Of: Res(0), Measure: MeasureLen, Op: CompareEq, Lit: &Literal{Kind: LitNumber, Value: "3"}}, NotNil(0)}},
		{"stated already", &Summary{NResults: 1, Results: []Result{made}, Facts: []Fact{NotNil(0)}}, []Fact{NotNil(0)}},
		{"a status number, never absent and possibly 0", &Summary{NResults: 1, Results: []Result{{Nil: NilNever}}}, nil},
		{"an operand returned", &Summary{NResults: 1, Results: []Result{{Alias: &recv, Nil: NilNever}}}, nil},
		{"made, and may be nil", &Summary{NResults: 1, Results: []Result{{Fresh: true, Nil: NilMaybe}}}, nil},
		{"made, and nothing said of nil", &Summary{NResults: 1, Results: []Result{{Fresh: true}}}, nil},
		{"a cell of the result", &Summary{NResults: 1, Results: []Result{{Fresh: true, Nil: NilNever, Cell: "value"}}}, nil},
		{"beside an error", &Summary{NResults: 2, Results: []Result{made}}, nil},
		{"beside an error, its fact stated by the rule", &Summary{NResults: 2, Results: []Result{made}, Facts: []Fact{conditional}}, []Fact{conditional}},
		{"no summary", nil, nil},
	} {
		p := &Package{Entries: []Entry{{Callee: Fn("lib", "F"), Summary: tc.s}}}
		var before int
		if tc.s != nil {
			before = len(tc.s.Facts)
		}
		got := NeverNil(p).Entries[0].Summary
		if tc.s == nil {
			require.Nil(t, got, tc.name)
			continue
		}
		require.Equal(t, tc.want, got.Facts, tc.name)
		require.Len(t, tc.s.Facts, before, "%s: the package given is not written", tc.name)
	}
}

// A rule of an interface's method says nothing of nil: an implementation of the program may return it.
func TestAnInterfacesMethodIsNotNeverNil(t *testing.T) {
	t.Parallel()
	e := Rule(M("lib", "Router", "Group"), Entry{Summary: &Summary{NResults: 1, Results: []Result{{Fresh: true, Nil: NilNever}}}})
	got := OfInterface(e)
	require.Equal(t, []Result{{Fresh: true}}, got.Summary.Results)
	require.Empty(t, got.WithNeverNil().Summary.Facts)
	require.Equal(t, NilNever, e.Summary.Results[0].Nil, "the rule given is not written")
	require.Equal(t, model.PositionResult, NotNil(0).Of.Kind)
}
