package gql

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// A call that runs code which is not in the graph and that no rule describes is untold (memgraph untold_call.go): it may do anything. What
// is asked by what calls do (their effects, the tables they touch) is not complete beside one, and says how many there are and of which
// libraries, in one gap: they are many, and one rule or one more checkout answers for all of a library.

// untoldCalls is the find of the untold calls among the operations w selects.
func untoldCalls(w when) (recipe, error) {
	w["ops"], w["not"] = []string{"Call", "OpaqueCall"}, map[string]any{"untoldCall": []string{"Closed"}}
	s, err := findStep([]string{"value"}, w)
	return recipe{s}, err
}

// mayReachCalls is the find, among the operations w selects, of the calls into the standard library that may have one of effects, where no
// rule says.
func mayReachCalls(w when, effects []string) (recipe, error) {
	w["ops"], w["mayReach"] = []string{"Call", "OpaqueCall"}, effects
	s, err := findStep([]string{"value"}, w)
	return recipe{s}, err
}

// untoldGap is the gap of the untold calls that finds find, nil for none. missing is what the answer may lack by them.
func (e *Engine) untoldGap(ctx context.Context, missing string, finds ...recipe) (*obj, error) {
	var calls []*query.Node
	for _, r := range finds {
		got, err := e.rn.run(ctx, r)
		if err != nil {
			return nil, fmt.Errorf("gql: the calls no rule describes: %w", err)
		}
		calls = append(calls, wrap(got).results()...)
	}
	if len(calls) == 0 {
		return nil, nil
	}
	of := make([]string, len(calls))
	for i, n := range calls {
		of[i] = libraryOf(attrs(n, "callee"))
	}
	g := newObj("Gap")
	g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"] = "no_rule", "OutsideCode", nilIfEmpty(place(calls[0])), e.short(calls[0].Name)
	g.vals["read"] = fmt.Sprintf("%d call%s into code that is not read and that no rule describes (%s): %s. The place is the first; ops(callee:) "+
		"lists those of a name", len(calls), plural(len(calls)), mostOf(of), missing)
	return g, nil
}

// effectArgs are the arguments of ops that ask what a call does.
var effectArgs = []string{"effect", "writes", "reads"}

// reachesOut are the effects that a layer hides: a library, or an adapter, that stores, sends or starts something for the program. Of the
// others (a lock, a wait, a panic, a log line) a list has what the rules state; that a library may do so inside itself is no gap of it.
var reachesOut = []string{"Store", "File", "Network", "ProcExec"}

// untoldEffects adds to o, the operations asked with a by what they do, the gap of the calls among those the other arguments select of
// which that is not known. owner is as in ops.
func (e *Engine) untoldEffects(ctx context.Context, o *obj, a map[string]any, owner *query.Node, sc scope) error {
	asked := func(arg string) bool { return len(listArg(a, arg)) > 0 }
	out := func(arg string) bool {
		return slices.ContainsFunc(listArg(a, arg), func(effect string) bool { return slices.Contains(reachesOut, effect) })
	}
	if !slices.ContainsFunc(effectArgs, out) || asked("op") && !slices.ContainsFunc(listArg(a, "op"), func(op string) bool { return op == "Call" || op == "OpaqueCall" }) {
		return nil
	}
	others := maps.Clone(a)
	for _, arg := range append([]string{"without"}, effectArgs...) {
		delete(others, arg)
	}
	selected, narrowed := func() when {
		if owner != nil {
			return when{}
		}
		w := sc.find()
		if in := strArg(a, "in"); in != "" {
			names(w, nameOf("path", "^"+regexp.QuoteMeta(in)))
		}
		if language := strArg(a, "language"); language != "" {
			w["language"] = []string{language}
		}
		return w
	}, owner != nil || slices.ContainsFunc(slices.Collect(maps.Keys(others)), func(arg string) bool {
		return !slices.Contains([]string{"in", "language", "tests", "op", "match"}, arg) && others[arg] != nil
	})
	untold, err := untoldCalls(selected())
	if err != nil {
		return err
	}
	var effects []string // but Store: a part of the standard library that is a store is untold
	for _, arg := range effectArgs {
		for _, effect := range listArg(a, arg) {
			if effect != "Store" && slices.Contains(reachesOut, effect) && !slices.Contains(effects, effect) {
				effects = append(effects, effect)
			}
		}
	}
	finds := []recipe{untold}
	if len(effects) > 0 {
		r, err := mayReachCalls(selected(), effects)
		if err != nil {
			return err
		}
		finds = append(finds, r)
	}
	if narrowed { // else a find itself has all that was asked: the calls of a whole program are not listed beside it
		of, err := e.opsRecipe(others, owner, sc)
		if err != nil {
			return err
		}
		for i, r := range finds {
			if owner != nil { // its operations are few: they alone are tested
				on := r[0]
				on.Do, on.Args = doOn, []int{len(of) - 1}
				finds[i] = of.then(on)
			} else {
				finds[i] = combined(query.AskIntersect, r, of)
			}
		}
	}
	return e.addUntold(ctx, o, finds...)
}

