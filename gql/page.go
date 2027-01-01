package gql

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// section is an engine answer with its nodes by id.
type section struct {
	*query.Section
	byID map[string]*query.Node
	from map[string][]int    // node id → the positions in Edges of the edges from it; built on the first edgesFrom
	res  []*query.Node       // the result nodes, in result order; made on the first results
	into map[string][]string // node id → the nodes edges lead from to it; built on the first edgesInto
	own  *ownTrails          // a flow of inputs' (input_reach.go unpassed): what its reads reach by themselves
}

// members are the nodes group gid of the answer groups: a trail's (query.Trail) listed from the answer's paths, any
// other group's its member edges reach.
func (s *section) members(gid string) ([]string, error) {
	if _, ok := query.TrailOf(s.Section, gid); ok {
		return query.TrailMembers(s.Section, gid)
	}
	var out []string
	for _, ed := range s.edgesFrom(gid) {
		if ed.Family == query.FamilyMember {
			out = append(out, ed.To)
		}
	}
	return out, nil
}

// edgesInto are the nodes the answer's edges lead from to node id, the index built once per answer.
func (s *section) edgesInto(id string) []string {
	if s.into == nil {
		s.into = make(map[string][]string, len(s.byID))
		for _, ed := range s.Edges {
			s.into[ed.To] = append(s.into[ed.To], ed.From)
		}
	}
	return s.into[id]
}

// edgesFrom are the answer's edges from node id, in edge order. The index is built once per answer, so a row reading
// its own edges costs its edges, not the answer's (a relations page of 500 file pairs read every edge per pair).
func (s *section) edgesFrom(id string) []query.Edge {
	if s.from == nil {
		s.from = map[string][]int{}
		for i, ed := range s.Edges {
			s.from[ed.From] = append(s.from[ed.From], i)
		}
	}
	out := make([]query.Edge, 0, len(s.from[id]))
	for _, i := range s.from[id] {
		out = append(out, s.Edges[i])
	}
	return out
}

func wrap(s *query.Section) *section {
	w := &section{Section: s, byID: make(map[string]*query.Node, len(s.Nodes))}
	for i := range s.Nodes {
		w.byID[s.Nodes[i].ID] = &s.Nodes[i]
	}
	return w
}

// results are the answer's result nodes, in result order. The list is the section's: a caller reads it, never changes
// it.
func (s *section) results() []*query.Node {
	if s.res != nil {
		return s.res
	}
	out := make([]*query.Node, 0, len(s.Result))
	for _, id := range s.Result {
		if n, ok := s.byID[id]; ok {
			out = append(out, n)
		}
	}
	s.res = out
	return out
}

func attr(n *query.Node, name string) string {
	for _, a := range n.Attrs {
		if a.Name == name {
			return a.Value
		}
	}
	return ""
}

func attrs(n *query.Node, name string) []string {
	var out []string
	for _, a := range n.Attrs {
		if a.Name == name {
			out = append(out, a.Value)
		}
	}
	return out
}

func place(n *query.Node) string {
	if n.File == "" {
		return ""
	}
	return n.File + ":" + strconv.FormatUint(uint64(n.Line), 10)
}

// wayOf are, of an operation that one piece of source stands for beside others (a call in a finally has one for each way
// into the block), its number, how many they are, and the first of them; "" where the source stands for it alone.
func wayOf(n *query.Node) (number, of int, first string) {
	if _, err := fmt.Sscanf(attr(n, "way"), "%d %d %s", &number, &of, &first); err != nil {
		return 0, 0, ""
	}
	return number, of, first
}

// together puts the operations of p that one piece of source stands for one after another, where the first of them is,
// and answers how many places in the source the rows stand at.
func (p *page) together() int {
	by := map[string][]*query.Node{}
	for _, n := range p.rows {
		if _, _, first := wayOf(n); first != "" {
			by[first] = append(by[first], n)
		}
	}
	if len(by) == 0 {
		return len(p.rows)
	}
	places, rows := 0, make([]*query.Node, 0, len(p.rows))
	for _, n := range p.rows {
		_, _, first := wayOf(n)
		if first == "" {
			places, rows = places+1, append(rows, n)
			continue
		}
		if ns := by[first]; ns != nil {
			slices.SortFunc(ns, func(a, b *query.Node) int {
				i, _, _ := wayOf(a)
				j, _, _ := wayOf(b)
				return i - j
			})
			places, rows, by[first] = places+1, append(rows, ns...), nil
		}
	}
	p.rows = rows
	return places
}

// rowFunc makes the object of one result row.
type rowFunc func(n *query.Node, s *section) *obj

// page is a list answer: its id, the engine answer, and how a row is made.
type page struct {
	id     string
	kind   string // the row type
	recipe recipe
	sec    *section
	rows   []*query.Node
	row    rowFunc
	// groupable: the list is an answer of the engine, so group <answer> <key> serves it; a list read off one hop's
	// edges is not.
	groupable bool
	// callees: the batch the page's Op rows read their callees with, shared beyond the page (nil: the rows read)
	callees *calleeBatch
}

