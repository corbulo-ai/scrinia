package gql

import (
	"github.com/corbulo-ai/scrinia/internal/query"
)

// unguarded is ops(unguardedBy: kind) over population r: the rows no guard of the kind covers, decided for every row
// at once and nothing in Go. For Bounds and Nil a guard must test the row's own subject (subjectPart). Error and Any
// test no subject: a guards cohort ended at a condition of the kind, whose none cohort is the answer (rows a path
// reaches with no such guard and no gap). Rows whose paths cross a gap are in the incomplete cohort: not listed, and
// the answer says where.
func unguarded(r recipe, kind string) (recipe, error) {
	switch kind {
	case "Bounds":
		length, err := subjectPart(r, []string{"IndexRange", "SliceRange"}, lengthOf, nil)
		if err != nil {
			return nil, err
		}
		size, err := subjectPart(r, []string{"MakeSize"}, itself, nil)
		if err != nil {
			return nil, err
		}
		return combined(query.AskUnion, length, size), nil
	case "Nil":
		return subjectPart(r, []string{"NilDeref"}, itself, guardKind["Nil"])
	case "Error", "Any":
		end := map[string]any{"kinds": []string{"value"}, "has": []any{conditionOf(map[string]any{"exits": []string{"Branch"}})}}
		if p, ok := guardKind[kind]; ok {
			end = map[string]any{"kinds": []string{"value"}, "has": []any{conditionOf(p)}}
		}
		g, err := queryStep(guardsCohort(end), nil, false)
		if err != nil {
			return nil, err
		}
		g.Do, g.Args, g.MembersOnly = doFrom, []int{len(r) - 1}, true // read only for the members no guard reaches
		return r.then(g, step{Do: doMembers, Args: []int{len(r)}, Key: query.CohortNone, Optional: true}), nil
	}
	return nil, refuse("unguardedBy %s: the kinds are Bounds, Nil, Error and Any", kind)
}

// subjectPart is the rows of r that may panic on one of panics, none of whose guards tests their own subject:
// tested makes the condition operand of a use of the row's lineage (the use itself, or its length), block the
// condition's branch block when the kind names one. A subject's lineage may be most of the program, and most rows are
// decided without theirs, so it is followed last, from the rows it decides:
//   - known: the rows whose guards trajectories cross no gap. A row crossing one is never listed: it is guarded, or
//     what guards it is not known, and the gap is the answer's;
//   - bare: of these, the rows no condition on any value of the subject's form (any length, any nil test) covers.
//     They are unguarded whatever their subject is;
//   - the rest: a guards follow ended at the conditions testing a use defined on that row's own lineage (a per-start
//     in over the lineage follow from the same rows); its none cohort is unguarded.
func subjectPart(r recipe, panics []string, tested func(map[string]any) map[string]any, block map[string]any) (recipe, error) {
	f, err := findStep([]string{"value"}, when{"repo": "yes", "mayPanic": panics})
	if err != nil {
		return nil, err
	}
	p := combined(query.AskIntersect, r, recipe{f})
	covered := func(use map[string]any) map[string]any {
		return map[string]any{"kinds": []string{"value"}, "has": []any{conditionOf(testingBlock(block, tested(use)))}}
	}
	// cohort appends the guards cohort of step from's rows ended at ends, and its none cohort's members: their position
	cohort := func(from int, in map[string]int, ends ...map[string]any) (int, error) {
		g, err := queryStep(guardsCohort(ends...), nil, false)
		if err != nil {
			return 0, err
		}
		g.Do, g.Args, g.In, g.MembersOnly = doFrom, []int{from}, in, len(in) == 0
		p = append(p, g, step{Do: doMembers, Args: []int{len(p)}, Key: query.CohortNone, Optional: true})
		return len(p) - 1, nil
	}
	known, err := cohort(len(p)-1, nil)
	if err != nil {
		return nil, err
	}
	bare, err := cohort(known, nil, covered(map[string]any{"kinds": []string{"value"}}))
	if err != nil {
		return nil, err
	}
	p = append(p, step{Do: string(query.AskMinus), Args: []int{known, bare}})
	rest := len(p) - 1
	lin, err := subjectLineage(nil)
	if err != nil {
		return nil, err
	}
	lin.Do, lin.Args, lin.EachStart = doFrom, []int{rest}, true
	p = append(p, lin)
	// a branch's condition testing the subject: never the row itself, which uses its subject too
	var ends []map[string]any
	for _, use := range lineageUses(map[string]any{"answer": "lineage", "over": "nodes", "per": "start"}) {
		ends = append(ends, covered(use))
	}
	other, err := cohort(rest, map[string]int{"lineage": len(p) - 1}, ends...)
	if err != nil {
		return nil, err
	}
	p = append(p, step{Do: string(query.AskMinus), Args: []int{rest, other}}) // the known rows guarded
	// taken from the known rows, not put together from bare and other: a minus carries the gaps of the rows known leaves
	// out, and is complete only where they have none
	return append(p, step{Do: string(query.AskMinus), Args: []int{known, len(p) - 1}}), nil
}

