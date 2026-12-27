package gql

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// Production code that only tests run: a function of a source file whose every call is made in test code, or in another
// such function. No program of the repository runs it, so a value it reads or hands on is none of a program's.

// entered are the entry kinds something other than a stored call runs. Exported is not among them: who may call an
// exported function from outside the repository is no program of it.
var entered = []string{"Main", "Init", "HTTPRoute", "Registered", "RPC", "Message", "Query", "BlockHook", "Genesis", "Consumer",
	"Scheduled", "Command", "Module", "Upgrade", "GovProposal", "Proposer"}

// calledFrom is an edge of the call family into a callable, from an operation of code of class class.
func calledFrom(class string) map[string]any {
	return map[string]any{"family": "link", "adj": "in", "edge": map[string]any{"kinds": "@call-edge-kinds"},
		"to": map[string]any{"kinds": []string{"value"}, "fileClass": []string{class}}}
}

// testOnlyStep answers the functions only tests run (runner.testOnly).
func testOnlyStep() step { return step{Do: doTestOnly} }

// testOnly is the answer of testOnlyStep: its result is the functions only tests run. They are looked for from those
// tests call and no production code does, down the calls; one that something outside them calls or enters is left.
func (rn *runner) testOnly(ctx context.Context) (*query.Section, error) {
	ask := func(q map[string]any, starts []string, tests bool) (*query.Section, error) {
		text, err := json.Marshal(q)
		if err != nil {
			return nil, fmt.Errorf("gql: writing a query: %w", err)
		}
		return fromEngine(rn.rd.Run(ctx, query.Written{Text: text, Starts: starts, TestCode: tests}))
	}
	// run: a function of the repository's source that nothing but a stored call runs
	run := func() when {
		w := production(false)
		w["not"] = map[string]any{"entryKind": entered}
		return w
	}
	w := run()
	w["has"] = []any{calledFrom("Test")}
	w["hasNot"] = []any{calledFrom("Source")}
	found, err := ask(findQuery([]string{"callable"}, w), nil, true)
	if err != nil {
		return nil, err
	}
	first := handles(wrap(found).results())
	if len(first) == 0 {
		return found, nil
	}
	callee := run()
	callee["kinds"] = []string{"callable"}
	calls := map[string]any{"family": "link", "adj": "out", "edge": map[string]any{"kinds": "@call-edge-kinds"}}
	down, err := ask(map[string]any{"ask": "follow", "direction": "forward",
		"rules": []any{
			map[string]any{"via": "owns", "family": "owns", "adj": "out", "from": map[string]any{"kinds": []string{"callable"}},
				"to": map[string]any{"kinds": []string{"value"}, "has": []any{calls}}},
			map[string]any{"via": "calls", "family": "link", "adj": "out", "from": map[string]any{"kinds": []string{"value"}},
				"edge": map[string]any{"kinds": "@call-edge-kinds"}, "to": callee}},
		"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"callable"}}}}}, first, true)
	if err != nil {
		return nil, err
	}
	reached := wrap(down)
	var all []string
	in := map[string]bool{} // by id: the functions that may be tests' alone
	for _, n := range reached.byID {
		if n.Kind == query.NodeCallable && !in[n.ID] {
			in[n.ID], all = true, append(all, n.Handle)
		}
	}
	slices.Sort(all)
	callers, err := ask(map[string]any{"ask": "follow", "direction": "backward",
		"rules": []any{
			map[string]any{"via": "called at", "family": "link", "adj": "in", "from": map[string]any{"kinds": []string{"callable"}},
				"edge": map[string]any{"kinds": "@call-edge-kinds"}, "to": map[string]any{"kinds": []string{"value"}, "fileClass": []string{"Source"}}},
			map[string]any{"via": "in", "family": "owns", "adj": "in", "from": map[string]any{"kinds": []string{"value"}},
				"to": map[string]any{"kinds": []string{"callable"}}, "stop": true}},
		"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"callable"}}}}}, all, true)
	if err != nil {
		return nil, err
	}
	by := map[string][]string{} // the production callers of each, by id
	owner := map[string]string{}
	for _, ed := range callers.Edges {
		if ed.Family == "owns" {
			owner[ed.From] = ed.To
		}
	}
	for _, ed := range callers.Edges {
		if ed.Family != "link" {
			continue
		}
		c, ok := owner[ed.To]
		if !ok {
			return nil, defect("the call %s has no function that holds it", ed.To)
		}
		by[ed.From] = append(by[ed.From], c)
	}
	for left := true; left; { // one left takes those it calls with it
		left = false
		for id := range in {
			if in[id] && slices.ContainsFunc(by[id], func(c string) bool { return !in[c] }) {
				in[id], left = false, true
			}
		}
	}
	out := *down
	out.Result = nil
	for i := range down.Nodes {
		if in[down.Nodes[i].ID] {
			out.Result = append(out.Result, down.Nodes[i].ID)
		}
	}
	return &out, nil
}

func handles(ns []*query.Node) []string {
	out := make([]string, 0, len(ns))
	for _, n := range ns {
		out = append(out, n.Handle)
	}
	return out
}
