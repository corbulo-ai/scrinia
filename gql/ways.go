package gql

import (
	"maps"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// What the program's control flow comes to after an operation. Which calls lead to what is looked for is one question,
// from that backward, whatever the number of operations asked about.

// find is the step of the values of the program, and of the cells library calls read, w holds of; in names the earlier steps its in
// predicates read.
func (p *stateRecipe) find(w when, in map[string]int) int {
	f, err := findStep([]string{"value", "lib-passed"}, w)
	if err != nil && p.err == nil {
		p.err = err
	}
	f.In = in
	return p.add(f)
}

// upTo is the recipe whose answer is step i's.
func (p *stateRecipe) upTo(i int) recipe { return p.steps[:i+1] }

// comesTo are the calls that lead to an op or a block of step targets in what they call, however deep, past nothing of step stops
// (none: below zero). What may never be reached in a function called counts as reached.
func (p *stateRecipe) comesTo(targets, stops int) int {
	in := map[string]int{}
	rule := func(family, to string) map[string]any {
		r := map[string]any{"via": to, "family": family, "adj": "in", "lane": to}
		if stops >= 0 {
			r["to"] = map[string]any{"not": map[string]any{"in": "stops"}}
			in["stops"] = stops
		}
		return r
	}
	return p.from(targets, map[string]any{"name": "the calls that lead to it", "ask": "follow", "direction": "backward", "lanes": []string{"value", "before", "calls"},
		"rules": []any{rule("cflow", "before"), rule("cflow-call", "calls"), rule("cflow-value-call", "calls")}, "resultsOnly": true, "startsAsOne": true,
		"ends": []any{map[string]any{"name": query.EndTarget, "inLanes": []string{"calls"}, "when": map[string]any{"kinds": []string{"value"}}}}}, in)
}

// openCalls are the ops at which what runs is not known, though it may be code of the program: a claim that nothing is reached is
// not shown past one. A call that runs only a library's code is none: the library is taken to return.
func (p *stateRecipe) openCalls() int {
	all := func(flag string) map[string]any {
		return map[string]any{"kinds": []string{"value"}, "all": []string{flag}}
	}
	dispatch, indirect := all("OpenDispatch"), all("Indirect")
	dispatch["has"] = []any{map[string]any{"family": "link", "adj": "out", "to": map[string]any{"repo": "no", "has": []any{map[string]any{"family": "call", "adj": "out"}}}}}
	indirect["valueCallClosed"] = []string{"no"}
	return p.union(p.find(dispatch, nil), p.find(indirect, nil), p.find(all("Absent"), nil), p.find(unrouted(), nil))
}

// unrouted is a call out of which a panic comes that its function stores no way for: it may be recovered there.
func unrouted() map[string]any {
	return map[string]any{"kinds": []string{"value"}, "ops": []string{"Call"}, "has": []any{map[string]any{"family": "cflow-ret", "adj": "in",
		"edge": map[string]any{"aux": []string{"raise-unrouted"}}}}}
}

// endless are the calls that may never come back: they lead to a call of a function with no way out, a loop that ends with the
// program.
func (p *stateRecipe) endless() int {
	block := func(w map[string]any) []any {
		w["kinds"] = []string{"block"}
		return []any{map[string]any{"family": "owns", "adj": "out", "to": w}}
	}
	loops := p.find(ofCall(when{"has": []any{map[string]any{"family": "link", "adj": "out", "to": map[string]any{"kinds": []string{"callable"}, "repo": "yes",
		"has": block(map[string]any{}), "hasNot": block(map[string]any{"exits": []string{"Return", "Panic", "NoReturn"}})}}}}), nil)
	return p.union(loops, p.comesTo(loops, -1))
}

// toComes is an op or a block of the step a claim reads as comes.
func toComes() map[string]any {
	return map[string]any{"kinds": []string{"value", "block"}, "in": "comes"}
}

// laterClaim is the control-flow claim from a call that returned no error (failed: the blocks that test it, per start) that some way
// reaches a call match holds of. It goes no further than a call before holds of, nor past one that may never come back (step
// endless), and stays in the function: what its calls come to, match reads from a question asked once for all (comesTo).
func laterClaim(match, before map[string]any) map[string]any {
	failed := map[string]any{"answer": "failed", "over": "nodes", "per": "start"}
	side := func(kind string) map[string]any { return map[string]any{"kinds": []string{kind}} }
	tests := func(pred, not string) map[string]any {
		w := map[string]any{"kinds": []string{"block"}, "in": failed, "pred": []string{pred}}
		if not != "" {
			w["not"] = map[string]any{"pred": []string{not}}
		}
		return w
	}
	flow := func(set map[string]any) []any {
		rule := func(via string, from, edge map[string]any) map[string]any {
			r := map[string]any{"via": via, "family": "cflow", "adj": "out", "lane": "after", "from": from}
			if edge != nil {
				r["edge"] = edge
			}
			maps.Copy(r, set)
			return r
		}
		return []any{
			rule("control flow", map[string]any{"kinds": []string{"value"}, "not": map[string]any{"in": "endless"}}, nil),
			rule("control flow", map[string]any{"kinds": []string{"block"}, "not": map[string]any{"in": failed}}, nil),
			rule("where it did not fail (err != nil)", tests("Not", ""), side("CFalse")),
			rule("where it did not fail (err == nil)", tests("IsNil", "Not"), side("CTrue")),
		}
	}
	return map[string]any{"ask": "follow", "direction": "forward", "matchSites": true, "claim": string(query.ClaimSomePath), "lanes": []string{"value", "after"},
		"defs":  map[string]any{"stop": before},
		"rules": append(flow(map[string]any{"to": map[string]any{"not": "@stop"}}), flow(map[string]any{"to": "@stop", "stop": true})...),
		"ends":  []any{map[string]any{"name": query.EndTarget, "when": match, "inLanes": []string{"after"}}},
		"breaks": []any{map[string]any{"use": "cflow-breaks"},
			map[string]any{"kind": "not_modelled", "reason": "NotBuilt", "farKey": "self", "far": "none_stored", "when": unrouted(),
				"detail": "a raise leaves the called function, and this one stores no route for it: the path does not follow the raise"}},
		"assume": []string{string(query.AssumeOutsideReturns)}}
}

// errorType is the type of an error as the graph spells it.
const errorType = ".error"

// failure is the follow of a call's error to the blocks that test whether it is nil: one side of each runs where the call failed.
// A test of a variable that may hold another error by then is none of them, nor one with a second condition.
func failure() map[string]any {
	isError := map[string]any{"kinds": []string{"value"}, "opType": []string{errorType}}
	return map[string]any{"name": "where the call failed", "ask": "follow", "direction": "forward", "rules": []any{
		map[string]any{"via": "its error", "family": "operand", "adj": "out", "from": map[string]any{"ops": []string{"Call"}},
			"edge": map[string]any{"aux": []string{"RoleFlow"}}, "to": map[string]any{"ops": []string{"Extract"}, "opType": []string{errorType}}},
		map[string]any{"via": "def→use", "family": "def-use", "adj": "out", "from": isError},
		map[string]any{"via": "tested by", "family": "guard-subject", "adj": "in", "from": isError, "to": map[string]any{"kinds": []string{"block"}, "pred": []string{"IsNil"}, "not": map[string]any{"pred": []string{"And", "Or"}}}},
	}, "ends": []any{map[string]any{"name": query.EndTarget, "when": map[string]any{"kinds": []string{"block"}}}}}
}

// groupOf are the starts, rows of step from, that follow q by groups under key; in names the earlier steps q's in
// predicates read. What is not known of another start is no gap of these.
func (p *stateRecipe) groupOf(from int, q map[string]any, by, key string, in map[string]int) int {
	q = maps.Clone(q)
	q["trajectories"] = by
	if q["extends"] != nil && q["extends"] != "transitive-callers" { // which functions run is no flow of a value
		q = wholeFlow(q, "every row asked about is grouped by its own ends")
	}
	g, err := queryStep(q, nil, false)
	if err != nil && p.err == nil {
		p.err = err
	}
	g.Do, g.Args, g.In, g.MembersOnly = doFrom, []int{from}, in, true
	return p.add(step{Do: doMembers, Args: []int{p.add(g)}, Key: key, Optional: true, Own: true})
}

// from is follow q from every row of step rows, whole.
func (p *stateRecipe) from(rows int, q map[string]any, in map[string]int) int {
	if q["extends"] != nil {
		q = wholeFlow(maps.Clone(q), "what each row asked about comes to is read whole")
	}
	g, err := queryStep(q, nil, false)
	if err != nil && p.err == nil {
		p.err = err
	}
	g.Do, g.Args, g.In = doFrom, []int{rows}, in
	return p.add(g)
}

// eachFrom is follow q from every row of step rows, read by the per-start in predicates of a later question from the same rows.
func (p *stateRecipe) eachFrom(rows int, q map[string]any) int {
	g, err := queryStep(q, nil, false)
	if err != nil && p.err == nil {
		p.err = err
	}
	g.Do, g.Args, g.EachStart = doFrom, []int{rows}, true
	return p.add(g)
}

// calledAs is a call of the library function named name.
func calledAs(name string) map[string]any {
	return map[string]any{"ops": []string{"Call"}, "has": []any{map[string]any{"family": "link", "adj": "out", "to": map[string]any{"name": nameOf("callable", name)}}}}
}

// sameRules are the steps from a value in one of lanes in to its identity, in lane.
func sameRules(in []string, lane string) []any {
	isValue := map[string]any{"kinds": []string{"value"}}
	return []any{
		map[string]any{"via": "the value it is", "family": "identity", "adj": "in", "from": isValue, "inLanes": in, "lane": lane},
		map[string]any{"via": "the class of equal values", "family": "member", "adj": "in", "from": isValue,
			"to": map[string]any{"kinds": []string{"class"}, "basis": []string{"value"}}, "inLanes": in, "lane": lane},
	}
}

// withRoleTo is a call's edge to an operand of role that is x.
func withRoleTo(role string, x map[string]any) map[string]any {
	of := withRole(role)
	of["to"] = x
	return of
}
