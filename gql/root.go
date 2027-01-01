package gql

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// root is the Query type.
func (e *Engine) root() *obj {
	o := newObj("Query")
	o.lazy["functions"] = func(ctx context.Context, c call) (any, error) { return e.functions(ctx, c.args, c.asks) }
	o.lazy["ops"] = func(ctx context.Context, c call) (any, error) { return e.ops(ctx, c.args, nil) }
	o.lazy["at"] = func(ctx context.Context, c call) (any, error) {
		return e.at(ctx, strArg(c.args, "place"), listArg(c.args, "op"))
	}
	o.lazy["function"] = func(ctx context.Context, c call) (any, error) { return e.function(ctx, strArg(c.args, "name")) }
	o.lazy["routes"] = func(ctx context.Context, c call) (any, error) { return e.routes(ctx, c.args) }
	o.lazy["fields"] = func(ctx context.Context, c call) (any, error) { return e.fields(ctx, c.args) }
	o.lazy["types"] = func(ctx context.Context, c call) (any, error) { return e.types(ctx, c.args) }
	o.lazy["ownParts"] = func(ctx context.Context, c call) (any, error) { return e.ownParts(ctx, c.args) }
	o.lazy["uses"] = func(ctx context.Context, c call) (any, error) { return e.uses(ctx, c.args) }
	o.lazy["conditions"] = func(ctx context.Context, c call) (any, error) { return e.conditions(ctx, c.args) }
	o.lazy["sourceLines"] = func(ctx context.Context, c call) (any, error) { return e.sourceLines(ctx, c.args) }
	o.lazy["files"] = func(ctx context.Context, c call) (any, error) { return e.files(ctx, c.args) }
	o.lazy["regions"] = func(ctx context.Context, c call) (any, error) { return e.regions(ctx, c.args, nil) }
	o.lazy["loops"] = func(ctx context.Context, c call) (any, error) { return e.loops(ctx, c.args, nil) }
	o.lazy["cycles"] = func(ctx context.Context, c call) (any, error) { return e.cycles(ctx, c.args) }
	o.lazy["units"] = func(ctx context.Context, c call) (any, error) { return e.units(ctx, c.args) }
	o.lazy["overview"] = func(ctx context.Context, _ call) (any, error) { return e.overview(ctx) }
	o.lazy["advisories"] = func(ctx context.Context, c call) (any, error) { return e.advisories(ctx, c.args) }
	o.lazy["failures"] = func(ctx context.Context, _ call) (any, error) { return e.failures(ctx) }
	o.lazy["builds"] = func(ctx context.Context, c call) (any, error) { return e.builds(ctx, c.args) }
	o.lazy["dependencies"] = func(ctx context.Context, c call) (any, error) { return e.dependencies(ctx, c.args) }
	o.lazy["fileSettings"] = func(ctx context.Context, c call) (any, error) { return e.fileSettings(ctx, c) }
	o.lazy["packageScripts"] = func(ctx context.Context, c call) (any, error) { return e.packageScripts(ctx, c.args) }
	o.lazy["managerSettings"] = func(ctx context.Context, c call) (any, error) { return e.managerSettings(ctx, c.args) }
	o.lazy["entries"] = func(ctx context.Context, c call) (any, error) { return e.entries(ctx, c.args, nil) }
	o.lazy["programs"] = func(ctx context.Context, c call) (any, error) { return e.withRowsUnread(ctx, c, e.programs) }
	o.lazy["commands"] = func(ctx context.Context, c call) (any, error) { return e.withRowsUnread(ctx, c, e.commands) }
	o.lazy["programAddresses"] = func(ctx context.Context, c call) (any, error) { return e.programAddresses(ctx, c.args) }
	o.lazy["settingChanges"] = func(ctx context.Context, c call) (any, error) { return e.settingChanges(ctx, c.args) }
	o.lazy["runsWith"] = func(ctx context.Context, c call) (any, error) { return e.runsWith(ctx, c.args) }
	o.lazy["containerCalls"] = func(ctx context.Context, c call) (any, error) { return e.containerCalls(ctx, c.args) }
	o.lazy["chainCalls"] = func(ctx context.Context, c call) (any, error) { return e.chainCalls(ctx, c.args) }
	o.lazy["deployments"] = func(ctx context.Context, c call) (any, error) { return e.deployments(ctx, c.args) }
	o.lazy["deploymentDifferences"] = func(ctx context.Context, c call) (any, error) { return e.deploymentDifferences(ctx, c.args) }
	o.lazy["similarities"] = func(ctx context.Context, c call) (any, error) { return e.similarities(ctx, c.args) }
	o.lazy["syncObjects"] = func(ctx context.Context, c call) (any, error) { return e.syncObjects(ctx, c.args) }
	o.lazy["collections"] = func(ctx context.Context, c call) (any, error) { return e.collections(ctx, c.args) }
	o.lazy["storeFields"] = func(ctx context.Context, c call) (any, error) { return e.storeFields(ctx, c.args) }
	o.lazy["sisterTables"] = func(ctx context.Context, _ call) (any, error) { return e.sisterTables(ctx) }
	o.lazy["changeablePointers"] = func(ctx context.Context, c call) (any, error) { return e.changeablePointers(ctx, c.args) }
	o.lazy["lookedUpTwice"] = func(ctx context.Context, c call) (any, error) { return e.lookedUpTwice(ctx, c.args) }
	o.lazy["lineTexts"] = func(ctx context.Context, c call) (any, error) { return e.lineTexts(ctx, c.args) }
	o.lazy["written"] = func(ctx context.Context, c call) (any, error) { return e.written(ctx, c.args) }
	o.lazy["storeCallsUnread"] = func(ctx context.Context, _ call) (any, error) { return e.storeCallsUnread(ctx) }
	o.lazy["__schema"] = func(context.Context, call) (any, error) { return e.schemaObj(), nil }
	o.lazy["__type"] = func(_ context.Context, c call) (any, error) {
		return e.namedType(e.schema.Types[strArg(c.args, "name")]), nil
	}
	return o
}

