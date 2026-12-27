package gql

import (
	"fmt"
	"slices"
	"sort"
)

// inputThreat is the one mapping of every InputSource of the schema to its Threat: which inputs a threat model counts as untrusted. TestThreatCoversEveryInputSource reads the
// InputSource values of the parsed schema, so a source added to the schema without a threat fails it.
var inputThreat = map[string]string{
	"Path": "remote", "Query": "remote", "Body": "remote", "Header": "remote", "Cookie": "remote", "Form": "remote",
	"Request": "remote", "Message": "remote", "Chain": "remote", "Signer": "remote",
	"Args": "local", "Stdin": "local",
	"Env": "environment", "Host": "environment",
	"File":      "file",
	"Principal": "identity",
	"Clock":     "nondeterminism", "Random": "nondeterminism",
}

// threatSources are the InputSource values of the listed threats, sorted: the inputSources a threat argument keeps.
func threatSources(threats []string) ([]string, error) {
	if len(threats) == 0 {
		return nil, refuse("threat: an empty list counts no input as untrusted; leave the argument out for every origin")
	}
	var out []string
	for _, t := range threats {
		n := len(out)
		for s, st := range inputThreat {
			if st == t {
				out = append(out, s)
			}
		}
		if len(out) == n {
			return nil, fmt.Errorf("gql: threat %q maps no input source", t)
		}
	}
	sort.Strings(out)
	return slices.Compact(out), nil
}

// threatEnds are the ends of an origins question at an input of srcs: a value (or a held object's elements) whose own
// input sources are among them, and a value a library call writes into memory from outside the program (rand.Read(b),
// env.Parse(&c)), met in the lane of that write alone: the call's result comes from none of them.
func threatEnds(srcs []string) []any {
	return []any{
		map[string]any{"name": "target", "when": when{"kinds": []string{"value", "elems"}, "inputSources": srcs}},
		map[string]any{"name": "target", "inLanes": []string{"written-outside"}, "when": when{"kinds": []string{"value"}, "writtenSources": srcs}},
	}
}

// threatened is origins question q (a follow that extends origins) keeping only the input origins of the listed
// threats. It takes the whole question's steps, so it is complete only when that is, and carries its gaps.
func threatened(q map[string]any, threats []string) (map[string]any, error) {
	srcs, err := threatSources(threats)
	if err != nil {
		return nil, err
	}
	q["ends+"], q["keepEnds"] = threatEnds(srcs), []string{"target"}
	return q, nil
}
