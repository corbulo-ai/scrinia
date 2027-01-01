package gql

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// A function's control flow as stored: its blocks with their ops, the successor edges with the decision each
// is a side of, and the derived edges a return, a raise, a deferred call, a recovery and a call that never returns
// take (memgraph control_blocks.go, control_try.go). One follow from the function reads them (flowQuery); with keep,
// the engine's contract (query.Contract) reduces the answer to the blocks holding the kept operations; with ends, to
// the blocks that leave the function as well; with decisions, to the branching blocks as well.

// flowEdgeKinds are the control rows a flow holds: the successors and the derived exit routes, not control dependence.
var flowEdgeKinds = []string{"CNext", "CTrue", "CFalse", "CDefault", "CBack", "CBreak", "CContinue", "CGoto", "CFallthrough",
	"CSelectArm", "CReturn", "CPanic", "CCleanup", "CRecover", "CExit"}

// controlDependence is the one kind of control row that is no way from a block: it leads from a decision to what it decides.
const controlDependence = "CControlDep"

// FlowEdgeKinds are the values of FlowEdge.kind: what a reader outside the package checks against the control rows the
// index stores and the text of the schema.
func FlowEdgeKinds() []string { return append(slices.Clone(flowEdgeKinds), query.FlowMayRaise) }

// flowQuery is flowQueryOf the kinds a flow lists.
var flowQuery = flowQueryOf(flowEdgeKinds)

// flowQueryOf is the follow from a function to its flow: its blocks (owns), their control rows of the kinds listed, their
// ops (in-block), the conditions deciding them (pred, pred-operand) and the regions protecting them (try). A block with a
// way out of another kind is a break: a flow that left it out without a word would read as whole.
func flowQueryOf(listed []string) map[string]any {
	return map[string]any{"ask": "follow", "direction": "forward",
		"rules": []any{
			map[string]any{"via": "owns", "family": "owns", "adj": "out", "from": map[string]any{"kinds": []string{"callable"}},
				"to": map[string]any{"kinds": []string{"block"}}},
			map[string]any{"via": "flows to", "family": "control", "adj": "out", "from": map[string]any{"kinds": []string{"block", "callable"}},
				"edge": map[string]any{"kinds": listed}},
			map[string]any{"via": "holds", "family": "in-block", "adj": "in", "from": map[string]any{"kinds": []string{"block"}}},
			map[string]any{"via": "decided by", "family": "pred", "adj": "out", "from": map[string]any{"kinds": []string{"block", "pred"}}},
			map[string]any{"via": "tests", "family": "pred-operand", "adj": "out", "from": map[string]any{"kinds": []string{"pred"}}},
			map[string]any{"via": "protected by", "family": "try", "adj": "out", "from": map[string]any{"kinds": []string{"block"}}},
		},
		"ends": []any{map[string]any{"name": "block", "when": map[string]any{"kinds": []string{"block"}}}},
		"breaks": []any{
			map[string]any{"kind": "absent", "fromAttr": "deriveReason",
				"detail": "its derived facts are absent: its derived control rows (return, raise, cleanup, recovery, cut) and conditions are not stored",
				"when":   map[string]any{"kinds": []string{"callable"}, "deriveStatus": []string{"Absent"}}, "farKey": "self", "far": "none_stored"},
			map[string]any{"kind": "not_modelled", "reason": "InternalFailure",
				"detail": "control leaves it in a way of a kind that a flow does not list",
				"when": map[string]any{"kinds": []string{"block", "callable"}, "has": []any{map[string]any{"family": "control", "adj": "out",
					"edge": map[string]any{"notKinds": append(slices.Clone(listed), controlDependence)}}}}, "farKey": "self", "far": "none_stored"},
		},
	}
}

