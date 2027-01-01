package gql

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// callees are the functions a function calls, one hop: the stored callees follow, so the list
// is an answer that groups, narrows and pages like any other. A function passed as a value is no callee; an indirect
// call's callees are the functions its stored creation rows name; an open call is a gap, its candidates no rows.
func (e *Engine) callees(ctx context.Context, h string) (any, error) {
	s, err := storedStep("callees", []string{h}, false)
	if err != nil {
		return nil, err
	}
	return e.list(ctx, recipe{s}, "Function", e.functionRow)
}

// transitiveCallers are the functions whose calls reach the function of handle h: the stored transitive-callers
// follow from it, less the function itself by its handle (the follow's end predicate holds on its start). The
// follow's breaks (open caller sets) are the answer's gaps.
func (e *Engine) transitiveCallers(ctx context.Context, h string, tests bool) (any, error) {
	q := storedQuery("transitive-callers")
	q["resultsOnly"] = true // as of transitiveCallees
	walk, err := queryStep(q, []string{h}, tests)
	if err != nil {
		return nil, err
	}
	self, err := selfStep([]string{h}, "callable")
	if err != nil {
		return nil, err
	}
	return e.list(ctx, combined(query.AskMinus, recipe{walk}, recipe{self}), "Function", e.functionRow)
}

// transitiveCallees are the functions the calls of the function of handle h reach: the stored
// calls follow from it, read for its results alone (resultsOnly: its paths are no part of the list), less the
// function itself. The follow's breaks (open dispatches, indirect calls no stored row closes) are the answer's gaps.
func (e *Engine) transitiveCallees(ctx context.Context, h string, tests bool) (any, error) {
	q := storedQuery("calls")
	q["resultsOnly"], q["breaks+"] = true, unnamedBreaks()
	walk, err := queryStep(q, []string{h}, tests)
	if err != nil {
		return nil, err
	}
	self, err := selfStep([]string{h}, "callable")
	if err != nil {
		return nil, err
	}
	return e.list(ctx, combined(query.AskMinus, recipe{walk}, recipe{self}), "Function", e.functionRow)
}

// handlerRoutes is the routes whose handler's calls reach function h (Function.routes): the stored transitive-callers
// climb, which stops at a route's handler, carried one hop on in a lane of its own to the route each handler it
// reaches serves (a registration naming it, or registering the function value made of it, or a call of a wrapper
// whose registration it reaches), each such route an end; the ends intersected with the stored routes answer, whose
// rows are the routes as Query.routes lists them. Its completeness is the climb's (an incomplete
// input keeps the intersection incomplete). The routes of an own router whose handler is one of the callers are added.
func (e *Engine) handlerRoutes(ctx context.Context, h string) (any, error) {
	route := []string{"HTTPRoute"}
	climb, err := queryStep(map[string]any{"ask": "follow", "extends": "transitive-callers", "lanes+": []string{"route"},
		"rules+": []any{
			map[string]any{"via": "the route it handles", "family": "handler", "adj": "in", "inLanes": []string{"value"},
				"from": map[string]any{"kinds": []string{"callable"}}, "to": map[string]any{"wiringEntries": route}, "lane": "route"},
			map[string]any{"via": "the route it is registered as the handler of", "family": "handler-operand", "adj": "in",
				"inLanes": []string{"value"}, "from": map[string]any{"kinds": []string{"value"}},
				"to": map[string]any{"wiringEntries": route}, "lane": "route"},
			map[string]any{"via": "the route a call of a wrapper registers it as the handler of", "family": "instance-handler",
				"adj": "in", "inLanes": []string{"value"}, "from": map[string]any{"kinds": []string{"callable"}},
				"to": map[string]any{"kinds": []string{"value"}}, "lane": "route"},
		},
		"ends+":    []any{map[string]any{"name": "route", "inLanes": []string{"route"}}},
		"keepEnds": []string{"route"}}, []string{h}, false)
	if err != nil {
		return nil, err
	}
	routes, err := routesRecipe()
	if err != nil {
		return nil, err
	}
	callers, err := queryStep(storedQuery("transitive-callers"), []string{h}, false)
	if err != nil {
		return nil, err
	}
	self, err := selfStep([]string{h}, "callable")
	if err != nil {
		return nil, err
	}
	own, err := ownRoutes(true, "", "", "")
	if err != nil {
		return nil, err
	}
	few, err := ownRoutes(false, "", "", "")
	if err != nil {
		return nil, err
	}
	list := combined(query.AskIntersect, routes, recipe{climb})
	serve := combined(query.AskUnion, recipe{callers}, recipe{self})
	mine, n, err := e.ownRoutesServedBy(ctx, own, serve)
	if err != nil {
		return nil, err
	}
	if few, _, err = e.ownRoutesServedBy(ctx, few, serve); err != nil {
		return nil, err
	}
	if n > 0 {
		list = combined(query.AskUnion, list, mine)
	}
	return e.routeList(ctx, list, "", own, few, n)
}

