package gql

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// thenQuery is the control-flow claim follow of Op.then and OpList.then. A cut (before) stops a path at the
// operations it matches: SomePath, a target after one does not count; EveryPath, a path reaching one before a target
// escapes (an operation that is both counts as the cut).
//
// A call that may run the function asked, or another one, is a break where a path comes to it: no target, no barrier and
// no cut by itself, and no path past it is free of them. So the verdict is unresolved only where such a call decides it.
// With it the gaps of the names asked that name nothing (askedCall.unknown).
func (e *Engine) thenQuery(ctx context.Context, a map[string]any) (map[string]any, []*obj, error) {
	match, target, err := e.thenMatch(ctx, a)
	if err != nil {
		return nil, nil, err
	}
	assume := listArg(a, "assume")
	for _, x := range assume {
		if !query.Assumption(x).Valid() {
			return nil, nil, refuse("assume %s: no such assumption", x)
		}
	}
	var cut map[string]any
	var cutBy askedCall
	if b, ok := a["before"].(map[string]any); ok {
		if cut, cutBy, err = e.thenMatch(ctx, b); err != nil {
			return nil, nil, fmt.Errorf("before: %w", err)
		}
	}
	before, _ := a["before"].(map[string]any)
	// a function that was passed: entered, every one that the call can run is; gone past, what it runs is left open
	entering, passed := "cflow-rules", []any(nil)
	if into, ok := a["intoPassed"].(bool); ok && !into {
		if strArg(a, "claim") != "SomePath" {
			return nil, nil, refuse("intoPassed: false is for claim SomePath: a path past a call says nothing about every path through it")
		}
		entering = "cflow-rules-by-name"
		for _, has := range []string{"@common/cflow-gone-past", "@common/cflow-value-gone-past"} {
			passed = append(passed, map[string]any{"kind": "open_dispatch", "reason": "OpenDispatch",
				"detail": "what this call runs is one of several functions that were passed, gone past as asked (intoPassed: false): none of them is looked at",
				"when":   map[string]any{"kinds": []string{"value"}, "has": []string{has}},
				"farKey": "self", "far": "none_stored"}) // it may run what is asked: no assumption that it returns decides that (query.OutsideOnly)
		}
	}
	unknownLocks := slices.Concat(lockUnknown(a, match), lockUnknown(before, cut))
	// the control-flow rules onto to (nil: any node): a return leaves only a callee the path entered, but a modifier's
	// body (a body's return in the start's context) goes on in the modifier that runs it, as code inline there
	flow := func(to any, more map[string]any) []any {
		in, out, inline := map[string]any{"lane": "after"}, map[string]any{"context": "entered"}, map[string]any{"context": "start"}
		for _, m := range []map[string]any{in, out, inline} {
			m["inLanes"] = []string{"value", "after"}
			if to != nil {
				m["to"] = to
			}
			maps.Copy(m, more)
		}
		return []any{map[string]any{"use": entering, "set": in}, map[string]any{"use": "cflow-return", "set": out},
			map[string]any{"use": "cflow-inline", "set": inline}}
	}
	// up to the calls w holds of, defined as def: the path stops at one that runs what by names, and at one that may run
	// it, in the lane may, which nothing leaves (its break is there)
	upTo := func(def string, w map[string]any, by askedCall) []any {
		rules := append(flow(map[string]any{"not": "@" + def}, nil), flow(by.runs(w), map[string]any{"stop": true})...)
		for _, m := range by.mayRun(w) {
			rules = append(rules, flow(m, map[string]any{"lane": "may"})...)
		}
		return rules
	}
	unknown := slices.Concat(target.unknown, cutBy.unknown)
	lanes := []string{"value", "after", "may"}
	if len(target.may)+len(cutBy.may)+len(target.given)+len(cutBy.given) == 0 {
		lanes = lanes[:2]
	}
	cflow := map[string]any{"use": "cflow-breaks"}
	if strArg(a, "claim") == "EveryPath" {
		rules := upTo("barrier", match, target)
		// an escape: a return or a raise of the function the path started in that no rule continues, or that
		// function's exit block, where a callee's raise leaves it (memgraph's FamCflowRet)
		ends := []any{map[string]any{"name": "escape", "when": map[string]any{"kinds": []string{"block"},
			"exits": []string{"Return", "Panic"}}, "alone": true},
			map[string]any{"name": "escape", "when": "@left-by-raise", "alone": true, "context": "start"}}
		if cut != nil {
			ends = append(ends, map[string]any{"name": "escape", "when": cutBy.runs(cut), "inLanes": []string{"after"}})
		}
		breaks := append(append(target.breaks(match, nil, "may"), cutBy.breaks(cut, nil)...), cflow)
		breaks = append(breaks, unknownLocks...)
		return withAssume(map[string]any{"ask": "follow", "direction": "forward", "matchSites": true, "claim": "every-path",
			"lanes": lanes, "defs": map[string]any{"barrier": match}, "rules": rules, "ends": ends,
			"breaks": breaks}, assume), unknown, nil
	}
	rules, defs := flow(nil, nil), map[string]any{}
	if cut != nil {
		defs["cut"] = cut
		rules = upTo("cut", cut, cutBy)
	}
	// some path goes on in a function that a library call runs before it returns. It ends with that function: the path
	// past the call is the call's own
	runs := map[string]any{"via": "invokes the callback", "family": "callback-entry", "adj": "out",
		"edge": map[string]any{"aux": []string{"Now", "Each", "Maybe"}}, "inLanes": []string{"value", "after"}, "lane": "after"}
	if cut != nil {
		runs["from"] = map[string]any{"not": "@cut"}
	}
	rules = append(rules, runs)
	breaks := slices.Concat(target.breaks(match, nil), []any{cflow}, unknownLocks, passed)
	if cut != nil {
		breaks = append(breaks, cutBy.breaks(cut, nil, "may")...)
	} else {
		lanes = lanes[:2]
	}
	return withAssume(map[string]any{"ask": "follow", "direction": "forward", "matchSites": true, "claim": "some-path",
		"lanes": lanes, "defs": defs, "rules": rules,
		"ends":   []any{map[string]any{"name": "target", "when": target.runs(match), "inLanes": []string{"after"}}},
		"breaks": breaks}, assume), unknown, nil
}

