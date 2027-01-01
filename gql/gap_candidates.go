package gql

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// gapOf is the break a gap is made from, and the gaps it was made with: what Gap.candidates goes on from. A gap that is
// no break of an answer (a file not read, a name to ask again) has none.
type gapOf struct {
	of *gapsOf
	b  *query.Break
}

// gapsOf are the gaps of one answer: the candidates of all of them are read together, when one's are asked for. It keeps
// the answer's nodes, which its rows keep too, and none of its edges.
type gapsOf struct {
	r      recipe // the recipe of the answer; nil: not known
	breaks []query.Break
	byID   map[string]*query.Node
	tests  bool                       // the question reads test code (query.Filters)
	held   map[nextNode][]*query.Node // what each node the gaps name as next stands for (standFor); nil: not read
	calls  map[string][]nextNode      // per result of a call an open gap stands at, by handle, what may come next at that call (resultCalls)
	// ways is the answer asked again with its routes, when a path is asked for (gapPath); nil after asked: it keeps none
	ways  *section
	asked bool
}

// nextNode is a node a break names as what may come next, by handle: a candidate it states, or the open call it stands
// at, which states none.
type nextNode struct {
	handle string
	call   bool
}

// gapField answers field name of gap o; false: it is none of a gap's own.
func (e *Engine) gapField(o *obj, name string) (resolver, bool) {
	if o.typ != "Gap" {
		if name == onlyOtherModules && o.page != nil {
			return func(ctx context.Context, _ call) (any, error) {
				only, err := e.otherModules(ctx, o)
				return namesOrNil(only), err
			}, true
		}
		if name == onlyOtherModules { // a list made by hand states no more than its gaps do
			return func(context.Context, call) (any, error) { return nil, nil }, true
		}
		return nil, false
	}
	switch name {
	case onlyOtherModules:
		return func(context.Context, call) (any, error) { return namesOrNil(otherModulesOf([]*obj{o})), nil }, true
	case "candidates":
		return func(ctx context.Context, _ call) (any, error) { return e.gapCandidates(ctx, o.gap) }, true
	case "path":
		return func(ctx context.Context, _ call) (any, error) { return e.gapPath(ctx, o.gap) }, true
	}
	return nil, false
}

// gapCandidates are the candidates the graph holds for gap g, each once, in the break's order: null where it holds none,
// which is no statement that there are none.
func (e *Engine) gapCandidates(ctx context.Context, g *gapOf) (any, error) {
	if g == nil {
		return (*obj)(nil), nil
	}
	if g.of.held == nil {
		held, err := e.standFor(ctx, g.of)
		if err != nil {
			return nil, fmt.Errorf("the candidates of the gaps: %w", err)
		}
		g.of.held = held
	}
	var rows []*query.Node
	listed := map[string]bool{}
	for _, at := range g.of.stoppedAt(g.b) {
		for _, n := range g.of.held[at] {
			if !listed[n.Handle] {
				listed[n.Handle] = true
				rows = append(rows, n)
			}
		}
	}
	if len(rows) == 0 {
		return (*obj)(nil), nil
	}
	o := newObj("GapCandidateList")
	o.vals["total"] = len(rows)
	o.lazy["rows"] = func(_ context.Context, c call) (any, error) {
		hops, calls := &hopBatch{}, &calleeBatch{}
		return pageRows(c.args, rows, func(n *query.Node) *obj { return e.gapCandidate(g.b, n, hops, calls) })
	}
	return o, nil
}

// readTests reports whether the answer reads test code: one made from others states it in their steps only.
func (g *gapsOf) readTests() bool {
	return g.tests || len(g.r) > 0 && g.r.readsTests(len(g.r)-1)
}

// readsTests reports whether the answer of step i of r reads test code, itself or through the answers it is made from. What a
// difference takes away adds nothing to it.
func (r recipe) readsTests(i int) bool {
	from := r[i].Args
	if r[i].Do == string(query.AskMinus) {
		from = from[:1]
	}
	return r[i].TestCode || slices.ContainsFunc(from, func(k int) bool { return k >= 0 && k < i && r.readsTests(k) })
}

