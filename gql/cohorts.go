package gql

import (
	"context"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// climb is the hop from a branch block to the function owning it: with it, a guards follow climbs into callers.
var climb = map[string]any{"inLanes": []string{"value"}, "via": "in function", "family": "owns", "adj": "in",
	"from": map[string]any{"kinds": []string{"block"}}, "to": map[string]any{"kinds": []string{"callable"}}}

// subject is the value an idea names: a field read, a call to a function, a literal, a call of an effect (Op.effect),
// a call of a callee of a role (role: the role table's callee predicate, callRolePred). asked is the callee t names.
func subject(t, role map[string]any, asked askedCall) map[string]any {
	switch {
	case t["effect"] != nil:
		return map[string]any{"kinds": []string{"value"}, "labels": listArg(t, "effect")}
	case role != nil:
		return map[string]any{"kinds": []string{"value"}, "ops": []string{"Call"}, "name": role}
	case strArg(t, "field") != "":
		f := strArg(t, "field")
		if _, mark := askedName(f); mark != "" { // compared with more than the field's own name: the declaration's
			return map[string]any{"kinds": []string{"value"}, "has": []any{map[string]any{"family": "link", "adj": "in",
				"to": map[string]any{"kinds": []string{"decl"}, "name": nameOf("decl", nameRegex(f))}}}}
		}
		return map[string]any{"kinds": []string{"value"}, "field": []string{f[strings.LastIndex(f, ".")+1:]}}
	case strArg(t, "callee") != "":
		return asked.runs(map[string]any{"kinds": []string{"value"}, "ops": []string{"Call"}, "name": asked.name})
	case t["literal"] != nil:
		return literalOf("value", t)
	}
	return nil
}

// literalOf are the nodes of kind that hold the literal target t gives; oneEnd has refused what holding would.
func literalOf(kind string, t map[string]any) map[string]any {
	w := when{"kinds": []string{kind}}
	if err := holding(w, t, "literal", "lit", "literal"); err != nil {
		panic(err)
	}
	return w
}

// oneEnd refuses a target that names no one end: the idea has one end (field, callee, literal, effect, role, input or
// length), and
// entry and threat narrow input alone. A second end, or a narrowing with nothing to narrow, would be dropped unread.
func oneEnd(along string, t map[string]any) error {
	var ends []string
	for _, k := range []string{"field", "callee", "literal", "effect", "role"} {
		if t[k] != nil {
			ends = append(ends, k)
		}
	}
	for _, k := range []string{"input", "length"} {
		if boolArg(t, k) {
			ends = append(ends, k)
		}
	}
	if len(ends) > 1 {
		return refuse("cohorts target gives %s: give one end (field, callee, literal, effect, role, input or length)", strings.Join(ends, " and "))
	}
	if err := caseOf(t, "literal"); err != nil {
		return err
	}
	for _, k := range []string{"entry", "threat"} {
		if t[k] != nil && (along != "Origins" || !boolArg(t, "input")) {
			return refuse("cohorts target %s narrows input: give it with input: true, along Origins", k)
		}
	}
	return nil
}

// calledEnds are the ends, named end, of a calls walk reaching a call of a callable name names: the call whose
// callee it is (exactly, or a candidate of the dispatch node the call targets), or the function value an indirect
// call runs. The end is the call, never the callable: a walk starting at the callable has made no call of it. A
// library callee is a callee like any other (the call's link row names it).
func calledEnds(end string, name map[string]any) []any {
	named := map[string]any{"kinds": []string{"callable"}, "name": name}
	callOf := func(edge, to map[string]any) map[string]any {
		return map[string]any{"kinds": []string{"value"}, "has": []any{map[string]any{"family": "link", "adj": "out", "edge": edge, "to": to}}}
	}
	call := map[string]any{"kinds": "@call-edge-kinds", "auxNone": []string{"Creation"}}
	dispatch := map[string]any{"kinds": []string{"callable"}, "repo": "no",
		"has": []any{map[string]any{"family": "call", "adj": "out", "to": named}}}
	return []any{
		map[string]any{"name": end, "inLanes": []string{"value"}, "when": callOf(call, named)},
		map[string]any{"name": end, "inLanes": []string{"value"}, "when": callOf(call, dispatch)},
		map[string]any{"name": end, "inLanes": []string{"through"},
			"when": callOf(map[string]any{"kinds": "@call-edge-kinds", "auxAll": []string{"Creation"}}, named)},
	}
}

// cohortQuery is the idea as one written follow over every start, and the end it keys the starts by. asked is the callee t names: a call that may run it or another is a break (cohortBreaks).
func cohortQuery(along string, t, role map[string]any, asked askedCall, through bool) (q map[string]any, end string, err error) {
	if err := oneEnd(along, t); err != nil {
		return nil, "", err
	}
	subj := subject(t, role, asked)
	guards := func(blocks ...map[string]any) map[string]any {
		var ends []any // a condition of a block any of blocks describes
		for _, b := range blocks {
			ends = append(ends, map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"value"}, "has": []any{conditionOf(b)}}})
		}
		q := map[string]any{"ask": "follow", "extends": "guards", "ends+": ends}
		if through {
			q["rules+"] = []any{climb}
		}
		return q
	}
	switch along {
	case "Guards":
		if boolArg(t, "length") {
			return guards(guardKind["Bounds"]), "target", nil
		}
		if subj == nil {
			return nil, "", refuse("cohorts along Guards takes target field, callee, literal, effect, role or length")
		}
		tests := map[string]any{"kinds": []string{"block"}, "has": []any{map[string]any{"family": "guard-subject", "adj": "out", "to": subj}}}
		if t["literal"] == nil {
			return guards(tests), "target", nil
		}
		// a literal is also what a test compares with: the block's test, or the test its negation is of, holds it
		compares := literalOf("pred", t)
		pred := func(to map[string]any) map[string]any {
			return map[string]any{"kinds": []string{"block"}, "has": []any{map[string]any{"family": "pred", "adj": "out", "to": to}}}
		}
		inner := map[string]any{"kinds": []string{"pred"}, "has": []any{map[string]any{"family": "pred", "adj": "out", "to": compares}}}
		return guards(tests, pred(compares), pred(inner)), "target", nil
	case "Calls":
		if f := strArg(t, "field"); f != "" {
			// a read of the field in the row's function or any function it calls
			return map[string]any{"ask": "follow", "extends": "calls", "ends+": []any{map[string]any{"name": "target",
				"when": map[string]any{"kinds": []string{"value"}, "ops": []string{"FieldRead", "GlobalRead", "Load"},
					"has": []any{map[string]any{"family": "link", "adj": "in", "to": map[string]any{"kinds": []string{"decl"},
						"name": nameOf("decl", nameRegex(f))}}}}}}}, "target", nil
		}
		if t["effect"] != nil || role != nil {
			// a call of the effect or role in the row's function or any function it calls
			return map[string]any{"ask": "follow", "extends": "calls", "ends+": []any{map[string]any{"name": "target",
				"inLanes": []string{"value"}, "when": subj}}}, "target", nil
		}
		c := strArg(t, "callee")
		if c == "" {
			return nil, "", refuse("cohorts along Calls takes target callee (a function), field (a read of it), effect or role (a call of them)")
		}
		// the stored calls walk: a function passed as a value is no call; an indirect call runs the functions its
		// stored creation rows name, open where they do not close
		return map[string]any{"ask": "follow", "extends": "calls",
			"ends+": calledEnds("target", nameOf("callable", asked.name["text"].(string)))}, "target", nil
	case "Origins":
		if boolArg(t, "input") {
			kinds := listArg(t, "entry")
			var srcs []string
			if t["threat"] != nil {
				var err error
				if srcs, err = threatSources(listArg(t, "threat")); err != nil {
					return nil, "", err
				}
			}
			if len(kinds) == 0 && srcs == nil {
				return wholeFlow(storedQuery("origins"), "cohorts along Origins list every row's ends"), "entry_input", nil
			}
			// input of the listed threats: an origin whose input source is one of theirs
			ends := threatEnds(srcs)
			if len(kinds) > 0 {
				w := map[string]any{}
				if srcs != nil {
					w["inputSources"] = srcs
				}
				var stored []string
				for _, k := range kinds {
					stored = append(stored, entryKinds[k])
				}
				// input to functions entered so: a parameter of one, the origins' entry input end narrowed by its owner
				w["sources"], w["ownerEntry"], w["entryKind"] = []string{"Param"}, "yes", stored
				ends = []any{map[string]any{"name": "target", "when": w}}
			}
			return wholeFlow(map[string]any{"ask": "follow", "extends": "origins", "ends+": ends},
				"cohorts along Origins list every row's ends"), "target", nil
		}
		if subj == nil {
			return nil, "", refuse("cohorts along Origins takes target input, field, callee, literal, effect or role")
		}
		return wholeFlow(map[string]any{"ask": "follow", "extends": "origins", "ends+": []any{map[string]any{"name": "target", "when": subj}}},
			"cohorts along Origins list every row's ends"), "target", nil
	}
	return nil, "", refuse("cohorts along %s: the walks are Guards, Calls and Origins", along)
}

