package gql

import (
	"context"
	"slices"
)

// What is missing from an answer only because a module that imports this one may have a type of its own for an interface of the repository
// (query.Break.OtherModules). `complete` is false there; beside it the answer says that for the repository it is whole.

const onlyOtherModules = "onlyOtherModules"

// otherModulesUnasked is the name of onlyOtherModules in a text answer, which says it whether the document asks or not.
const otherModulesUnasked = "only other modules, unasked"

// hereUnasked is the name of Verdict.inThisRepository in a text answer, which says it whether the document asks or not.
const hereUnasked = "in this repository, unasked"

// otherModulesOf are the interfaces that gaps name, where each gap is one of those; nil where one is not, or there is none.
func otherModulesOf(gaps []*obj) (out []string) {
	for _, g := range gaps {
		if g.gap == nil || len(g.gap.b.OtherModules) == 0 {
			return nil
		}
		out = append(out, g.gap.b.OtherModules...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func namesOrNil(names []string) any {
	if len(names) == 0 {
		return nil
	}
	return names
}

// otherModules is List.onlyOtherModules of list o. What makes a list incomplete and is no gap (a part not followed, a row of which it is not
// known whether it belongs there) leaves it null.
func (e *Engine) otherModules(ctx context.Context, o *obj) ([]string, error) {
	s := o.page.sec
	if complete, _ := o.vals["complete"].(bool); complete || s == nil || len(s.Frontier) > 0 || s.UndecidedLeftOut > 0 || s.BreaksLeftOut > 0 {
		return nil, nil
	}
	gaps, ok := o.vals["gaps"].([]*obj)
	if !ok {
		ask := o.lazy["gaps"]
		if ask == nil {
			return nil, nil
		}
		v, err := ask(ctx, call{})
		if err != nil {
			return nil, err
		}
		gaps, _ = v.([]*obj)
	}
	return otherModulesOf(gaps), nil
}