// subjectLineage is the lineage of the value that decides whether each start fails (the list indexed, the size a list is made with), as a guard's subject reads it: the stored
// origins, through parameters into callers, not past a library call's result. What a library call returns is a value
// of its own: a check of what the call was given (the text a list was decoded from) says nothing of its length, nor of
// it being nil. The result itself is on the lineage, so a check of it is a guard.
func subjectLineage(starts []string) (step, error) {
	return queryStep(map[string]any{"ask": "follow", "extends": "library-cut-origins", "startFailing": true}, starts, false)
}

// guardsCohort is the guards follow climbing through callers, ended at any of ends (target), its starts grouped by
// whether their paths reach it.
func guardsCohort(ends ...map[string]any) map[string]any {
	var es []any
	for _, e := range ends {
		es = append(es, map[string]any{"name": "target", "when": e})
	}
	return map[string]any{"ask": "follow", "extends": "guards", "rules+": []any{climb}, "ends+": es, "trajectories": "cohort:target"}
}

// lineageUses are the values that are the lineage's value (in: the answer named lineage), each a form of its own:
// a use whose definition is a node of the lineage; the address of a local whose definition is one (local-def: a
// Rust v.len() takes &v, a call take(&c) passes &c) — a parameter is its own definition, a Define or Assign defines
// the value it stores (derive's DefUse), so for those the stored value is the lineage's node.
func lineageUses(in map[string]any) []map[string]any {
	addr := func(def map[string]any) map[string]any {
		return map[string]any{"kinds": []string{"value"}, "ops": []string{"AddrLocal"},
			"has": []any{map[string]any{"family": "local-def", "adj": "in", "to": def}}}
	}
	return []map[string]any{
		{"kinds": []string{"value"}, "has": []any{map[string]any{"family": "def-use", "adj": "in", "to": map[string]any{"in": in}}}},
		addr(map[string]any{"in": in}),
		addr(map[string]any{"ops": []string{"Define", "Assign"}, "has": []any{map[string]any{"family": "operand", "adj": "in", "to": map[string]any{"in": in}}}}),
	}
}

// itself is the subject u as a condition tests it (a size, a nil value).
func itself(u map[string]any) map[string]any { return u }

// lengthOf is the length of what u is (len-of: a Len operation over it, or a library call whose rule guarantees its
// result is its operand's length: a Rust v.len()).
func lengthOf(u map[string]any) map[string]any {
	return map[string]any{"kinds": []string{"value"}, "has": []any{map[string]any{"family": "len-of", "adj": "out", "to": u}}}
}

// testingBlock is a branch block (of predicate block; nil: any branch) whose condition tests tested: a row one of its
// sides implies — its root, or a clause of a short circuit (`a && len(p) == 1`) — has tested as the value it tests
// or compares with.
func testingBlock(block, tested map[string]any) map[string]any {
	out := map[string]any{"exits": []string{"Branch"}}
	for k, v := range block {
		out[k] = v
	}
	row := map[string]any{"kinds": []string{"pred"}, "has": []any{map[string]any{"family": "pred-operand", "adj": "out", "to": tested}}}
	out["has"] = []any{map[string]any{"family": "pred-implied", "adj": "out", "to": row}}
	return out
}
