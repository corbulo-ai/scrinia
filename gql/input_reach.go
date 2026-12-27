package gql

import (
	"context"
	"fmt"
	"maps"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// inputReach lists what function f returns, raises, writes or tests whose value an input of the sources reaches: the
// reads are followed by value through the whole program (stored query reach-tested), once per document for every
// function asked. What a condition testing such a value decides is not followed and is a gap (testedValues): followed through the whole
// program, or through the functions f's calls reach alone, a condition arrives where everything decides everything.
func (e *Engine) inputReach(ctx context.Context, f string, args map[string]any) (any, error) {
	srcs := listArg(args, "source")
	if len(srcs) == 0 {
		return nil, refuse("reachedByInput source: name the input sources to follow")
	}
	reads, found, err := e.programReads(ctx, srcs)
	if err != nil {
		return nil, err
	}
	byValue := wholeFlow(storedQuery("reach-tested"), "Function.reachedByInput lists every value reached")
	byValue["keepEnds"] = inputEnds
	all, flowed, err := e.from(ctx, reads, byValue)
	if err != nil {
		return nil, err
	}
	nodes, err := ownedStep(f, []string{"value"}, nil)
	if err != nil {
		return nil, err
	}
	owned, err := e.rn.run(ctx, recipe{nodes})
	if err != nil {
		return nil, err
	}
	r := combined(query.AskIntersect, all, recipe{nodes})
	if g := flowed.Query.Generation; g != "" {
		if err := e.sess.pin(g); err != nil {
			return nil, err
		}
	}
	// r is the recipe a later document reads the rows by. Here they are picked from the one answer every function asked
	// shares: the set operation copies and sorts the whole of it for each.
	id, held := e.sess.add(r, "InputReach"), e.rn.wrap(owned)
	from, err := e.startNodes(ctx, reads, flowed)
	if err != nil {
		return nil, err
	}
	unsure := map[int]bool{} // the reads whose own trail the flow does not tell from the others'
	notTold(flowed, from, unsure)
	rows, _, _ := rowsOf(flowed, held, unsure)
	own, err := e.unpassed(ctx, all, flowed, from, rows)
	if err != nil {
		return nil, err
	}
	notTold(own.flow, from, unsure)
	rows, tested, maybe := rowsOf(flowed, held, unsure)
	kinds := func(n *query.Node) []string { return attrs(flowed.byID[n.ID], "end") }
	entries := passedEdges(flowed, own.flow)
	handing := sync.OnceValues(func() (map[string]*query.Node, error) { return e.passingFunctions(ctx, flowed, entries) })
	row := func(n *query.Node, s *section) *obj {
		o := newObj("InputReach")
		o.vals["op"] = e.opRow(n, s)
		for field, end := range map[string]string{"returned": "returned", "written": "written", "raised": "panic", "tested": "tested"} {
			o.vals[field] = slices.Contains(kinds(n), end)
		}
		ops, passed := []*obj{}, []*obj{}
		for _, k := range startsOf(flowed.byID[n.ID], flowed) {
			if unsure[k] {
				continue
			}
			if own.by(n.ID, k) {
				ops = append(ops, e.opRow(from[k], s))
				continue
			}
			p := newObj("PassedInput")
			p.vals["read"] = e.opRow(from[k], s)
			p.lazy["callers"] = func(context.Context, call) (any, error) {
				byNode, err := handing()
				if err != nil {
					return nil, err
				}
				return passers(flowed, entries, byNode, k, e.functionRow), nil
			}
			passed = append(passed, p)
		}
		o.vals["from"], o.vals["passedIn"] = ops, passed
		return o
	}
	o := e.pageOf(&page{id: id, kind: "InputReach", recipe: r, sec: flowed, rows: rows, row: row})
	delete(o.lazy, "gaps") // the answer's own are those of the whole program: stoppedHere
	o.vals["gaps"] = []*obj{}
	// the flow is asked whole, so its frontier is where it would enter a function only tests run: left out, not unknown
	o.vals["testCodeLeftOut"] = flowed.TestCodeLeftOut + found - len(flowed.Query.Starts) + len(flowed.Frontier)
	o.vals["complete"] = len(flowed.Breaks) == 0
	here := stopsIn(flowed, held)
	if gaps := slices.Concat(e.testedValues(flowed, tested), e.partsTaken(flowed, rows), notApart(maybe, from), e.stoppedHere(flowed, here)); len(gaps) > 0 {
		addGaps(o, gaps)
	}
	var in, may []*obj
	var asked bool
	decided := func(ctx context.Context) ([]*obj, []*obj, error) { // the rows and the gap of one question, asked once
		if !asked {
			var err error
			if in, may, err = e.testedInCallees(ctx, f, flowed, from, unsure); err != nil {
				return nil, nil, err
			}
			asked = true
		}
		return in, may, nil
	}
	var way *section
	var noRule []*obj
	back := func(ctx context.Context) (*section, []*obj, error) { // the way back and the gap it has of its own, asked once
		if way == nil {
			w, err := e.wayBack(ctx, f)
			if err != nil {
				return nil, nil, err
			}
			outside, err := e.outsideValues(ctx, w)
			if err != nil {
				return nil, nil, err
			}
			way, noRule = w, e.unruled(outside)
		}
		return way, noRule, nil
	}
	told, _ := o.vals["gaps"].([]*obj)
	delete(o.vals, "gaps") // made when asked: the way back from the function and its calls are questions of their own
	gaps := func(ctx context.Context) ([]*obj, error) {
		behind, unruled, err := back(ctx)
		if err != nil {
			return nil, err
		}
		near := e.inputMeets(behind, flowed, from, here, func(id string, k int) bool {
			n, ok := flowed.byID[id]
			return ok && !unsure[k] && slices.Contains(startsOf(n, flowed), k)
		})
		_, may, err := decided(ctx)
		if err != nil {
			return nil, err
		}
		return slices.Concat(near, unruled, may, told), nil
	}
	o.lazy["gaps"] = func(ctx context.Context, _ call) (any, error) { return gaps(ctx) }
	if o.vals["complete"] == true { // so far: it is where no gap is told
		delete(o.vals, "complete")
		o.lazy["complete"] = func(ctx context.Context, _ call) (any, error) {
			all, err := gaps(ctx)
			return len(all) == 0, err
		}
	}
	o.lazy["testedInCallees"] = func(ctx context.Context, _ call) (any, error) {
		rows, _, err := decided(ctx)
		return rows, err
	}
	return o, nil
}

// rowsOf are the nodes of the function asked, whose nodes are held's, that a row of flowed is of, those of them a
// condition tests, and the reads that may reach one of them, no row naming it: of unsure, whose own trail is not known.
func rowsOf(flowed, held *section, unsure map[int]bool) (rows, tested []*query.Node, maybe map[int]bool) {
	maybe = map[int]bool{}
	for _, n := range flowed.results() {
		if _, ok := held.byID[n.ID]; !ok {
			continue
		}
		sure := false
		for _, k := range startsOf(n, flowed) {
			if unsure[k] {
				maybe[k] = true
			} else {
				sure = true
			}
		}
		if !sure {
			continue // reached by no read known to: by one read's value in a call another made, or by a read in maybe
		}
		kinds := attrs(n, "end")
		if slices.ContainsFunc(kinds, func(k string) bool { return slices.Contains(inputEnds, k) }) {
			rows = append(rows, n)
		}
		if slices.Contains(kinds, "tested") {
			tested = append(tested, n)
		}
	}
	return rows, tested, maybe
}

// notTold adds to unsure the reads (their positions in from) whose own trail answer s does not tell from the others'.
func notTold(s *section, from []*query.Node, unsure map[int]bool) {
	if s == nil {
		return
	}
	for _, b := range s.Breaks {
		if b.Detail != query.StartNotApart {
			continue
		}
		unsure[slices.IndexFunc(from, func(n *query.Node) bool { return n.ID == b.At })] = true
	}
}

// ownTrails are what the reads of a flow reach by themselves, no caller handing the value to an entry, for the reads
// that come to an entry's input; every other read reaches by itself all it reaches.
type ownTrails struct {
	inputs map[string]bool // the entries' inputs the flow comes to: a parameter, the state an entry starts with
	flow   *section        // stored query reach-tested-own from the reads at of them; nil until a row needs it
	at     map[int]int     // the read's position among flow's starts, by its position in the whole flow's
}

// by reports whether read k reaches node id by itself.
func (o *ownTrails) by(id string, k int) bool {
	if o.flow == nil {
		return true
	}
	i, handed := o.at[k]
	if !handed {
		return true
	}
	n, ok := o.flow.byID[id]
	return ok && slices.Contains(startsOf(n, o.flow), i)
}

// unpassed are the own trails of the reads from of flowed, the answer of recipe all. The question stopped at the
// entries' inputs is asked only where a trail of flowed leads to one of rows through such an input, and once per
// document; else every read of a row is the function's or its callees' own.
func (e *Engine) unpassed(ctx context.Context, all recipe, flowed *section, from, rows []*query.Node) (*ownTrails, error) {
	if flowed.own == nil {
		inputs, err := e.entryInputs(ctx, all)
		if err != nil {
			return nil, err
		}
		flowed.own = &ownTrails{inputs: inputs, at: map[int]int{}}
	}
	own := flowed.own
	if own.flow != nil || len(own.inputs) == 0 || !comesThrough(flowed, rows, own.inputs) {
		return own, nil
	}
	handed := map[int]bool{}
	for id := range own.inputs {
		for _, k := range startsOf(flowed.byID[id], flowed) {
			handed[k] = true
		}
	}
	var starts []string
	for _, k := range slices.Sorted(maps.Keys(handed)) {
		starts = append(starts, from[k].Handle)
	}
	q := storedQuery("reach-tested-own")
	q["narrow"] = map[string]any{"where": map[string]any{"not": ownedByTests()}}
	s, err := queryStep(q, starts, false)
	if err != nil {
		return nil, err
	}
	s.In = map[string]int{testRun: 0}
	sec, err := e.rn.run(ctx, recipe{testOnlyStep()}.then(s))
	if err != nil {
		return nil, err
	}
	own.flow = e.rn.wrap(sec)
	for i, id := range sec.Query.Starts {
		own.at[slices.IndexFunc(from, func(n *query.Node) bool { return n.ID == id })] = i
	}
	return own, nil
}

// entryInputs are the nodes of the answer of recipe all that are an entry's input: a parameter a call gives, the state
// an entry starts with.
func (e *Engine) entryInputs(ctx context.Context, all recipe) (map[string]bool, error) {
	given, err := findStep([]string{"value"}, when{"entryKind": "@input-entries", "has": []any{map[string]any{"family": "arg", "adj": "in"}}})
	if err != nil {
		return nil, err
	}
	state, err := findStep([]string{"memory"}, when{"entryKind": "@input-entries", "mem": []string{"Entry"}})
	if err != nil {
		return nil, err
	}
	given.Do, given.Args = doOn, []int{len(all) - 1}
	state.Do, state.Args = given.Do, given.Args
	sec, err := e.rn.run(ctx, all.then(given, state, step{Do: string(query.AskUnion), Args: []int{len(all), len(all) + 1}}))
	if err != nil {
		return nil, err
	}
	out := map[string]bool{}
	for _, n := range e.rn.wrap(sec).results() {
		out[n.ID] = true
	}
	return out, nil
}

// comesThrough reports whether edges of s lead to one of rows through a node of via.
func comesThrough(s *section, rows []*query.Node, via map[string]bool) bool {
	seen := map[string]bool{}
	var todo []string
	for _, n := range rows {
		todo = append(todo, n.ID)
	}
	for len(todo) > 0 {
		id := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[id] {
			continue
		}
		if via[id] {
			return true
		}
		seen[id] = true
		todo = append(todo, s.edgesInto(id)...)
	}
	return false
}

// notApart is the gap that counts and names the reads (their positions in from) that may reach a value of the function
// asked, or may reach only what another read's call does: following each alone would cost more than following all did.
func notApart(reads map[int]bool, from []*query.Node) []*obj {
	if len(reads) == 0 {
		return nil
	}
	var at []string
	for _, k := range slices.Sorted(maps.Keys(reads)) {
		at = append(at, place(from[k]))
	}
	return []*obj{notRecorded(fmt.Sprintf("%d read%s may reach a value of this function, and no row names %s: each goes through a "+
		"function value other reads go through too, and following each alone would cost more than following all of them did: %s",
		len(at), plural(len(at)), map[bool]string{true: "it", false: "them"}[len(at) == 1], strings.Join(at, ", ")))}
}

// partsTaken are the gaps of the places where a part of a collection is taken (xs[1:]) on the way of a read to one of
// rows: the flow follows the collection's elements together, so the value may be one the part leaves out.
func (e *Engine) partsTaken(flowed *section, rows []*query.Node) []*obj {
	var out []*obj
	seen, placed := map[string]bool{}, map[string]bool{}
	var todo []string
	for _, n := range rows {
		todo = append(todo, n.ID)
	}
	for len(todo) > 0 {
		id := todo[len(todo)-1]
		todo = todo[:len(todo)-1]
		if seen[id] {
			continue
		}
		seen[id] = true
		if n, ok := flowed.byID[id]; ok && attr(n, "op") == "Slice" && !placed[place(n)] {
			placed[place(n)] = true
			g := notRecorded("a part of a collection is taken here: which of its elements an input's value is in is not followed, so a row it leads to may hold another")
			g.vals["place"], g.vals["at"] = nilIfEmpty(place(n)), e.short(n.Name)
			out = append(out, g)
		}
		todo = append(todo, flowed.edgesInto(id)...)
	}
	slices.SortFunc(out, func(a, b *obj) int { return strings.Compare(fmt.Sprint(a.vals["place"]), fmt.Sprint(b.vals["place"])) })
	return out
}

// inputEnds are the ends a row of reachedByInput is one of.
var inputEnds = []string{"tested", "returned", "written", "panic"}

// stopsIn reports of a break of answer s whether its trail stops in the function asked, whose nodes are owned's, or may
// go on into it (a candidate).
func stopsIn(s, owned *section) func(query.Break) bool {
	var fn string
	for _, n := range owned.byID {
		if n.Kind == query.NodeCallable {
			fn = n.Name
		}
	}
	in := func(id string) bool {
		if _, ok := owned.byID[id]; ok {
			return true
		}
		n, ok := s.byID[id]
		return ok && n.Kind == "memory" && strings.HasPrefix(n.Name, fn+" memory#")
	}
	return func(b query.Break) bool {
		return in(b.At) || slices.ContainsFunc(b.Candidates, func(c query.Edge) bool { return in(c.To) })
	}
}

// stoppedHere are the gaps of answer s where a trail stops in the function asked, or may go on into it (here), and one
// that counts the others by reason, with their place where it is one: any of them may lead here, none is known to.
func (e *Engine) stoppedHere(s *section, here func(query.Break) bool) []*obj {
	elsewhere, at := map[string]int{}, map[string]bool{}
	kept := *s.Section
	kept.Breaks = nil
	for _, b := range s.Breaks {
		if b.Detail == query.StartNotApart {
			continue // notApart's
		}
		if here(b) {
			kept.Breaks = append(kept.Breaks, b)
			continue
		}
		elsewhere[b.Reason]++
		if n, ok := s.byID[b.At]; ok {
			at[place(n)] = true
		} else {
			at[""] = true
		}
	}
	out := e.gaps(e.rn.wrap(&kept))
	if len(elsewhere) == 0 {
		return out
	}
	total, by := 0, []string{}
	for _, reason := range slices.Sorted(maps.Keys(elsewhere)) {
		total += elsewhere[reason]
		by = append(by, fmt.Sprintf("%s %d", reason, elsewhere[reason]))
	}
	rest := notRecorded(fmt.Sprintf("in other functions a trail stops %d time%s (%s): any of them may lead here, none is known to",
		total, plural(total), strings.Join(by, ", ")))
	if len(at) == 1 {
		for only := range at {
			rest.vals["place"] = nilIfEmpty(only)
		}
	}
	return append(out, rest)
}

// testedValues are the gaps of the conditions that test a value an input reaches: one per place in the function asked
// (own), and one that counts the places elsewhere, any of which may decide what the function is given or whether it runs.
func (e *Engine) testedValues(flowed *section, own []*query.Node) []*obj {
	gap := func(at *query.Node, read string) *obj {
		g := notRecorded(read)
		if at != nil {
			g.vals["place"], g.vals["at"] = nilIfEmpty(place(at)), e.short(at.Name)
		}
		return g
	}
	var out []*obj
	here, seen := map[string]bool{}, map[string]bool{}
	for _, n := range own {
		here[n.ID] = true
		if at := place(n); !seen[at] {
			seen[at] = true
			out = append(out, gap(n, "a condition tests a value an input reaches: what runs only under it is not followed"))
		}
	}
	elsewhere := map[string]bool{}
	for _, n := range flowed.results() {
		if !here[n.ID] && slices.Contains(attrs(n, "end"), "tested") {
			elsewhere[place(n)] = true
		}
	}
	if len(elsewhere) > 0 {
		out = append(out, gap(nil, fmt.Sprintf(
			"conditions of other functions test a value an input reaches, at %d places: what they decide is not followed", len(elsewhere))))
	}
	return out
}

// inputReads are the reads the question starts at: each read of production code whose value enters from one of the
// sources, and each library call that writes such a value into memory.
func inputReads(srcs []string) (recipe, error) {
	var reads recipe
	for _, held := range []string{"inputSources", "writtenSources"} {
		w := production(false)
		w[held] = srcs
		s, err := queryStep(findQuery([]string{"value"}, w), nil, false)
		if err != nil {
			return nil, err
		}
		if reads == nil {
			reads = recipe{s}
			continue
		}
		reads = combined(query.AskUnion, reads, recipe{s})
	}
	return reads, nil
}

// testRun is the name the questions give the functions only tests run (testOnlyStep).
const testRun = "test-run"

// ownedByTests holds on an operation of a function only tests run.
func ownedByTests() map[string]any {
	return map[string]any{"kinds": []string{"value"}, "has": []any{map[string]any{"family": "owns", "adj": "in",
		"to": map[string]any{"in": map[string]any{"answer": testRun}}}}}
}

// programReads are the reads of srcs (inputReads) a program of the repository may run: those of functions only tests
// run are left out, found is how many reads there are with them.
func (e *Engine) programReads(ctx context.Context, srcs []string) (reads recipe, found int, err error) {
	all, err := inputReads(srcs)
	if err != nil {
		return nil, 0, err
	}
	s, err := e.rn.run(ctx, all)
	if err != nil {
		return nil, 0, err
	}
	out := recipe{testOnlyStep()}
	st, err := queryStep(findQuery([]string{"value"}, ownedByTests()), nil, false)
	if err != nil {
		return nil, 0, err
	}
	st.In = map[string]int{testRun: 0}
	return combined(query.AskMinus, all, append(out, st)), len(s.Result), nil
}

// from runs question q from every result of recipe starts, never through a function only tests run.
func (e *Engine) from(ctx context.Context, starts recipe, q map[string]any) (recipe, *section, error) {
	q["narrow"] = map[string]any{"where": map[string]any{"not": ownedByTests()}}
	s, err := queryStep(q, nil, false)
	if err != nil {
		return nil, nil, err
	}
	r := starts.then(testOnlyStep())
	s.Do, s.Args, s.In = doFrom, []int{len(starts) - 1}, map[string]int{testRun: len(r) - 1}
	r = r.then(s)
	sec, err := e.rn.run(ctx, r)
	if err != nil {
		return nil, nil, err
	}
	return r, e.rn.wrap(sec), nil
}

// startsOf are the starts of answer s that reach its node n: an answer asked from one start leaves Node.Starts empty.
func startsOf(n *query.Node, s *section) []int {
	if len(s.Query.Starts) == 1 {
		return []int{0}
	}
	return n.Starts
}

// startNodes are the nodes of answer reads that flowed, asked from them, started at, by their position among its starts
// (query.Node.Starts).
func (e *Engine) startNodes(ctx context.Context, reads recipe, flowed *section) ([]*query.Node, error) {
	s, err := e.rn.run(ctx, reads)
	if err != nil {
		return nil, err
	}
	byID := e.rn.wrap(s).byID
	out := make([]*query.Node, len(flowed.Query.Starts))
	for i, id := range flowed.Query.Starts {
		n, ok := byID[id]
		if !ok {
			return nil, defect("start %s is no node of the answer it was taken from", id)
		}
		out[i] = n
	}
	return out, nil
}

// passedEdges are the edges of flowed over which a caller hands a value to an entry: into a node the question that
// stops at an entry's input (reach-tested-own) reached and did not go on from, from another function.
func passedEdges(flowed, unpassed *section) []query.Edge {
	if unpassed == nil {
		return nil // no row is reached through an entry's input
	}
	stopped := map[string]bool{}
	for _, f := range unpassed.Frontier {
		stopped[f.At] = true
	}
	var out []query.Edge
	for _, ed := range flowed.Edges {
		if stopped[ed.To] && (ed.Family == "arg" || ed.Family == "invoke" || ed.Family == "cell-caller") {
			out = append(out, ed)
		}
	}
	return out
}

// passers are the functions that hand read k to an entry, each once: those the passing edges it arrives at lead from
// (byNode, passingFunctions).
func passers(flowed *section, passing []query.Edge, byNode map[string]*query.Node, k int, row rowFunc) []*obj {
	out, seen := []*obj{}, map[string]bool{}
	for _, ed := range passing {
		n, ok := flowed.byID[ed.From]
		if !ok || !slices.Contains(startsOf(n, flowed), k) {
			continue
		}
		if f, ok := byNode[n.ID]; ok && !seen[f.ID] {
			seen[f.ID] = true
			out = append(out, row(f, nil))
		}
	}
	return out
}

// passingFunctions is the function each node a passing edge leads from stands in, by the node's id: the owner of an
// operation, asked once for all of them, and for the memory nodes, which no stored edge leads from to their function,
// the function their name begins with ("pkg.f memory#4"), found once for all of them.
func (e *Engine) passingFunctions(ctx context.Context, flowed *section, passing []query.Edge) (map[string]*query.Node, error) {
	out := map[string]*query.Node{}
	inMemory := map[string][]string{} // function name: the memory nodes that carry it
	var ops, patterns []string
	seen := map[string]bool{}
	for _, ed := range passing {
		n, ok := flowed.byID[ed.From]
		if !ok || seen[n.ID] {
			continue
		}
		seen[n.ID] = true
		if n.Kind != "memory" {
			ops = append(ops, n.Handle)
			continue
		}
		name, _, ok := strings.Cut(n.Name, " memory#")
		if !ok {
			return nil, defect("memory node %s is named %q, not by its function", n.ID, n.Name)
		}
		if inMemory[name] == nil {
			patterns = append(patterns, regexp.QuoteMeta(name))
		}
		inMemory[name] = append(inMemory[name], n.ID)
	}
	if len(ops) > 0 {
		s, err := queryStep(map[string]any{"ask": "follow", "direction": "backward",
			"rules": []any{map[string]any{"via": "in", "family": "owns", "adj": "in", "from": map[string]any{"kinds": []string{"value"}},
				"to": map[string]any{"kinds": []string{"callable"}}, "stop": true}},
			"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"callable"}}}}}, ops, true)
		if err != nil {
			return nil, err
		}
		sec, err := e.rn.run(ctx, recipe{s})
		if err != nil {
			return nil, err
		}
		w := e.rn.wrap(sec)
		for _, ed := range w.Edges { // an edge of a backward answer leads from its start, or as stored
			for _, end := range [][2]string{{ed.From, ed.To}, {ed.To, ed.From}} {
				if f, ok := w.byID[end[1]]; ok && f.Kind == query.NodeCallable {
					out[end[0]] = f
				}
			}
		}
	}
	if len(patterns) > 0 {
		w := when{"repo": "yes"}
		names(w, nameOf("callable", "^("+strings.Join(patterns, "|")+")$"))
		s, err := queryStep(findQuery([]string{"callable"}, w), nil, true)
		if err != nil {
			return nil, err
		}
		sec, err := e.rn.run(ctx, recipe{s})
		if err != nil {
			return nil, err
		}
		for _, f := range e.rn.wrap(sec).results() {
			for _, id := range inMemory[f.Name] {
				out[id] = f
			}
		}
	}
	for id := range seen {
		if out[id] == nil {
			return nil, defect("node %s hands an input to an entry and no function holds it", id)
		}
	}
	return out, nil
}
