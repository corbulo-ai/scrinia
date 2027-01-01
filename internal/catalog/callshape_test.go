package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A part of a part names the inner value (the fulfilled values of an iterable's promises); a third level, or an
// inner part of the whole value, is rejected when the catalogue is assembled.
func TestNestedParts(t *testing.T) {
	a0 := Arg(0)
	require.Equal(t, Endpoint{Kind: model.PositionArg, Part: PartElem, Inner: PartRejected}, a0.Elem().Rejected())
	require.Equal(t, Endpoint{Kind: model.PositionArg, Part: PartKey}, a0.Keys())
	require.Equal(t, Endpoint{Kind: model.PositionArg, Field: "args", Part: PartElem}, Endpoint{Kind: model.PositionArg, Field: "args"}.Elem())
	flow := func(from Endpoint) *Package {
		return &Package{ID: 9, Name: "lib", Entries: []Entry{Rule(Fn("m", "f"), Entry{Summary: &Summary{Params: 1, NResults: 1,
			Flows: []Flow{{From: from, To: Res(0), How: HowCopy}}}})}}
	}
	_, err := New(flow(a0.Elem().Elem()))
	require.NoError(t, err)
	_, err = New(flow(a0.Elem().Elem().Elem()))
	require.ErrorContains(t, err, "deeper than two levels")
	_, err = New(flow(Endpoint{Kind: model.PositionArg, Inner: PartElem}))
	require.ErrorContains(t, err, "inner part of the whole value")
}

// An argument-form condition names a whole argument inside the signature (or one counted from the end) and
// compares nothing; the last function-valued argument is an endpoint inside every signature.
func TestArgFormConditions(t *testing.T) {
	a0, a1 := Arg(0), Arg(1)
	cond := func(c *Condition) *Package {
		return &Package{ID: 9, Name: "lib", Entries: []Entry{Rule(Fn("m", "f"), Entry{Summary: &Summary{Params: 2, NResults: 1,
			Conditional: []Conditional{{Result: &Result{Nil: NilAlways}, Cond: *c}}}})}}
	}
	tests := []struct {
		name string
		p    *Package
		err  string
	}{
		{"the last function argument invoked", &Package{ID: 9, Name: "lib", Entries: []Entry{Rule(Fn("m", "f"),
			Entry{Summary: &Summary{Params: 2, NResults: 1, Invokes: []Endpoint{LastFunc()}}})}}, ""},
		{"a form of argument 1", cond(Arity(a1, FormFunction)), ""},
		{"a form of the last function argument", cond(Arity(LastFunc(), FormPassed)), ""},
		{"a form outside the signature", cond(Arity(Arg(2), FormAbsent)), "outside 2 parameters"},
		{"a form of a part", cond(Arity(a0.Elem(), FormPassed)), "whole argument"},
		{"a form of a field", cond(Arity(Endpoint{Kind: model.PositionArg, Field: "x"}, FormPassed)), "whole argument"},
		{"a member that is set", cond(Arity(a1.At("shell"), FormSet)), ""},
		{"a member that is not set", cond(Arity(a1.At("shell"), FormNotSet)), ""},
		{"a set member with no name", cond(Arity(a1, FormSet)), "names a whole argument, or a member"},
		{"a form of a result", cond(Arity(Res(0), FormPassed)), "whole argument"},
		{"a form with a comparison", cond(&Condition{Subject: a0, Form: FormPassed, Operator: "=="}), "compares nothing"},
		{"an undefined form", cond(Arity(a0, FormNotSet+1)), "is not a form"},
		{"a comparison without a form", cond(&Condition{Subject: a0, Measure: "len", Operator: ">", LiteralKind: "int", Literal: "0"}), ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := New(tt.p)
			if tt.err == "" {
				require.NoError(t, err)
				return
			}
			require.ErrorContains(t, err, tt.err)
		})
	}
}

// A rule's basis is catalogue (also when unset), convention or name heuristic; it is part of the rule's digest, and
// an unset basis leaves the digest of a rule without the field unchanged.
func TestEntryBasis(t *testing.T) {
	callee := Fn("m", "f")
	digest := func(b model.Basis) (model.KeyHash, error) {
		c, err := New(&Package{ID: 9, Name: "lib", Entries: []Entry{Rule(callee, Entry{Labels: []model.LabelKind{model.LabelLog}, Basis: b})}})
		if err != nil {
			return model.KeyHash{}, err
		}
		return c.Digest(Key(callee.String())), nil
	}
	unset, err := digest(model.BasisInvalid)
	require.NoError(t, err)
	convention, err := digest(model.BasisConvention)
	require.NoError(t, err)
	require.NotEqual(t, unset, convention)
	_, err = digest(model.BasisTyped)
	require.ErrorContains(t, err, "basis")

	want, err := contentDigest(entryContent{Pkg: 9, Labels: []model.LabelKind{model.LabelLog}})
	require.NoError(t, err)
	var zero model.KeyHash
	require.Equal(t, Key(string(zero[:])+string(want[:])), unset)
}