// stoppedAt are the nodes break b names as what may come next. An open call that names none is one itself: the graph may
// hold what it could run beside the question that stopped there. A result of a call names what the call does.
func (g *gapsOf) stoppedAt(b *query.Break) []nextNode {
	if len(b.Candidates) == 0 && b.Kind == "open_dispatch" {
		if n, ok := g.byID[b.At]; ok && n.Handle != "" {
			if at, ok := g.calls[n.Handle]; ok {
				return at
			}
			return []nextNode{{handle: n.Handle, call: true}}
		}
		return nil
	}
	out := make([]nextNode, len(b.Candidates))
	for i, c := range b.Candidates {
		out[i] = nextNode{handle: c.Handle}
	}
	return out
}

// gapCandidate is candidate n of a gap, with the function or the operation to ask further from.
func (e *Engine) gapCandidate(b *query.Break, n *query.Node, hops *hopBatch, calls *calleeBatch) *obj {
	o := newObj("GapCandidate")
	o.vals["name"], o.vals["place"] = e.short(n.Name), nilIfEmpty(place(n))
	o.vals["declaredOnly"] = dispatchNode(n) || b.Reason == "DeclarationWithoutBody" && n.Kind != query.NodeCallable
	o.vals["function"], o.vals["op"] = (*obj)(nil), (*obj)(nil)
	switch {
	case n.Kind == query.NodeCallable || n.Kind == query.NodeExternal:
		f := e.functionRow(n, nil)
		f.hops = hops
		hops.add(n.Handle)
		o.vals["function"] = f
	case attr(n, "op") != "":
		op := e.opRow(n, nil)
		op.hops, op.callees = hops, calls
		hops.add(n.Handle)
		calls.add(n.Handle)
		o.vals["op"] = op
	}
	return o
}

// dispatchNode reports whether n is the node of a method that is declared and has no body (an interface's, a trait's):
// the graph names it "node <its name>" (store.ExternalName).
func dispatchNode(n *query.Node) bool {
	return n.Kind == query.NodeExternal && strings.HasPrefix(n.Name, "node ")
}

// standForQuery follows each candidate a gap names to what it stands for, all in one question: the open marker of a call
// through a value to the functions that could arrive at it (the stored could-arrive), a declared method to the functions
// that implement it, and a result to the function that returns it. Any other candidate is a start it leads nowhere from.
// As in every answer, code only tests run is followed where the question reads test code.
var standForQuery = map[string]any{"ask": "follow", "extends": couldArriveQuery, "lanes+": []string{"returned"},
	"rules+": []any{
		map[string]any{"via": "dispatch candidate", "family": "call", "adj": "out", "from": map[string]any{"kinds": []string{"callable"}, "repo": "no"},
			"to": map[string]any{"kinds": []string{"callable"}}, "inLanes": []string{"value"}, "stop": true},
		map[string]any{"via": "returned", "family": "return", "adj": "in", "from": map[string]any{"kinds": []string{"slot"}},
			"to": map[string]any{"kinds": []string{"value"}}, "inLanes": []string{"value"}, "lane": "returned"},
		map[string]any{"via": "its function", "family": "owns", "adj": "in", "from": map[string]any{"kinds": []string{"value"}},
			"to": map[string]any{"kinds": []string{"callable"}}, "inLanes": []string{"returned"}, "stop": true},
	}}

// resultCalls are the open gaps of g that stand at one result of a call that returns several, each by its handle with what
// may come next at the call: what the gaps at the call name, or else the call itself. All are read in one hop.
func (e *Engine) resultCalls(ctx context.Context, g *gapsOf) (map[string][]nextNode, error) {
	var results []string
	at := map[string][]nextNode{} // what the open gaps at a node name, by its handle
	for i := range g.breaks {
		b := &g.breaks[i]
		n := g.byID[b.At]
		if b.Kind != "open_dispatch" || n == nil || n.Handle == "" {
			continue
		}
		if len(b.Candidates) == 0 && attr(n, "op") == "Extract" {
			results = append(results, n.Handle)
			continue
		}
		at[n.Handle] = append(at[n.Handle], g.stoppedAt(b)...)
	}
	slices.Sort(results)
	of, err := e.hopsOfAnyDir(ctx, slices.Compact(results), "operand", query.Backward)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]nextNode, len(of))
	for result, calls := range of {
		for _, c := range calls {
			next, ok := at[c.node.Handle]
			if !ok {
				next = []nextNode{{handle: c.node.Handle, call: true}}
			}
			out[result] = append(out[result], next...)
		}
	}
	return out, nil
}