// flow answers Function.flow: the flow of the function (handle h, full name owner), reduced to the blocks holding
// the ops keep matches when it is given, to the blocks that leave the function when ends is, and to the branching
// blocks when decisions is.
func (e *Engine) flow(ctx context.Context, a map[string]any, owner, h string) (any, error) {
	fs, err := queryStep(flowQuery, []string{h}, false)
	if err != nil {
		return nil, err
	}
	r := recipe{fs}
	keep, kept := a["keep"].(map[string]any)
	ends, decisions := boolArg(a, "ends"), boolArg(a, "decisions")
	reduced := kept || ends || decisions
	var unresolved []*obj
	if reduced {
		if keep, unresolved, err = e.resolveCallees(ctx, keep); err != nil {
			return nil, err
		}
		var kr recipe
		w := when{"merge": "no"}
		names(w, nameOf("callable", "^"+regexp.QuoteMeta(owner)+"$"))
		criteria := 0
		for arg, pred := range map[string]string{"op": "ops", "effect": "labels", "mayPanic": "mayPanic"} {
			if xs := listArg(keep, arg); len(xs) > 0 {
				w[pred] = xs
				criteria++
			}
		}
		callee := listArg(keep, "callee")
		if len(callee) > 0 {
			maps.Copy(w, scope{}.calls(nameOf("callee", anyRegex(callee)))[0])
			criteria++
		}
		criteria += len(listArg(keep, "field"))
		switch {
		case criteria > 0:
			if kr, err = opsFind(w, listArg(keep, "field"), scope{}); err != nil {
				return nil, err
			}
		case !ends && !decisions:
			return nil, refuse("keep takes op, effect, callee, field or mayPanic")
		}
		// the blocks kept whatever they hold, by how control leaves them: the leaving blocks are the ones exits lists,
		// the branching ones those whose successors are the sides of a decision. A block is kept as a result of the
		// kept answer (query.Contract)
		var exits []string
		if ends {
			exits = append(exits, exitKinds...)
		}
		if decisions {
			exits = append(exits, branchingExits...)
		}
		if len(exits) > 0 {
			es, err := findStep([]string{"block"}, when{"exits": exits})
			if err != nil {
				return nil, err
			}
			if kr == nil {
				kr = recipe{es}
			} else {
				kr = combined(query.AskUnion, kr, recipe{es})
			}
		}
		r = r.with(kr)
		// the kept ops and blocks are found among the flow's own nodes (the answer's), not over the whole generation:
		// an on step reads the flow's nodes alone, so its cost and its breaks are the function's
		for i := 1; i < len(r); i++ {
			if r[i].Do == doQuery && len(r[i].Args) == 0 {
				r[i].Do, r[i].Args = doOn, []int{0}
			}
		}
		r = append(r, step{Do: doContract, Args: []int{0, len(r) - 1}})
		if len(callee) > 0 {
			set, name, err := scope{}.callSet(callee, false)
			if err != nil {
				return nil, err
			}
			r = among(set, name, r)
		}
	}
	s, id, err := e.answer(ctx, r, "Flow")
	if err != nil {
		return nil, err
	}
	o := newObj("Flow")
	o.vals["answer"] = id
	o.vals["reduced"] = reduced
	o.vals["complete"] = s.Complete
	o.vals["gaps"] = e.gaps(s)
	if len(unresolved) > 0 {
		addGaps(o, unresolved)
	}
	blocks := flowBlocks(s)
	o.vals["entry"] = (*obj)(nil)
	for _, n := range blocks {
		if attr(n, "blockIx") == "0" {
			o.vals["entry"] = e.blockRow(n, s)
		}
	}
	o.vals["blocks"] = e.pageOf(&page{id: id, kind: "Block", recipe: r, sec: s, rows: blocks, row: e.blockRow, groupable: true})
	o.lazy["edges"] = func(context.Context, call) (any, error) {
		rows, err := e.flowEdges(s, reduced)
		if err != nil {
			return nil, err
		}
		return e.flowEdgeList(s, id, rows), nil
	}
	return o, nil
}

// with is r followed by b, b's step positions shifted past r.
func (r recipe) with(b recipe) recipe {
	out := append(recipe{}, r...)
	for _, s := range b {
		s.Args = shift(s.Args, len(r))
		if s.In != nil {
			in := make(map[string]int, len(s.In))
			for name, k := range s.In {
				in[name] = k + len(r)
			}
			s.In = in
		}
		out = append(out, s)
	}
	return out
}

// flowBlocks are the answer's blocks in body order (the entry first, the exit join last).
func flowBlocks(s *section) []*query.Node {
	out := slices.Clone(s.results()) // the answer's own result list is shared: sorted as a copy
	slices.SortStableFunc(out, func(a, b *query.Node) int { return cmp.Compare(blockOrder(a), blockOrder(b)) })
	return out
}