// within is r intersected with the answer id names: its recipe replayed, then intersect. An answer
// of the other row type is converted first by one hop of owns: functions within operations are the functions owning
// them; operations within functions are the operations they own, of which w (nil: every one) holds as of r's: the functions of an
// answer may own most of the program.
func (e *Engine) within(id, kind string, r recipe, w when) (recipe, error) {
	if id == "" {
		return r, nil
	}
	a, err := e.sess.get(id)
	if err != nil {
		return nil, refuse("%v", err)
	}
	base := a.Recipe
	switch {
	case a.Kind == kind || a.Kind == "Cohort":
	case a.Kind == linesKind && (kind == "Op" || kind == "Function"):
		base = recipe{linesStep(a.Recipe[0].Lines, kind == "Function")}
	case a.Kind == "Op" && kind == "Function", a.Kind == "Function" && kind == "Op":
		q := ownersQuery
		if kind == "Op" {
			q = maps.Clone(ownedQuery)
			q["ends"] = []any{ownedEnd([]string{"value"}, w)}
		}
		st, err := queryStep(q, nil, false)
		if err != nil {
			return nil, err
		}
		st.Do, st.Args = doFrom, []int{len(base) - 1}
		base = base.then(st)
	default:
		return nil, refuse("within: %s is a list of %s rows; %s rows can be asked within a list of %s or of the other kind (Op, Function)",
			id, a.Kind, kind, kind)
	}
	return combined(query.AskIntersect, base, r), nil
}

// ownersQuery and ownedQuery are one hop of owns: an operation's function, a function's operations. They are read for their results
// alone: which row leads to which is not.
var (
	ownersQuery = map[string]any{"ask": "follow", "direction": "backward", "resultsOnly": true, "startsAsOne": true,
		"rules": []any{map[string]any{"via": "in function", "family": "owns", "adj": "in", "from": map[string]any{"kinds": []string{"value"}},
			"to": map[string]any{"kinds": []string{"callable"}}, "stop": true}},
		"ends": []any{map[string]any{"name": "function", "when": map[string]any{"kinds": []string{"callable"}}}}}
	ownedQuery = map[string]any{"ask": "follow", "direction": "forward", "resultsOnly": true, "startsAsOne": true,
		"rules": []any{map[string]any{"via": "owns", "family": "owns", "adj": "out", "from": map[string]any{"kinds": []string{"callable"}},
			"to": map[string]any{"kinds": []string{"value"}}, "stop": true}}}
)

// ownedEnd is the end of a hop of owns at the nodes of kinds that hold w.
func ownedEnd(kinds []string, w when) map[string]any {
	end := map[string]any{"kinds": kinds}
	for k, v := range w {
		end[k] = v
	}
	return map[string]any{"name": "target", "when": end}
}

// ownedStep is one stored hop of owns forward from the row's node h to the nodes of kinds it owns (value: its
// operations; block: its blocks) that hold w, the field's own predicates: the hop ends only at what the field lists,
// never at every node the function owns (a join of two definitions, a block holding no operation: no place in the
// source to show).
func ownedStep(h string, kinds []string, w when) (step, error) {
	return queryStep(map[string]any{"ask": "follow", "direction": "forward",
		"rules": []any{map[string]any{"via": "owns", "family": "owns", "adj": "out", "from": map[string]any{"kinds": []string{"callable"}},
			"to": map[string]any{"kinds": kinds}, "stop": true}},
		"ends": []any{ownedEnd(kinds, w)}}, []string{h}, true)
}

