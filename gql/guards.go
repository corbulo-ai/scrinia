package gql

import (
	"cmp"
	"context"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// guards are the conditions on the paths to a function or an operation: the stored guards follow
// from the handle, climbing from an operation to its function and through every caller. A kind narrows them by an intersect with a find of the conditions whose branch block tests
// that kind. The rows' blocks, polarities and distances are read from the follow's own edges.
func (e *Engine) guards(ctx context.Context, h, kind string, subject boundsSubject) (any, error) {
	s, err := queryStep(map[string]any{"ask": "follow", "extends": "guards", "rules+": []any{climb}}, []string{h}, false)
	if err != nil {
		return nil, err
	}
	r := recipe{s}
	if kind == "Bounds" && subject != subjectNone {
		k, constant, err := e.constIndex(ctx, h, subject)
		if err != nil {
			return nil, err
		}
		if constant {
			r, err = constBoundsGuards(h, k)
		} else {
			r, err = boundsGuards(s, h, subject)
		}
		if err != nil {
			return nil, err
		}
	} else if kind == "Bounds" && subject == subjectNone {
		return nil, refuse("guards kind Bounds tests the length of an indexed or sliced value or an allocation's size: this operation has none")
	} else if pred, ok := guardKind[kind]; ok {
		f, err := findStep([]string{"value"}, when{"repo": "yes", "has": []any{conditionOf(pred)}})
		if err != nil {
			return nil, err
		}
		r = combined(query.AskIntersect, r, recipe{f})
	} else if kind != "" && kind != "Any" {
		return nil, refuse("guards kind %s: the kinds are Bounds, Nil, Error and Any", kind)
	}
	top, id, err := e.answer(ctx, r, "Condition")
	if err != nil {
		return nil, err
	}
	follow, err := e.rn.run(ctx, recipe{s})
	if err != nil {
		return nil, err
	}
	m := wrap(&query.Section{Query: top.Query, Complete: top.Complete, Nodes: follow.Nodes, Edges: follow.Edges, Breaks: top.Breaks})
	rows := make([]*query.Node, 0, len(top.Result))
	for _, n := range top.results() {
		if mn, ok := m.byID[n.ID]; ok {
			rows = append(rows, mn)
		}
	}
	dist, calls := callDistances(follow), guardedCalls(follow)
	// the nearest first: a write everything reaches has thousands, and its own function's would stand anywhere among them
	slices.SortStableFunc(rows, func(a, b *query.Node) int { return cmp.Compare(dist[a.ID], dist[b.ID]) })
	row := func(n *query.Node, s *section) *obj {
		o := e.conditionRow(n, s)
		o.vals["distance"] = dist[n.ID]
		rows := make([]*obj, 0, len(calls[n.ID]))
		sides := map[bool]bool{}
		for _, c := range calls[n.ID] {
			g := newObj("GuardedCall")
			g.vals["call"], g.vals["when"] = e.opRow(m.byID[c.call], m), c.when
			rows = append(rows, g)
			sides[c.when] = true
		}
		o.vals["calls"] = rows
		if len(sides) > 1 {
			o.vals["when"] = nil // a call on each side: no one side is the guard's
		}
		return o
	}
	return e.pageOf(&page{id: id, kind: "Condition", recipe: r, sec: m, rows: rows, row: row, groupable: true}), nil
}

// guardedCall is a call a caller's condition decides, and the side of the condition it is on.
type guardedCall struct {
	call string
	when bool
}

// guardedCalls are, for each condition of a guards follow, the calls it decides, read from the follow's edges: a call
// climbed to, its block, a branch guarding that block, the condition the branch tests. In the order the edges come.
func guardedCalls(s *query.Section) map[string][]guardedCall {
	climbed := map[string]bool{}
	inBlock, tests := map[string][]string{}, map[string][]string{}
	for _, ed := range s.Edges {
		switch ed.Kind {
		case "calls", "called through the value at":
			climbed[ed.To] = true
		case "in block":
			inBlock[ed.To] = append(inBlock[ed.To], ed.From)
		case "condition":
			tests[ed.From] = append(tests[ed.From], ed.To)
		}
	}
	out := map[string][]guardedCall{}
	seen := map[string]map[guardedCall]bool{}
	for _, ed := range s.Edges {
		if ed.Kind != "guarded by" {
			continue
		}
		for _, v := range inBlock[ed.From] {
			if !climbed[v] {
				continue
			}
			c := guardedCall{call: v, when: ed.EdgeKind != "CFalse"}
			for _, t := range tests[ed.To] {
				if seen[t] == nil {
					seen[t] = map[guardedCall]bool{}
				}
				if !seen[t][c] {
					seen[t][c] = true
					out[t] = append(out[t], c)
				}
			}
		}
	}
	return out
}

// callDistances are, for each node of a guards follow, the fewest call hops from the follow's start to it (0: in the
// start's own function, on the way to it), read from the follow's edges: a call (direct, or through a function value) is one hop, every
// other edge none. Only along the steps the follow took: a condition of the start's own function that decides a call leading
// back to it is as far as that way is long. The section names its starts by node id.
func callDistances(s *query.Section) map[string]int {
	start := map[string]bool{}
	for _, h := range s.Query.Starts {
		start[h] = true
	}
	adj := map[string][]query.Edge{}
	for _, ed := range s.Edges {
		adj[ed.From] = append(adj[ed.From], ed)
	}
	dist := map[string]int{}
	var queue []string
	for _, n := range s.Nodes {
		if start[n.ID] || start[n.Handle] {
			dist[n.ID] = 0
			queue = append(queue, n.ID)
		}
	}
	// 0-1 breadth-first: a free edge's far node goes to the front, a call hop's to the back
	for len(queue) > 0 {
		id := queue[0]
		queue = queue[1:]
		for _, ed := range adj[id] {
			far := ed.To
			w := 0
			if ed.Kind == "calls" || ed.Kind == "called through the value at" {
				w = 1
			}
			if d, ok := dist[far]; ok && d <= dist[id]+w {
				continue
			}
			dist[far] = dist[id] + w
			if w == 0 {
				queue = append([]string{far}, queue...)
			} else {
				queue = append(queue, far)
			}
		}
	}
	return dist
}

// MiddlewareGuard is the ConditionKind of a guard that is no condition: a function in front of a route.
const MiddlewareGuard = "Middleware"

// conditionRow is one guard of a guards answer: the condition, the kind its branch block tests, and the branch the
// guarded code is on relative to the condition as written in the source. A
// middleware end is a guard too: the function in front of the route.
func (e *Engine) conditionRow(n *query.Node, s *section) *obj {
	o := newObj("Condition")
	o.vals["place"] = place(n)
	o.vals["source"] = nilIfEmpty(e.source(n.File, n.Line))
	o.vals["literal"] = nilIfEmpty(attr(n, "lit"))
	if end := orDefault(attr(n, "end"), "condition"); end != "condition" {
		// the one guard that is no condition is a middleware end; any other end is no kind the schema names
		o.lazy["kind"] = func(context.Context, call) (any, error) {
			if !strings.Contains(end, "middleware") {
				return nil, defect("guard end %q of %s is no ConditionKind", end, n.ID)
			}
			return MiddlewareGuard, nil
		}
		o.vals["tests"], o.vals["when"], o.vals["literal"] = []*obj{}, true, e.short(n.Name)
		o.vals["operator"] = nil
		e.guardConditionFields(o, n, nil)
		return o
	}
	var block *query.Node
	for _, ed := range s.Edges {
		if ed.To == n.ID && ed.Kind == "condition" {
			block = s.byID[ed.From]
			break
		}
	}
	kind, when := "Untyped", true
	if block != nil {
		neg := false
		var ks []string
		for _, p := range attrs(block, "pred") {
			if p == "Not" {
				neg = true
				continue
			}
			ks = append(ks, p)
		}
		switch {
		case len(ks) > 0:
			kind = ks[0]
		case neg:
			kind = "Not"
		}
		for _, ed := range s.Edges {
			if ed.To == block.ID && ed.Kind == "guarded by" {
				when = ed.EdgeKind != "CFalse"
				break
			}
		}
	}
	o.vals["kind"] = kind
	o.vals["when"] = when
	o.vals["tests"] = []*obj{e.opRow(n, s)}
	o.vals["operator"] = nil
	if block != nil {
		// the comparison the branch tests, as its stored predicate states it (a negation's operand: the condition as
		// written is the comparison, `when` says which side): its operator, and the constant it compares with
		bh, lit := block.Handle, o.vals["literal"]
		delete(o.vals, "operator")
		delete(o.vals, "literal")
		test := func(ctx context.Context) (*query.Node, error) { return e.branchTest(ctx, bh) }
		o.lazy["operator"] = func(ctx context.Context, _ call) (any, error) {
			p, err := test(ctx)
			if err != nil || p == nil {
				return nil, err
			}
			return nilIfEmpty(attr(p, "predOp")), nil
		}
		o.lazy["literal"] = func(ctx context.Context, _ call) (any, error) {
			p, err := test(ctx)
			if err != nil {
				return nil, err
			}
			if p != nil && attr(p, "lit") != "" {
				return attr(p, "lit"), nil
			}
			return lit, nil
		}
	}
	e.guardConditionFields(o, n, block)
	return o
}

// branchTest is the root test of branch block h's stored predicate, below any negation; nil when the block has none.
func (e *Engine) branchTest(ctx context.Context, h string) (*query.Node, error) {
	for seen := map[string]bool{}; !seen[h]; {
		seen[h] = true
		s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: "pred", Dir: query.Forward}})
		if err != nil {
			return nil, err
		}
		var root *query.Node
		for i := range s.Nodes {
			if n := &s.Nodes[i]; n.Kind == query.NodePred && n.Handle != h {
				if root != nil {
					return nil, defect("branch %s holds predicate rows %s and %s below it", h, root.ID, n.ID)
				}
				root = n
			}
		}
		if root == nil || attr(root, "pred") != "Not" {
			return root, nil
		}
		h = root.Handle
	}
	return nil, defect("predicate %s is below itself", h)
}