// cohortBreaks are the breaks of a cohorts follow that comes to a call that may run the callee asked, or another one:
// the row is of neither cohort by it. Along Calls such a call reaches the callee (calledEnds): what a call can run is
// what is asked there. A call is asked for what it does (effects, or a role): one of which that is not known is a break.
func cohortBreaks(along string, asked askedCall, effects []string, role bool) []any {
	call := map[string]any{"kinds": []string{"value"}, "ops": []string{"Call"}, "name": asked.name}
	switch along {
	case "Guards":
		// at the block that tests the call: the follow stops at its condition
		return asked.breaks(call, func(subj map[string]any) map[string]any {
			return map[string]any{"kinds": []string{"block"}, "has": []any{map[string]any{"family": "guard-subject", "adj": "out", "to": subj}}}
		}, "guard", "guard-true", "guard-false")
	case "Origins":
		return asked.breaks(call, nil)
	case "Calls":
		out := hiddenBreaks()
		if len(effects) > 0 || role {
			out = append(out, untoldBreak())
		}
		if len(effects) > 0 {
			out = append(out, mayReachBreak(effects))
		}
		return out
	}
	return nil
}

// cohorts runs the idea from every row of the list (not only the rows shown) as one follow, the engine grouping
// the starts by whether a path reaches the idea's end (cohort:<end>); smallest first. For the rows shown of a
// reached cohort, the same follow by start-end gives where each reached the end and the places on its path.
func (e *Engine) cohorts(ctx context.Context, p *page, a map[string]any, asks []string) (any, error) {
	if len(p.rows) == 0 {
		return []*obj{}, nil
	}
	t, _ := a["target"].(map[string]any)
	through := true
	if b, ok := a["throughCallers"].(bool); ok {
		through = b
	}
	var role map[string]any
	if rs := listArg(t, "role"); t["role"] != nil {
		var err error
		if role, err = e.callRolePred(rs); err != nil {
			return nil, refuse("cohorts target role: %v", err)
		}
	}
	var asked askedCall
	if c := strArg(t, "callee"); c != "" {
		var err error
		if asked, err = e.askedCall(ctx, oneOfNames(c)); err != nil {
			return nil, err
		}
	}
	q, end, err := cohortQuery(strArg(a, "along"), t, role, asked, through)
	if err != nil {
		return nil, err
	}
	if bs := cohortBreaks(strArg(a, "along"), asked, listArg(t, "effect"), role != nil); len(bs) > 0 {
		q["breaks+"] = bs
	}
	base, err := e.stopAt(t, q)
	if err != nil {
		return nil, err
	}
	if arg, ok := a["argument"]; ok && arg != nil {
		if strArg(a, "along") != "Origins" {
			return nil, refuse("cohorts: argument starts an Origins walk at a call's argument")
		}
		n, err := intArg(map[string]any{"argument": arg}, "argument", 0)
		if err != nil {
			return nil, err
		}
		q = withArgument(q, n)
		without, listed, err := e.withoutArgument(ctx, p, n)
		if err != nil {
			return nil, err
		}
		if without != nil { // the calls that pass no such argument start no walk: a cohort of their own, beside those of the others
			if len(listed.rows) == 0 {
				return []*obj{without}, nil
			}
			rest, err := e.cohorts(ctx, listed, a, asks)
			if err != nil {
				return nil, err
			}
			return append(rest.([]*obj), without), nil
		}
	}
	// a row of a stopAt answer is where the walk stops: no follow starts there (a start is always gone on from, and
	// the one follow from every row would carry the other rows' walks past it); it is a cohort of its own
	rows, stopped, stop, err := e.stoppedRows(ctx, p.rows, base)
	if err != nil {
		return nil, err
	}
	out := []*obj{}
	if len(rows) == 0 {
		return append(out, e.rowCohort(p, stoppedKey, combined(query.AskIntersect, p.recipe, base), stop, stopped)), nil
	}
	starts := make([]string, len(rows))
	tests := false // a list holding test code (asked with tests: true): its tests' paths run the test binary's calls
	for i, n := range rows {
		starts[i] = n.Handle
		tests = tests || attr(n, "fileClass") == "Test"
	}
	q["trajectories"] = "cohort:" + end
	st, err := queryStep(q, starts, tests)
	if err != nil {
		return nil, err
	}
	st.In = stopIn(base)
	gs, err := e.cohortGroups(ctx, base, st, asks)
	if err != nil {
		return nil, err
	}
	if !slices.Contains(asks, "gaps") {
		st.MembersOnly = true // what is asked within a cohort is asked of its members (E8)
	}
	listed := make(map[string]*query.Node, len(p.rows)) // the list's own rows carry the places and names shown
	for _, n := range p.rows {
		listed[n.ID] = n
	}
	for _, g := range gs.results() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var members []*query.Node
		for _, ed := range gs.Edges {
			if m, ok := gs.byID[ed.To]; ok && ed.From == g.ID && ed.Family == "member" {
				if ln, ok := listed[m.ID]; ok {
					m = ln
				}
				members = append(members, m)
			}
		}
		key := attr(g, "key")
		c := newObj("Cohort")
		c.vals["key"] = key
		if key == end {
			c.vals["key"] = "reached"
		}
		c.vals["count"], c.vals["assumed"] = len(members), []string{}
		if c.vals["exact"], err = groupExact(g); err != nil {
			return nil, err
		}
		c.lazy["gaps"] = func(context.Context, call) (any, error) { return e.gaps(gs), nil }
		// each cohort is an answer of its own (E8): its members, to page, narrow (within:) or group again
		c.vals["answer"] = e.sess.add(base.then(st, step{Do: doMembers, Args: []int{len(base)}, Key: key}), p.kind)
		reached := key == end
		c.lazy["rows"] = func(ctx context.Context, cl call) (any, error) {
			first, err := intArg(cl.args, "first", 5)
			if err != nil {
				return nil, err
			}
			shown := members[:min(max(first, 0), len(members))]
			// the shown rows' trajectories, read when a row's reached or path is asked: each start's own follow
			var depth map[string]trail
			trailOf := func(ctx context.Context, id string) (trail, bool, error) {
				if depth == nil {
					depth = map[string]trail{}
					if reached && len(shown) > 0 {
						d, err := e.trails(ctx, base, q, end, shown, slices.Contains(cl.asks, "path"))
						if err != nil {
							depth = nil
							return trail{}, false, err
						}
						depth = d
					}
				}
				d, ok := depth[id]
				return d, ok, nil
			}
			rows := make([]*obj, len(shown))
			for i, n := range shown {
				r := newObj("CohortRow")
				r.vals["givenToIt"], r.vals["onlyOtherModules"] = nil, nil
				name := n.Name
				if n.Kind != query.NodeCallable {
					name = strings.SplitN(name, ":", 2)[0]
				}
				r.vals["place"], r.vals["name"] = place(n), e.short(name)
				r.vals["source"] = nilIfEmpty(e.source(n.File, n.Line))
				r.vals["ends"], r.vals["gaps"] = []string{}, nil
				r.lazy["reached"] = func(ctx context.Context, _ call) (any, error) {
					d, ok, err := trailOf(ctx, n.ID)
					if err != nil || !ok {
						return nil, err
					}
					at := place(d.end)
					if at == "" { // an end of no place in the repository (a library callee): its name
						at = e.short(d.end.Name)
					}
					if src := e.source(d.end.File, d.end.Line); src != "" {
						at += "  | " + src
					}
					return at, nil
				}
				r.lazy["path"] = func(ctx context.Context, _ call) (any, error) {
					d, ok, err := trailOf(ctx, n.ID)
					if err != nil {
						return nil, err
					}
					if !ok {
						return []string{}, nil
					}
					return d.places, nil
				}
				rows[i] = r
			}
			return rows, nil
		}
		out = append(out, c)
	}
	if len(stopped) > 0 {
		// smallest first, as the follow's cohorts are
		c := e.rowCohort(p, stoppedKey, combined(query.AskIntersect, p.recipe, base), stop, stopped)
		at := slices.IndexFunc(out, func(o *obj) bool { return o.vals["count"].(int) > len(stopped) })
		if at < 0 {
			at = len(out)
		}
		out = slices.Insert(out, at, c)
	}
	if len(asked.unknown) > 0 {
		for _, c := range out {
			addGaps(c, asked.unknown)
		}
	}
	return out, nil
}