// blockOrder is a block's index in its body; the exit join, which has none, after every block.
func blockOrder(n *query.Node) int {
	if i, err := strconv.Atoi(attr(n, "blockIx")); err == nil {
		return i
	}
	return int(^uint(0) >> 1)
}

// flowEdge is one row of Flow.edges or Block.succs: a stored control row, or a contracted one.
type flowEdge struct {
	ed      query.Edge
	from    *query.Node
	to      *query.Node // nil: a call (op) or the function (a raise leaving it)
	crossed []query.Crossed
}

// flowEdges are the answer's flow rows, ordered by their block, then cleanup order: a block's successors by
// position, its cleanup rows by the order they run in, then its return, raise, recovery and cut rows.
func (e *Engine) flowEdges(s *section, reduced bool) ([]flowEdge, error) {
	var out []flowEdge
	eds := s.Edges
	if !reduced {
		eds = append(slices.Clone(eds), query.RaiseEdges(s.Section)...)
	}
	for _, ed := range eds {
		if reduced && ed.Family != query.FlowContracted && (ed.Family != "control" || ed.EdgeKind != "CCleanup") {
			continue
		}
		if !reduced && ed.EdgeKind != query.FlowMayRaise && (ed.Family != "control" || ed.EdgeKind == controlDependence) {
			continue
		}
		if !reduced && ed.EdgeKind != query.FlowMayRaise && !slices.Contains(flowEdgeKinds, ed.EdgeKind) {
			return nil, fmt.Errorf("control leaves a block in a way of the kind %s, which a flow does not list", ed.EdgeKind)
		}
		from, ok := s.byID[ed.From]
		if !ok || from.Kind != query.NodeBlock {
			continue // the implicit raise source (the function itself) recovered by a deferred call: no block of the flow
		}
		fe := flowEdge{ed: ed, from: from}
		if to, ok := s.byID[ed.To]; ok && to.Kind == query.NodeBlock {
			fe.to = to
		}
		xs, err := query.ParseCrossed(ed.Crossed)
		if err != nil {
			return nil, err
		}
		fe.crossed = xs
		out = append(out, fe)
	}
	slices.SortStableFunc(out, func(a, b flowEdge) int {
		return cmp.Or(cmp.Compare(blockOrder(a.from), blockOrder(b.from)), cmp.Compare(edgeRank(a.ed.EdgeKind), edgeRank(b.ed.EdgeKind)),
			cmp.Compare(edgeOrder(a.ed), edgeOrder(b.ed)))
	})
	return out, nil
}

// edgeRank orders a block's rows: its successors, its cleanup rows, then its return, raise, recovery and cut.
func edgeRank(kind string) int {
	switch kind {
	case "CCleanup":
		return 1
	case "CReturn":
		return 2
	case "CPanic":
		return 3
	case "CRecover":
		return 4
	case "CExit":
		return 5
	case query.FlowMayRaise:
		return 6
	}
	return 0
}

// edgeOrder is a row's position among its kind's rows at its block: a successor's position, a cleanup's order.
func edgeOrder(ed query.Edge) int {
	if ed.EdgeKind == "CCleanup" {
		if n, err := strconv.Atoi(ed.Form); err == nil {
			return n
		}
	}
	return int(ed.Slot)
}

func (e *Engine) flowEdgeList(s *section, id string, rows []flowEdge) *obj {
	o := newObj("FlowEdgeList")
	o.vals["answer"] = id
	o.vals["total"] = len(rows)
	o.vals["complete"] = s.Complete
	o.vals["testCodeLeftOut"] = s.TestCodeLeftOut
	o.vals["gaps"] = e.gaps(s)
	o.lazy["rows"] = func(_ context.Context, c call) (any, error) {
		first, err := intArg(c.args, "first", 20)
		if err != nil {
			return nil, err
		}
		start := 0
		if a, ok := c.args["after"].(string); ok && a != "" {
			if start, err = strconv.Atoi(a); err != nil || start < 0 {
				return nil, refuse("after %q: give the number of rows already shown", a)
			}
		}
		start = min(start, len(rows))
		end := min(start+max(first, 0), len(rows))
		out := make([]*obj, 0, end-start)
		for _, fe := range rows[start:end] {
			out = append(out, e.flowEdgeRow(s, fe))
		}
		return out, nil
	}
	return o
}

