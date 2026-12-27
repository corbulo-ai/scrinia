package gql

import (
	"context"
	"maps"
	"slices"
)

// overviewLists are the lists of what is no code that the overview counts, in the order shown, each the root field that answers it. All
// are read from rows the held graph keeps once one of them is asked: no question follows an edge for them.
var overviewLists = []struct {
	name string
	of   func(e *Engine, ctx context.Context, args map[string]any) (any, error)
}{
	{"programs", (*Engine).programList}, {"commands", (*Engine).commandList}, {"builds", (*Engine).builds}, {"dependencies", (*Engine).dependencies},
	{"settingChanges", (*Engine).settingChanges}, {"runsWith", (*Engine).runsWith}, {"containerCalls", (*Engine).containerCalls},
	{"chainCalls", (*Engine).chainCalls}, {"programAddresses", (*Engine).programAddresses}, {"deployments", (*Engine).deployments}, {"deploymentDifferences", (*Engine).deploymentDifferences},
}

// testsList is the question whose rows are the functions a test runner calls.
const testsList = "functions(role: [TestEntry, Benchmark, Fuzz, Example], tests: true)"

// listCounts answers Overview.lists: how many rows each list has when it is asked with no argument, and what is missing from it, as the
// list itself says.
func (e *Engine) listCounts(ctx context.Context) (any, error) {
	out := []*obj{}
	for _, l := range overviewLists {
		answer, err := l.of(e, ctx, map[string]any{})
		if err != nil {
			return nil, err
		}
		list, ok := answer.(*obj)
		if !ok {
			return nil, defect("%s answers %T, no list", l.name, answer)
		}
		o := newObj("ListCount")
		o.vals["list"], o.vals["count"], o.vals["complete"], o.vals["gaps"] = l.name, list.vals["total"], list.vals["complete"], list.vals["gaps"]
		o.vals["kinds"] = []*obj{}
		if l.name == "programs" {
			if o.vals["kinds"], err = e.programParts(ctx); err != nil {
				return nil, err
			}
		}
		out = append(out, o)
	}
	tests, err := e.testCount(ctx)
	if err != nil {
		return nil, err
	}
	return append(out, tests), nil
}

// programParts are the programs by the part of a deployment each is, the most first.
func (e *Engine) programParts(ctx context.Context) ([]*obj, error) {
	ps, err := e.rn.rd.Programs(ctx)
	if err != nil {
		return nil, err
	}
	count := map[string]int{}
	var parts []string
	for _, p := range ps.Rows {
		if count[p.Part] == 0 {
			parts = append(parts, p.Part)
		}
		count[p.Part]++
	}
	slices.SortStableFunc(parts, func(a, b string) int { return count[b] - count[a] })
	out := []*obj{}
	for _, p := range parts {
		out = append(out, kindCount(p, count[p], true, nil))
	}
	return out, nil
}

// testCount is the row of the functions a test runner calls, by what it calls them as: one find by an attribute the graph holds.
func (e *Engine) testCount(ctx context.Context) (*obj, error) {
	w := production(true)
	w["callableRole"] = slices.Sorted(maps.Keys(callableRoles))
	f, err := findStep([]string{"callable"}, w)
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{f})
	if err != nil {
		return nil, err
	}
	kinds, _, _, err := e.grouped(ctx, []string{"callable"}, w, "attr:callableRole")
	if err != nil {
		return nil, err
	}
	o := newObj("ListCount")
	o.vals["list"], o.vals["count"], o.vals["complete"] = testsList, len(s.Result), s.Complete
	o.lazy["gaps"] = func(context.Context, call) (any, error) { return e.gaps(wrap(s)), nil }
	rows := []*obj{}
	for _, k := range kinds {
		rows = append(rows, kindCount(k.key, k.count, k.exact, k.gaps))
	}
	o.vals["kinds"] = rows
	return o, nil
}

// kindCount is a group of an overview: a count, no answer to ask within.
func kindCount(key string, count int, exact bool, gaps func() []*obj) *obj {
	g := newObj("Group")
	g.vals["key"], g.vals["count"], g.vals["exact"], g.vals["answer"] = key, count, exact, nil
	g.lazy["gaps"] = func(context.Context, call) (any, error) {
		if gaps == nil {
			return []*obj{}, nil
		}
		return gaps(), nil
	}
	return g
}