// cohortGroups is the answer of the cohorts' question st after base, recorded as an answer of the session. Where no gap is asked
// (asks: the fields asked of a cohort), only its groups are read: the ways from every row, most of what the answer is, are then not
// written down. A gap names functions that stand on them.
func (e *Engine) cohortGroups(ctx context.Context, base recipe, st step, asks []string) (*section, error) {
	if slices.Contains(asks, "gaps") {
		gs, _, err := e.answer(ctx, base.then(st), "Cohort")
		return gs, err
	}
	groups := st
	groups.GroupsOnly = true
	s, err := e.rn.run(ctx, base.then(groups))
	if err != nil {
		return nil, err
	}
	if g := s.Query.Generation; g != "" {
		if err := e.sess.pin(g); err != nil {
			return nil, err
		}
	}
	e.sess.add(base.then(st), "Cohort")
	return e.rn.wrap(s), nil
}

// stoppedKey is the key of the cohort of a list's rows that are rows of the target's stopAt answers.
const stoppedKey = "stopped"

// stoppedRows splits rows into those no stopAt answer of base holds (the follow's starts) and those one does (none
// without stopAt), with the stop answer. An incomplete stop answer holds what it found: a row it does not hold is a
// start.
func (e *Engine) stoppedRows(ctx context.Context, rows []*query.Node, base recipe) (starts, stopped []*query.Node, stop *section, err error) {
	if len(base) == 0 {
		return rows, nil, nil, nil
	}
	s, err := e.rn.run(ctx, base)
	if err != nil {
		return nil, nil, nil, err
	}
	in := make(map[string]bool, len(s.Result))
	for _, id := range s.Result {
		in[id] = true
	}
	for _, n := range rows {
		if in[n.ID] {
			stopped = append(stopped, n)
		} else {
			starts = append(starts, n)
		}
	}
	return starts, stopped, wrap(s), nil
}