func (e *Engine) flowEdgeRow(s *section, fe flowEdge) *obj {
	o := newObj("FlowEdge")
	o.vals["from"] = e.blockRow(fe.from, s)
	o.vals["to"] = (*obj)(nil)
	if fe.to != nil {
		o.vals["to"] = e.blockRow(fe.to, s)
	}
	o.vals["kind"] = fe.ed.EdgeKind
	o.vals["contracted"] = fe.ed.Family == query.FlowContracted
	o.vals["exact"] = fe.ed.Evidence != query.Candidate
	o.vals["order"] = nil
	if fe.ed.EdgeKind == "CCleanup" {
		o.vals["order"] = edgeOrder(fe.ed)
	}
	o.vals["call"] = (*obj)(nil)
	if to, ok := s.byID[fe.ed.To]; ok && to.Kind == query.NodeValue {
		o.vals["call"] = e.opRow(to, s)
	}
	// a raise leaving the function reaches the function itself; a cut at a call that never returns reaches the call
	o.vals["leaves"] = fe.ed.EdgeKind == "CExit" || (fe.ed.EdgeKind == "CPanic" && fe.to == nil)
	from := fe.from.Handle
	o.vals["condition"] = (*obj)(nil)
	if slices.Contains(sideKinds, fe.ed.EdgeKind) && fe.ed.Family != query.FlowContracted {
		delete(o.vals, "condition")
		o.lazy["condition"] = func(ctx context.Context, _ call) (any, error) { return e.blockCondition(ctx, from) }
	}
	o.lazy["resumes"] = func(ctx context.Context, _ call) (any, error) {
		if fe.ed.EdgeKind != "CRecover" || fe.ed.Family == query.FlowContracted {
			if fe.ed.EdgeKind == "CRecover" && fe.to != nil {
				return e.blockRow(fe.to, s), nil
			}
			return (*obj)(nil), nil
		}
		return e.tryStep(ctx, from, "resumes")
	}
	crossed := make([]*obj, 0, len(fe.crossed))
	for _, x := range fe.crossed {
		c := newObj("CrossedCondition")
		c.vals["side"] = x.Side
		b, ok := s.byID[x.Block]
		if !ok {
			continue
		}
		c.vals["block"] = e.blockRow(b, s)
		bh := b.Handle
		c.lazy["condition"] = func(ctx context.Context, _ call) (any, error) { return e.blockCondition(ctx, bh) }
		crossed = append(crossed, c)
	}
	o.vals["crossed"] = crossed
	return o
}

// sideKinds are the successor kinds that leave a decision by one of its sides.
var sideKinds = []string{"CTrue", "CFalse", "CSelectArm", "CDefault"}

// blockCondition is the condition deciding branch block h: the root row of its predicate (pred, slot 0); null for a
// block whose decision the generation types no predicate of.
func (e *Engine) blockCondition(ctx context.Context, h string) (*obj, error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: "pred", Dir: query.Forward}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	for _, ed := range s.Edges {
		if n, ok := w.byID[ed.To]; ok && n.Kind == query.NodePred {
			return e.predicateRow(n, w), nil
		}
	}
	return (*obj)(nil), nil
}