// addUntold adds to o, a list by what calls do, the gap of the untold calls that finds find.
func (e *Engine) addUntold(ctx context.Context, o *obj, finds ...recipe) error {
	g, err := e.untoldGap(ctx, "whether they do what was asked is not known", finds...)
	if err != nil {
		return err
	}
	if g != nil {
		addGaps(o, []*obj{g})
	}
	return nil
}

// untoldBreak is where a follow along calls comes to an untold call, for a question of what the calls do. That a dispatch or a function
// value may run more than is known is a break of the follow's own.
func untoldBreak() map[string]any {
	return map[string]any{"kind": "no_rule", "fromAttr": "untoldCall", "farKey": "self", "far": "none_stored",
		"detail": "the call leaves the code that is read, and no rule says what it does",
		"when":   map[string]any{"kinds": []string{"value"}, "none": []string{"OpenDispatch", "Indirect"}, "not": map[string]any{"untoldCall": []string{"Closed"}}}}
}

// mayReachBreak is where a follow along calls comes to a call into the standard library that may have one of effects, where no rule says.
func mayReachBreak(effects []string) map[string]any {
	return map[string]any{"kind": "no_rule", "reason": "OutsideCode", "farKey": "self", "far": "none_stored",
		"detail": "the call is of a part of the standard library that may do this, and no rule says what this function of it does",
		"when":   map[string]any{"kinds": []string{"value"}, "mayReach": effects}}
}

// unnamedBreaks are where a follow along calls comes to a call that has no callee in the graph, or one that may be another function, for a
// question of which functions the calls reach. The language and its standard library are taken at their word.
func unnamedBreaks() []any {
	const named = "@call-edge-kinds"
	link := func(more map[string]any) map[string]any {
		out := map[string]any{"family": "link", "adj": "out", "edge": map[string]any{"kinds": named}, "to": map[string]any{"kinds": []string{"callable"}}}
		maps.Copy(out, more)
		return out
	}
	direct := []string{"OpenDispatch", "Indirect"}
	open := map[string]any{"edge": map[string]any{"kinds": named, "auxNone": []string{"Creation"}, "exact": "no"}}
	return append(hiddenBreaks(),
		map[string]any{"kind": "no_rule", "reason": "OutsideCode", "farKey": "self", "far": "none_stored",
			"detail": "the call has no callee in the graph: what it runs is not known (Op.callee has the name the source gives it)",
			"when": map[string]any{"kinds": []string{"value"}, "ops": []string{"Call", "OpaqueCall"}, "none": direct,
				"hasNot": []any{link(nil), map[string]any{"family": "creation-call", "adj": "in"}, map[string]any{"family": "callee-value", "adj": "out"}}}},
		map[string]any{"kind": "no_rule", "fromEdge": true, "farKey": "self",
			"detail":     "what the call runs may be other code than the function it names (a missing dependency, a type that is not checked)",
			"candidates": []any{map[string]any{"via": "open callee row", "family": "link", "adj": "out", "edge": open["edge"]}},
			"when": map[string]any{"kinds": []string{"value"}, "ops": []string{"Call", "OpaqueCall"}, "none": direct,
				"not": map[string]any{"standardCallee": []string{"yes"}}, "has": []any{link(open)}}})
}

// hiddenBreaks are where a follow along calls comes to a library's call that runs code of the program which is not followed from there: a
// function it is given (handedBreak), or methods of its object (memgraph runsUnnamed).
func hiddenBreaks() []any {
	return []any{handedBreak(), map[string]any{"kind": "no_rule", "reason": "OpenDispatch", "farKey": "self", "far": "none_stored",
		"detail": "beside what its rule states the library runs methods of its object that it doesn't name (a record's callbacks): read the object's class",
		"when":   map[string]any{"kinds": []string{"value"}, "runsUnnamed": []string{"yes"}}}}
}

// handedBreak is where a follow along calls comes to a call outside that is given a function and of which no rule says whether, and when,
// it runs it: what the function does may happen by this call. A handler that is registered runs by a request, and not by this call.
func handedBreak() map[string]any {
	when := givenOutside(map[string]any{"hasNot": []any{map[string]any{"family": "handler-operand", "adj": "in"}}})
	when["hasNot"] = append(when["hasNot"].([]any), map[string]any{"family": "callback-entry", "adj": "out"})
	return map[string]any{"kind": "no_rule", "reason": "UsedAsValue", "farKey": "self", "far": "none_stored", "when": when,
		"detail": "the call is given a function, and no rule says whether it runs it: what that function does is not followed"}
}
