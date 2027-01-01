package gql

import (
	"context"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The fields of a function or a file over its held attributes (memgraph held_n7.go, held_n5.go, held_agg.go,
// fileroles.go): each is read off the row's own node, as the reader shows it, never computed here. A number the
// node does not show is not known there (its stored row is absent, or it does not apply): null.

// numAttr is the node's numeric attribute name: nil when it shows none; a value that is no number is a defect of the
// stored fact, and fails its field alone (errors.go).
func numAttr(n *query.Node, name string) (any, error) {
	v := attr(n, name)
	if v == "" {
		return nil, nil
	}
	x, err := strconv.Atoi(v)
	if err != nil {
		return nil, defect("%s's attribute %s is %q, not a number", n.ID, name, v)
	}
	return x, nil
}

// yesNoAttr is the node's two-valued attribute name as a boolean: nil when it shows none (not decided, or not
// applicable); any other value is a defect.
func yesNoAttr(n *query.Node, name string) (any, error) {
	switch v := attr(n, name); v {
	case "":
		return nil, nil
	case "yes":
		return true, nil
	case "no":
		return false, nil
	default:
		return nil, defect("%s's attribute %s is %q, not yes or no", n.ID, name, v)
	}
}

// functionAttrFields adds the held-attribute fields of a function row.
func (e *Engine) functionAttrFields(o *obj, n *query.Node) {
	for field, name := range map[string]string{"endLine": "endLine", "lines": "lines", "nesting": "nesting", "params": "params",
		"fanOut": "fanOut", "asserts": "asserts", "doubles": "doubles", "sleeps": "sleeps"} {
		o.lazy[field] = func(context.Context, call) (any, error) { return numAttr(n, name) }
	}
	// synthetic is decided for every callable (memgraph held_async.go)
	for field, name := range map[string]string{"tested": "tested", "reached": "entryReached", "testOnly": "testOnly", "synthetic": "synthetic"} {
		o.lazy[field] = func(context.Context, call) (any, error) { return yesNoAttr(n, name) }
	}
	// outside is a fact of repository functions: a library's function shows none (null)
	o.lazy["outside"] = func(context.Context, call) (any, error) { return yesNoAttr(n, "outside") }
	// async is held for every callable with a body (memgraph holdAsync); none: null
	o.lazy["async"] = func(context.Context, call) (any, error) { return yesNoAttr(n, "async") }
	// anonymous is held for every callable with a body (memgraph holdAsync); none: null
	o.lazy["anonymous"] = func(context.Context, call) (any, error) { return yesNoAttr(n, "anonymous") }
	visibilityFields(o, n)
	o.lazy["stateEffect"] = func(context.Context, call) (any, error) {
		vs, err := enumValues(n, "stateEffect", stateEffects, nil)
		if err != nil || len(vs) == 0 {
			return nil, err
		}
		return vs[0], nil
	}
	o.vals["language"] = nilIfEmpty(attr(n, "language"))
	o.vals["unit"] = nilIfEmpty(attr(n, "package"))
	moduleLanguageFields(o, n)
	o.vals["stableKey"] = nilIfEmpty(attr(n, "stableKey"))
	o.lazy["role"] = func(context.Context, call) (any, error) { return enumValues(n, "callableRole", callableRoles, nil) }
	o.lazy["covers"] = func(ctx context.Context, _ call) (any, error) { return e.covers(ctx, n.Handle) }
	o.lazy["testedBy"] = func(ctx context.Context, _ call) (any, error) { return e.testedBy(ctx, n.Handle) }
}

// moduleLanguageFields adds what the repository module of a function's or unit's unit declares (memgraph held_n7.go
// languageVersion, toolchain, languageRecorded): null, and languageRecorded false, where it is not recorded.
func moduleLanguageFields(o *obj, n *query.Node) {
	o.vals["languageVersion"] = nilIfEmpty(attr(n, "languageVersion"))
	o.vals["toolchain"] = nilIfEmpty(attr(n, "toolchain"))
	o.vals["languageRecorded"] = attr(n, "languageRecorded") == "yes"
}

// visibilityFields adds a declaration's declared visibility (memgraph visibility.go): the schema's Visibility of the
// value the node shows, and the module a Module visibility names. A declaration that shows none has none, or its
// visibility is not known (its language declares none, its generation does not record it): null.
func visibilityFields(o *obj, n *query.Node) {
	o.lazy["visibility"] = func(context.Context, call) (any, error) {
		vs, err := enumValues(n, "visibility", visibilities, nil)
		if err != nil || len(vs) == 0 {
			return nil, err
		}
		if len(vs) > 1 {
			return nil, defect("%s shows %d visibilities", n.ID, len(vs))
		}
		return vs[0], nil
	}
	o.vals["visibleIn"] = nilIfEmpty(attr(n, "visibleIn"))
}

// fileAttrFields adds the held-attribute fields of a file row.
func fileAttrFields(o *obj, n *query.Node) {
	// a file no unit publishes has no counted lines, one that was not read no digest: null (memgraph held_n7.go)
	for _, name := range []string{"lines", "nonBlank"} {
		o.lazy[name] = func(context.Context, call) (any, error) { return numAttr(n, name) }
	}
	o.lazy["size"] = func(context.Context, call) (any, error) { return numAttr(n, "size") }
	o.vals["scope"] = nilIfEmpty(attr(n, "fileScope"))
	o.vals["scopeEntry"] = nilIfEmpty(attr(n, "scopeEntry"))
	o.vals["skip"] = attr(n, "skip")
	o.vals["digest"] = nilIfEmpty(attr(n, "digest"))
	o.vals["unit"] = nilIfEmpty(attr(n, "package"))
	o.lazy["roles"] = func(context.Context, call) (any, error) { return enumValues(n, "fileRole", fileRoles, fileRoleOf) }
}

// The schema's enums over held vocabularies, by the value the reader shows. CallableRole names the roles of the
// model's CallableRole the reader holds (the test runner's: memgraph rolesOf); FileRole names memgraph's file roles
// ("test-support" is the schema's test_support: an enum value has no dash).
var (
	callableRoles = map[string]bool{"TestEntry": true, "Benchmark": true, "Fuzz": true, "Example": true}
	fileRoles     = map[string]bool{"router": true, "handler": true, "middleware": true, "data": true, "client": true,
		"config": true, "main": true, "test_support": true, "sample": true, "controller": true, "service": true,
		"repository": true, "model": true, "dto": true, "worker": true, "component": true, "migration": true, "module": true,
		"utility": true, "validator": true}
	visibilities = map[string]bool{"Public": true, "External": true, "Internal": true, "Private": true, "Package": true,
		"Module": true}
	stateEffects = map[string]bool{"Pure": true, "View": true, "Mutating": true, "Payable": true}
)

// fileRoleOf is the schema value of a shown file role; fileRoleStored is its inverse.
func fileRoleOf(shown string) string { return strings.ReplaceAll(shown, "-", "_") }

func fileRoleStored(v string) string { return strings.ReplaceAll(v, "_", "-") }

// enumValues are the node's values of attribute name as schema enum values; a value the schema does not name is a
// defect, never dropped.
func enumValues(n *query.Node, name string, valid map[string]bool, conv func(string) string) ([]string, error) {
	out := []string{}
	for _, v := range attrs(n, name) {
		if conv != nil {
			v = conv(v)
		}
		if !valid[v] {
			return nil, defect("%s's attribute %s holds %q, which the schema does not name", n.ID, name, v)
		}
		out = append(out, v)
	}
	return out, nil
}

// yesNo is a boolean argument as a two-valued attribute's value.
func yesNo(b bool) []string {
	if b {
		return []string{"yes"}
	}
	return []string{"no"}
}

// testRoles are the roles of the callables a test runner calls.
var testRoles = []string{"TestEntry", "Benchmark", "Fuzz", "Example"}

// covers is a test's covered production functions: the stored calls walk from it, reading test code, kept to the
// production functions. A complete walk is kept by an on step over its own answer, not intersected with the find of
// every production function (an intersection reads both inputs whole: per row, work growing with the generation).
//
// The walk answers with its results alone (resultsOnly): the rows, completeness and gaps read only those, and a list
// asking covers of each of its rows would otherwise build and hash every row's paths — on tokio-rs/bytes'
// tests/test_buf.rs, 876 tests whose walks each cross Buf's dispatch to ~1,400 nodes, 80 s and 5.6 GiB.
func (e *Engine) covers(ctx context.Context, h string) (any, error) {
	q := storedQuery("calls")
	q["resultsOnly"] = true
	walk, err := queryStep(q, []string{h}, true)
	if err != nil {
		return nil, err
	}
	prod, err := findStep([]string{"callable"}, production(false))
	if err != nil {
		return nil, err
	}
	w, err := e.rn.run(ctx, recipe{walk})
	if err != nil {
		return nil, err
	}
	if w.Complete {
		// a complete walk kept to production code: an on step over its answer, costing what it reached
		o, err := e.list(ctx, asked(walk, recipe{prod}), "Function", e.functionRow)
		if err != nil {
			return nil, err
		}
		return o, e.coversGap(ctx, o, walk)
	}
	// a walk crossing a gap is intersected with every production function: where it already reaches all of them, no
	// function the gap hides can be added, and the intersection says the list is complete (query.combine)
	o, err := e.list(ctx, combined(query.AskIntersect, recipe{walk}, recipe{prod}), "Function", e.functionRow)
	if err != nil {
		return nil, err
	}
	return o, e.coversGap(ctx, o, walk)
}

// testedBy are the tests whose calls reach the function of handle h: the stored transitive-callers follow from the
// function, reading test code, kept to the test runner's callables by an on step over its own answer (a follow from
// the one function, costing what reaches it).
//
// Where that follow is complete, every caller is known and so is the answer. Where it stops at an open caller set
// (an exported function of a library, a function value passed to code the index does not see, a contract entry),
// code the index does not see may call the function, and whether a test reaches it there is decided by the tests'
// own calls (doTestsKnown): where every test's calls are known on the generation, none does, and the answer is
// complete; otherwise its gaps are the follow's own breaks, where the question about this function stops. The open
// dispatches the repository's tests reach elsewhere are no gaps of it: listed for every function they made each
// answer as large as the repository's tests' reach (on Sentry's head 113,145 of them per function).
//
// The function itself where no test reaches it (held tested: no), by its handle, is taken from the tests. It removes
// nothing (the function is no test reaching itself), but where tested is not decided (a caller set that is not
// closed: a test may reach the function through a caller the index does not see, such as a test of another language
// sending a transaction to a contract) its gap makes the list incomplete, as tested is: never "no test, complete"
// there.
func (e *Engine) testedBy(ctx context.Context, h string) (any, error) {
	w := production(true)
	w["callableRole"] = testRoles
	tests, err := findStep([]string{"callable"}, w)
	if err != nil {
		return nil, err
	}
	callers, err := storedStep("transitive-callers", []string{h}, true)
	if err != nil {
		return nil, err
	}
	c, err := e.rn.run(ctx, recipe{callers})
	if err != nil {
		return nil, err
	}
	reached := asked(callers, recipe{tests})
	if c.Complete {
		return e.list(ctx, reached, "Function", e.functionRow)
	}
	reached = reached.then(step{Do: doTestsKnown, Args: []int{len(reached) - 1}})
	self, err := selfStep([]string{h}, "callable")
	if err != nil {
		return nil, err
	}
	untested, err := findStep([]string{"callable"}, when{"tested": yesNo(false)})
	if err != nil {
		return nil, err
	}
	return e.list(ctx, combined(query.AskMinus, reached, asked(self, recipe{untested})), "Function", e.functionRow)
}