// rowCohort is the cohort key of rows of page p that start no walk: members, which the answer r holds. stop is what decided that
// they are of it: whether that is all of them, and its gaps.
func (e *Engine) rowCohort(p *page, key string, r recipe, stop *section, members []*query.Node) *obj {
	c := newObj("Cohort")
	c.vals["key"], c.vals["count"], c.vals["exact"] = key, len(members), stop.Complete
	c.vals["assumed"] = []string{}
	c.lazy["gaps"] = func(context.Context, call) (any, error) { return e.gaps(stop), nil }
	c.vals["answer"] = e.sess.add(r, p.kind)
	c.lazy["rows"] = func(_ context.Context, cl call) (any, error) {
		first, err := intArg(cl.args, "first", 5)
		if err != nil {
			return nil, err
		}
		shown := members[:min(max(first, 0), len(members))]
		rows := make([]*obj, len(shown))
		for i, n := range shown {
			r := newObj("CohortRow")
			r.vals["givenToIt"], r.vals["onlyOtherModules"] = nil, nil
			name := n.Name
			if n.Kind != query.NodeCallable {
				name = strings.SplitN(name, ":", 2)[0]
			}
			r.vals["place"], r.vals["name"] = place(n), e.short(name)
			r.vals["source"] = nilIfEmpty(e.source(n.File, n.Line))
			r.vals["reached"], r.vals["path"], r.vals["ends"], r.vals["gaps"] = nil, []string{}, []string{}, nil
			rows[i] = r
		}
		return rows, nil
	}
	return c
}

