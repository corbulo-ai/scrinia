package gql

import (
	"bytes"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// A filter that names the callee of a call (functions calls, notCalls and passedTo, ops callee) reads the name the
// call's stored row has. That is the function's own only where the call is bound to one function: a call that is
// dispatched has the name of its dispatch node, which is the method of the receiver's class (Kid.check for a check that
// Kid has from Base), and the node holds the functions it can run. So a name asked is resolved first to every name a
// call of the function can have (functionNames), and the dispatch nodes that can run them are an answer of their own
// (calledNodes, dispatchNodes), which the list's find asks a call's callee to be in: what it resolves to is what
// Function.callers of the function starts from.

// exactName marks a resolved name: a node's whole name, where one asked may be its last parts or a pattern. No name of
// a source starts with it.
const exactName = "="

// calleeArgs are the arguments of a list that name callees.
var calleeArgs = []string{"calls", "notCalls", "passedTo", "callee"}

// resolveCallees is a with the names of its callee arguments resolved, and a gap for each name that is not resolved
// to the functions it means (unresolved): the list is not complete without them. Where a gives none, it is a itself.
func (e *Engine) resolveCallees(ctx context.Context, a map[string]any) (map[string]any, []*obj, error) {
	out, copied := a, false
	var gaps []*obj
	for _, arg := range calleeArgs {
		xs := listArg(a, arg)
		if len(xs) == 0 {
			continue
		}
		names, gs, err := e.functionNames(ctx, xs)
		if err != nil {
			return nil, nil, fmt.Errorf("gql: %s: %w", arg, err)
		}
		if !copied {
			out, copied = maps.Clone(a), true
		}
		vals := make([]any, len(names))
		for i, n := range names {
			vals[i] = n
		}
		out[arg], gaps = vals, append(gaps, gs...)
	}
	return out, gaps, nil
}

// calledSet and dispatchSet are the names the finds of a filter by callee give the answers of calledNodes and dispatchNodes.
const (
	calledSet   = "called"
	dispatchSet = "dispatches"
)

// dispatchNodes are the dispatch nodes that can run a function names names, by the hop the stored callers question goes
// from a function to them (queries/common.json run-by-dispatch); with tests, by a choice only test code makes too. other
// leaves out the nodes that have one of names themselves. The functions named are its first step. Its break rule is
// that question's for absent facts: who else calls the functions is not asked, so an open caller set is no gap of it.
func dispatchNodes(names []string, tests, other bool) (recipe, error) {
	named := map[string]any{"name": nameOf("callable", anyRegex(names))}
	fns, err := findStep([]string{"callable"}, named)
	if err != nil {
		return nil, err
	}
	end := map[string]any{"kinds": []string{"callable"}, "repo": "no"}
	if other {
		end["not"] = named
	}
	hop, err := queryStep(map[string]any{"ask": "follow", "direction": "backward",
		"rules": []any{map[string]any{"use": "run-by-dispatch", "set": map[string]any{"stop": true}}},
		"ends":  []any{map[string]any{"name": "target", "when": end}},
		"breaks": []any{map[string]any{"kind": "absent", "fromAbsent": true, "when": map[string]any{"all": []string{"Absent"}},
			"farKey": "self", "far": "none_stored"}}}, nil, tests)
	if err != nil {
		return nil, err
	}
	hop.Do, hop.Args = doFrom, []int{0}
	return recipe{fns, hop}, nil
}

// calledNodes are the callables a call of a function names names is bound to: the functions, and the dispatch nodes
// that can run one; where the scope is what a list leaves out, those the repository's own code uses, decided once for each.
func (s scope) calledNodes(names []string, tests bool) (recipe, error) {
	r, err := dispatchNodes(names, tests, false)
	if err != nil {
		return nil, err
	}
	return s.ownOf(r.then(step{Do: string(query.AskUnion), Args: []int{0, 1}}))
}

// ownOf is r, callables; where the scope is what a list leaves out, those of them the repository's own code uses.
func (s scope) ownOf(r recipe) (recipe, error) {
	if len(s.leftOut) == 0 {
		return r, nil
	}
	own, err := findStep([]string{"callable"}, s.own(when{}))
	if err != nil {
		return nil, err
	}
	own.Do, own.Args = doOn, []int{len(r) - 1}
	return r.then(own), nil
}

// among is recipe r after set, whose answer the queries of r name name in their in predicates.
func among(set recipe, name string, r recipe) recipe {
	out := joined(set, r)
	for i := len(set); i < len(out); i++ {
		if !bytes.Contains(out[i].Text, []byte(`{"answer":"`+name+`"}`)) {
			continue
		}
		in := maps.Clone(out[i].In)
		if in == nil {
			in = map[string]int{}
		}
		in[name] = len(set) - 1
		out[i].In = in
	}
	return out
}

// boundTo holds of an operation linked to a callable of the answer name: a call it is the callee of, or a value made of it.
func boundTo(name string) map[string]any {
	return map[string]any{"family": "link", "adj": "out", "edge": map[string]any{"kinds": callEdgeKinds},
		"to": map[string]any{"kinds": []string{"callable"}, "in": map[string]any{"answer": name}}}
}

// calledThrough holds of a call that runs a callable of the answer name through a value made of it.
func calledThrough(name string) map[string]any {
	return map[string]any{"has": []any{map[string]any{"family": "creation-call", "adj": "in",
		"to": map[string]any{"kinds": []string{"value"}, "has": []any{boundTo(name)}}}}}
}

// ranByLibrary are the families of the rows from a library call to a function of the program that it runs before it returns: one that it is
// given (run-by), and a method of a value that it prints (printed). Such a function is a callee of the call (memgraph/queries/callees.json),
// so the calls of a callee are found by these too. The attribute callee leaves them out: the roles of their arguments are not the call's.
var ranByLibrary = []string{"run-by", "printed"}

// ranThrough holds of a call that runs a callable of the answer name by a row of family.
func ranThrough(name, family string) map[string]any {
	return map[string]any{"has": []any{map[string]any{"family": family, "adj": "out",
		"to": map[string]any{"kinds": []string{"callable"}, "in": map[string]any{"answer": name}}}}}
}

// callOps are the operations that call.
var callOps = []string{"Call", "OpaqueCall"}

// makesFunctionValue holds of an operation that makes a function a value (it is named, assigned, passed on): the
// function does not run there. Where the value is called, that call is an operation of its own.
func makesFunctionValue() map[string]any {
	return map[string]any{"family": "link", "adj": "out", "edge": map[string]any{"kinds": callEdgeKinds, "auxAll": []string{"Creation"}}}
}

// givenOutside are the calls into code outside with an argument that is a function, made a value there where that where says holds:
// what such code does with it is not known. Code of the repository is followed to where it runs the value.
func givenOutside(where map[string]any) map[string]any {
	made := map[string]any{"kinds": []string{"value"}, "has": []any{makesFunctionValue()}}
	maps.Copy(made, where)
	return map[string]any{"kinds": []string{"value"}, "ops": callOps,
		"has": []any{map[string]any{"family": "operand", "adj": "in", "to": made}},
		"hasNot": []any{map[string]any{"family": "link", "adj": "out", "edge": map[string]any{"kinds": callEdgeKinds, "auxNone": []string{"Creation"}},
			"to": map[string]any{"kinds": []string{"callable"}, "repo": "yes"}}}}
}

// functionNames are the names xs, each with the functions a type it names has from a base after it, marked exactName.
func (e *Engine) functionNames(ctx context.Context, xs []string) ([]string, []*obj, error) {
	var out []string
	var gaps []*obj
	for _, x := range xs {
		out = append(out, x)
		has, several, typed, err := e.inheritedAs(ctx, x)
		if err != nil {
			return nil, nil, err
		}
		for _, n := range has {
			out = append(out, exactName+n)
		}
		text, _ := askedName(x)
		if len(several) > 0 {
			gaps = append(gaps, calleeGap("OpenDispatch", fmt.Sprintf("%s: the type has it from several bases (%s), and which one runs is not "+
				"decided: ask by the name of the base", text, strings.Join(several, ", "))))
			continue
		}
		if len(has) > 0 {
			continue
		}
		why, err := e.unresolved(ctx, x, typed)
		if err != nil {
			return nil, nil, err
		}
		if why != "" {
			gaps = append(gaps, calleeGap("OutsideCode", text+why))
		}
	}
	return out, gaps, nil
}

// askedCall is the callee a claim names. A call that is dispatched, or made through a function value, may run one of the
// functions named and may run another: it is no proof that one runs, and none that none does.
type askedCall struct {
	name map[string]any   // the callee name of every call that runs one, or may
	fns  map[string]any   // the name of the functions themselves, and of the methods that a dispatch runs them by
	may  []map[string]any // what a call that may run another too has: a relation each
	// where set, the calls into code outside that are given one of the functions, and may run it
	given []map[string]any
	// the gaps of the names asked that no function and no call has, beside others that some have: alternatives, of which
	// the claim is about those there are
	unknown []*obj
}

// askedCall is the callee xs names, any of them. Where none is a function's or a call's it is refused: a claim about it
// would be about nothing. So is a name the graph holds from several bases, of which it cannot tell which one runs.
func (e *Engine) askedCall(ctx context.Context, xs []string) (askedCall, error) {
	fns, gaps, err := e.functionNames(ctx, xs)
	if err != nil {
		return askedCall{}, err
	}
	for _, g := range gaps {
		if len(gaps) == len(xs) || g.vals["kind"] != "absent" || g.vals["reason"] != "OutsideCode" {
			return askedCall{}, refuse("callee %s", g.vals["read"])
		}
	}
	nodes, err := e.dispatchesTo(ctx, fns, false)
	if err != nil {
		return askedCall{}, err
	}
	other := map[string]any{"kinds": []string{"callable"}, "not": map[string]any{"name": nameOf("callable", anyRegex(slices.Concat(fns, nodes)))}}
	made := map[string]any{"kinds": []string{"value"}, "has": []any{map[string]any{"family": "link", "adj": "out",
		"edge": map[string]any{"kinds": callEdgeKinds, "auxAll": []string{"Creation"}}, "to": other}}}
	// a call through an interface that code outside may implement, or one whose callee is not known, is undecided only where
	// it may run one of those asked: it runs a function of its own method's name
	name := nameOf("callee", anyRegex(slices.Concat(fns, nodes)))
	name["open"] = openFor(eachWithBases(fns), false)
	out := askedCall{unknown: gaps, name: name, fns: nameOf("callable", anyRegex(slices.Concat(fns, nodes))), may: []map[string]any{
		{"family": "creation-call", "adj": "in", "to": made}, {"family": "callee-value", "adj": "out", "to": made}}}
	// a dispatch named by the name asked, which no function has (an interface's method), is what is asked, whatever it runs
	whole, err := e.interfaceMethods(ctx, fns)
	if err != nil {
		return askedCall{}, err
	}
	nodes = slices.DeleteFunc(nodes, func(n string) bool { return slices.Contains(whole, n) })
	several, err := e.runOthers(ctx, nodes, fns)
	if err != nil {
		return askedCall{}, err
	}
	if len(several) > 0 {
		out.may = append(out.may, map[string]any{"family": "link", "adj": "out",
			"edge": map[string]any{"kinds": callEdgeKinds, "auxNone": []string{"Creation"}},
			"to":   map[string]any{"kinds": []string{"callable"}, "repo": "no", "name": nameOf("callable", anyRegex(several))}})
	}
	return out, nil
}

// runs is w, a predicate of the calls of c, for those that run one of the functions named whatever the dispatch chooses.
func (c askedCall) runs(w map[string]any) map[string]any {
	if len(c.may) == 0 {
		return w
	}
	out := maps.Clone(w)
	none, _ := w["hasNot"].([]any)
	none = slices.Clone(none)
	for _, m := range c.may {
		none = append(none, m)
	}
	out["hasNot"] = none
	return out
}

// mayRun are w, a predicate of the calls of c, for those that may run another function, one predicate per relation, and
// the calls that are given one of the functions.
func (c askedCall) mayRun(w map[string]any) []map[string]any {
	out := make([]map[string]any, len(c.may))
	for i, m := range c.may {
		out[i] = maps.Clone(w)
		out[i]["has"] = []any{m}
	}
	return append(out, c.given...)
}

// breaks are the breaks of a follow at the calls mayRun of w names: at, where given, is the predicate of the node the
// follow comes to for such a call, and lanes the only ones it is a break in.
func (c askedCall) breaks(w map[string]any, at func(map[string]any) map[string]any, lanes ...string) []any {
	var out []any
	for _, when := range c.mayRun(w) {
		if at != nil {
			when = at(when)
		}
		b := map[string]any{"kind": "open_dispatch", "reason": "OpenDispatch", "when": when, "farKey": "self", "far": "none_stored",
			"detail": "the call may run the function asked or another one: whether it runs it is not decided"}
		if len(lanes) > 0 {
			b["inLanes"] = lanes
		}
		out = append(out, b)
	}
	return out
}

// runOthers are those of the dispatch nodes named nodes that can run a function none of fns names, by a choice that is
// not only test code's.
func (e *Engine) runOthers(ctx context.Context, nodes, fns []string) ([]string, error) {
	if len(nodes) == 0 {
		return nil, nil
	}
	at, err := findStep([]string{"callable"}, when{"repo": "no", "name": nameOf("callable", anyRegex(nodes))})
	if err != nil {
		return nil, err
	}
	other := map[string]any{"kinds": []string{"callable"}, "not": map[string]any{"name": nameOf("callable", anyRegex(fns))}}
	hop, err := queryStep(map[string]any{"ask": "follow", "direction": "forward",
		"rules": []any{map[string]any{"via": "dispatches to", "family": "call", "adj": "out", "from": map[string]any{"kinds": []string{"callable"}, "repo": "no"},
			"edge": map[string]any{"kinds": []string{"KInterface"}}, "to": other, "stop": true}},
		"ends": []any{map[string]any{"name": "called", "when": map[string]any{"kinds": []string{"callable"}, "repo": "yes"}}}}, nil, false)
	if err != nil {
		return nil, err
	}
	hop.Do, hop.Args = doFrom, []int{0}
	s, err := e.rn.run(ctx, recipe{at, hop})
	if err != nil {
		return nil, fmt.Errorf("what the dispatches run: %w", err)
	}
	w := wrap(s)
	var out []string
	for _, ed := range s.Edges {
		if n, ok := w.byID[ed.From]; ok {
			if x := exactName + attr(n, "decl"); slices.Contains(nodes, x) && !slices.Contains(out, x) {
				out = append(out, x)
			}
		}
	}
	return out, nil
}

// interfaceMethods are, marked exactName, the dispatch nodes names name whose whole name no function of the repository has.
func (e *Engine) interfaceMethods(ctx context.Context, names []string) ([]string, error) {
	var by [2][]string
	for i, repo := range []string{"no", "yes"} {
		s, err := findStep([]string{"callable"}, when{"repo": repo, "name": nameOf("callable", anyRegex(names))})
		if err != nil {
			return nil, err
		}
		found, err := e.found(ctx, recipe{s})
		if err != nil {
			return nil, fmt.Errorf("the functions named: %w", err)
		}
		for _, n := range found {
			name := n.Name
			if repo == "no" {
				name = attr(n, "decl")
			}
			by[i] = append(by[i], exactName+name)
		}
	}
	return slices.DeleteFunc(by[0], func(n string) bool { return slices.Contains(by[1], n) }), nil
}

func calleeGap(reason, read string) *obj {
	g := newObj("Gap")
	g.vals["kind"], g.vals["reason"], g.vals["place"], g.vals["at"], g.vals["read"] = "absent", reason, nil, nil, read
	return g
}

// dispatchesTo are, marked exactName, the names of dispatchNodes.
func (e *Engine) dispatchesTo(ctx context.Context, names []string, tests bool) ([]string, error) {
	r, err := dispatchNodes(names, tests, false)
	if err != nil {
		return nil, err
	}
	nodes, err := e.found(ctx, r)
	if err != nil {
		return nil, fmt.Errorf("the dispatches that run them: %w", err)
	}
	var out []string
	for _, n := range nodes {
		if x := exactName + attr(n, "decl"); !slices.Contains(out, x) {
			out = append(out, x)
		}
	}
	return out, nil
}

// found are the results of r.
func (e *Engine) found(ctx context.Context, r recipe) ([]*query.Node, error) {
	s, err := e.rn.run(ctx, r)
	if err != nil {
		return nil, err
	}
	return wrap(s).results(), nil
}

// unresolved says why x, a name of no function, does not mean that nothing calls it; "" where it is a function's name,
// or nothing calls it. typed: its type is one of the repository's, which states every function it has. A name with a
// qualifier the repository does not declare is a library's (os.Open); where no function and no call has even its last
// part, nothing calls it. A name compared as a whole one, or as the start of one, that is a part of one is most likely
// asked by mistake.
func (e *Engine) unresolved(ctx context.Context, x string, typed bool) (string, error) {
	const none = ": the graph holds no function of this name and no call that names one: functions(named) finds the name it is stored under"
	known, err := e.namesCallee(ctx, x)
	if err != nil || known {
		return "", err
	}
	text, mark := askedName(x)
	if wider, ok := map[string]string{markExact: "", markStarts: markContains}[mark]; ok {
		if known, err = e.namesCallee(ctx, wider+text); err != nil {
			return "", err
		}
		if known {
			return map[string]string{markExact: ": no full name is this, and some end with it: ask it with match: EndsWith",
				markStarts: ": no full name starts with this, and some hold it: ask it with match: Contains"}[mark], nil
		}
	}
	_, last, qualified := memberOf(text)
	if typed || !qualified {
		return none, nil
	}
	if mark == markContains {
		last = mark + last
	}
	if known, err = e.namesCallee(ctx, last); err != nil || !known {
		return "", err
	}
	return none, nil
}

// namesCallee reports whether x names a callable the graph holds (a function, a dispatch node, a library's function a
// call names) or the callee of a call that is bound to none. Whether one does is all it reads, so the calls whose callee
// is not known are no part of its answer: a gap for each was most of the time a question of an unknown name took.
func (e *Engine) namesCallee(ctx context.Context, x string) (bool, error) {
	for _, by := range []struct{ kind, of string }{{"callable", "callable"}, {"value", "callee"}} {
		q := findQuery([]string{by.kind}, when{"name": nameOf(by.of, nameRegex(x))})
		q["matchesOnly"] = true
		s, err := queryStep(q, nil, false)
		if err != nil {
			return false, err
		}
		got, err := e.found(ctx, recipe{s})
		if err != nil || len(got) > 0 {
			return len(got) > 0, err
		}
	}
	return false, nil
}

// inheritedAs are the names of the functions that x, a type's name and a function's, names in a base of the type,
// where the type does not declare the function: those of the first type up its bases that declares it, the one all others
// that do are bases of. Where no base is that one, they are several, and none is told. typed: the repository declares a
// type of that name. A name that finds and lists (Contains, StartsWith) may mean several functions of several types: each
// is decided on its own.
func (e *Engine) inheritedAs(ctx context.Context, x string) (has, several []string, typed bool, err error) {
	text, mark := askedName(x)
	of, member, ok := memberOf(text)
	if !ok || strings.HasSuffix(of, "*") {
		return nil, nil, false, nil // no type, or any: the base is one of them
	}
	types, err := findStep([]string{"decl"}, when{"name": nameOf("type", nameStart(mark, of)+namePattern(of, mark)+"$")})
	if err != nil {
		return nil, nil, false, err
	}
	asked, err := e.found(ctx, recipe{types})
	if err != nil || len(asked) == 0 {
		return nil, nil, false, err
	}
	up, err := typesAbove(recipe{types})
	if err != nil {
		return nil, nil, true, err
	}
	s, err := e.rn.run(ctx, up)
	if err != nil {
		return nil, nil, true, err
	}
	above := wrap(s)
	if len(above.results()) == 0 {
		return nil, nil, true, nil
	}
	fns, err := findStep([]string{"callable"}, when{"repo": "yes", "name": nameOf("callable",
		"^("+oneOf(slices.Concat(asked, above.results()))+`)\.`+namePattern(member, mark)+nameEnd(mark, member))})
	if err != nil {
		return nil, nil, true, err
	}
	declared, err := e.found(ctx, recipe{fns})
	if err != nil {
		return nil, nil, true, err
	}
	has, several = e.firstDeclaring(asked, above, declared, mark == markContains || mark == markStarts)
	return has, several, true, nil
}

// firstDeclaring are those of the functions declared that the types asked have from the first type up their bases that
// declares them, and the names of the types where no one is the first, by the answer of typesAbove: which types a base
// is above of is what the answer states on it (query.Node.Starts). each: every type and every name of a function is
// decided on its own; else the types asked are one, and so are the functions.
func (e *Engine) firstDeclaring(asked []*query.Node, above *section, declared []*query.Node, each bool) (has, several []string) {
	at := make(map[string]int, len(above.Query.Starts)) // a node's position among the starts
	for i, id := range above.Query.Starts {
		at[id] = i
	}
	isAsked := make(map[int]bool, len(asked))
	for _, t := range asked {
		isAsked[at[t.ID]] = true
	}
	byMember := map[string]map[string][]string{} // by the function's name and the type that declares it
	for _, f := range declared {
		t, m, _ := memberOf(f.Name)
		if !each {
			m = ""
		}
		if byMember[m] == nil {
			byMember[m] = map[string][]string{}
		}
		byMember[m][t] = append(byMember[m][t], f.Name)
	}
	bases := map[string][]*query.Node{}
	for _, b := range above.results() {
		bases[b.Name] = append(bases[b.Name], b)
	}
	// over: b is a base of d and d none of b's
	over := func(b, d *query.Node) bool {
		return b != d && startsAt(b, at[d.ID]) && !startsAt(d, at[b.ID])
	}
	for _, in := range byMember {
		from := map[int][]*query.Node{} // by the type asked (all of them one where not each): the bases that declare the function
		for t := range in {
			for _, b := range bases[t] {
				for _, k := range b.Starts {
					if !isAsked[k] || in[above.byID[above.Query.Starts[k]].Name] != nil {
						continue // it declares the function itself
					}
					if !each {
						k = 0
					}
					if n := len(from[k]); n == 0 || from[k][n-1] != b {
						from[k] = append(from[k], b)
					}
				}
			}
		}
		for _, bs := range from {
			first := slices.DeleteFunc(slices.Clone(bs), func(b *query.Node) bool {
				return slices.ContainsFunc(bs, func(d *query.Node) bool { return over(b, d) })
			})
			if len(first) == 1 {
				has = append(has, in[first[0].Name]...)
				continue
			}
			for _, b := range first {
				several = append(several, e.short(b.Name))
			}
		}
	}
	slices.Sort(has)
	slices.Sort(several)
	return slices.Compact(has), slices.Compact(several)
}

// startsAt reports whether the start at position k reaches n.
func startsAt(n *query.Node, k int) bool {
	_, ok := slices.BinarySearch(n.Starts, k)
	return ok
}

// typesAbove is the types r's results have functions from, transitively, asked from those results and from each of
// these types too: so its answer states on each which types it is a base of, among them the others found.
func typesAbove(r recipe) (recipe, error) {
	end := map[string]any{"kinds": []string{"decl"}}
	s, err := queryStep(map[string]any{"ask": "follow", "direction": "forward", "lanes": []string{"value", "up"},
		"rules": []any{map[string]any{"via": "has functions from", "family": "link", "adj": "out", "to": end,
			"edge": map[string]any{"kinds": []string{"TInherits", "TEmbeds", "TImplements"}}, "inLanes": []string{"value", "up"}, "lane": "up"}},
		"ends": []any{map[string]any{"name": "target", "inLanes": []string{"up"}, "when": end}}}, nil, true)
	if err != nil {
		return nil, err
	}
	s.Do, s.Args = doFrom, []int{len(r) - 1}
	r = r.then(s)
	r = r.then(step{Do: string(query.AskUnion), Args: []int{s.Args[0], len(r) - 1}})
	s.Args = []int{len(r) - 1}
	return r.then(s), nil
}

// oneOf is a pattern of the whole names of ns.
func oneOf(ns []*query.Node) string {
	out := make([]string, len(ns))
	for i, n := range ns {
		out[i] = regexp.QuoteMeta(n.Name)
	}
	return strings.Join(out, "|")
}
