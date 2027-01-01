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

// A question by a callee's name is undecided at the calls whose callee is not known. openTo says, in the name predicate
// itself, which functions are asked and what decides in each language, so that only the calls that may run one of those
// stay (memgraph/open_callee.go has the rules and the stored facts they read).

// openLanguages are what decides in each language. A language that lists nothing keeps every such call: in Python,
// Ruby and JavaScript a member holds any function under any name, and is given any arguments.
var openLanguages = map[string]map[string]any{
	// a dispatch runs a method; two function types of the same parameters and results are one type
	"Go": {"method": true, "receiver": true, "signature": true, "callers": true},
	// a method reference or a lambda is a method of its own, "f#0", that runs under its interface's method name
	"Java":                  {"method": true, "anyMethod": javaMadeMethod, "callers": true},
	"Rust":                  {"method": true, "count": true, "callers": true, "foreign": true},
	"C/C++":                 {"method": true, "callers": true, "foreign": true}, // a pointer to a function may be cast to any type
	"Solidity":              {"method": true, "anyMethod": solidityAnyMethod, "count": true, "bases": true},
	"Python":                {},
	"Ruby":                  {},
	"TypeScript/JavaScript": {},
}

const (
	javaMadeMethod    = `#`
	solidityAnyMethod = `^(fallback|receive)$` // run under any name the contract has no function of
)

var runsUnderAnyName = regexp.MustCompile(javaMadeMethod + "|" + solidityAnyMethod)

// openTo is the callee's name predicate of names that is undecided only at the calls that may run one of them.
func openTo(names []string, tests bool) map[string]any {
	out := nameOf("callee", anyRegex(names))
	out["open"] = openFor(eachWithBases(names), tests)
	return out
}

// eachWithBases are the names functionNames gives, each name asked with the functions it means by a base.
func eachWithBases(names []string) [][]string {
	var out [][]string
	for i := 0; i < len(names); {
		start := i
		for i++; i < len(names) && strings.HasPrefix(names[i], exactName); i++ {
		}
		out = append(out, names[start:i])
	}
	return out
}

// openFor is the "open" of a callee's name predicate that asks each of asked, the names of one function by any of its
// types: the first is the one whose own name a dispatch is decided by.
func openFor(asked [][]string, tests bool) map[string]any {
	each := make([]any, len(asked))
	for i, one := range asked {
		each[i] = map[string]any{"name": anyRegex(one), "own": ownRegex(one[0]), "last": lastRegex(one[0])}
	}
	return map[string]any{"asked": each, "tests": tests, "languages": openLanguages}
}

// lastRegex is the expression of the names that hold the last part of name: what did not resolve is named by it alone.
func lastRegex(name string) string {
	text, _ := askedName(strings.TrimPrefix(name, exactName))
	if strings.Count(text, "(") != strings.Count(text, ")") { // a part of a name that ends in its parameter types
		return "()"
	}
	return "(" + pattern(lastOf(text)) + ")"
}

// lastOf is what the full name text says of a function's own name.
func lastOf(text string) string {
	text = query.WithoutParams(text)
	return text[strings.LastIndexAny(text, "./:")+1:]
}

// ownRegex is the expression of the own name of a function that name means, "" where the name does not say it.
func ownRegex(name string) string {
	text, mark := askedName(strings.TrimPrefix(name, exactName))
	if mark == markContains || mark == markStarts {
		return ""
	}
	text = lastOf(text)
	start := "^"
	if at := strings.LastIndexByte(text, '*'); at >= 0 && mark != markExact { // it may stand for a separator too
		start, text = "", text[at+1:]
	}
	switch {
	case text == "", runsUnderAnyName.MatchString(text):
		return ""
	case strings.HasPrefix(text, "~"):
		return "^~$" // destructors have one name
	}
	return start + regexp.QuoteMeta(text) + "$"
}

// addOpenCalls adds to o, the list of functions asked with arguments a over the code of sc, a gap that counts the calls
// whose callee is not known and that may run what a names: ops(callee:) tells the same calls one by one. For calls and
// notCalls they are those of the functions the other arguments mean, for passedTo those that are given a function.
func (e *Engine) addOpenCalls(ctx context.Context, o *obj, a map[string]any, sc scope) error {
	calls, passedTo := slices.Concat(listArg(a, "calls"), listArg(a, "notCalls")), listArg(a, "passedTo")
	n := 0
	if len(calls) > 0 {
		others := maps.Clone(a)
		for _, arg := range []string{"calls", "notCalls", "passedTo"} {
			delete(others, arg)
		}
		set, err := e.functionsFind(ctx, others, sc)
		if err != nil {
			return err
		}
		of := map[string]any{"family": "owns", "adj": "in",
			"to": map[string]any{"kinds": []string{"callable"}, "in": map[string]any{"answer": askedFunctions}}}
		if n, err = e.openCalls(ctx, calls, boolArg(a, "tests"), sc, set, of); err != nil {
			return err
		}
	}
	if len(passedTo) > 0 {
		made := map[string]any{"kinds": []string{"value"}, "has": []any{makesFunctionValue()}}
		m, err := e.openCalls(ctx, passedTo, boolArg(a, "tests"), sc, nil, map[string]any{"family": "operand", "adj": "in", "to": made})
		if err != nil {
			return err
		}
		n += m
	}
	if n > 0 {
		g := calleeGap("OpenDispatch", fmt.Sprintf("%d call%s whose callee is not known may call it: ops(callee:) tells each, with its place", n, plural(n)))
		g.vals["kind"] = "open_dispatch"
		addGaps(o, []*obj{g})
	}
	return nil
}

// openCalls is the number of operations in the code of sc that may call one of names, which is not known: they have
// the edge of, whose answer askedFunctions, where it names it, is set's. One bound to a dispatch that can run one of
// names is known to.
func (e *Engine) openCalls(ctx context.Context, names []string, tests bool, sc scope, set recipe, of map[string]any) (int, error) {
	w := sc.find()
	w["merge"], w["name"], w["has"] = "no", openTo(names, tests), []any{of}
	w["hasNot"] = []any{boundTo(dispatchSet)}
	q := findQuery([]string{"value"}, w)
	q["matchesOnly"] = true // the calls not known are counted, not told one by one
	s, err := queryStep(q, nil, false)
	if err != nil {
		return 0, err
	}
	runs, err := dispatchNodes(names, tests, false)
	if err != nil {
		return 0, err
	}
	r := among(runs, dispatchSet, recipe{s})
	if set != nil {
		r = joined(set, r)
		last := &r[len(r)-1]
		last.In = maps.Clone(last.In)
		last.In[askedFunctions] = len(set) - 1
	}
	got, err := e.rn.run(ctx, r)
	if err != nil {
		return 0, fmt.Errorf("gql: the calls whose callee is not known: %w", err)
	}
	return got.UndecidedLeftOut, nil
}

// askedFunctions names the functions whose calls addOpenCalls counts.
const askedFunctions = "asked"
