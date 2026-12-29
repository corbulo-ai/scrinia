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
		return []any{map[string]any{"use": "cflow-rules", "set": in}, map[string]any{"use": "cflow-return", "set": out},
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
	if len(target.may)+len(cutBy.may) == 0 {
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
	breaks := append(target.breaks(match, nil), cflow)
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
			asked.given = append(asked.given, givenOutside(asked.name))
		}
	}
	if len(match) == 1 {
		return nil, asked, refuse("then takes callee, effect or op")
	}
	if same := strArg(a, "same"); same != "" {
		in := objectAnswer[same]
		match["not"] = map[string]any{"hasNot": []any{subjectIn(objectNodes(in)), subjectIn(sharesObject(in))}}
	}
	return match, asked, nil
}

// asksSubject reports whether claim a, or what ends its paths, asks for operations on the start's subject.
func asksSubject(a map[string]any) bool {
	b, _ := a["before"].(map[string]any)
	return strArg(a, "same") == "Subject" || strArg(b, "same") == "Subject"
}

// withoutSubject is the group of the rows of p that act on no object, such as a call of a plain function, and p with the others
// alone; nil when every row has one.
func (e *Engine) withoutSubject(ctx context.Context, p *page) (*obj, *page, error) {
	return e.lacking(ctx, p, map[string]any{"family": "operand", "adj": "in", "edge": map[string]any{"aux": []string{"RoleBase", "RoleReceiver"}}})
}

// thenAll is OpList.then: the claim decided for every row of the list at once, the rows grouped
// by their verdict, smallest group first. Each group is an answer of its own (its members).
func (e *Engine) thenAll(ctx context.Context, p *page, a map[string]any) (any, error) {
	if len(p.rows) == 0 {
		return []*obj{}, nil
	}
	if asksSubject(a) {
		without, listed, err := e.withoutSubject(ctx, p)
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
		holds := key == query.Holds
		if key == query.Unresolved {
			open = members
		}
		c.lazy["rows"] = func(ctx context.Context, cl call) (any, error) {
			first, err := intArg(cl.args, "first", 5)
			if err != nil {
				return nil, err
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