// withAssume states the assumptions the asker made (then's assume) on path question q: none by default.
func withAssume(q map[string]any, assume []string) map[string]any {
	q["ifReturns"], q["here"] = true, true
	if len(assume) > 0 {
		q["assume"] = assume
	}
	return q
}

// thenMatch is the operation predicate of a then target or cut: its callee, effect or op, and with same the object
// of the start it acts on (TASKS D5); with callee, the predicate holds of every call that runs it or may, which the
// askedCall tells apart.
func (e *Engine) thenMatch(ctx context.Context, a map[string]any) (map[string]any, askedCall, error) {
	var asked askedCall
	match := map[string]any{"kinds": []string{"value"}}
	if xs := listArg(a, "effect"); len(xs) > 0 {
		match["labels"] = xs
	}
	ops := listArg(a, "op")
	if len(ops) > 0 {
		match["ops"] = ops
	}
	if xs := listArg(a, "callee"); len(xs) > 0 {
		var err error
		if asked, err = e.askedCall(ctx, xs); err != nil {
			return nil, asked, err
		}
		match["name"] = asked.name
		if len(ops) == 0 { // op says itself what is asked: FuncRef, the places that name a function
			match["hasNot"] = []any{makesFunctionValue()}
		}
		if len(ops) == 0 || slices.ContainsFunc(ops, func(op string) bool { return slices.Contains(callOps, op) }) {
			asked.given = append(asked.given, givenOutside(map[string]any{"name": asked.name}))
		}
	}
	back, err := e.calledBack(ctx, match, asked.fns)
	if err != nil {
		return nil, asked, err
	}
	asked.given = append(asked.given, back...)
	if len(match) == 1 {
		return nil, asked, refuse("then takes callee, effect or op")
	}
	switch same := strArg(a, "same"); same {
	case "":
	case "Lock":
		if xs := listArg(a, "effect"); len(xs) == 0 || slices.ContainsFunc(xs, func(x string) bool { return x != "LockAcquire" && x != "LockRelease" }) {
			return nil, asked, refuse("same: Lock is about a lock taken or given back: it goes with effect: [LockAcquire] or [LockRelease]")
		}
		match["has"] = []any{actsOnLock(objectNodes(objectAnswer[same]))}
	default:
		in := objectAnswer[same]
		match["not"] = map[string]any{"hasNot": []any{subjectIn(objectNodes(in)), subjectIn(sharesObject(in))}}
	}
	return match, asked, nil
}

// asksSame reports whether claim a, or what ends its paths, asks for operations on the start's object of the kind.
func asksSame(a map[string]any, kind string) bool {
	b, _ := a["before"].(map[string]any)
	return strArg(a, "same") == kind || strArg(b, "same") == kind
}