// guardConditionFields answers a guard's Condition fields from its branch's root condition (the predicate tree the
// branch block decides by): its id, operands, children and branch (operator and literal are the comparison's, below
// any negation: conditionRow). A guard whose block holds no predicate row is the tested value alone: its id is the
// value's, it has no operands or children, and no branch.
func (e *Engine) guardConditionFields(o *obj, n, block *query.Node) {
	root := func(ctx context.Context) (*obj, error) {
		if block == nil {
			return nil, nil
		}
		rows, err := e.slotted(ctx, block.Handle, "pred", query.Forward, query.NodePred, e.predicateRow)
		if err != nil || len(rows) == 0 {
			return nil, err
		}
		return rows[0], nil
	}
	field := func(name string, none any) {
		o.lazy[name] = func(ctx context.Context, c call) (any, error) {
			r, err := root(ctx)
			if err != nil || r == nil {
				return none, err
			}
			if v, ok := r.vals[name]; ok {
				return v, nil
			}
			return r.lazy[name](ctx, c)
		}
	}
	field("id", n.ID)
	field("operands", []*obj{})
	field("children", []*obj{})
	field("branch", (*obj)(nil))
}

// boundsSubject is what a Bounds guard of an operation tests: the length of the value it indexes or slices, or the
// size it allocates; a function's Bounds guards are its length comparisons (subjectFunction).
type boundsSubject uint8