// answer runs r and records it as a new answer id of the session.
func (e *Engine) answer(ctx context.Context, r recipe, kind string) (*section, string, error) {
	s, err := e.rn.run(ctx, r)
	if err != nil {
		return nil, "", err
	}
	if g := s.Query.Generation; g != "" {
		if err := e.sess.pin(g); err != nil {
			return nil, "", err
		}
	}
	if err := e.rn.list(r); err != nil {
		return nil, "", err
	}
	return e.rn.wrap(s), e.sess.add(r, kind), nil
}

// list is the page of r's answer, its rows the answer's result.
func (e *Engine) list(ctx context.Context, r recipe, kind string, row rowFunc) (*obj, error) {
	s, id, err := e.answer(ctx, r, kind)
	if err != nil {
		return nil, err
	}
	return e.pageOf(&page{id: id, kind: kind, recipe: r, sec: s, rows: s.results(), row: row, groupable: true}), nil
}

// The budgets of text answers, for lists whose document does not say how many rows it wants (rows(first:) is always given in full):
// nested lists share about 40 rows across their parent's rows, at least 3 each; condition lists are never cut below 50 rows (they are written compactly).
const (
	nestedShared  = 40
	nestedMinimum = 3
	conditionRows = 50
)

func (e *Engine) pageOf(p *page) *obj {
	o := newObj(p.kind + "List")
	if p.kind == "Op" {
		o.vals["places"] = p.together()
	}
	o.page = p
	o.vals["answer"] = p.id
	o.vals["total"] = len(p.rows)
	o.vals["complete"] = p.sec.Complete
	o.vals["testCodeLeftOut"] = p.sec.TestCodeLeftOut
	if p.kind == "Function" {
		o.vals["inherited"], o.vals["inheritedTotal"] = nil, nil // no list looks for them but the one functions(...) sets them on
	}
	// the gaps are the whole list's, made when asked: a page asking only its rows (the next page of a list read page
	// by page) makes none of them
	o.lazy["gaps"] = func(context.Context, call) (any, error) { return e.gapsOf(p.recipe, p.sec), nil }
	o.lazy["rows"] = func(ctx context.Context, c call) (any, error) {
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
		if e.format == Text && !c.explicit {
			lim := first
			if c.nested {
				lim = max(nestedMinimum, nestedShared/max(1, e.parent))
			}
			if p.kind == "Condition" {
				lim = max(lim, conditionRows)
			}
			first = min(first, lim)
		}
		start = min(start, len(p.rows))
		end := min(start+max(first, 0), len(p.rows))
		if end < len(p.rows) {
			// rows follow this page: the next page's document takes the answer instead of making it again
			if err := e.rn.page(p.recipe); err != nil {
				return nil, err
			}
		}
		rows := make([]*obj, 0, end-start)
		// the calls shown are read together when a callee is asked (calleeBatch): the page's own batch, or the one
		// the page shares with its siblings (a relations page's calls lists)
		batch := p.callees
		if batch == nil {
			batch = &calleeBatch{parts: e.inParts()}
		}
		hops := &hopBatch{parts: e.inParts()} // the rows shown read their one-hop fields together (owner, captures, couldArrive)
		for _, n := range p.rows[start:end] {
			if err := ctx.Err(); err != nil {
				return nil, err
			}
			o := p.row(n, p.sec)
			if o != nil && o.typ == "Op" {
				o.callees = batch
				batch.add(n.Handle)
			}
			if o != nil && n.Handle != "" {
				o.hops = hops
				hops.add(n.Handle)
			}
			rows = append(rows, o)
		}
		v := e.views[p.id]
		v.start, v.shown = start, len(rows)
		e.views[p.id] = v
		if !c.nested {
			e.parent = len(rows)
		}
		return rows, nil
	}
	o.lazy["groups"] = func(ctx context.Context, c call) (any, error) {
		by, _ := c.args["by"].(string)
		all, err := e.groups(ctx, p, by)
		if err != nil {
			return nil, err
		}
		shown, _ := all.([]*obj)
		first, err := intArg(c.args, "first", len(shown))
		if err != nil {
			return nil, err
		}
		if first < 0 {
			return nil, refuse("groups: first %d is no number of groups", first)
		}
		v := e.views[p.id]
		if v.groups = len(shown); v.groupBy != "" {
			v.groups = 0
		}
		v.groupBy = by
		e.views[p.id] = v
		return shown[:min(first, len(shown))], nil
	}
	o.lazy["cohorts"] = func(ctx context.Context, c call) (any, error) {
		return e.cohorts(ctx, p, c.args, c.asks)
	}
	o.lazy["then"] = func(ctx context.Context, c call) (any, error) {
		if into, ok := c.args["intoPassed"].(bool); ok && !into {
			v := e.views[p.id]
			v.gonePast = true
			e.views[p.id] = v
		}
		return e.thenAll(ctx, p, c.args)
	}
	o.lazy["relations"] = func(ctx context.Context, _ call) (any, error) { return e.relations(ctx, p) }
	return o
}

