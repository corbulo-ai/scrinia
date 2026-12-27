package gql

import (
	"context"
	"fmt"
	"slices"
	"strconv"
)

// A list of the repository's code reads the files of class Source. What it leaves out of the checkout beside the tests
// (testCodeLeftOut, and tests: true) is a library's copy and generated code. A question that names a function or a
// declaration is of its uses, and one there is as real as one here: the list says how many rows it leaves out, so that
// it is never complete without them.

// leftOutClass is a class of files such a list leaves out, and how its gap reads.
type leftOutClass struct{ class, reason, of string }

var leftOutClasses = []leftOutClass{
	{"Vendored", "OutsideCode", "in a library's copy in the checkout"},
	{"Generated", "OutsideCode", "in generated files"},
}

// testsLeftOut are the rows of tests, a gap only where the question names their place.
var testsLeftOut = leftOutClass{"Test", "OutsideCode", "in test files"}

// leftOutGaps adds to list o, asked with arguments a, one gap per class of files with rows it leaves out: find is the
// list's recipe over a scope, sc the list's own. named are the arguments that name a function or a declaration; a
// question giving none of them is of the repository's own code, and what a library does beside it is no gap of it. A
// list of a place with no source file (sc.place) leaves out the tests there alone, and says so whatever is asked.
func (e *Engine) leftOutGaps(ctx context.Context, o *obj, a map[string]any, sc scope, named []string, find func(scope) (recipe, error)) error {
	if sc.all || len(sc.place) == 0 && !slices.ContainsFunc(named, func(arg string) bool { return strArg(a, arg) != "" || len(listArg(a, arg)) > 0 }) {
		return nil
	}
	asked := func(sc scope) (*section, error) {
		r, err := find(sc)
		if err != nil {
			return nil, err
		}
		s, err := e.rn.run(ctx, r)
		if err != nil {
			return nil, err
		}
		return e.rn.wrap(s), nil
	}
	if len(sc.place) > 0 {
		s, err := asked(scope{place: []string{testsLeftOut.class}})
		if err != nil {
			return fmt.Errorf("gql: what the list leaves out %s: %w", testsLeftOut.of, err)
		}
		if g := leftOutGap(testsLeftOut, s, "tests: true lists them"); g != nil {
			addGaps(o, []*obj{g})
		}
		return nil
	}
	ask := func(classes ...string) (*section, error) { return asked(scope{leftOut: classes}) }
	// both classes at once first: most questions leave nothing out, and are asked once
	both, err := ask("Vendored", "Generated")
	if err != nil {
		return fmt.Errorf("gql: what the list leaves out: %w", err)
	}
	if len(both.results()) == 0 {
		return nil
	}
	var gaps []*obj
	for _, c := range leftOutClasses {
		s, err := ask(c.class)
		if err != nil {
			return fmt.Errorf("gql: what the list leaves out %s: %w", c.of, err)
		}
		if g := leftOutGap(c, s, "tests: true lists them"); g != nil {
			gaps = append(gaps, g)
		}
	}
	addGaps(o, gaps)
	return nil
}

// leftOutGap is the gap of the rows of s a list leaves out, nil for none. Their number is exact, or not given: an
// answer that is not complete may have more.
func leftOutGap(c leftOutClass, s *section, how string) *obj {
	rows := s.results()
	if len(rows) == 0 {
		return nil
	}
	n := strconv.Itoa(len(rows)) + " more"
	if !s.Complete {
		n = "more"
	}
	g := newObj("Gap")
	g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "absent", c.reason, nil, nil
	g.vals["read"] = fmt.Sprintf("%s %s: %s", n, c.of, how)
	return g
}

// calls are the predicates of a call (or a function value) of what of means (the callee's name predicate, nameOf's or
// openTo's), one of which holds: by the name the source states or bound to a dispatch that can run one; where the scope is what a list leaves out, bound to a callable of calledNodes, or
// bound to none. The answer they name is callSet's.
func (s scope) calls(of map[string]any) []map[string]any {
	if len(s.leftOut) == 0 {
		return []map[string]any{{"not": map[string]any{"not": map[string]any{"name": of}, "hasNot": []any{boundTo(dispatchSet)}}}}
	}
	return []map[string]any{{"has": []any{boundTo(calledSet)}}, {"name": of, "ops": []string{"OpaqueCall"}}}
}

// namedCalls are the predicates of a call (or a function value) naming what of means, one of which holds: by the name the
// source states; where the scope is what a list leaves out, bound to a callable of calledNodes (the answer calledSet), or bound
// to none. A find by the name starts at its index; the dispatched calls under another name are dispatchedOps.
func (s scope) namedCalls(of map[string]any) []map[string]any {
	if len(s.leftOut) == 0 {
		return []map[string]any{{"name": of}}
	}
	return []map[string]any{
		{"name": of, "has": []any{boundTo(calledSet)}},
		{"name": of, "ops": []string{"OpaqueCall"}},
	}
}

// dispatchedOps are the operations bound to a dispatch node that can run a function names names and has none of names itself
// (an operation bound to a node names it, so those of the others are namedCalls), each followed to from its node; where the scope is what a list leaves out, from the nodes the repository's own code uses.
func (s scope) dispatchedOps(names []string, tests bool) (recipe, error) {
	r, err := dispatchNodes(names, tests, true)
	if err != nil {
		return nil, err
	}
	if r, err = s.ownOf(r); err != nil {
		return nil, err
	}
	// every operation, a test's too: which of them the list reads is its find's to say
	ops, err := queryStep(map[string]any{"ask": "follow", "direction": "backward",
		"rules": []any{map[string]any{"via": "bound to it", "family": "link", "adj": "in", "stop": true, "from": map[string]any{"kinds": []string{"callable"}},
			"edge": map[string]any{"kinds": callEdgeKinds}, "to": map[string]any{"kinds": []string{"value"}}}},
		"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"value"}}}}}, nil, true)
	if err != nil {
		return nil, err
	}
	ops.Do, ops.Args = doFrom, []int{len(r) - 1}
	return r.then(ops), nil
}

// callSet is the answer the predicates of calls name, and its name.
func (s scope) callSet(names []string, tests bool) (recipe, string, error) {
	if len(s.leftOut) == 0 {
		r, err := dispatchNodes(names, tests, false)
		return r, dispatchSet, err
	}
	r, err := s.calledNodes(names, tests)
	return r, calledSet, err
}

// coversGap adds to the list of what a test covers how many generated functions its calls (walk) reach: they are no
// production code of a source file.
func (e *Engine) coversGap(ctx context.Context, o *obj, walk step) error {
	c := leftOutClasses[1]
	of, err := findStep([]string{"callable"}, scope{leftOut: []string{c.class}}.find())
	if err != nil {
		return err
	}
	s, err := e.rn.run(ctx, asked(walk, recipe{of}))
	if err != nil {
		return fmt.Errorf("gql: the generated functions a test covers: %w", err)
	}
	if g := leftOutGap(c, e.rn.wrap(s), "transitiveCallees lists them"); g != nil {
		addGaps(o, []*obj{g})
	}
	return nil
}