// hasObject is, by the kind of object asked, the edge of an operation that has one. Nothing can be asked of a row's own object where it has
// none, such as a call of a plain function, or a lock of which it is not known which it is.
var hasObject = map[string]map[string]any{
	"Subject": {"family": "operand", "adj": "in", "edge": map[string]any{"aux": []string{"RoleBase", "RoleReceiver"}}},
	"Lock":    actsOnLock(nil),
}

// lockKnown refuses a claim about the lock of operation h where the graph does not know which that is.
func (e *Engine) lockKnown(ctx context.Context, h string, a map[string]any) error {
	if !asksSame(a, "Lock") {
		return nil
	}
	s, err := queryStep(objectQuestion("Lock"), []string{h}, false)
	if err != nil {
		return err
	}
	lock, err := e.rn.run(ctx, recipe{s})
	if err != nil {
		return err
	}
	if len(lock.Result) == 0 {
		return refuse("same: Lock: this operation takes or gives back no lock whose field or variable is known")
	}
	return nil
}

// lockUnknown are the breaks of a claim about the start's own lock at the operations that take, or as a asks give back, one of which it is
// not known which it is; match is the predicate of those that are the start's. A library's call that takes a lock of its own and gives it
// back is none.
func lockUnknown(a, match map[string]any) []any {
	if strArg(a, "same") != "Lock" {
		return nil
	}
	when := maps.Clone(match)
	delete(when, "has")
	when["hasNot"] = []any{actsOnLock(nil)}
	effects := listArg(a, "effect")
	if len(effects) == 1 {
		other := "LockRelease"
		if effects[0] == other {
			other = "LockAcquire"
		}
		when["not"] = map[string]any{"labels": []string{other}}
	}
	return []any{map[string]any{"kind": "alias_unknown", "reason": "InstanceNotDecided", "when": when, "farKey": "self", "far": "none_stored",
		"detail": "of the lock taken or given back here it is not known which field or variable holds it: whether it is the same one is not decided"}}
}