const (
	subjectNone     boundsSubject = iota // an operation with no length or size to check
	subjectLength                        // an index or a slice: the length of operand 0
	subjectSize                          // an allocation: its size, operand 0
	subjectFunction                      // a function: any length comparison on its paths
)

// opSubject is the Bounds subject of an operation by what it may panic on.
func opSubject(n *query.Node) boundsSubject {
	ps := attrs(n, "mayPanic")
	switch {
	case hasValue(ps, "IndexRange"), hasValue(ps, "SliceRange"):
		return subjectLength
	case hasValue(ps, "MakeSize"):
		return subjectSize
	}
	return subjectNone
}

// boundsGuards are the guards of operation h that check its subject: the guards trajectory
// intersected with the conditions comparing the subject, a use whose definition is a node of the lineage of the
// value that decides whether h fails (the stored origins from that operand, through parameters into callers): len(use) for an
// index or a slice, the use itself for an allocation's size. A length check of another value is no Bounds guard.
func boundsGuards(g step, h string, subject boundsSubject) (recipe, error) {
	if subject == subjectFunction {
		f, err := findStep([]string{"value"}, when{"repo": "yes", "has": []any{conditionOf(guardKind["Bounds"])}})
		if err != nil {
			return nil, err
		}
		return combined(query.AskIntersect, recipe{g}, recipe{f}), nil
	}
	lin, err := subjectLineage([]string{h})
	if err != nil {
		return nil, err
	}
	r := recipe{g, lin}
	var parts []int
	for _, use := range lineageUses(map[string]any{"answer": "lineage", "over": "nodes"}) {
		tested := use
		if subject == subjectLength {
			tested = lengthOf(use)
		}
		c, err := findStep([]string{"value"}, when{"repo": "yes", "has": []any{conditionOf(testingBlock(nil, tested))}})
		if err != nil {
			return nil, err
		}
		c.In = map[string]int{"lineage": 1}
		parts = append(parts, len(r))
		r = append(r, c)
	}
	r = append(r, step{Do: string(query.AskUnion), Args: parts})
	return append(r, step{Do: string(query.AskIntersect), Args: []int{0, len(r) - 1}}), nil
}

