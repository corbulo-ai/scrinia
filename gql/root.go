package gql

import (
	"context"
	"fmt"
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
	o.lazy["uses"] = func(ctx context.Context, c call) (any, error) { return e.uses(ctx, c.args) }
	o.lazy["conditions"] = func(ctx context.Context, c call) (any, error) { return e.conditions(ctx, c.args) }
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
// them; operations within functions are the operations they own.
func (e *Engine) within(id, kind string, r recipe) (recipe, error) {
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
	case a.Kind == "Op" && kind == "Function", a.Kind == "Function" && kind == "Op":
		q := ownersQuery
		if kind == "Op" {
			q = ownedQuery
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

// ownersQuery and ownedQuery are one hop of owns: an operation's function, a function's operations.
var (
	ownersQuery = map[string]any{"ask": "follow", "direction": "backward",
		"rules": []any{map[string]any{"via": "in function", "family": "owns", "adj": "in", "from": map[string]any{"kinds": []string{"value"}},
			"to": map[string]any{"kinds": []string{"callable"}}, "stop": true}},
		"ends": []any{map[string]any{"name": "function", "when": map[string]any{"kinds": []string{"callable"}}}}}
	ownedQuery = map[string]any{"ask": "follow", "direction": "forward",
		"rules": []any{map[string]any{"via": "owns", "family": "owns", "adj": "out", "from": map[string]any{"kinds": []string{"callable"}},
			"to": map[string]any{"kinds": []string{"value"}}, "stop": true}},
		"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"value"}}}}}
)

// ownedStep is one stored hop of owns forward from the row's node h to the nodes of kinds it owns (value: its
// operations; block: its blocks) that hold w, the field's own predicates: the hop ends only at what the field lists,
// never at every node the function owns (a join of two definitions, a block holding no operation: no place in the
// source to show).
func ownedStep(h string, kinds []string, w when) (step, error) {
	end := map[string]any{"kinds": kinds}
	for k, v := range w {
		end[k] = v
	}
	return queryStep(map[string]any{"ask": "follow", "direction": "forward",
		"rules": []any{map[string]any{"via": "owns", "family": "owns", "adj": "out", "from": map[string]any{"kinds": []string{"callable"}},
			"to": map[string]any{"kinds": kinds}, "stop": true}},
		"ends": []any{map[string]any{"name": "target", "when": end}}}, []string{h}, true)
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
	return e.within(strArg(a, "within"), "Function", r)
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
		return among(set, name, r), nil
	}
	bound, err := sc.dispatchedOps(xs, tests)
	if err != nil {
		return nil, err
	}
	out, err := e.opsCalling(a, owner, sc, nil, bound)
	if err != nil {
		return nil, err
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
		for _, k := range []string{"has", "not"} {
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
	names(w, preds...)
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
	if s, ok := a["literal"].(string); ok {
		w["lit"] = []any{literalValue(s)}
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
	r, err = e.within(strArg(a, "within"), "Op", r)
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
	var fns []*query.Node
	text, _ := askedName(name)
	if file, line, err := splitPlace(text); err == nil && strings.Contains(file, ".") {
		// a place: the callable whose span holds the line (the engine's at answers it beside the line's operations)
		s, err := e.rn.run(ctx, recipe{{Do: doAt, Path: file, Line: line}})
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
		s, err := e.rn.run(ctx, recipe{st})
		if err != nil {
			return nil, err
		}
		w = wrap(s)
		fns = w.results()
	}
	o := newObj("FunctionResult")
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
// as, a variable), by the stored callers question's hops (queries/callers.json "taken as a value at", "called through
// the value at"): from the callable to the value, to the call made through it, to the function whose call it is.
func valueCallers(set recipe) (recipe, error) {
	value, callable := map[string]any{"kinds": []string{"value"}}, map[string]any{"kinds": []string{"callable"}}
	r := set
	for _, hop := range []struct {
		rules []any
		end   map[string]any
	}{{[]any{
		map[string]any{"via": "taken as a value at", "family": "link", "adj": "in", "from": callable,
			"edge": map[string]any{"kinds": callEdgeKinds, "auxAll": []string{"Creation"}}, "to": value},
		map[string]any{"via": "called through the value at", "family": "creation-call", "adj": "out", "from": value, "to": value, "stop": true},
	}, map[string]any{"kinds": []string{"value"}, "has": []any{map[string]any{"family": "creation-call", "adj": "in", "to": value}}}},
		{[]any{map[string]any{"via": "a call of", "family": "owns", "adj": "in", "from": value, "to": callable, "stop": true}}, callable}} {
		// every call, a test's too: which functions the list reads is its find's to say
		s, err := queryStep(map[string]any{"ask": "follow", "direction": "backward", "rules": hop.rules,
			"ends": []any{map[string]any{"name": "target", "when": hop.end}}}, nil, true)
		if err != nil {
			return nil, err
		}
		s.Do, s.Args = doFrom, []int{len(r) - 1}
		r = r.then(s)
	}
	return r, nil
}