// thenAll is OpList.then: the claim decided for every row of the list at once, the rows grouped
// by their verdict, smallest group first. Each group is an answer of its own (its members).
func (e *Engine) thenAll(ctx context.Context, p *page, a map[string]any) (any, error) {
	if len(p.rows) == 0 {
		return []*obj{}, nil
	}
	for _, kind := range []string{"Subject", "Lock"} {
		if !asksSame(a, kind) {
			continue
		}
		without, listed, err := e.lacking(ctx, p, hasObject[kind])
		if err != nil {
			return nil, err
		}
		if without != nil { // no question of the same object can be asked of them: a group of their own, beside the others' verdicts
			if len(listed.rows) == 0 {
				return []*obj{without}, nil
			}
			rest, err := e.thenAll(ctx, listed, a)
			if err != nil {
				return nil, err
			}
			return append(rest.([]*obj), without), nil
		}
	}
	q, unknown, err := e.thenQuery(ctx, a)
	if err != nil {
		return nil, err
	}
	q["trajectories"] = query.GroupVerdict
	starts := make([]string, len(p.rows))
	listed := make(map[string]*query.Node, len(p.rows))
	for i, n := range p.rows {
		starts[i] = n.Handle
		listed[n.ID] = n
	}
	r, err := thenRecipe(q, starts, a)
	if err != nil {
		return nil, err
	}
	gs, _, err := e.answer(ctx, r, "Cohort")
	if err != nil {
		return nil, err
	}
	// the grouped answer keeps no gaps: they are those of the rows it leaves undecided, each asked alone (what a row's object is differs
	// from row to row, so no one question has them), once, when a group's are asked for; every group shows them
	var open []*query.Node
	var whole []*obj
	gaps := func(ctx context.Context) ([]*obj, error) {
		if whole != nil {
			return whole, nil
		}
		all, seen := []*obj{}, map[string]bool{}
		for _, n := range open {
			own, err := e.thenGaps(ctx, n.Handle, a)
			if err != nil {
				return nil, fmt.Errorf("gql: the gaps of the list's verdicts: %w", err)
			}
			for _, g := range own {
				key := fmt.Sprint(g.vals["kind"], g.vals["reason"], g.vals["at"], g.vals["place"])
				if !seen[key] {
					seen[key] = true
					all = append(all, g)
				}
			}
		}
		whole = all
		return whole, nil
	}
	out := []*obj{}
	for _, g := range gs.results() {
		var members []*query.Node
		for _, ed := range gs.Edges {
			if m, ok := gs.byID[ed.To]; ok && ed.From == g.ID && ed.Family == query.FamilyMember {
				if ln, ok := listed[m.ID]; ok {
					m = ln
				}
				members = append(members, m)
			}
		}
		key := attr(g, query.GroupAttrKey)
		c := newObj("Cohort")
		c.vals["key"], c.vals["count"] = outcome(key), len(members)
		c.vals["assumed"] = append([]string{}, listArg(a, "assume")...)
		c.vals["answer"] = e.sess.add(r.then(step{Do: doMembers, Args: []int{len(r) - 1}, Key: key}), p.kind)
		if c.vals["exact"], err = groupExact(g); err != nil {
			return nil, err
		}
		holds, here := key == query.Holds, key == query.HereGroup(query.Holds) || key == query.HereGroup(query.Refuted)
		if key == query.Unresolved {
			open = members
		}
		c.lazy["rows"] = func(ctx context.Context, cl call) (any, error) {
			first, err := intArg(cl.args, "first", 5)
			if err != nil {
				return nil, err
			}
			var given map[string]*bool
			if holds && slices.Contains(cl.asks, "givenToIt") {
				if given, err = e.givenTo(ctx, members, a); err != nil {
					return nil, err
				}
				// first the rows whose value what is reached does not take, last those it is about
				rank := func(n *query.Node) int {
					switch g := given[n.ID]; {
					case g == nil:
						return 1
					case *g:
						return 2
					}
					return 0
				}
				members = slices.Clone(members)
				slices.SortStableFunc(members, func(a, b *query.Node) int { return rank(a) - rank(b) })
			}
			shown := members[:min(max(first, 0), len(members))]
			rows := make([]*obj, len(shown))
			for i, n := range shown {
				r := newObj("CohortRow")
				r.vals["place"], r.vals["name"] = place(n), e.short(strings.SplitN(n.Name, ":", 2)[0])
				r.vals["source"] = nilIfEmpty(e.source(n.File, n.Line))
				// the row's own witness, asked when one of the two is: the path to the matching operation (Holds),
				// or the path that escapes
				var asked *trail
				witness := func(ctx context.Context) (*trail, error) {
					if asked == nil {
						t, err := e.thenTrail(ctx, n.Handle, a)
						if err != nil {
							return nil, err
						}
						asked = &t
					}
					return asked, nil
				}
				r.lazy["path"] = func(ctx context.Context, _ call) (any, error) {
					t, err := witness(ctx)
					if err != nil {
						return nil, err
					}
					return t.places, nil
				}
				r.lazy["gaps"] = func(ctx context.Context, _ call) (any, error) { return e.thenGaps(ctx, n.Handle, a) }
				r.lazy["onlyOtherModules"] = func(ctx context.Context, _ call) (any, error) {
					if !here {
						return nil, nil
					}
					return e.thenModules(ctx, n.Handle, a)
				}
				r.vals["givenToIt"] = nil
				if g := given[n.ID]; g != nil {
					r.vals["givenToIt"] = *g
				}
				r.lazy["ends"] = func(ctx context.Context, _ call) (any, error) {
					if !holds { // no operation matched: there is no end to find
						return []string{}, nil
					}
					t, err := witness(ctx)
					if err != nil {
						return nil, err
					}
					ends := []string{}
					for _, end := range t.ends {
						if end.Line > 0 {
							ends = append(ends, e.placeAndSource(end))
						}
					}
					return ends, nil
				}
				r.lazy["reached"] = func(ctx context.Context, _ call) (any, error) {
					if !holds {
						return nil, nil
					}
					t, err := witness(ctx)
					if err != nil || t.end == nil || t.end.Line == 0 {
						return nil, err
					}
					return e.placeAndSource(t.end), nil
				}
				rows[i] = r
			}
			return rows, nil
		}
		c.lazy["gaps"] = func(ctx context.Context, _ call) (any, error) { return gaps(ctx) }
		if len(unknown) > 0 {
			addGaps(c, unknown)
		}
		out = append(out, c)
	}
	return out, nil
}

// thenGaps are the gaps of the then claim a asked from operation h alone: where its paths go on into what is not known.
func (e *Engine) thenGaps(ctx context.Context, h string, a map[string]any) ([]*obj, error) {
	q, _, err := e.thenQuery(ctx, a) // what is not known of the question itself, each group says
	if err != nil {
		return nil, err
	}
	r, err := thenRecipe(q, []string{h}, a)
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, r)
	if err != nil {
		return nil, err
	}
	return e.gapsOf(r, wrap(s)), nil
}