// constIndex is the constant an index operation indexes at (operand 1 an integer literal), read off its operand
// edges; ok false for any other operation or index.
func (e *Engine) constIndex(ctx context.Context, h string, subject boundsSubject) (k uint64, ok bool, err error) {
	if subject != subjectLength {
		return 0, false, nil
	}
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: "operand", Dir: query.Backward}})
	if err != nil {
		return 0, false, err
	}
	w := wrap(s)
	for _, ed := range s.Edges {
		if !ed.HasSlot || ed.Slot != 1 {
			continue
		}
		for _, id := range []string{ed.From, ed.To} {
			if n, found := w.byID[id]; found && n.Handle != h && attr(n, "op") == "Literal" {
				if v, err := strconv.ParseUint(attr(n, "lit"), 10, 32); err == nil {
					return v, true, nil
				}
			}
		}
	}
	return 0, false, nil
}

// constBoundsGuards are the Bounds guards of an index at constant k: one follow, the
// guards trajectory ended at a condition comparing len(u), u a use defined on the indexed value's lineage, reached
// on a side of its branch that leaves at least k+1 (lenTrue or lenFalse, derive's), keeping those ends alone. A
// check leaving fewer (len(b) > 3 before b[4]) is no guard.
func constBoundsGuards(h string, k uint64) (recipe, error) {
	lin, err := subjectLineage([]string{h})
	if err != nil {
		return nil, err
	}
	// a row a side of the branch implies (its root, or a clause of a short circuit: `a && len(p) == 1`, the pred-implied
	// slot 2×side + the row's value) comparing the length with a bound that leaves at least k+1 where it holds that value
	implied := func(tested map[string]any, slot uint32, bound string) map[string]any {
		row := map[string]any{"kinds": []string{"pred"}, bound: map[string]any{"ge": k + 1}, "has": []any{tested}}
		return map[string]any{"family": "pred-implied", "adj": "out", "edge": map[string]any{"slot": []uint32{slot}}, "to": row}
	}
	var ends []any
	for _, use := range lineageUses(map[string]any{"answer": "lineage", "over": "nodes"}) {
		tested := map[string]any{"family": "pred-operand", "adj": "out", "to": lengthOf(use)}
		end := func(lane string, slot uint32, bound string) map[string]any {
			block := map[string]any{"kinds": []string{"block"}, "has": []any{implied(tested, slot, bound)}}
			return map[string]any{"name": "target", "inLanes": []string{lane},
				"when": map[string]any{"kinds": []string{"value"}, "has": []any{conditionOf(block)}}}
		}
		ends = append(ends, end("guard-true", 3, "lenTrue"), end("guard-true", 2, "lenFalse"),
			end("guard-false", 1, "lenTrue"), end("guard-false", 0, "lenFalse"))
	}
	g, err := queryStep(map[string]any{"ask": "follow", "extends": "guards", "rules+": []any{climb},
		"ends+": ends, "keepEnds": []string{"target"}}, []string{h}, false)
	if err != nil {
		return nil, err
	}
	g.In = map[string]int{"lineage": 0}
	return recipe{lin, g}, nil
}