// standFor is what each node the gaps g name as next (stoppedAt) stands for: a declared method for its implementations
// (none held: itself), a result for the function that returns it, the open marker of a call through a value for the
// functions that could arrive at it (Op.couldArrive), an open call that names none for those of its own marker and of the
// declared method it names, and any other node for itself. A declaration without a name states nothing and stands for
// none.
func (e *Engine) standFor(ctx context.Context, g *gapsOf) (map[nextNode][]*query.Node, error) {
	calls, err := e.resultCalls(ctx, g)
	if err != nil {
		return nil, err
	}
	g.calls = calls
	from := map[nextNode][]string{} // the candidates each is, by handle
	var open []string
	for i := range g.breaks {
		for _, n := range g.stoppedAt(&g.breaks[i]) {
			if _, ok := from[n]; ok {
				continue
			}
			if from[n] = []string{n.handle}; n.call {
				from[n], open = nil, append(open, n.handle)
			}
		}
	}
	if len(open) > 0 {
		for _, family := range []string{"fallback-of", "link"} {
			rows, err := e.hopsOf(ctx, open, family, query.Forward)
			if err != nil {
				return nil, err
			}
			for _, h := range open {
				for _, x := range rows[h] {
					if query.HandleKind(x.node.Kind) == query.HandleFallback || dispatchNode(x.node) {
						from[nextNode{handle: h, call: true}] = append(from[nextNode{handle: h, call: true}], x.node.Handle)
					}
				}
			}
		}
	}
	var starts []string
	for _, hs := range from {
		starts = append(starts, hs...)
	}
	slices.Sort(starts)
	starts = slices.Compact(starts)
	out := make(map[nextNode][]*query.Node, len(from))
	if len(starts) == 0 {
		return out, nil
	}
	st, err := queryStep(standForQuery, starts, g.readTests())
	if err != nil {
		return nil, err
	}
	s, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	w := e.rn.wrap(s)
	next := map[string][]string{}
	for i := range s.Edges {
		next[s.Edges[i].From] = append(next[s.Edges[i].From], s.Edges[i].To)
	}
	ids := startIDs(s, starts)
	for at, hs := range from {
		for _, h := range hs {
			n := w.byID[ids[h]]
			if n == nil {
				return nil, fmt.Errorf("gql: candidate %s is no node of the answer from it", h)
			}
			out[at] = append(out[at], standsFor(w, next, n)...)
		}
	}
	return out, nil
}

// standsFor is what start n of standForQuery's answer w stands for, next its edges by the node they leave.
func standsFor(w *section, next map[string][]string, n *query.Node) []*query.Node {
	kind := query.HandleKind(n.Kind)
	switch {
	case kind == query.HandleDecl && strings.HasPrefix(n.Name, " "):
		return nil
	case kind != query.HandleFallback && kind != query.HandleSlot && !dispatchNode(n):
		return []*query.Node{n}
	}
	var fs []*query.Node
	seen := map[string]bool{n.ID: true}
	for queue := []string{n.ID}; len(queue) > 0; queue = queue[1:] {
		for _, to := range next[queue[0]] {
			if seen[to] {
				continue
			}
			seen[to] = true
			if m := w.byID[to]; m != nil && m.Kind == query.NodeCallable {
				fs = append(fs, m)
				continue
			}
			queue = append(queue, to)
		}
	}
	if len(fs) == 0 && kind != query.HandleFallback {
		return []*query.Node{n}
	}
	return fs
}