// addGaps adds gaps to answer o's own, made when asked on a list (pageOf), and o is not complete.
func addGaps(o *obj, gaps []*obj) {
	o.vals["complete"] = false
	own, ok := o.lazy["gaps"]
	if !ok {
		have, _ := o.vals["gaps"].([]*obj)
		o.vals["gaps"] = append(have, gaps...)
		return
	}
	o.lazy["gaps"] = func(ctx context.Context, c call) (any, error) {
		have, err := own(ctx, c)
		if err != nil {
			return nil, err
		}
		listed, _ := have.([]*obj)
		return append(append([]*obj{}, listed...), gaps...), nil
	}
}

func intArg(args map[string]any, name string, def int) (int, error) {
	v, ok := args[name]
	if !ok || v == nil {
		return def, nil
	}
	switch t := v.(type) {
	case int64:
		return int(t), nil
	case int:
		return t, nil
	}
	return 0, fmt.Errorf("gql: argument %s is %T, not an integer", name, v)
}

func strArg(args map[string]any, name string) string {
	s, _ := args[name].(string)
	return s
}

func boolArg(args map[string]any, name string) bool {
	b, _ := args[name].(bool)
	return b
}

// listArg reads a list argument. A single value given for a list is a list of that one value (GraphQL input
// coercion): `field: "X"` filters as `field: ["X"]` does, never as no filter.
func listArg(args map[string]any, name string) []string {
	switch v := args[name].(type) {
	case string:
		return []string{v}
	case []any:
		out := make([]string, 0, len(v))
		for _, e := range v {
			if s, ok := e.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return []string{}
}

// gaps are the answer's breaks: where the graph stops, why, and what to read.
func (e *Engine) gaps(s *section) []*obj { return e.gapsOf(nil, s) }

// gapsOf is gaps of the answer s of recipe r.
func (e *Engine) gapsOf(r recipe, s *section) []*obj {
	out := make([]*obj, 0, len(s.Breaks))
	of, from := &gapsOf{r: r, breaks: s.Breaks, byID: s.byID, tests: s.Query.Filters.TestCode}, make([]gapOf, len(s.Breaks))
	for i := range s.Breaks {
		b := &s.Breaks[i]
		g := newObj("Gap")
		from[i] = gapOf{of: of, b: b}
		g.gap = &from[i]
		g.vals["kind"] = b.Kind
		g.vals["reason"] = b.Reason
		read := b.Detail
		if strings.Contains(read, dataUnit) {
			read = e.failureShown(read)
		}
		if len(b.Candidates) > 0 && !markers(b.Candidates) {
			var names []string
			for _, c := range b.Candidates[:min(3, len(b.Candidates))] {
				if n, ok := s.byID[c.To]; ok {
					names = append(names, e.short(n.Name))
				}
			}
			if read != "" {
				read += "; "
			}
			read += fmt.Sprintf("%d candidate%s", len(b.Candidates), plural(len(b.Candidates)))
			if len(names) > 0 {
				read += ": " + strings.Join(names, ", ")
			}
		}
		if b.Kind == "shape_unknown" && b.Paths > 0 {
			// a similarity scope's break is stated once for every class of the answer it stands in: how many
			read += fmt.Sprintf(" (%d class%s of this answer)", b.Paths, pluralEs(b.Paths))
		}
		g.vals["read"] = nilIfEmpty(read)
		g.vals["place"], g.vals["at"] = nil, nil
		if n, ok := s.byID[b.At]; ok {
			g.vals["place"] = nilIfEmpty(place(n))
			g.vals["at"] = e.short(n.Name)
		}
		if b.Reason == "StubVersion" {
			if n, ok := s.byID[b.FarKey]; ok && attr(n, query.AttrCalleeOtherVersion) != "" {
				key := attr(n, query.AttrCalleeOtherVersion)
				delete(g.vals, "read")
				g.lazy["read"] = func(ctx context.Context, _ call) (any, error) { return e.otherVersionOf(ctx, key) }
			}
		}
		out = append(out, g)
	}
	slices.SortStableFunc(out, func(a, b *obj) int { return cmp.Compare(b.gap.b.LinesLost, a.gap.b.LinesLost) })
	return out
}

// markers reports whether every candidate of a gap is a fallback node: the open marker of an unresolved call, whose
// rule the gap's detail states. It is no list of what could be called (Op.couldArrive lists that), so it is not
// counted as candidates.
func markers(cands []query.Edge) bool {
	for _, c := range cands {
		if h, err := query.ParseHandle(c.Handle); err != nil || h.Kind != query.HandleFallback {
			return false
		}
	}
	return true
}

func plural(n int) string {
	if n == 1 {
		return ""
	}
	return "s"
}

func nilIfEmpty(s string) any {
	if s == "" {
		return nil
	}
	return s
}

// pluralEs is "es" for a count other than one.
func pluralEs(n int) string {
	if n == 1 {
		return ""
	}
	return "es"
}
