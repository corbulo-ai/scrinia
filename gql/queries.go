package gql

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The written queries the fields compile to (the reader's query notation, memgraph/notation*.go). A field's
// arguments fill the predicates; the engine runs them.

// when is a start or end predicate of the notation.
type when map[string]any

// findQuery is the find of the nodes of kinds that w holds of. The repository's functions are those of its program: one that the index
// makes to hold what it states of a type (memgraph madeByIndex) is among them only where the question asks for synthetic ones.
func findQuery(kinds []string, w when) map[string]any {
	if _, asked := w["synthetic"]; !asked && w["repo"] == "yes" && slices.Equal(kinds, []string{"callable"}) {
		w = maps.Clone(w)
		w["madeByIndex"] = yesNo(false)
	}
	return map[string]any{"ask": "find", "start": map[string]any{"kinds": kinds, "when": w}}
}

func storedQuery(name string) map[string]any { return map[string]any{"ask": "follow", "extends": name} }

// wholeFlow states that q, an origins or reach question, is asked for its whole answer, and why (query.Flow All: the
// notation's "all").
func wholeFlow(q map[string]any, why string) map[string]any {
	q["all"] = why
	return q
}

func findStep(kinds []string, w when) (step, error) {
	return queryStep(findQuery(kinds, w), nil, false)
}

func storedStep(name string, starts []string, testCode bool) (step, error) {
	return queryStep(storedQuery(name), starts, testCode)
}

// literalValue is a value of the graph as an item of a query's list (a lit, a callee): the notation reads a string starting with "@" as a
// reference to a def, so such a value is quoted ({"text": …}) and stays the value it is ("@@", "@Override", "@lib/npm/…").
func literalValue(s string) any {
	if strings.HasPrefix(s, "@") {
		return map[string]string{"text": s}
	}
	return s
}

// literalValues are ss, each as literalValue.
func literalValues(ss []string) []any {
	out := make([]any, len(ss))
	for i, s := range ss {
		out[i] = literalValue(s)
	}
	return out
}

func nameOf(of, regex string) map[string]any {
	return map[string]any{"of": of, "match": "regex", "text": regex}
}

// names sets the name predicate of w: one, or all of several.
func names(w when, preds ...map[string]any) {
	switch len(preds) {
	case 0:
	case 1:
		w["name"] = preds[0]
	default:
		w["name"] = preds
	}
}

// production is the scope of a find: repository code, production only unless tests.
func production(tests bool) when { return scopeOf(tests).find() }

// scope is whose code a list reads: the repository's own (memgraph own_code.go: the files of class Source, and what its
// deployable contracts have from a library's copy), with all every file's, with place those of these classes (the
// question names a place with no file of class Source: placed). leftOut names the classes of files whose
// rows the list leaves out, when it is asked for those: a name the question gives then means only what the repository's
// own code uses (own).
type scope struct {
	all     bool
	place   []string
	leftOut []string
}

func scopeOf(tests bool) scope {
	return scope{all: tests}
}

func (s scope) find() when {
	w := when{"repo": "yes"}
	switch {
	case len(s.place) > 0:
		w["fileClass"] = s.place
	case len(s.leftOut) > 0:
		w["fileClass"], w["ownCode"] = s.leftOut, []string{"no"}
	case !s.all:
		w["ownCode"] = []string{"yes"}
	}
	return w
}

// own narrows w, the predicate of a function or a declaration the question names, to one the repository's own code
// uses (memgraph own_uses.go), where the scope is what a list leaves out: a library's unrelated function of the same
// name is not meant.
func (s scope) own(w map[string]any) map[string]any {
	if len(s.leftOut) > 0 {
		w["ownUses"] = []string{"yes"}
	}
	return w
}

// codeButTests are the classes of files but the tests', from the schema's own list of them.
func (e *Engine) codeButTests() []string {
	var out []string
	for _, c := range e.schema.Types["CodeClass"].EnumValues {
		if c.Name != testsLeftOut.class {
			out = append(out, c.Name)
		}
	}
	return out
}

// placed is the scope of a list asked with arguments a: the repository's own code, all with tests: true. Where in:
// names a place that holds files, none of class Source (lib/x/, a folder of generated code, test/), it is every file's
// there but the tests', whose rows are a gap (leftOutGaps): who names the place asks of it, and an empty list would
// read as a place holding nothing.
func (e *Engine) placed(ctx context.Context, a map[string]any) (scope, error) {
	sc, in := scopeOf(boolArg(a, "tests")), strArg(a, "in")
	if sc.all || in == "" {
		return sc, nil
	}
	held := func(w when) (bool, error) {
		w["name"] = nameOf("path", "^"+regexp.QuoteMeta(in))
		s, err := findStep([]string{"file"}, w)
		if err != nil {
			return false, err
		}
		got, err := e.rn.run(ctx, recipe{s})
		if err != nil {
			return false, fmt.Errorf("gql: the files under %s: %w", in, err)
		}
		return len(got.Result) > 0, nil
	}
	if source, err := held(when{"fileClass": []string{"Source"}}); err != nil || source {
		return sc, err
	}
	files, err := held(when{})
	if files {
		sc.place = e.codeButTests()
	}
	return sc, err
}

// bodyScope is the scope of a list of what bodies hold: the repository's production code unless tests, or with an
// owner that function's own body, whatever the class of its file. The question named the function: a test's, a
// generated or a library copy's body left out would read as a body holding nothing.
func (e *Engine) bodyScope(ctx context.Context, a map[string]any, owner *query.Node) (scope, error) {
	if owner != nil {
		return scopeOf(true), nil
	}
	return e.placed(ctx, a)
}

// callsAny: an edge of the call family to a callable of the answer calledSet, where the callable is called: a function
// that only makes a value of it (a class body its methods) calls nothing.
func callsAny() map[string]any {
	return map[string]any{"family": "call", "adj": "out", "edge": map[string]any{"auxNone": []string{"Creation"}},
		"to": map[string]any{"kinds": []string{"callable"}, "in": map[string]any{"answer": calledSet}}}
}

// opaqueCallsAny: an owned opaque call naming any of names as its callee.
func opaqueCallsAny(names []string) map[string]any {
	return map[string]any{"family": "owns", "adj": "out", "to": map[string]any{"kinds": []string{"value"},
		"ops": []string{"OpaqueCall"}, "name": nameOf("callee", anyRegex(names))}}
}

// callEdgeKinds are the call rows' edge kinds (memgraph/queries/common.json call-edge-kinds).
var callEdgeKinds = []string{"KStatic", "KInterface", "KFuncValue", "KCallback", "KReflect", "KLinked"}

// passedToAny: a callable a creation row makes as a value (its address taken, passed as a value) where that value is
// an operand of a call (a predicate of scope.calls) — directly, or (converted) when it converts the value first: a
// function passed to a parameter of interface type (Go's any) is an operand of its conversion, which is the call's operand.
func passedToAny(to map[string]any, converted bool) map[string]any {
	callee := map[string]any{"kinds": []string{"value"}}
	for k, v := range to {
		callee[k] = v
	}
	call := map[string]any{"family": "operand", "adj": "out", "to": callee}
	use := call
	if converted {
		use = map[string]any{"family": "operand", "adj": "out",
			"to": map[string]any{"kinds": []string{"value"}, "ops": []string{"Convert"}, "has": []any{call}}}
	}
	return map[string]any{"family": "link", "adj": "in", "edge": map[string]any{"kinds": callEdgeKinds, "auxAll": []string{"Creation"}},
		"to": map[string]any{"kinds": []string{"value"}, "has": []any{use}}}
}

// readsAny: an owned value linked from a declaration named any of names.
func (s scope) readsAny(names []string) map[string]any {
	return map[string]any{"family": "owns", "adj": "out", "to": map[string]any{"kinds": []string{"value"},
		"has": []any{map[string]any{"family": "link", "adj": "in", "to": s.own(map[string]any{"kinds": []string{"decl"},
			"name": nameOf("decl", anyRegex(names))})}}}}
}

// conditionOf: a value whose operand edge goes to a branch block matching to.
func conditionOf(to map[string]any) map[string]any {
	return map[string]any{"family": "operand", "adj": "out", "to": to}
}

// guardKind is the block predicate of a GuardKind (Function.guards).
var guardKind = map[string]map[string]any{
	// a branch one of whose implied rows compares a length (len-of: Go's len(x), a library call whose rule says its
	// result is a length: a Rust v.len()), a clause of a short circuit included
	"Bounds": testingBlock(map[string]any{"kinds": []string{"block"}},
		map[string]any{"kinds": []string{"value"}, "has": []any{map[string]any{"family": "len-of", "adj": "out"}}}),
	"Nil":   {"kinds": []string{"block"}, "pred": []string{"IsNil"}},
	"Error": {"kinds": []string{"block"}, "predSubject": []string{"CallError"}},
}

// entryKinds are the schema's EntryKind values and the values of the held attribute entryKind they name (the call
// layer's entry flags, and the kinds the entry rows state): the one translation both ways.
var entryKinds = map[string]string{"Main": "Main", "Init": "Init", "Exported": "Outside", "Test": "TestEntry", "HTTPRoute": "HTTPRoute",
	"Registered": "Registered", "Benchmark": "Benchmark", "Fuzz": "Fuzz", "Example": "Example", "RPC": "RPC", "Message": "Message",
	"Query": "Query", "BlockHook": "BlockHook", "Genesis": "Genesis", "Consumer": "Consumer", "Scheduled": "Scheduled",
	"Command": "Command", "Module": "Module", "Upgrade": "Upgrade", "GovProposal": "GovProposal", "Proposer": "Proposer"}

// entryKindOf is the schema value of a stored entry flag.
func entryKindOf(stored string) (string, bool) {
	for k, v := range entryKinds {
		if v == stored {
			return k, true
		}
	}
	return "", false
}

// entryKindsOf are the schema values of stored entry flags; a flag the schema does not name is a defect of the
// stored fact (errors.go), never dropped.
func entryKindsOf(stored []string) ([]string, error) {
	out := make([]string, 0, len(stored))
	for _, s := range stored {
		k, ok := entryKindOf(s)
		if !ok {
			return nil, defect("entry flag %q has no EntryKind", s)
		}
		out = append(out, k)
	}
	return out, nil
}