// fileDeclaredStep is one stored hop of in-file backward from file node h to the callables declared in it.
func fileDeclaredStep(h string) (step, error) {
	return queryStep(map[string]any{"ask": "follow", "direction": "forward",
		"rules": []any{map[string]any{"via": "declared in", "family": "in-file", "adj": "in", "from": map[string]any{"kinds": []string{"file"}},
			"to": map[string]any{"kinds": []string{"callable"}}, "stop": true}},
		"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"callable"}}}}}, []string{h}, true)
}

// asked is find recipe r asked of the answer of step first instead of the whole generation: first, then r with each
// of its finds run on first's answer (an on step costs what that answer holds), its other steps' positions shifted past
// first. A row's own nodes (its operations, its blocks, its file's functions) are found this way, never by a find over
// every node by the row's name.
func asked(first step, r recipe) recipe { return askedOf(recipe{first}, r) }

// askedOf is asked of the answer of recipe first.
func askedOf(first, r recipe) recipe {
	out := joined(first, r)
	for i := len(first); i < len(out); i++ {
		if s := &out[i]; s.Do == doQuery && len(s.Starts) == 0 && len(s.Args) == 0 {
			s.Do, s.Args = doOn, []int{len(first) - 1}
		}
	}
	return out
}

func (e *Engine) functions(ctx context.Context, a map[string]any, asks []string) (any, error) {
	a, unresolved, err := e.resolveCallees(ctx, a)
	if err != nil {
		return nil, err
	}
	find := func(sc scope) (recipe, error) { return e.functionsFind(ctx, a, sc) }
	sc, err := e.placed(ctx, a)
	if err != nil {
		return nil, err
	}
	r, err := find(sc)
	if err != nil {
		return nil, err
	}
	o, err := e.list(ctx, r, "Function", e.functionRow)
	if err != nil {
		return nil, err
	}
	if err := e.leftOutGaps(ctx, o, a, sc, []string{"named", "calls", "passedTo", "reads", "implements"}, find); err != nil {
		return nil, err
	}
	if len(unresolved) > 0 { // a name that names nothing: what may be it is not told
		addGaps(o, unresolved)
	} else if err := e.addOpenCalls(ctx, o, a, sc); err != nil {
		return nil, err
	}
	name := strArg(a, "named")
	if name == "" && strArg(a, "entry") != "Exported" {
		return o, nil
	}
	inherited, err := e.inheritedFor(ctx, a)
	if err != nil {
		return nil, err
	}
	inherited.asked = slices.Contains(asks, "inherited") || slices.Contains(asks, "inheritedTotal")
	gaps, err := e.unseenGaps(ctx, a, sc, name, inherited)
	if err != nil {
		return nil, err
	}
	absent, err := e.summariesAbsentGap(ctx, gaps)
	if err != nil {
		return nil, err
	}
	if gaps = append(gaps, absent...); len(gaps) > 0 {
		addGaps(o, gaps)
	}
	o.vals["inherited"], o.vals["inheritedTotal"] = append([]*obj{}, inherited.rows...), len(inherited.rows)
	return o, nil
}

// functionsFind is the recipe of functions over the code of sc.
func (e *Engine) functionsFind(ctx context.Context, a map[string]any, sc scope) (recipe, error) {
	w := sc.find()
	if strArg(a, "named") != "" || strArg(a, "implements") != "" {
		sc.own(w)
	}
	var preds []map[string]any
	if s := strArg(a, "named"); s != "" {
		preds = append(preds, nameOf("callable", nameRegex(s)))
	}
	if s := strArg(a, "in"); s != "" {
		preds = append(preds, nameOf("path", "^"+regexp.QuoteMeta(s)))
	}
	names(w, preds...)
	var has []any
	if xs := listArg(a, "reads"); len(xs) > 0 {
		has = append(has, sc.readsAny(xs))
	}
	if len(has) > 0 {
		w["has"] = has
	}
	if s := strArg(a, "entry"); s != "" {
		w["entryKind"] = []string{entryKinds[s]}
		if s == "Exported" && !sc.all && len(sc.place) == 0 {
			w["ownReplaced"] = []string{"no"} // the function that replaces it is the one called from outside
		}
	}
	if s := strArg(a, "language"); s != "" {
		w["language"] = []string{s}
	}
	if s := strArg(a, "kind"); s != "" {
		w["callableKind"] = []string{s}
	}
	if s := strArg(a, "unit"); s != "" {
		w["package"] = []string{s}
	}
	if xs := listArg(a, "role"); len(xs) > 0 {
		w["callableRole"] = xs
	}
	if xs := listArg(a, "visibility"); len(xs) > 0 {
		w["visibility"] = xs
	}
	if xs := listArg(a, "stateEffect"); len(xs) > 0 {
		w["stateEffect"] = xs
	}
	for arg, held := range map[string]string{"tested": "tested", "reached": "entryReached", "testOnly": "testOnly", "synthetic": "synthetic"} {
		if b, ok := a[arg].(bool); ok {
			w[held] = yesNo(b)
		}
	}
	s, err := findStep([]string{"callable"}, w)
	if err != nil {
		return nil, err
	}
	r := recipe{s}
	if xs := listArg(a, "passedTo"); len(xs) > 0 {
		var passed recipe
		for _, call := range sc.calls(openTo(xs, boolArg(a, "tests"))) {
			for _, converted := range []bool{false, true} {
				pw := sc.find()
				pw["has"] = []any{passedToAny(call, converted)}
				ps, err := findStep([]string{"callable"}, pw)
				if err != nil {
					return nil, err
				}
				if passed == nil {
					passed = recipe{ps}
				} else {
					passed = combined(query.AskUnion, passed, recipe{ps})
				}
			}
		}
		set, name, err := sc.callSet(xs, boolArg(a, "tests"))
		if err != nil {
			return nil, err
		}
		r = combined(query.AskIntersect, r, among(set, name, passed))
	}
	if xs := listArg(a, "calls"); len(xs) > 0 {
		c, err := callers(xs, sc, boolArg(a, "tests"))
		if err != nil {
			return nil, err
		}
		r = combined(query.AskIntersect, r, c)
	}
	if m := strArg(a, "implements"); m != "" {
		if r, err = e.implementers(ctx, r, m); err != nil {
			return nil, err
		}
	}
	if xs := listArg(a, "notCalls"); len(xs) > 0 {
		c, err := callers(xs, sc, boolArg(a, "tests"))
		if err != nil {
			return nil, err
		}
		r = combined(query.AskMinus, r, c)
	}
	if xs := listArg(a, "notReads"); len(xs) > 0 {
		nw := sc.find()
		nw["has"] = []any{sc.readsAny(xs)}
		ns, err := findStep([]string{"callable"}, nw)
		if err != nil {
			return nil, err
		}
		r = combined(query.AskMinus, r, recipe{ns})
	}
	if keys := listArg(a, "leadsTo"); len(keys) > 0 {
		to, err := e.leadingTo(ctx, keys, boolArg(a, "tests"))
		if err != nil {
			return nil, err
		}
		r = combined(query.AskIntersect, to, r)
	}
	return e.within(strArg(a, "within"), "Function", r, nil)
}

// leadingTo is the recipe of the functions with these stable keys and those whose calls reach one: the stored transitive-callers follow
// from all of them at once, so what leads to several is gone through once.
func (e *Engine) leadingTo(ctx context.Context, keys []string, tests bool) (recipe, error) {
	st, err := findStep([]string{"callable"}, when{"stableKey": keys})
	if err != nil {
		return nil, err
	}
	of := recipe{st}
	fns, err := e.found(ctx, of)
	if err != nil {
		return nil, fmt.Errorf("gql: the functions with %d stable keys: %w", len(keys), err)
	}
	has := map[string]bool{}
	for _, f := range fns {
		has[attr(f, "stableKey")] = true
	}
	for _, k := range keys {
		if !has[k] {
			return nil, refuse("leadsTo: no function has the stableKey %q", k)
		}
	}
	q := storedQuery("transitive-callers")
	q["resultsOnly"], q["startsAsOne"] = true, true
	walk, err := queryStep(q, nil, tests)
	if err != nil {
		return nil, err
	}
	walk.Do, walk.Args = doFrom, []int{0}
	return append(of, walk, step{Do: string(query.AskUnion), Args: []int{1, 0}}), nil
}

// ops answers Query.ops and Function.ops (owner: the function's node; nil for Query.ops).
func (e *Engine) ops(ctx context.Context, a map[string]any, owner *query.Node) (any, error) {
	a, unresolved, err := e.resolveCallees(ctx, a)
	if err != nil {
		return nil, err
	}
	states := listArg(a, "wait")
	find := func(sc scope) (recipe, error) {
		if len(states) == 0 {
			return e.opsRecipe(a, owner, sc)
		}
		// A function's operations are found among its own. A list by what is called or by its guards has gaps of its own, at
		// calls not known to wait too, and those are told: it is asked whole.
		if owner != nil || len(listArg(a, "callee")) > 0 || len(listArg(a, "callRole")) > 0 || strArg(a, "unguardedBy") != "" {
			r, err := e.opsRecipe(a, owner, sc)
			if err != nil {
				return nil, err
			}
			return e.waitStates(ctx, r, states)
		}
		of, err := waitingCalls()
		if err != nil {
			return nil, err
		}
		r, err := e.opsCalling(a, nil, sc, nil, of)
		if err != nil {
			return nil, err
		}
		return e.waitStates(ctx, r, states)
	}
	var notKnown func(context.Context, *obj, scope) error
	if len(listArg(a, "runsAs")) > 0 {
		calls := maps.Clone(a)
		if len(listArg(a, "op")) == 0 {
			calls["op"] = []any{"Call", "OpaqueCall"}
		}
		a = calls
		narrowed, open := e.runningAs(a, find)
		find, notKnown = func(sc scope) (recipe, error) { return narrowed(ctx, sc) }, open
	}
	sc, err := e.bodyScope(ctx, a, owner)
	if err != nil {
		return nil, err
	}
	r, err := find(sc)
	if err != nil {
		return nil, err
	}
	o, err := e.list(ctx, r, "Op", e.opRow)
	if err != nil {
		return nil, err
	}
	if notKnown != nil {
		if err := notKnown(ctx, o, sc); err != nil {
			return nil, err
		}
	}
	if restsOnLibrary(a) {
		gaps, err := e.otherVersionGaps(ctx, r)
		if err != nil {
			return nil, err
		}
		if len(gaps) > 0 {
			addGaps(o, gaps)
		}
	}
	if n := e.rn.rd.CopiesUnnamed(); n > 0 && len(listArg(a, "callRole")) > 0 {
		addGaps(o, []*obj{notRecorded(fmt.Sprintf("the generation does not record the library names of %d copied library files: "+
			"a call into one has no role here", n))})
	}
	if len(states) > 0 && !e.rn.rd.WaitsRecorded() {
		addGaps(o, []*obj{notRecorded(waitsNotRecorded)})
	}
	if len(unresolved) > 0 {
		addGaps(o, unresolved)
	}
	if owner == nil {
		if err := e.leftOutGaps(ctx, o, a, sc, []string{"owner", "callee", "field"}, find); err != nil {
			return nil, err
		}
	}
	if err := e.memberGaps(ctx, o, a, owner, sc); err != nil {
		return nil, err
	}
	if err := e.memberCallGaps(ctx, o, a, owner); err != nil {
		return nil, err
	}
	if xs := listArg(a, "effect"); len(xs) > 0 {
		language := strArg(a, "language")
		if owner != nil { // a function's operations: its own language's coverage ("" for a library's: it holds none)
			language = attr(owner, "language")
		}
		var gaps []*obj
		if owner == nil || language != "" {
			if gaps, err = e.effectGaps(ctx, xs, strArg(a, "in"), language); err != nil {
				return nil, err
			}
		}
		if len(gaps) > 0 {
			addGaps(o, gaps)
		}
	}
	if err := e.untoldEffects(ctx, o, a, owner, sc); err != nil {
		return nil, err
	}
	return o, e.unseenOwner(ctx, o, a, sc)
}

// opsRecipe is the recipe of ops over the code of sc.
func (e *Engine) opsRecipe(a map[string]any, owner *query.Node, sc scope) (recipe, error) {
	xs, tests := listArg(a, "callee"), boolArg(a, "tests")
	if len(xs) == 0 {
		return e.opsCalling(a, owner, sc, nil, nil)
	}
	if owner != nil { // the operations are its own, few: each is tested
		r, err := e.opsCalling(a, owner, sc, sc.calls(openTo(xs, tests))[0], nil)
		if err != nil {
			return nil, err
		}
		set, name, err := sc.callSet(xs, tests)
		if err != nil {
			return nil, err
		}
		called, err := sc.calledNodes(xs, tests)
		if err != nil {
			return nil, err
		}
		v, err := e.opsCalling(a, owner, sc, calledThrough(calledSet), nil)
		if err != nil {
			return nil, err
		}
		out := combined(query.AskUnion, among(set, name, r), among(called, calledSet, v))
		for _, family := range ranByLibrary {
			l, err := e.opsCalling(a, owner, sc, ranThrough(calledSet, family), nil)
			if err != nil {
				return nil, err
			}
			out = combined(query.AskUnion, among(called, calledSet, l), out)
		}
		return out, nil
	}
	bound, err := sc.dispatchedOps(xs, tests)
	if err != nil {
		return nil, err
	}
	out, err := e.opsCalling(a, owner, sc, nil, bound)
	if err != nil {
		return nil, err
	}
	fns, err := sc.calledNodes(xs, tests)
	if err != nil {
		return nil, err
	}
	through, err := valueCalls(fns)
	if err != nil {
		return nil, err
	}
	byValue, err := e.opsCalling(a, owner, sc, nil, through)
	if err != nil {
		return nil, err
	}
	out = combined(query.AskUnion, byValue, out)
	for _, family := range ranByLibrary {
		calls, err := libraryRuns(fns, family)
		if err != nil {
			return nil, err
		}
		l, err := e.opsCalling(a, owner, sc, nil, calls)
		if err != nil {
			return nil, err
		}
		out = combined(query.AskUnion, l, out)
	}
	for _, call := range sc.namedCalls(openTo(xs, tests)) {
		if open, ok := call["ops"].([]string); ok {
			if asked := listArg(a, "op"); len(asked) > 0 && !slices.Contains(asked, open[0]) {
				continue
			}
		}
		r, err := e.opsCalling(a, owner, sc, call, nil)
		if err != nil {
			return nil, err
		}
		out = combined(query.AskUnion, r, out)
	}
	if len(sc.leftOut) == 0 {
		return out, nil
	}
	set, err := sc.calledNodes(xs, tests)
	if err != nil {
		return nil, err
	}
	return among(set, calledSet, out), nil
}

// opsCalling is opsRecipe of the operations the predicate call (one of scope.calls or namedCalls; nil: any operation) holds of,
// of all operations or, where given, of those the answer of from holds.
func (e *Engine) opsCalling(a map[string]any, owner *query.Node, sc scope, call map[string]any, from recipe) (recipe, error) {
	w := sc.find()
	var preds []map[string]any
	if s := strArg(a, "in"); s != "" {
		preds = append(preds, nameOf("path", "^"+regexp.QuoteMeta(s)))
	}
	if s := strArg(a, "owner"); s != "" {
		preds = append(preds, nameOf("callable", nameRegex(s)))
		sc.own(w)
	}
	if call != nil {
		if of, ok := call["name"].(map[string]any); ok {
			preds = append(preds, of)
		}
		for _, k := range []string{"has", "not", "field", "hasNot"} {
			if p, ok := call[k]; ok {
				w[k] = p
			}
		}
	}
	if xs := listArg(a, "callRole"); len(xs) > 0 {
		p, err := e.callRolePred(xs)
		if err != nil {
			return nil, err
		}
		preds = append(preds, p)
	}
	if xs := listArg(a, "text"); len(xs) > 0 {
		preds = append(preds, textPred(xs, boolArg(a, "tests")))
	}
	if err := holding(w, a, "literal", "lit", "literal", preds...); err != nil {
		return nil, err
	}
	w["merge"] = "no" // the join of two definitions is no operation written in the source
	for arg, pred := range map[string]string{"op": "ops", "mayPanic": "mayPanic", "effect": "labels", "writes": "writes", "reads": "reads",
		"operator": "opSub", "basic": "opBasic", "width": "opWidth", "mode": "callMode", "noReturn": "noReturn"} {
		if xs := listArg(a, arg); len(xs) > 0 {
			w[pred] = xs
		}
	}
	if open, ok := call["ops"]; ok {
		w["ops"] = open
	}
	if s := strArg(a, "language"); s != "" {
		w["language"] = []string{s}
	}
	r, err := opsFind(w, listArg(a, "field"), sc)
	if err != nil {
		return nil, err
	}
	if owner != nil { // a function's operations: found among the nodes it owns
		own, err := ownedStep(owner.Handle, []string{"value"}, w)
		if err != nil {
			return nil, err
		}
		r = asked(own, r)
	}
	if from != nil {
		r = askedOf(from, r)
	}
	if xs := listArg(a, "without"); len(xs) > 0 {
		has, err := findStep([]string{"value"}, when{"labels": xs})
		if err != nil {
			return nil, err
		}
		r = combined(query.AskMinus, r, recipe{has})
	}
	r, err = e.within(strArg(a, "within"), "Op", r, w)
	if err != nil {
		return nil, err
	}
	if k := strArg(a, "unguardedBy"); k != "" {
		return unguarded(r, k)
	}
	return r, nil
}

// at answers the operations on one line (the engine's at; its result are the line's operations, E9); with ops, those
// of these kinds: the line's answer intersected with the nodes of it (on) of those kinds, so the find reads the
// line's nodes alone.
func (e *Engine) at(ctx context.Context, p string, ops []string) (any, error) {
	file, line, err := splitPlace(p)
	if err != nil {
		return nil, err
	}
	r := recipe{{Do: doAt, Path: file, Line: line}}
	if len(ops) > 0 {
		on, err := findStep([]string{"value"}, when{"ops": ops})
		if err != nil {
			return nil, err
		}
		on.Do, on.Args = doOn, []int{0}
		r = r.then(on, step{Do: string(query.AskIntersect), Args: []int{0, 1}})
	}
	return e.list(ctx, r, "Op", e.opRow)
}

var placeRE = regexp.MustCompile(`^(.+):(\d+)$`)

func splitPlace(p string) (file string, line uint32, err error) {
	m := placeRE.FindStringSubmatch(p)
	if m == nil {
		return "", 0, refuse("place %q: give file:line, the path relative to the repository root", p)
	}
	n, err := strconv.ParseUint(m[2], 10, 32)
	if err != nil || n == 0 {
		return "", 0, refuse("place %q: the line is a positive number", p)
	}
	return m[1], uint32(n), nil
}

// function is one function by name, or the candidates (a place names one by its declaration).
func (e *Engine) function(ctx context.Context, name string) (any, error) {
	var w *section
	var asked recipe
	var fns []*query.Node
	text, _ := askedName(name)
	if file, line, err := splitPlace(text); err == nil && strings.Contains(file, ".") {
		// a place: the callable whose span holds the line (the engine's at answers it beside the line's operations)
		asked = recipe{{Do: doAt, Path: file, Line: line}}
		s, err := e.rn.run(ctx, asked)
		if err != nil {
			return nil, err
		}
		w = wrap(s)
		for i := range s.Nodes {
			if s.Nodes[i].Kind == query.NodeCallable {
				fns = append(fns, &s.Nodes[i])
			}
		}
	} else {
		st, err := findStep([]string{"callable"}, when{"repo": "yes", "name": nameOf("callable", nameRegex(name))})
		if err != nil {
			return nil, err
		}
		asked = recipe{st}
		s, err := e.rn.run(ctx, asked)
		if err != nil {
			return nil, err
		}
		w = wrap(s)
		fns = w.results()
	}
	o := newObj("FunctionResult")
	o.vals["complete"] = w.Complete
	o.lazy["gaps"] = func(context.Context, call) (any, error) { return e.gapsOf(asked, w), nil }
	o.vals["function"], o.vals["candidates"], o.vals["nearest"] = (*obj)(nil), []*obj{}, []string{}
	if len(fns) == 0 {
		near, err := e.nearest(ctx, text)
		if err != nil {
			return nil, err
		}
		o.vals["nearest"] = near
		return o, nil
	}
	if len(fns) == 1 {
		o.vals["function"] = e.functionRow(fns[0], w)
		return o, nil
	}
	cands := make([]*obj, len(fns))
	for i, n := range fns {
		cands[i] = e.functionRow(n, w)
	}
	o.vals["candidates"] = cands
	return o, nil
}

// opsFind is the find of ops; with fields, the union of the reads (a link from the field's declaration) and the
// writes (a link to it) of any field named, by member name or by declaration.
func opsFind(w when, fields []string, sc scope) (recipe, error) {
	if len(fields) == 0 {
		s, err := findStep([]string{"value"}, w)
		return recipe{s}, err
	}
	var sides []recipe
	for _, adj := range []string{"in", "out"} {
		ws := when{}
		for k, v := range w {
			ws[k] = v
		}
		has, _ := w["has"].([]any)
		ws["has"] = append(slices.Clone(has), map[string]any{"family": "link", "adj": adj, "to": sc.own(map[string]any{"kinds": []string{"decl"},
			"name": nameOf("decl", anyRegex(fields))})})
		s, err := findStep([]string{"value"}, ws)
		if err != nil {
			return nil, err
		}
		sides = append(sides, recipe{s})
	}
	return combined(query.AskUnion, sides[0], sides[1]), nil
}

// implementers narrows r to the repository functions implementing method m: those its dispatch node dispatches to,
// and those the stored override rows name as replacing it, transitively (an implementation no call dispatches
// through has no dispatch node: Rust impls, Solidity overrides, a class hierarchy nothing calls through).
// The override rows join declaration nodes, so their answer's names are found again as functions.
//
// The implementers are found first, by m's name (placed finds: memgraph ownNameCands), and r's find is asked of
// their answer (placedImplementers) where that answers what the intersection with r's find over the whole generation
// answers: a library callee no repository type implements answers from its own few nodes, never by expanding every
// callable of the generation.
func (e *Engine) implementers(ctx context.Context, r recipe, m string) (recipe, error) {
	disp, err := dispatchImplementers(m)
	if err != nil {
		return nil, err
	}
	d, err := findStep([]string{"decl"}, when{"name": nameOf("decl", nameRegex(m))})
	if err != nil {
		return nil, err
	}
	over, err := queryStep(map[string]any{"ask": "follow", "direction": "forward", "lanes": []string{"value", "to"},
		"rules": []any{map[string]any{"via": "replaced by", "family": "link", "adj": "in", "edge": map[string]any{"kinds": []string{"TOverrides"}},
			"to": map[string]any{"kinds": []string{"decl"}}, "inLanes": []string{"value", "to"}, "lane": "to"}},
		"ends": []any{map[string]any{"name": "target", "inLanes": []string{"to"}, "when": map[string]any{"kinds": []string{"decl"}}}},
		"breaks": []any{map[string]any{"kind": "open_dispatch", "fromEdge": true, "farKey": "self",
			"detail": "a method replacing it is of a class whose bases are not all known: one the index does not hold may declare the method first",
			"when":   map[string]any{"kinds": []string{"decl"}, "has": []any{openOverride("in")}},
			"candidates": []any{map[string]any{"via": "open override row", "family": "link", "adj": "in",
				"edge": map[string]any{"kinds": []string{"TOverrides"}, "exact": "no"}}}}}}, nil, false)
	if err != nil {
		return nil, err
	}
	over.Do, over.Args = doFrom, []int{0}
	replacing, err := e.rn.run(ctx, recipe{d, over})
	if err != nil {
		return nil, err
	}
	var names []string
	for _, n := range wrap(replacing).results() {
		names = append(names, "^"+regexp.QuoteMeta(n.Name)+"$")
	}
	// the follow itself joins the union: its results are declaration nodes, which the intersection with r drops, and
	// its completeness is the answer's (an override row stored Open: a linearisation not all known)
	impl := combined(query.AskUnion, disp, recipe{d, over})
	if len(names) > 0 {
		fw := when{"repo": "yes", "name": nameOf("callable", strings.Join(names, "|"))}
		f, err := findStep([]string{"callable"}, fw)
		if err != nil {
			return nil, err
		}
		impl = combined(query.AskUnion, impl, recipe{f})
	}
	if placed, ok, err := e.placedImplementers(ctx, r, impl); err != nil || ok {
		return placed, err
	}
	return combined(query.AskIntersect, r, impl), nil
}

// placedImplementers is r ∩ impl with r's one find (no starts) asked of impl's answer instead of the whole generation
// (ok false: r is no such find, or the placed recipe would not answer what r ∩ impl does). The two have the same
// results: the find holds at a node of impl's answer or not, wherever it is asked. They are equally complete when impl
// is complete and each of its results is a result of the placed find: the intersection is then exactly impl's results
// whatever r's find did not reach (query.Combine's rule), and neither carries a break. Otherwise (an implementer the
// find does not hold, an override row's declaration node, an incomplete impl) the completeness of the find over the
// whole generation decides the answer, and r ∩ impl is asked as written.
func (e *Engine) placedImplementers(ctx context.Context, r, impl recipe) (recipe, bool, error) {
	if !placeImplementers || len(r) != 1 || r[0].Do != doQuery || len(r[0].Starts) > 0 || len(r[0].In) > 0 {
		return nil, false, nil
	}
	is, err := e.rn.run(ctx, impl)
	if err != nil {
		return nil, false, err
	}
	if !is.Complete {
		return nil, false, nil
	}
	on := r[0]
	on.Do, on.Args = doOn, []int{len(impl) - 1}
	placed := impl.then(on, step{Do: string(query.AskIntersect), Args: []int{len(impl), len(impl) - 1}})
	ps, err := e.rn.run(ctx, placed[:len(impl)+1])
	if err != nil {
		return nil, false, err
	}
	found := make(map[string]bool, len(ps.Result))
	for _, id := range ps.Result {
		found[id] = true
	}
	for _, id := range is.Result {
		if !found[id] {
			return nil, false, nil
		}
	}
	return placed, true, nil
}

// placeImplementers: implements: asks its find of the implementers' answer where that answers the same
// (placedImplementers); a test turns it off to compare the answers with the intersection as written.
var placeImplementers = true

// openOverride is the predicate of a declaration with an override row stored Open on side adj.
func openOverride(adj string) map[string]any {
	return map[string]any{"family": "link", "adj": adj, "edge": map[string]any{"kinds": []string{"TOverrides"}, "exact": "no"}}
}

// dispatchImplementers are the repository functions an interface method's dispatch node (named m) dispatches to: the
// find of the dispatch node and one hop of its stored dispatch candidates.
func dispatchImplementers(m string) (recipe, error) {
	d, err := findStep([]string{"callable"}, when{"repo": "no", "name": nameOf("callable", nameRegex(m))})
	if err != nil {
		return nil, err
	}
	hop, err := queryStep(map[string]any{"ask": "follow", "direction": "forward",
		"rules": []any{map[string]any{"via": "dispatches to", "family": "call", "adj": "out", "from": map[string]any{"kinds": []string{"callable"}, "repo": "no"},
			"to": map[string]any{"kinds": []string{"callable"}, "repo": "yes"}, "stop": true}},
		"ends": []any{map[string]any{"name": "called", "when": map[string]any{"kinds": []string{"callable"}, "repo": "yes"}}}}, nil, false)
	if err != nil {
		return nil, err
	}
	hop.Do, hop.Args = doFrom, []int{0}
	return recipe{d, hop}, nil
}

// callers are the functions calling any of names: through a stored call row to a callable of that name, or through
// an opaque call naming it (a method of a type from a dependency that is not indexed: (*gorm.DB).Find), whose
// callee has no node but whose name the source states.
func callers(names []string, sc scope, tests bool) (recipe, error) {
	cw := sc.find()
	cw["has"] = []any{callsAny()}
	c, err := findStep([]string{"callable"}, cw)
	if err != nil {
		return nil, err
	}
	ow := sc.find()
	ow["has"] = []any{opaqueCallsAny(names)}
	o, err := findStep([]string{"callable"}, ow)
	if err != nil {
		return nil, err
	}
	set, err := sc.calledNodes(names, tests)
	if err != nil {
		return nil, err
	}
	v, err := findStep([]string{"callable"}, sc.find())
	if err != nil {
		return nil, err
	}
	through, err := valueCallers(set)
	if err != nil {
		return nil, err
	}
	direct := combined(query.AskUnion, among(set, calledSet, recipe{c}), recipe{o})
	return combined(query.AskUnion, direct, askedOf(through, recipe{v})), nil
}

// valueCallers are the functions that call one of the callables set answers through a value made of it (a parameter it is passed
// as, a variable, a field): those the calls of valueCalls are in.
func valueCallers(set recipe) (recipe, error) {
	r, err := valueCalls(set)
	if err != nil {
		return nil, err
	}
	return backTo(r, map[string]any{"kinds": []string{"callable"}},
		map[string]any{"via": "a call of", "family": "owns", "adj": "in", "from": map[string]any{"kinds": []string{"value"}},
			"to": map[string]any{"kinds": []string{"callable"}}, "stop": true})
}

// valueCalls are the calls that run one of the callables set answers through a value made of it, by the stored callers
// question's hops (queries/callers.json "taken as a value at", "called through the value at"): from the callable to the
// value, and to the call made through it.
func valueCalls(set recipe) (recipe, error) {
	value := map[string]any{"kinds": []string{"value"}}
	return backTo(set, map[string]any{"kinds": []string{"value"}, "has": []any{map[string]any{"family": "creation-call", "adj": "in", "to": value}}},
		map[string]any{"via": "taken as a value at", "family": "link", "adj": "in", "from": map[string]any{"kinds": []string{"callable"}},
			"edge": map[string]any{"kinds": callEdgeKinds, "auxAll": []string{"Creation"}}, "to": value},
		map[string]any{"via": "called through the value at", "family": "creation-call", "adj": "out", "from": value, "to": value, "stop": true})
}

// libraryRuns are the library calls that run one of the callables set answers, by the rows of family (ranByLibrary).
func libraryRuns(set recipe, family string) (recipe, error) {
	value := map[string]any{"kinds": []string{"value"}}
	return backTo(set, value, map[string]any{"via": "run by the library call at", "family": family, "adj": "in",
		"from": map[string]any{"kinds": []string{"callable"}}, "to": value, "stop": true})
}

// backTo is r and what rules lead to backward from its answer that end holds of: every one, a test's too, as which of
// them a list reads is its find's to say.
func backTo(r recipe, end map[string]any, rules ...any) (recipe, error) {
	s, err := queryStep(map[string]any{"ask": "follow", "direction": "backward", "rules": rules,
		"ends": []any{map[string]any{"name": "target", "when": end}}}, nil, true)
	if err != nil {
		return nil, err
	}
	s.Do, s.Args = doFrom, []int{len(r) - 1}
	return r.then(s), nil
}
