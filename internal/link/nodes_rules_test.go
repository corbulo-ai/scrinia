package link

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A library candidate whose complete rule states a form no stored row holds (a promise's rejection reason, the last
// function-valued argument) is the same gap derive across makes of a call of it: RuleIncomplete, never Stated with
// the form dropped (a whole-value hop for an element, position 257 for the last function argument). The controls
// are rules with no such form: a complete one is Stated (an element of the receiver is one: PassElement), an
// incomplete one Incomplete, no rule Missing.
func TestCandRules_unstoredFormIsNotApplied(t *testing.T) {
	recv, a0, a1, r0 := catalog.Recv(), catalog.Arg(0), catalog.Arg(1), catalog.Res(0)
	lastFunc := catalog.Endpoint{Kind: model.PositionArg, Index: catalog.LastFuncIndex}
	method := func(name string, s catalog.Summary) catalog.Entry {
		return catalog.Rule(catalog.Callee{Pkg: "lib", Recv: "Map", Name: name}, catalog.Entry{Summary: &s})
	}
	cat, err := catalog.New(&catalog.Package{ID: 9, Name: "lib", Entries: []catalog.Entry{
		method("get", catalog.Summary{Params: 1, NResults: 1, Complete: true,
			Flows: []catalog.Flow{{From: recv.Rejected(), To: r0, How: catalog.HowCopy}}}),
		method("first", catalog.Summary{Params: 1, NResults: 1, Complete: true,
			Flows: []catalog.Flow{{From: recv.Elem(), To: r0, How: catalog.HowCopy}}}),
		method("each", catalog.Summary{Params: 2, NResults: 0, Complete: true, Invokes: []catalog.Endpoint{lastFunc}}),
		method("set", catalog.Summary{Params: 2, NResults: 1, Complete: true,
			Flows: []catalog.Flow{{From: a1, To: recv, How: catalog.HowCopy}, {From: recv, To: r0, How: catalog.HowCopy}}}),
		method("peek", catalog.Summary{Params: 1, NResults: 1, Flows: []catalog.Flow{{From: a0, To: r0, How: catalog.HowDerived}}}),
	}})
	require.NoError(t, err)
	tests := []struct {
		name  string
		state model.CandidateRule
	}{
		{"get", model.RuleIncomplete},  // the receiver's rejection reason: refused
		{"first", model.RuleStated},    // the receiver's element: held
		{"each", model.RuleIncomplete}, // the last function-valued argument: refused
		{"set", model.RuleStated},
		{"peek", model.RuleIncomplete},
		{"absent", model.RuleMissing},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			c := nodeCand{id: unitID{path: "lib", kind: model.LinkUnitLibrary}, recv: "Map", name: tt.name}
			state, key := candRule(cat, c)
			require.Equal(t, tt.state, state)
			require.Equal(t, catalog.Key(catalog.Callee{Pkg: "lib", Recv: "Map", Name: tt.name}.String()), key)
		})
	}
	// The same through candRules.
	var p model.NodePortion
	cands := make([]nodeCand, len(tests))
	for i, tt := range tests {
		cands[i] = nodeCand{id: unitID{path: "lib", kind: model.LinkUnitLibrary}, recv: "Map", name: tt.name}
	}
	candRules(cat, &p, cands)
	require.Equal(t, []model.CandidateRule{model.RuleIncomplete, model.RuleStated, model.RuleIncomplete, model.RuleStated, model.RuleIncomplete,
		model.RuleMissing}, p.Candidates.Rule)
}
