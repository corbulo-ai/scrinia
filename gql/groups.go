package gql

import (
	"context"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// groupKey maps a GroupKey of the schema to the engine's group key; kind depends on the row type.
var groupKey = map[string]string{"owner": query.GroupOwner, "file": query.GroupFile, "callee": query.GroupCallee,
	"op": "attr:opKind", "effect": "attr:labels", "mayPanic": "attr:mayPanic", "literal": "attr:lit",
	"entry": "attr:entryKind", "language": "attr:language", "unit": query.GroupUnit}

// functionGroupKeys are the keys a function row has.
var functionGroupKeys = map[string]bool{"file": true, "kind": true, "entry": true, "language": true, "unit": true, "role": true}

// groups is the engine's group of the list's answer by one key: one row per key with its count.
func (e *Engine) groups(ctx context.Context, p *page, by string) (any, error) {
	if !p.groupable {
		return nil, refuse("groups is not served on this list: its rows are one hop, not an answer")
	}
	if p.kind == "Function" && !functionGroupKeys[by] {
		// a function is no operation: it has no owner, callee or op of its own (functions(…){ groups(by: owner) }
		// answered one group "(none)")
		return nil, refuse("groups by %s: a function row has no %s; functions group by file, kind, entry, language, unit or role", by, by)
	}
	if by == "role" {
		key, ok := map[string]string{"Function": "attr:callableRole", "File": "attr:fileRole"}[p.kind]
		if !ok {
			return nil, refuse("groups by role: functions and files have roles; a %s row has none", p.kind)
		}
		return e.groupsBy(ctx, p, key)
	}
	key, ok := groupKey[by]
	if by == "operator" {
		key, ok = "attr:opSub", true
		if p.kind == "Condition" {
			key = "attr:predOp"
		}
	}
	if by == "kind" {
		key, ok = map[string]string{"Function": "attr:callableKind", "Condition": "attr:pred"}[p.kind]
		if !ok && p.kind == "Op" {
			key, ok = "attr:opKind", true // an operation's kind is its op
		}
		if !ok {
			return nil, refuse("groups by kind: functions, conditions and operations have a kind; a %s row has none", p.kind)
		}
	}
	if !ok {
		return nil, refuse("groups by %s: the keys are owner, file, callee, op, operator, effect, mayPanic, literal, entry, kind, language, unit, role", by)
	}
	return e.groupsBy(ctx, p, key)
}

// groupsBy is the engine's group of the list's answer by the engine key key.
func (e *Engine) groupsBy(ctx context.Context, p *page, key string) (any, error) {
	r := p.recipe.then(step{Do: doGroup, Args: []int{len(p.recipe) - 1}, Group: groupSpec(key)})
	s, err := e.rn.run(ctx, r)
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	out := []*obj{}
	// the group answer's breaks are every group's: a member whose key is not known could be in any group, so every
	// count is then a lower bound (memgraph group.go)
	gaps := func(context.Context, call) (any, error) { return e.gaps(w), nil }
	for _, n := range w.results() {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		g := newObj("Group")
		text := orDefault(orDefault(attr(n, "keyText"), attr(n, "key")), n.Name)
		if k, ok := entryKindOf(text); ok && key == "attr:entryKind" {
			text = k // the schema's name of the stored entry flag
		}
		g.vals["key"] = e.short(text)
		g.vals["answer"] = e.sess.add(r.then(step{Do: doMembers, Args: []int{len(r) - 1}, Key: attr(n, query.GroupAttrKey)}), p.kind)
		c, err := groupCount(n)
		if err != nil {
			return nil, err
		}
		g.vals["count"] = c
		if g.vals["exact"], err = groupExact(n); err != nil {
			return nil, err
		}
		g.lazy["gaps"] = gaps
		out = append(out, g)
	}
	return out, nil
}

// groupSpec groups an answer's result by key, the largest group first (a cohort key groups smallest first).
func groupSpec(key string) *query.GroupSpec {
	return &query.GroupSpec{By: key, Over: query.GroupOverResult, Order: query.GroupOrderCount, Direction: query.GroupDesc}
}

// groupCount is a group node's member count, which the engine always writes: a group without one is a defect.
func groupCount(n *query.Node) (int, error) {
	c, err := strconv.Atoi(attr(n, query.GroupAttrCount))
	if err != nil {
		return 0, defect("group %s has no count (%q)", n.ID, attr(n, query.GroupAttrCount))
	}
	return c, nil
}

// groupExact is whether a group node's count is exact (the engine's countExact, written with every count): a group
// without one is a defect.
func groupExact(n *query.Node) (bool, error) {
	switch v := attr(n, query.GroupAttrCountExact); v {
	case "yes":
		return true, nil
	case "no":
		return false, nil
	default:
		return false, defect("group %s has no countExact (%q)", n.ID, v)
	}
}