// thenModules are the types at which alone another module could change the claim of a from the operation of handle h.
func (e *Engine) thenModules(ctx context.Context, h string, a map[string]any) (any, error) {
	v, err := e.then(ctx, h, a)
	if err != nil {
		return nil, err
	}
	o, _ := v.(*obj)
	if o == nil {
		return nil, nil
	}
	return o.vals["onlyOtherModules"], nil
}

// placeAndSource is where n is written, and its line where the checkout is at hand.
func (e *Engine) placeAndSource(n *query.Node) string {
	at := place(n)
	if src := e.source(n.File, n.Line); src != "" {
		at += "  | " + src
	}
	return at
}

// thenTrail is the first witness of the then claim a asked from operation h alone: the node its trajectory ends at
// and the places on it, in source order, and the end of every other; no places when no trajectory decided the claim.
func (e *Engine) thenTrail(ctx context.Context, h string, a map[string]any) (trail, error) {
	out := trail{places: []string{}}
	q, _, err := e.thenQuery(ctx, a) // the verdict has the gaps
	if err != nil {
		return out, err
	}
	r, err := thenRecipe(q, []string{h}, a)
	if err != nil {
		return out, err
	}
	s, err := e.rn.run(ctx, r)
	if err != nil {
		return out, err
	}
	if s.Verdict == nil || len(s.Verdict.Witness) == 0 {
		return out, nil
	}
	w := wrap(s)
	for i, gid := range s.Verdict.Witness {
		if g, ok := w.byID[gid]; ok {
			end := w.byID[attr(g, "trajectoryEnd")]
			if i == 0 {
				out.end = end
			}
			if end != nil {
				out.ends = append(out.ends, end)
			}
		}
	}
	sort.SliceStable(out.ends, func(i, j int) bool { return placeLess(place(out.ends[i]), place(out.ends[j])) })
	seen := map[string]bool{}
	for _, id := range s.Verdict.Way {
		if m, ok := w.byID[id]; ok && m.Line > 0 && !seen[place(m)] {
			seen[place(m)] = true
			out.places = append(out.places, place(m))
		}
	}
	sort.Slice(out.places, func(i, j int) bool { return placeLess(out.places[i], out.places[j]) })
	return out, nil
}

// givenTo tells, by id, of each of rows whether its value, or something made from it, is given to an operation that claim a asks for: as an
// argument, or as what it is called on. nil: not known. All rows are asked at once.
func (e *Engine) givenTo(ctx context.Context, rows []*query.Node, a map[string]any) (map[string]*bool, error) {
	match, asked, err := e.thenMatch(ctx, a)
	if err != nil {
		return nil, err
	}
	handles, tests := make([]string, len(rows)), false
	for i, n := range rows {
		handles[i] = n.Handle
		tests = tests || attr(n, "fileClass") == "Test"
	}
	values, starts, err := e.valuesOfAll(ctx, rows, handles)
	if err != nil {
		return nil, err
	}
	taken := map[string]any{"kinds": []string{"value"}, "has": []any{map[string]any{"family": "operand", "adj": "out",
		"edge": map[string]any{"aux": []string{"RoleArg", "RoleReceiver"}}, "to": asked.runs(match)}}}
	q := wholeFlow(map[string]any{"ask": "follow", "extends": "reach", "ends+": []any{map[string]any{"name": "target", "when": taken}},
		"trajectories": "cohort:target"}, "whether what each row gives is given to what is asked")
	st, err := queryStep(q, starts, tests)
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	is := map[string]bool{} // by the value's node: absent, not known
	for _, g := range wrap(s).results() {
		key := attr(g, query.GroupAttrKey)
		if key != "target" && key != query.CohortNone {
			continue
		}
		for _, ed := range s.Edges {
			if ed.From == g.ID && ed.Family == query.FamilyMember {
				is[ed.To] = key == "target"
			}
		}
	}
	out := map[string]*bool{}
	for _, n := range rows {
		given, known := false, true
		for _, v := range values[n.ID] {
			g, ok := is[v]
			given, known = given || g, known && ok
		}
		if given || known {
			out[n.ID] = &given
		}
	}
	return out, nil
}