// blockFields adds Block's flow fields to o, block node n's: its id, ops, successor rows, lines and protecting region.
func (e *Engine) blockFields(o *obj, n *query.Node) {
	o.vals["id"] = cmp.Or(attr(n, "blockIx"), "exit")
	h := n.Handle
	ops := func(ctx context.Context) ([]*obj, error) {
		s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: "in-block", Dir: query.Backward}})
		if err != nil {
			return nil, err
		}
		w := wrap(s)
		eds := slices.Clone(s.Edges)
		slices.SortStableFunc(eds, func(a, b query.Edge) int { return cmp.Compare(a.Slot, b.Slot) })
		out := []*obj{}
		for _, ed := range eds {
			if v, ok := w.byID[ed.To]; ok && v.Kind == query.NodeValue {
				out = append(out, e.opRow(v, w))
			}
		}
		return out, nil
	}
	o.lazy["ops"] = func(ctx context.Context, _ call) (any, error) { return ops(ctx) }
	o.lazy["joins"] = func(ctx context.Context, _ call) (any, error) { return e.blockJoins(ctx, o.hops, h) }
	o.lazy["returned"] = func(ctx context.Context, _ call) (any, error) { return e.blockReturned(ctx, o.hops, h) }
	lines := func(ctx context.Context, last bool) (any, error) {
		os, err := ops(ctx)
		if err != nil || len(os) == 0 {
			return nil, err
		}
		var ls []int
		for _, op := range os {
			if _, l, err := splitPlace(op.vals["place"].(string)); err == nil {
				ls = append(ls, int(l))
			}
		}
		if len(ls) == 0 {
			return nil, nil
		}
		if last {
			return slices.Max(ls), nil
		}
		return slices.Min(ls), nil
	}
	o.lazy["first"] = func(ctx context.Context, _ call) (any, error) { return lines(ctx, false) }
	o.lazy["last"] = func(ctx context.Context, _ call) (any, error) { return lines(ctx, true) }
	o.lazy["succs"] = func(ctx context.Context, _ call) (any, error) {
		s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: "control", Dir: query.Forward}})
		if err != nil {
			return nil, err
		}
		w := wrap(s)
		rows, err := e.flowEdges(w, false)
		if err != nil {
			return nil, err
		}
		out := make([]*obj, 0, len(rows))
		for _, fe := range rows {
			if fe.from.Handle == h {
				out = append(out, e.flowEdgeRow(w, fe))
			}
		}
		return out, nil
	}
	o.lazy["loops"] = func(ctx context.Context, _ call) (any, error) { return e.blockLoops(ctx, o.hops, h) }
	e.controlFields(o, n)
	o.lazy["tryRegion"] = func(ctx context.Context, _ call) (any, error) {
		rows, w, err := e.tryRows(ctx, h)
		if err != nil {
			return nil, err
		}
		for _, r := range rows {
			if r.form == "handler" || r.form == "finally" {
				return e.tryRegion(r, w), nil
			}
		}
		return (*obj)(nil), nil
	}
}

// tryRow is one try row from a block: its form (handler, finally, parent, head, resumes), the block it reaches and
// whether its region is one the language adds.
type tryRow struct {
	form     string
	to       *query.Node
	implicit bool
}

// tryRows are block h's try rows.
func (e *Engine) tryRows(ctx context.Context, h string) ([]tryRow, *section, error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: "try", Dir: query.Forward}})
	if err != nil {
		return nil, nil, err
	}
	w := wrap(s)
	var out []tryRow
	for _, ed := range s.Edges {
		if b, ok := w.byID[ed.To]; ok && b.Handle != h {
			out = append(out, tryRow{form: ed.Form, to: b, implicit: ed.Slot == 1})
		}
	}
	return out, w, nil
}

// tryStep is the block block h's try row of form reaches; null when none.
func (e *Engine) tryStep(ctx context.Context, h, form string) (*obj, error) {
	rows, w, err := e.tryRows(ctx, h)
	if err != nil {
		return nil, err
	}
	for _, r := range rows {
		if r.form == form {
			return e.blockRow(r.to, w), nil
		}
	}
	return (*obj)(nil), nil
}

// tryRegion is the protected region a protected block's row r names: its catcher (the handler or finally block, which
// stands for the region), the region's head and its parent region.
func (e *Engine) tryRegion(r tryRow, w *section) *obj {
	o := newObj("TryRegion")
	c := e.blockRow(r.to, w)
	o.vals["catcher"] = c
	o.vals["handler"], o.vals["finally"] = (*obj)(nil), (*obj)(nil)
	o.vals[r.form] = c
	o.vals["implicit"] = r.implicit
	h := r.to.Handle
	o.lazy["head"] = func(ctx context.Context, _ call) (any, error) { return e.tryStep(ctx, h, "head") }
	o.lazy["parent"] = func(ctx context.Context, _ call) (any, error) {
		rows, cw, err := e.tryRows(ctx, h)
		if err != nil {
			return nil, err
		}
		for _, p := range rows {
			if p.form != "parent" {
				continue
			}
			// the catcher is protected by the parent region: its own handler or finally row names which the parent's
			// catcher is
			for _, q := range rows {
				if (q.form == "handler" || q.form == "finally") && q.to.ID == p.to.ID {
					return e.tryRegion(q, cw), nil
				}
			}
		}
		return (*obj)(nil), nil
	}
	return o
}
