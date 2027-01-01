package gql

import (
	"context"
	"fmt"
	"maps"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// memberGaps adds to o, the operations asked with arguments a by the fields they read and write, those that read or write a
// member with the name of one and do not say whose: the value it is a member of has no known type (JavaScript's x.limit), so
// it may be the field asked. Each is a gap with its place.
func (e *Engine) memberGaps(ctx context.Context, o *obj, a map[string]any, owner *query.Node, sc scope) error {
	fields := listArg(a, "field")
	if len(fields) == 0 {
		return nil
	}
	var members []string
	asked := map[string]string{} // a member's name → the field asked by it
	for _, f := range fields {
		text, _ := askedName(f)
		if m := text[strings.LastIndex(text, ".")+1:]; m != "" && !strings.Contains(m, "*") {
			members, asked[m] = append(members, m), text
		}
	}
	if len(members) == 0 {
		return nil
	}
	others := maps.Clone(a)
	delete(others, "field")
	delete(others, "callee")
	of := ofNoType()
	of["field"] = members
	r, err := e.opsCalling(others, owner, sc, of, nil)
	if err != nil {
		return err
	}
	s, err := e.rn.run(ctx, r)
	if err != nil {
		return fmt.Errorf("gql: the members of values of no known type: %w", err)
	}
	var gaps []*obj
	for _, n := range wrap(s).results() {
		next := "Read the line"
		if in := path.Dir(n.File) + "/"; in != "./" && !strings.HasPrefix(strArg(a, "in"), in) {
			next = fmt.Sprintf("Read the line, or ask for the code you mean alone: ops(field: %q, in: %q)", asked[attr(n, "field")], in)
		}
		gaps = append(gaps, buildGap("MissingType", place(n), fmt.Sprintf("a member %s of a value whose type is not known: it may be the one asked. %s", attr(n, "field"), next)))
	}
	if len(gaps) > 0 {
		addGaps(o, gaps)
	}
	return nil
}

// ofNoType holds of an operation on a member of a value of no known type. A member the code gives a type is that type's
// (Open, UncheckedType), declared as a field or not (a method).
func ofNoType() map[string]any {
	decl := func(adj string) map[string]any {
		return map[string]any{"family": "link", "adj": adj, "to": map[string]any{"kinds": []string{"decl"}}}
	}
	return map[string]any{"hasNot": []any{decl("in"), decl("out")}, "not": map[string]any{"opOpen": []string{"UncheckedType"}}}
}

// ofDeclaredType holds of an operation on a member that a type of the program declares, by a type the compiler alone checks
// (Open, UncheckedType): a property that holds a function, and any object with a function of that name may be the value.
func ofDeclaredType() map[string]any {
	decl := scope{}.own(map[string]any{"kinds": []string{"decl"}})
	return map[string]any{"opOpen": []string{"UncheckedType"}, "has": []any{map[string]any{"family": "link", "adj": "in", "to": decl}}}
}

// memberCalls are, by its name, the calls of a member (x.take(id)) of a value of no known type, or of a property that a type of
// the program declares, that the graph knows no callee of: where each reads the member. owner is the expression of the functions
// they stand in; those of every function ("") are found once for as long as the graph is held, for the code with tests and for that
// without: a program that asks for the callers of one function after the other, each in a document of its own, would else look
// through the whole graph each time.
func (e *Engine) memberCalls(ctx context.Context, tests bool, owner string) (map[string][]*query.Node, error) {
	if owner != "" {
		by, _, err := e.findMemberCalls(ctx, tests, owner)
		return by, err
	}
	by, err := e.rn.rd.Kept(fmt.Sprintf("memberCalls\x00%t", tests), func() (any, int64, error) { return e.findMemberCalls(ctx, tests, "") })
	if err != nil {
		return nil, err
	}
	return by.(map[string][]*query.Node), nil
}

// findMemberCalls are the memberCalls, and the bytes they hold.
func (e *Engine) findMemberCalls(ctx context.Context, tests bool, owner string) (map[string][]*query.Node, int64, error) {
	var both []recipe
	for _, of := range []map[string]any{ofNoType(), ofDeclaredType()} {
		w := scopeOf(tests).find()
		if owner != "" {
			names(w, nameOf("callable", owner))
		}
		maps.Copy(w, of)
		w["ops"] = []string{"FieldRead"}
		has, _ := w["has"].([]any)
		w["has"] = append(has, map[string]any{"family": "operand", "adj": "out", "edge": map[string]any{"slot": []int{0}},
			"to": map[string]any{"kinds": []string{"value"}, "ops": []string{"Call"}, "hasNot": []any{map[string]any{"family": "creation-call", "adj": "in"}}}})
		st, err := findStep([]string{"value"}, w)
		if err != nil {
			return nil, 0, err
		}
		both = append(both, recipe{st})
	}
	s, err := e.rn.run(ctx, combined(query.AskUnion, both[0], both[1]))
	if err != nil {
		return nil, 0, fmt.Errorf("gql: the calls of members of values of no known type: %w", err)
	}
	by, held := map[string][]*query.Node{}, int64(0)
	for _, n := range wrap(s).results() {
		member, own := attr(n, "field"), *n // a copy: n is part of the whole answer, which is not kept
		by[member] = append(by[member], &own)
		held += nodeBytes(n) + pointerBytes
	}
	return by, held + capacity.MapBytes(len(by), capacity.SlotOf[string, []*query.Node]()), nil
}

// calledByName adds to o, a list of the calls of the function called name, the calls of a member of that name whose object has
// no known type: each may run it. languages are those of the functions called so (nil: any): code of another one calls none of
// them by its name. in and owner (memberCalls) are what the list was asked for alone ("": everything).
func (e *Engine) calledByName(ctx context.Context, o *obj, name string, languages []string, tests bool, in, owner string) error {
	member := lastOf(name)
	if member == "" || strings.Contains(member, "*") {
		return nil
	}
	by, err := e.memberCalls(ctx, tests, owner)
	if err != nil {
		return err
	}
	reads := slices.Clone(by[member])
	if of, _, ok := memberOf(query.WithoutParams(name)); ok && owner == "" {
		shaped, err := e.shapedCalls(ctx, of, member, tests)
		if err != nil {
			return err
		}
		reads = append(reads, shaped...)
	}
	listed := map[string]bool{} // told already, and the calls that the list has
	if o.page != nil {
		for _, r := range o.page.rows {
			listed[place(r)] = true
		}
	}
	var gaps []*obj
	for _, n := range reads {
		if languages != nil && !slices.Contains(languages, attr(n, "language")) {
			continue
		}
		if !strings.HasPrefix(n.File, in) || listed[n.ID] || listed[place(n)] {
			continue
		}
		listed[n.ID] = true
		why, reason := "calls %s of a value whose type is not known: it may run this one. Read what the value is", "MissingType"
		if attr(n, "opOpen") == "UncheckedType" {
			why, reason = "calls %s, a property that a type declares, of an object that is not known: it may run this one. Read what the value is", "UncheckedType"
		}
		gaps = append(gaps, buildGap(reason, place(n), fmt.Sprintf(why, member)))
	}
	if len(gaps) > 0 {
		addGaps(o, gaps)
	}
	return nil
}

// languagesOf are the languages of the program's functions called name; nil where it has none of that name.
func (e *Engine) languagesOf(ctx context.Context, name string) ([]string, error) {
	s, err := findStep([]string{"callable"}, when{"repo": "yes", "name": nameOf("callable", nameRegex(name))})
	if err != nil {
		return nil, err
	}
	fns, err := e.found(ctx, recipe{s})
	if err != nil {
		return nil, fmt.Errorf("gql: the functions called %s: %w", name, err)
	}
	var out []string
	for _, f := range fns {
		if l := attr(f, "language"); l != "" && !slices.Contains(out, l) {
			out = append(out, l)
		}
	}
	return out, nil
}

// memberCallGaps adds to o, the operations asked with arguments a by what they call, the calls of a member with the name of one
// of the functions asked whose object has no known type (calledByName).
func (e *Engine) memberCallGaps(ctx context.Context, o *obj, a map[string]any, owner *query.Node) error {
	ops := listArg(a, "op")
	if len(ops) > 0 && !slices.Contains(ops, "Call") {
		return nil
	}
	in := "" // the functions they stand in
	if owner != nil {
		in = "^" + regexp.QuoteMeta(owner.Name) + "$"
	} else if name := strArg(a, "owner"); name != "" {
		in = nameRegex(name)
	}
	seen := map[string]bool{}
	for _, name := range listArg(a, "callee") {
		text, _ := askedName(strings.TrimPrefix(name, exactName))
		member := lastOf(text)
		if seen[member] {
			continue
		}
		seen[member] = true
		languages, err := e.languagesOf(ctx, text)
		if err != nil {
			return err
		}
		if err := e.calledByName(ctx, o, member, languages, boolArg(a, "tests"), strArg(a, "in"), in); err != nil {
			return err
		}
	}
	return nil
}