// selfStep is the nodes of handles hs alone, those of kind: a follow from it taking no edge, whose end holds on its start. A
// row's own node is named by its handle this way, never found again over every node by its name.
func selfStep(hs []string, kind string) (step, error) {
	return queryStep(map[string]any{"ask": "follow", "direction": "forward", "rules": []any{},
		"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{kind}}}}}, hs, true)
}

// hopBatch is the rows of one page whose one-hop reads are read together: the first hop of a family and direction
// asked of any row reads that hop from every row of the page not read yet (hopsOf), so a page costs one reader query
// per hop asked, never one per row. A per-row hop built a whole answer per row, the generation's absent units among
// its breaks each time: 1,423,110 breaks and 10 GB for the owners of a pull request's changed lines on Lido, 2.3 M
// for readScopeCallEdges.
type hopBatch struct {
	rows   []string
	known  map[string]bool
	read   map[hopKey]map[string][]hopEdge // per hop, the rows read so far and what each reaches
	below  *hopBatch                       // the operands of the rows: their own hops are read together (operandsOf)
	spread int                             // how many of rows have their operands in below
	far    *hopBatch                       // the nodes the rows' callbacks begin at: their owners are read together (callbacksOf)
	// rowsRead is read for the hops asked with the rows from a row to itself (hopRows)
	rowsRead          map[hopKey]map[string][]hopEdge
	defined, returned *definitions // what the values of the rows are taken from, and what the blocks among them return (batched)
	parts             *batchParts  // of a document with a time bound; nil: every row is read at once
}

// hopEdge is one edge of a hop: the node at its other end, what the edge states of it, its kind, and whether it is an
// edge from the row to itself.
type hopEdge struct {
	node *query.Node
	form string
	kind string // the edge's own kind: a guard's side (CTrue, CFalse)
	slot uint32
	self bool
	// exposure is, of an operand, how the operation may hand it on
	exposure string
}

type hopKey struct {
	family string
	dir    query.Direction
}

// add puts row h among the rows read with the next hop asked.
func (b *hopBatch) add(h string) {
	if b.known == nil {
		b.known = map[string]bool{}
	}
	if !b.known[h] {
		b.known[h] = true
		b.rows = append(b.rows, h)
	}
}

// hop is one hop of a stored edge family from handle h: the nodes at the other end, each once, in edge order. Read with
// the rows of batch b (nil: h alone).
func (e *Engine) hop(ctx context.Context, b *hopBatch, h, family string, dir query.Direction) ([]*query.Node, error) {
	edges, err := e.hopEdges(ctx, b, h, family, dir)
	if err != nil {
		return nil, err
	}
	var out []*query.Node
	seen := make(map[string]bool, len(edges))
	for _, x := range edges {
		if !seen[x.node.ID] {
			seen[x.node.ID] = true
			out = append(out, x.node)
		}
	}
	return out, nil
}

// hopEdges is hop with every edge: one that reaches a node another reached too states its own of it. A row from h
// to itself is no hop to another node and is left out (hopRows keeps it).
func (e *Engine) hopEdges(ctx context.Context, b *hopBatch, h, family string, dir query.Direction) ([]hopEdge, error) {
	if b == nil {
		b = &hopBatch{}
	}
	return b.hop(ctx, b.readOf(false), h, hopKey{family, dir}, e.hopsOf)
}

// hopRows are the stored rows of family at h in direction dir, a row from h to itself among them, read with the rows
// of batch b (nil: h alone).
func (e *Engine) hopRows(ctx context.Context, b *hopBatch, h, family string, dir query.Direction) ([]hopEdge, error) {
	if b == nil {
		b = &hopBatch{}
	}
	return b.hop(ctx, b.readOf(true), h, hopKey{family, dir}, e.hopRowsOf)
}

// readOf is the batch's read of its hops, made on first use: with the rows from a row to itself (rows) or without.
func (b *hopBatch) readOf(rows bool) map[hopKey]map[string][]hopEdge {
	m := &b.read
	if rows {
		m = &b.rowsRead
	}
	if *m == nil {
		*m = map[hopKey]map[string][]hopEdge{}
	}
	return *m
}

// hop is what row h reaches by hop k, kept in read: where h is not read yet, every row of the batch not read yet is
// read with it, in one call of of.
func (b *hopBatch) hop(ctx context.Context, read map[hopKey]map[string][]hopEdge, h string, k hopKey,
	of func(context.Context, []string, string, query.Direction) (map[string][]hopEdge, error)) ([]hopEdge, error) {
	if xs, ok := read[k][h]; ok {
		return xs, nil
	}
	b.add(h)
	var starts []string
	for _, r := range b.rows {
		if _, ok := read[k][r]; !ok {
			starts = append(starts, r)
		}
	}
	got, err := of(ctx, b.parts.next("hop "+k.family+string(k.dir), starts, h), k.family, k.dir)
	if err != nil {
		return nil, err
	}
	if read[k] == nil {
		read[k] = map[string][]hopEdge{}
	}
	maps.Copy(read[k], got)
	return read[k][h], nil
}

// hopsOf is one hop of a stored edge family from each of hs, in one reader query: per handle, its
// edges with the node at the other end, in edge order; a row from a handle to itself is no hop and is left out.
func (e *Engine) hopsOf(ctx context.Context, hs []string, family string, dir query.Direction) (map[string][]hopEdge, error) {
	out, err := e.hopRowsOf(ctx, hs, family, dir)
	for h, rows := range out {
		out[h] = slices.DeleteFunc(rows, func(x hopEdge) bool { return x.self })
	}
	return out, err
}

// hopRowsOf are the stored rows of an edge family at each of hs, in one reader query: per handle, its rows with the
// node at the other end, in edge order, a row to itself among them (self). The reader states every edge from the
// start it was read from (its From), so each start's rows are those of a hop from it alone.
func (e *Engine) hopRowsOf(ctx context.Context, hs []string, family string, dir query.Direction) (map[string][]hopEdge, error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: hs, Family: family, Dir: dir}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	ids := startIDs(s, hs)
	if len(ids) != len(hs) {
		return nil, fmt.Errorf("gql: %d starts asked of a %s hop, %d answered", len(hs), family, len(ids))
	}
	of := make(map[string]string, len(ids)) // start id → its handle
	for h, id := range ids {
		of[id] = h
	}
	out := make(map[string][]hopEdge, len(hs))
	for _, h := range hs {
		out[h] = nil
	}
	for _, ed := range s.Edges {
		h, ok := of[ed.From]
		if !ok {
			return nil, fmt.Errorf("gql: a %s hop answered an edge from %s, no start of it", family, ed.From)
		}
		n, ok := w.byID[ed.To]
		if !ok {
			continue
		}
		out[h] = append(out[h], hopEdge{node: n, form: ed.Form, kind: ed.EdgeKind, slot: ed.Slot, self: ed.To == ed.From, exposure: ed.Exposure})
	}
	return out, nil
}

// couldArriveQuery is the stored question of the functions that could arrive at a call, from its fallback nodes.
const couldArriveQuery = "could-arrive"

// couldArrive are the repository functions that could arrive at the call of handle h, whose callee the graph does
// not resolve: the stored could-arrive follow from the call's fallback node (one hop of fallback-of: the open marker
// that states the selecting rule). The follow selects them from the generation's value sets when asked; no list is
// stored per call. An operation with no fallback node has none: null.
func (e *Engine) couldArrive(ctx context.Context, b *hopBatch, h string) (any, error) {
	markers, err := e.hop(ctx, b, h, "fallback-of", query.Forward)
	if err != nil {
		return nil, err
	}
	var starts []string
	for _, n := range markers {
		if query.HandleKind(n.Kind) == query.HandleFallback {
			starts = append(starts, n.Handle)
		}
	}
	if len(starts) == 0 {
		return (*obj)(nil), nil
	}
	s, err := storedStep(couldArriveQuery, starts, false)
	if err != nil {
		return nil, err
	}
	return e.list(ctx, recipe{s}, "Function", e.functionRow)
}

// ownerNode is the function that owns an operation: one hop of owns, backward, read with the rows of b (nil: h
// alone).
func (e *Engine) ownerNode(ctx context.Context, b *hopBatch, h string) (*query.Node, error) {
	ns, err := e.hop(ctx, b, h, "owns", query.Backward)
	if err != nil {
		return nil, err
	}
	for _, n := range ns {
		if n.Kind == query.NodeCallable {
			return n, nil
		}
	}
	return nil, nil
}

func (e *Engine) owner(ctx context.Context, b *hopBatch, h string) (any, error) {
	n, err := e.ownerNode(ctx, b, h)
	if err != nil || n == nil {
		return (*obj)(nil), err
	}
	return e.functionRow(n, nil), nil
}

func (e *Engine) ownerVerdict(ctx context.Context, b *hopBatch, h string) (*obj, error) {
	n, err := e.ownerNode(ctx, b, h)
	if err != nil {
		return nil, err
	}
	if n == nil {
		return nil, refuse("the operation has no owning function")
	}
	return e.reachable(ctx, n.Handle, nil)
}

// calleeBatch is the calls of one page whose callees are read together: the first callee asked of any of them reads
// every pending call's (calleesOfOps), so a page of calls costs a few reader queries, never a few per call (a
// relations page of a large project ran 161,317 sub-queries, one Get, two follows and a find per call). A relations
// page's calls lists share one batch across its rows (relationCalls).
type calleeBatch struct {
	pending []string
	known   map[string]bool
	read    map[string]*callees
	parts   *batchParts // as a hopBatch's
}

// add puts call h among the calls read with the next callee asked.
func (b *calleeBatch) add(h string) {
	if b.known == nil {
		b.known = map[string]bool{}
	}
	if !b.known[h] {
		b.known[h] = true
		b.pending = append(b.pending, h)
	}
}

// calleeCount is Op.calleeCount of callees fs: how many, and how many of them Function.exported holds of.
func calleeCount(ctx context.Context, fs []*obj) (*obj, error) {
	exported := 0
	for _, f := range fs {
		v, ok := f.vals["exported"]
		if !ok {
			r, ok := f.lazy["exported"]
			if !ok {
				return nil, fmt.Errorf("gql: a callee row of type %s answers no exported", f.typ)
			}
			var err error
			if v, err = r(ctx, call{}); err != nil {
				return nil, err
			}
		}
		if b, _ := v.(bool); b {
			exported++
		}
	}
	o := newObj("CalleeCount")
	o.vals["total"], o.vals["exported"] = len(fs), exported
	return o, nil
}

// calleeOf is Op.callee of call h and its gaps, read with the pending calls of batch b (nil: h alone).
func (e *Engine) calleeOf(ctx context.Context, b *calleeBatch, h string) (*callees, error) {
	if b == nil {
		b = &calleeBatch{}
	}
	if c, ok := b.read[h]; ok {
		return c, nil
	}
	b.add(h)
	hs := b.parts.next("callees", b.pending, h)
	got, err := e.calleesOfOps(ctx, hs)
	if err != nil {
		return nil, err // the calls stay to be read: the page may go on when the time of the others is over
	}
	if len(hs) == len(b.pending) {
		b.pending = nil
	} else {
		b.pending = slices.DeleteFunc(b.pending, func(p string) bool { _, is := got[p]; return is })
	}
	if b.read == nil {
		b.read = map[string]*callees{}
	}
	maps.Copy(b.read, got)
	return b.read[h], nil
}

// callees are one call's Op.callee and why the list may miss some: the breaks of the stored callees question at the
// call (none: the list is every function the stored rows say the call can run).
type callees struct {
	fs   []*obj
	gaps []*obj
}

// opCalleesQuery is the stored callees question (memgraph/queries/callees.json) from calls, with one rule of its own:
// the dispatch nodes the call's rows name (lane named, followed no further), whose method the call names and whose
// candidates (or the methods of the type its receiver is created as) stand for it, so the method is never listed by
// name (a library's method beside which the program's are candidates, ownBehind, runs itself and is listed); and the function that an operation which makes a function value makes it of, whether a call of it is asked
// with it or not.
var opCalleesQuery = map[string]any{"ask": "follow", "extends": "callees", "lanes+": []string{"named"},
	"rules+": []any{map[string]any{"via": "names the dispatch node", "family": "link", "adj": "out",
		"from": map[string]any{"kinds": []string{"value"}}, "edge": map[string]any{"kinds": "@call-edge-kinds", "auxNone": []string{"Creation"}},
		"to":      map[string]any{"kinds": []string{"callable"}, "repo": "no", "ownBehind": []string{"no"}, "has": []any{map[string]any{"family": "call", "adj": "out"}}},
		"inLanes": []string{"value"}, "lane": "named", "stop": true},
		map[string]any{"via": functionOfValue, "family": "link", "adj": "out",
			"from": map[string]any{"kinds": []string{"value"}, "not": map[string]any{"ops": callOps}},
			"edge": map[string]any{"kinds": "@call-edge-kinds", "auxAll": []string{"Creation"}}, "to": map[string]any{"kinds": []string{"callable"}},
			"inLanes": []string{"value"}, "lane": "callee", "stop": true}},
	"ends+": []any{map[string]any{"name": "called", "when": map[string]any{"kinds": []string{"callable"}}, "inLanes": []string{"named"}}}}

// calleeEnds are the rules of the callees question (memgraph/queries/callees.json) whose far end is a callee; the
// other rules lead to one (a dispatch node, a function value, the value a creation made).
var calleeEnds = map[string]bool{"calls": true, "a method of the type the receiver is created as": true, "dispatch candidate": true,
	"a method of what it prints": true, "a function that the library runs": true,
	functionOfValue: true}

// functionOfValue is the rule from the operation that makes a function value to the function it is made of.
const functionOfValue = "the function of the value"

// calleesOfOps are the callees of each call of hs, by its handle: one run of the stored callees question from every
// call (its rules from a call's value: the call rows it names, the candidates of the dispatch node a row names, the
// functions whose values reach a call through a function value), each call's own read off the answer's edges, and
// its breaks at the call its gaps. A callee the call names that is no node of the graph (code outside the repository,
// a method declared without a body: the call's callee attribute) is listed by name. Every call is read in two reader
// queries (a Get and the follow), each callee's row made once and shared by the calls reaching it.
func (e *Engine) calleesOfOps(ctx context.Context, hs []string) (map[string]*callees, error) {
	ns, err := fromEngine(e.rn.rd.Get(ctx, hs))
	if err != nil {
		return nil, err
	}
	if len(ns) != len(hs) {
		return nil, fmt.Errorf("gql: %d operations asked of the reader, %d answered", len(hs), len(ns))
	}
	// in production code's scope, as every callee answer is (Function.callees, the find this replaced): a dispatch
	// candidate whose receiver only test code makes is no callee (the candidate decisions the call rows store)
	st, err := queryStep(opCalleesQuery, hs, false)
	if err != nil {
		return nil, err
	}
	sec, err := e.rn.run(ctx, recipe{st})
	if err != nil {
		return nil, err
	}
	if len(sec.Frontier) > 0 {
		// every rule of the question stops at a callee: a frontier is a follow the reader cut short
		return nil, fmt.Errorf("gql: the callees of %d calls stopped at %d nodes before their callees", len(hs), len(sec.Frontier))
	}
	w := wrap(sec)
	ids := startIDs(sec, hs)
	at := map[string]int{}
	for i, id := range w.Result {
		at[id] = i
	}
	// the answer's edges by the node they leave. Each has the question's direction (query.Edge), whatever its stored row
	// has: a call leads to the operation that made what it calls, also where that one is asked too
	next := map[string][]query.Edge{}
	for _, ed := range sec.Edges {
		next[ed.From] = append(next[ed.From], ed)
	}
	breaks := map[string][]query.Break{}
	for _, b := range sec.Breaks {
		breaks[b.At] = append(breaks[b.At], b)
	}
	rows := map[string]*obj{} // a callee's row by node id, shared by the calls reaching it
	out := make(map[string]*callees, len(hs))
	for i, h := range hs {
		id := ids[h]
		// the callees: the far ends of the call's paths over the answer's edges, in result order
		reached := map[string]bool{}
		dispatchers := map[string]bool{} // the names of the dispatch nodes the call's rows name
		seen := map[string]bool{id: true}
		queue := []string{id}
		calls := slices.Contains(callOps, attr(&ns[i], "op"))
		for len(queue) > 0 {
			n := queue[0]
			queue = queue[1:]
			for _, ed := range next[n] {
				// a call may itself make the function that another one runs: what it is made of is then no callee of the
				// call that makes it, and what that call runs is none of the other
				if ed.Kind == functionOfValue && n == id && calls || ed.Kind != functionOfValue && n != id && isValue(w.byID[n]) {
					continue
				}
				if ed.Kind == "names the dispatch node" {
					if d, ok := w.byID[ed.To]; ok {
						dispatchers[d.Name] = true
					}
					continue
				}
				if calleeEnds[ed.Kind] {
					reached[ed.To] = true
					continue
				}
				if !seen[ed.To] {
					seen[ed.To] = true
					queue = append(queue, ed.To)
				}
			}
		}
		var ends []string
		for c := range reached {
			ends = append(ends, c)
		}
		slices.SortFunc(ends, func(a, b string) int { return cmp.Compare(at[a], at[b]) })
		c := &callees{fs: []*obj{}}
		decls := map[string]bool{}
		for _, cid := range ends {
			n := w.byID[cid]
			if n == nil || n.Kind != query.NodeCallable {
				continue
			}
			decls[n.Name] = true
			for _, k := range attrs(n, "decl") {
				decls[k] = true
			}
			o, ok := rows[cid]
			if !ok {
				o = e.functionRow(n, w)
				rows[cid] = o
			}
			c.fs = append(c.fs, o)
		}
		// the names the call states with no node among its callees: code outside the repository, a method declared
		// without a body; never the method a dispatch node stands for: it is no function that runs, and where none of its
		// candidates is listed (none is known, or test code's alone) the call's gap names it
		ks := slices.Clone(attrs(&ns[i], "callee"))
		slices.Sort(ks)
		for _, k := range slices.Compact(ks) {
			if !decls[k] && !dispatchers[k] && !dispatchers["node "+k] {
				c.fs = append(c.fs, namedOnly(e.short(k)))
			}
		}
		if bs := breaks[id]; len(bs) > 0 {
			q := *sec
			q.Breaks = bs
			c.gaps = e.gaps(&section{Section: &q, byID: w.byID})
		}
		out[h] = c
	}
	return out, nil
}

func isValue(n *query.Node) bool { return n != nil && n.Kind == query.NodeValue }

// startIDs are the node ids of the starts hs in answer s, by handle.
func startIDs(s *query.Section, hs []string) map[string]string {
	want := make(map[string]bool, len(hs))
	for _, h := range hs {
		want[h] = true
	}
	ids := map[string]string{}
	for i := range s.Nodes {
		if want[s.Nodes[i].Handle] {
			ids[s.Nodes[i].Handle] = s.Nodes[i].ID
		}
	}
	return ids
}

// namedOnly is a callee the graph holds a name of and no function: code outside the repository that no library unit
// of the generation declares, or a method declared without a body (an interface's). Its name is the one fact; every
// measured field is null (not measured, never a default), it is no entry and has no test role, and what would be
// read from a function's node is refused saying so.
func namedOnly(name string) *obj {
	o := newObj("Function")
	o.vals["name"] = name
	for _, f := range []string{"place", "kind", "fileClass", "complexity", "endLine", "lines", "nesting", "params", "fanOut",
		"language", "unit", "stableKey", "asserts", "doubles", "sleeps", "tested", "reached", "testOnly", "outside", "async", "anonymous", "synthetic", "source", "visibility",
		"visibleIn", "stateEffect", "languageVersion", "toolchain"} {
		o.vals[f] = nil
	}
	o.vals["exported"], o.vals["entry"], o.vals["role"], o.vals["languageRecorded"] = false, []string{}, []string{}, false
	for _, f := range []string{"covers", "testedBy", "callees", "callers", "compiledIn", "transitiveCallers", "reachable", "guards", "ops",
		"recovered", "then", "regions", "exits", "loops", "returned", "reachedByInput", "advisories", "types",
		"entries", "startedBy", "callerTests"} {
		o.lazy[f] = func(context.Context, call) (any, error) {
			return nil, &nameOnlyError{name, f}
		}
	}
	return o
}

// captures are the capture ops one hop of family from h reaches (a closure op's link rows to its closure's capture
// ops; a function's own ops), in position order: per captured local its name, mode, the capture op and the parent's
// operations giving the local a value (the capture rows into the capture op).
func (e *Engine) captures(ctx context.Context, b *hopBatch, h, family string) ([]*obj, error) {
	ns, err := e.hop(ctx, b, h, family, query.Forward)
	if err != nil {
		return nil, err
	}
	type capture struct {
		pos int
		n   *query.Node
	}
	var cs []capture
	for _, n := range ns {
		if attr(n, "op") != "CaptureIn" {
			continue
		}
		pos, err := strconv.Atoi(attr(n, "capturePos"))
		if err != nil {
			return nil, defect("capture op %s holds no position: %v", n.ID, err)
		}
		cs = append(cs, capture{pos, n})
	}
	slices.SortFunc(cs, func(a, b capture) int { return cmp.Compare(a.pos, b.pos) })
	out := make([]*obj, len(cs))
	for i, c := range cs {
		o := newObj("Capture")
		o.vals["position"], o.vals["local"] = c.pos, nilIfEmpty(attr(c.n, "local"))
		o.vals["mode"] = nilIfEmpty(attr(c.n, "captureMode"))
		o.vals["inside"] = e.opRow(c.n, nil)
		ch := c.n.Handle
		o.lazy["definitions"] = func(ctx context.Context, _ call) (any, error) {
			r, err := relationRecipe(ch, []typeRule{{family: "capture", adj: "in", to: []string{"value"}}}, false)
			if err != nil {
				return nil, err
			}
			return e.list(ctx, r, "Op", e.opRow)
		}
		out[i] = o
	}
	return out, nil
}
