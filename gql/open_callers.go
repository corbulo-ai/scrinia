package gql

import (
	"context"
	"fmt"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"unicode"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// openCallers adds to o, the list of the calls of function n, the calls of its name whose callee the graph does not know: the
// value called on has no known type (service.execute, service a parameter in Ruby or Python, or of a class that is not in the
// graph in Java), so each may run n. Only code of n's language calls it by its name, and only with as many arguments as n
// requires. TypeScript stores such a call as the read of a member (calledByName). Those in a file that shares most words with n's
// name come first, as there may be hundreds of a frequent name: the order says nothing of what they run.
func (e *Engine) openCallers(ctx context.Context, o *obj, n *query.Node, tests bool) error {
	member := lastOf(n.Name)
	if member == "" || strings.Contains(member, "#") { // a function without a name of its own is called by none
		return nil
	}
	all, err := e.openCallsOf(ctx, member, tests, -1)
	if err != nil || len(all) == 0 {
		return err
	}
	needs, err := e.lastRequired(ctx, n)
	if err != nil {
		return err
	}
	given := map[string]bool{} // the calls that pass the last argument n requires
	if needs >= 0 {
		enough, err := e.openCallsOf(ctx, member, tests, needs)
		if err != nil {
			return err
		}
		for _, c := range enough {
			given[c.ID] = true
		}
	}
	languages, words := attrs(n, "language"), wordsOf(n.Name)
	var calls []*query.Node
	shared := map[string]int{}
	for _, c := range all {
		if !slices.Contains(languages, attr(c, "language")) || needs >= 0 && !given[c.ID] && attr(c, "spread") == "" {
			continue
		}
		calls = append(calls, c)
		for w := range wordsOf(c.File) {
			if words[w] {
				shared[c.ID]++
			}
		}
	}
	slices.SortStableFunc(calls, func(a, b *query.Node) int { return shared[b.ID] - shared[a.ID] })
	var gaps []*obj
	for i, c := range calls {
		read := fmt.Sprintf("calls %s, and what it runs is not known: it may be this one. Read what the value is", member)
		if i == 0 && len(calls) > gapPlaces { // a text names one place of so many
			var next []string
			for _, c := range calls[1:] {
				if p := place(c); p != place(calls[0]) && !slices.Contains(next, p) && len(next) < gapPlaces-1 {
					next = append(next, p)
				}
			}
			read += fmt.Sprintf(". Next by the names in their paths: %s. All: ops(op: [OpaqueCall], callee: [%q], language: %q)",
				strings.Join(next, ", "), member, attr(c, "language"))
		}
		gaps = append(gaps, buildGap("MissingType", place(c), read))
	}
	if len(gaps) > 0 {
		addGaps(o, gaps)
	}
	return nil
}

// openCallsOf are the calls of the name member without a known callee (argument: that pass an argument at this position, the
// receiver not counted; -1: all), found once for a document, for the code with tests and for that without.
func (e *Engine) openCallsOf(ctx context.Context, member string, tests bool, argument int) ([]*query.Node, error) {
	key := fmt.Sprintf("%t %d %s", tests, argument, member)
	if calls, ok := e.callsByName[key]; ok {
		return calls, nil
	}
	w := scopeOf(tests).find()
	names(w, nameOf("callee", "^"+regexp.QuoteMeta(member)+"$"))
	w["ops"] = []string{"OpaqueCall"}
	if argument >= 0 {
		has, _ := w["has"].([]any)
		w["has"] = append(has, map[string]any{"family": "operand", "adj": "in", "edge": map[string]any{"slot": []int{argument + firstArgument}},
			"to": map[string]any{"kinds": []string{"value"}}})
	}
	st, err := findStep([]string{"value"}, w)
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, fmt.Errorf("gql: the calls of %s without a known callee: %w", member, err)
	}
	if e.callsByName == nil {
		e.callsByName = map[string][]*query.Node{}
	}
	e.callsByName[key] = wrap(s).results()
	return e.callsByName[key], nil
}

// lastRequired is the position of the last argument a call of n must pass (-1: none, or not known). In Ruby and Java the
// language raises or refuses a call with fewer; Python's functions may be given a first argument by the object they are read
// from, so only a method, whose receiver is known, is judged there.
func (e *Engine) lastRequired(ctx context.Context, n *query.Node) (int, error) {
	if attr(n, "signatureRecorded") != "yes" {
		return -1, nil // which parameters have a default is not known
	}
	r, err := relationRecipe(n.Handle, []typeRule{{family: "parameter", adj: "out", to: []string{"decl", "value"}}}, false)
	if err != nil {
		return -1, err
	}
	params, err := e.found(ctx, r)
	if err != nil {
		return -1, fmt.Errorf("gql: the parameters of %s: %w", n.Name, err)
	}
	receiver, required := false, 0
	block := attr(n, "language") == "Ruby" // a Ruby function's parameter 0 is its block, which every call passes
	for _, p := range params {
		switch attr(p, "paramKind") {
		case "Receiver":
			receiver = true
		case "Positional":
			if at, err := strconv.Atoi(attr(p, "position")); err == nil && !(block && at == 0) && attr(p, "hasDefault") != "yes" {
				required++ // a keyword argument may stand for one, in any place: only how many there are counts
			}
		}
	}
	switch language := attr(n, "language"); {
	case required == 0, language != "Ruby" && language != "Java" && (language != "Python" || !receiver):
		return -1, nil // in the other languages a call may pass fewer, or it was not looked at
	case language == "Ruby":
		return required, nil
	}
	return required - 1, nil
}

// wordsOf are the words of a name or a path, in lower case: CreatePipeline and create_pipeline have the same.
func wordsOf(s string) map[string]bool {
	out := map[string]bool{}
	start, prev := 0, rune(0)
	add := func(w string) {
		if len(w) > 1 {
			out[strings.ToLower(w)] = true
		}
	}
	for i, r := range s {
		switch {
		case !unicode.IsLetter(r):
			add(s[start:i])
			start = i + len(string(r))
		case unicode.IsUpper(r) && unicode.IsLower(prev):
			add(s[start:i])
			start = i
		}
		prev = r
	}
	add(s[start:])
	return out
}