func hasValue(xs []string, v string) bool {
	for _, x := range xs {
		if x == v {
			return true
		}
	}
	return false
}

func placeLess(a, b string) bool {
	fa, la, _ := strings.Cut(a, ":")
	fb, lb, _ := strings.Cut(b, ":")
	if fa != fb {
		return fa < fb
	}
	if len(la) != len(lb) { // lines are decimal numbers without leading zeros
		return len(la) < len(lb)
	}
	return la < lb
}

// stopName is what a cohort's follow names the union of its target's stopAt answers (its narrowing's in predicate).
const stopName = "stop"

// stopAt is the recipe of the union of target t's stopAt answers (empty: none), and narrows cohort follow q to the
// nodes outside it: the follow does not go past a row of them (a stop by the question's own condition, a frontier
// that leaves the walk incomplete there), whatever end it would reach beyond.
func (e *Engine) stopAt(t, q map[string]any) (recipe, error) {
	ids := listArg(t, "stopAt")
	if len(ids) == 0 {
		return recipe{}, nil
	}
	var base recipe
	for _, id := range ids {
		a, err := e.sess.get(id)
		if err != nil {
			return nil, refuse("stopAt: %v", err)
		}
		if base == nil {
			base = a.Recipe
			continue
		}
		base = combined(query.AskUnion, base, a.Recipe)
	}
	q["narrow"] = map[string]any{"where": map[string]any{"not": map[string]any{"in": map[string]any{"answer": stopName}}}}
	return base, nil
}