// valuesOfAll is valuesOf for all rows at once: by row the nodes that hold its value, and the handles of all of those.
func (e *Engine) valuesOfAll(ctx context.Context, rows []*query.Node, handles []string) (map[string][]string, []string, error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: handles, Family: "operand", Dir: query.Forward}})
	if err != nil {
		return nil, nil, err
	}
	extract := map[string]string{} // the handle of an operation that takes one result of a call, by node
	for i := range s.Nodes {
		if n := &s.Nodes[i]; attr(n, "op") == "Extract" {
			extract[n.ID] = n.Handle
		}
	}
	values := map[string][]string{}
	var starts []string
	for _, n := range rows {
		if slices.Contains(callOps, attr(n, "op")) {
			for _, ed := range s.Edges {
				if h, ok := extract[ed.To]; ok && ed.From == n.ID && !slices.Contains(values[n.ID], ed.To) {
					values[n.ID] = append(values[n.ID], ed.To)
					starts = append(starts, h)
				}
			}
		}
		if len(values[n.ID]) == 0 {
			values[n.ID] = []string{n.ID}
			starts = append(starts, n.Handle)
		}
	}
	return values, starts, nil
}

// comingThere are the functions from which calls come to the operations it starts at. A function that is a value is gone back from to where it is
// called by its name and to where it is made, and not to all code that runs what it is given: that would be every user of such code. A function
// that runs one which an object holds since earlier is therefore not among them.
func comingThere() map[string]any {
	callable := func(more map[string]any) map[string]any {
		maps.Copy(more, map[string]any{"kinds": []string{"callable"}})
		return more
	}
	value := map[string]any{"kinds": []string{"value"}}
	return map[string]any{"ask": "follow", "direction": "backward", "resultsOnly": true, "startsAsOne": true,
		"rules": []any{
			map[string]any{"via": "is in", "family": "owns", "adj": "in", "from": value, "to": callable(map[string]any{})},
			map[string]any{"via": "called at", "family": "link", "adj": "in", "from": callable(map[string]any{}), "to": value,
				"edge": map[string]any{"kinds": callEdgeKinds, "auxNone": []string{"Creation"}}},
			map[string]any{"via": "made at", "family": "link", "adj": "in", "from": callable(map[string]any{"repo": "yes"}), "to": value,
				"edge": map[string]any{"kinds": callEdgeKinds, "auxAll": []string{"Creation"}}},
			map[string]any{"via": "one that a dispatch runs", "family": "call", "adj": "in",
				"from": callable(map[string]any{"repo": "yes", "not": map[string]any{"callableKind": []string{"Closure"}}}), "to": callable(map[string]any{"repo": "no"})},
		},
		"ends": []any{map[string]any{"name": "called", "when": callable(map[string]any{"repo": "yes"})}}}
}

// calledBack are the calls into code outside that are handed an object or a function of the program of which something comes to an operation
// that match holds of: a set may call hashCode of what it holds, a sort its comparator, and whether it does is not known. The functions
// that come there are asked once for each match.
func (e *Engine) calledBack(ctx context.Context, match, fns map[string]any) ([]map[string]any, error) {
	kind, w := "callable", map[string]any{"name": fns}
	if fns == nil { // the operations by what they do: whose object one acts on is not known of what is run there
		kind, w = "value", map[string]any{}
		if match["labels"] == nil {
			return nil, nil // an operation that most functions have (a round of a loop, a write): that one of them may run says nothing
		}
		for _, k := range []string{"labels", "ops"} {
			if v, ok := match[k]; ok {
				w[k] = v
			}
		}
	}
	text := fmt.Sprint(w)
	keys, ok := e.comingTo[text]
	if !ok {
		at, err := findStep([]string{kind}, w)
		if err != nil {
			return nil, err
		}
		q := comingThere()
		walk, err := queryStep(q, nil, false)
		if err != nil {
			return nil, err
		}
		walk.Do, walk.Args = doFrom, []int{0}
		r := recipe{at, walk}
		if fns != nil { // the functions asked may themselves be what is run
			r = append(r, step{Do: string(query.AskUnion), Args: []int{1, 0}})
		}
		from, err := e.found(ctx, r)
		if err != nil {
			return nil, fmt.Errorf("gql: the functions that come to what is asked: %w", err)
		}
		keys = []string{}
		for _, f := range from {
			if k := attr(f, "stableKey"); k != "" {
				keys = append(keys, k)
			}
		}
		if e.comingTo == nil {
			e.comingTo = map[string][]string{}
		}
		e.comingTo[text] = keys
	}
	if len(keys) == 0 {
		return nil, nil
	}
	return []map[string]any{{"kinds": []string{"value"}, "ops": append([]string{"Convert"}, callOps...), "calledBack": keys}}, nil
}