// stopIn binds a cohort follow's stop answer to the last step of base (none for an empty base).
func stopIn(base recipe) map[string]int {
	if len(base) == 0 {
		return nil
	}
	return map[string]int{stopName: len(base) - 1}
}

// withArgument starts origins query q (a follow extending the stored origins) at argument n of each start, a call
// (the engine's startArgument).
// absentKey keys the calls that pass fewer arguments than the one asked.
const absentKey = "absent"

// withoutArgument is the cohort of the rows of p that pass no argument n, and p with the others alone; nil when every row passes one.
func (e *Engine) withoutArgument(ctx context.Context, p *page, n int) (*obj, *page, error) {
	if n < 0 {
		return nil, nil, nil
	}
	return e.lacking(ctx, p, map[string]any{"family": "operand", "adj": "in", "edge": map[string]any{"slot": []int{firstArgument + n}}})
}

// lacking is the cohort of the rows of p with no edge like has, and p with the others alone; nil when every row has one.
func (e *Engine) lacking(ctx context.Context, p *page, has map[string]any) (*obj, *page, error) {
	if len(p.rows) == 0 {
		return nil, nil, nil
	}
	passes, err := findStep([]string{"value"}, when{"has": []any{has}})
	if err != nil {
		return nil, nil, err
	}
	with := askedOf(p.recipe, recipe{passes})
	s, err := e.rn.run(ctx, with)
	if err != nil {
		return nil, nil, err
	}
	in := make(map[string]bool, len(s.Result))
	for _, id := range s.Result {
		in[id] = true
	}
	var lack []*query.Node
	rest := *p
	rest.rows, rest.recipe = nil, with
	for _, r := range p.rows {
		if in[r.ID] {
			rest.rows = append(rest.rows, r)
		} else {
			lack = append(lack, r)
		}
	}
	if len(lack) == 0 {
		return nil, nil, nil
	}
	return e.rowCohort(p, absentKey, combined(query.AskMinus, p.recipe, with), wrap(s), lack), &rest, nil
}

func withArgument(q map[string]any, n int) map[string]any {
	out := maps.Clone(q)
	out["startArgument"] = n
	return out
}
