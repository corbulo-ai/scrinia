package callertest

import (
	"maps"
	"slices"
	"sort"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// answer is the question's answer by node and by the rule (via) of each edge.
type answer struct {
	nodes     map[string]*query.Node
	out       map[string]map[string][]query.Edge // via → node → its edges, by slot
	trees     map[string]outcome                 // by function and the body given to it
	open      map[string]bool                    // the functions being shaped
	ends      map[string][]string
	heard     map[string]bool          // tested()
	handed    map[string]bool          // handedOn()
	refused   map[string]map[bool]bool // reverts()
	testing   map[string]bool          // the conditions being read
	tests     map[string]*Test         // by condition and side, as test() made it
	made      map[string][]string      // parts()
	joined    map[string]bool          // the conditions another one joins (skips)
	said      map[string]string        // the values written so far in the text being made
	inside    map[string]string        // the function each call stands in (storesBeside)
	keeps     []callerWrite            // stored(), once keepsMade
	keepsMade bool
	library   map[string][]*query.CallSummary // by call: what the summaries of the library function it runs state
}

func newAnswer(s *query.Section) *answer {
	a := &answer{nodes: map[string]*query.Node{}, out: map[string]map[string][]query.Edge{}, trees: map[string]outcome{},
		open: map[string]bool{}, ends: map[string][]string{}, testing: map[string]bool{}, tests: map[string]*Test{},
		made: map[string][]string{}, library: map[string][]*query.CallSummary{}}
	for i := range s.Nodes {
		a.nodes[s.Nodes[i].ID] = &s.Nodes[i]
	}
	for _, e := range s.Edges {
		if a.out[e.Kind] == nil {
			a.out[e.Kind] = map[string][]query.Edge{}
		}
		a.out[e.Kind][e.From] = append(a.out[e.Kind][e.From], e)
	}
	for _, by := range a.out {
		for _, es := range by {
			sort.SliceStable(es, func(i, j int) bool { return es[i].Slot < es[j].Slot })
		}
	}
	return a
}

func (a *answer) to(via, from string) []string {
	var out []string
	for _, e := range a.out[via][from] {
		if !slices.Contains(out, e.To) {
			out = append(out, e.To)
		}
	}
	return out
}

func (a *answer) attrs(id, name string) []string {
	var out []string
	if n := a.nodes[id]; n != nil {
		for _, at := range n.Attrs {
			if at.Name == name {
				out = append(out, at.Value)
			}
		}
	}
	return out
}

func (a *answer) attr(id, name string) string {
	if vs := a.attrs(id, name); len(vs) > 0 {
		return vs[0]
	}
	return ""
}

func (a *answer) notRead(at, why string) *Test { return &Test{Kind: NotRead, Node: at, Why: why} }

// codeNotRead is notRead of code: whether it returns, reverts or ends the whole call is not known either.
func (a *answer) codeNotRead(at, why string) *Test {
	t := a.notRead(at, why)
	t.unreadCode = true
	return t
}

// outcome is what a function asks of a run that returns from it (returns), of one that ends the whole call in it, by assembly's
// return or stop (halts; noReturn where none does), and of either. skips are the tests of the caller of which both sides go on in it and in what
// it calls (answer.skips).
type outcome struct {
	returns, halts, whole *Test
	skips                 []*Test
}

// returning is the outcome of what only returns.
func returning(t *Test) outcome { return outcome{returns: t, halts: &Test{Kind: noReturn}, whole: t} }

// function is what function fn asks, given body to run at its placeholder ("" for none).
func (a *answer) function(fn, body string) outcome {
	k := fn + "\x00" + body
	if t, ok := a.trees[k]; ok {
		return t
	}
	if a.open[k] {
		return returning(a.codeNotRead(fn, "it calls itself"))
	}
	a.open[k] = true
	t := a.shape(fn, body)
	delete(a.open, k)
	a.trees[k] = t
	return t
}

func (a *answer) shape(fn, body string) outcome {
	var returns, stops, reverts []string // reverts: the stops that end no run well
	ends := a.to("ends at", fn)
	for _, b := range ends {
		if a.attr(b, "blockIx") != "0" && len(a.to("after", b)) == 0 {
			continue // no run comes to it: what the source writes after a revert
		}
		switch a.attr(b, "exit") {
		case "Return":
			returns = append(returns, b)
		case "Panic":
			stops, reverts = append(stops, b), append(reverts, b)
		case "NoReturn": // its call is told by what it asks
		default:
			return returning(a.codeNotRead(b, "how it ends is not known"))
		}
	}
	if len(ends) == 0 {
		return returning(a.codeNotRead(fn, "its body is not held"))
	}
	calls := a.callsOf(fn, body)
	halting := false
	for _, c := range calls {
		halting = halting || c.asks.halts.Kind != noReturn
		if c.asks.returns.Kind == noReturn { // a run does not come past it
			stops = append(stops, c.block)
			if c.asks.halts.Kind == noReturn {
				reverts = append(reverts, c.block)
			}
		}
	}
	if len(returns)+len(stops) == 0 {
		return returning(a.codeNotRead(fn, "how it ends is not known"))
	}
	stopping := map[string]bool{} // the branches with a revert below: one of their sides does not go on
	for _, s := range reverts {
		for b := range a.sides(s) {
			stopping[b] = true
		}
	}
	var back, halts []*Test
	for _, r := range returns {
		back = append(back, a.way(r, nil, stops, calls, stopping))
	}
	skips := a.skips(fn, body, stopping)
	if !halting {
		t := ways(back)
		if t.Kind == noReturn {
			t = &Test{Kind: noReturn, over: a.comeTo(calls)}
		}
		o := returning(t)
		o.skips = skips
		return o
	}
	for i, c := range calls {
		if c.asks.halts.Kind != noReturn {
			halts = append(halts, a.way(c.block, &calls[i], stops, calls, stopping))
		}
	}
	return outcome{returns: ways(back), halts: ways(halts), whole: ways(append(back, halts...)), skips: skips}
}

// comeTo is the unread code of calls that a run comes to: a block after a revert has none.
func (a *answer) comeTo(calls []call) []*Test {
	var out []*Test
	for _, c := range calls {
		if a.attr(c.block, "blockIx") == "0" || len(a.to("after", c.block)) > 0 {
			out = append(out, c.asks.returns.codeUnread()...)
		}
	}
	return out
}

// call is a call of a function: where it stands and what the function it runs asks.
type call struct {
	at, block string
	slot      uint32
	asks      outcome
}

// callsOf are the operations of fn that ask something of who runs them: its calls, and the checked subtractions from an entry
// of the caller's, which revert where it holds less.
func (a *answer) callsOf(fn, body string) []call {
	var out []call
	for _, c := range append(a.to("calls at", fn), a.to("subtracts at", fn)...) {
		t := a.called(c, body)
		if t.returns.Kind == noTest && t.halts.Kind == noReturn {
			continue
		}
		for _, e := range a.out["stands in"][c] {
			out = append(out, call{at: c, block: e.To, slot: e.Slot, asks: t})
		}
	}
	return out
}

// called is what call c asks of who runs it, in a function given body.
func (a *answer) called(c, body string) outcome {
	callee := a.attr(c, "callee")
	switch {
	case a.attr(c, "op") == "Operator":
		return returning(a.subtraction(c))
	case a.attr(c, "op") == "OpaqueStmt":
		if slices.Contains([]string{"ParseRecovery", "NotBuilt", "UnsupportedConstruct"}, a.attr(c, "opOpen")) {
			return returning(a.codeNotRead(c, "a statement here is not read"))
		}
		return returning(&Test{Kind: noTest}) // an event whose declaration is not in the index
	case delegates(callee):
		// the code runs as this contract's own: msg.sender there is this function's caller, and a test of it is not seen here
		return returning(a.notRead(c, "the code that "+builtin(callee)+" runs is not read, and it sees the same caller"))
	case strings.Contains(callee, ":builtin.") && a.attr(c, "noReturn") == "ProcessExit":
		return outcome{returns: &Test{Kind: noReturn}, halts: &Test{Kind: noTest}, whole: &Test{Kind: noTest}}
	case strings.Contains(callee, ":builtin."):
		return returning(&Test{Kind: noTest})
	case a.attr(c, "op") == "OpaqueCall" && a.attr(c, "recoverCover") == "Covered":
		return returning(&Test{Kind: noTest}) // a try calls another contract, and its revert is caught
	case a.attr(c, "op") == "OpaqueCall":
		// which code runs is not known: another contract's, or this one's (a function a library attaches), which sees the same caller
	case a.attr(c, "internalCall") == "no":
		return returning(a.outside(c))
	case a.attr(c, "internalCall") != "yes":
		return returning(a.codeNotRead(c, "whether "+last(callee)+" runs in this contract is not known"))
	case a.message(c):
		return returning(a.sent(c, callee))
	}
	return a.ran(c, callee, body)
}

// message reports whether call c is a message the contract sends itself (this.f()): the caller f sees is the contract.
func (a *answer) message(c string) bool {
	return a.attr(c, "internalCall") == "yes" && a.attr(c, "receiverWritten") == "yes"
}

// sent is what message c of the contract to itself asks of the outer caller. A revert there may be caught, and its return ends that
// message alone. A test of the caller is there one of this contract, which the answer does not decide.
func (a *answer) sent(c, callee string) *Test {
	if a.attr(c, "recoverCover") == "Covered" {
		return &Test{Kind: noTest}
	}
	t := a.ran(c, callee, "").whole
	if t.asksCaller() {
		of := a.notRead(c, "this."+last(callee)+"() tests a caller that is this contract there")
		of.files = t.Missing()
		return of
	}
	return t
}

// ran is what the function that call c runs asks, in a function given body.
func (a *answer) ran(c, callee, body string) outcome {
	if body != "" && a.attr(c, "dispatch") == "function_value" {
		return a.function(body, "")
	}
	given := ""
	for _, v := range a.to("given the body", c) {
		for _, b := range a.to("the body", v) {
			given = b
		}
	}
	var trees []outcome
	for _, p := range a.to("runs", c) {
		for _, f := range a.to("of the function", p) {
			trees = append(trees, a.function(f, given))
		}
	}
	trees = append(trees, a.summarised(c, given)...)
	if len(trees) == 0 {
		t := a.codeNotRead(c, "which function a call here runs is not known") // the graph has no name for it (super.f() past a base not read)
		if callee != "" {
			t.Why, t.lacks = "the code of "+last(callee)+" is not in the index", []string{last(callee)}
		}
		if file, _, ok := strings.Cut(callee, ".sol."); ok {
			t.files = []string{file + ".sol"}
		}
		if given != "" { // the body runs, if at all, under a modifier that is not read
			return under(t, a.function(given, ""))
		}
		return returning(t)
	}
	same := !slices.ContainsFunc(trees, func(o outcome) bool {
		return o.returns.key() != trees[0].returns.key() || o.halts.key() != trees[0].halts.key()
	})
	var skips []*Test
	for _, t := range trees {
		skips = append(skips, t.skips...)
	}
	switch {
	case a.attr(c, "opOpen") != "":
		return returning(a.codeNotRead(c, "not every function "+last(callee)+" can be is known"))
	case same:
		o := trees[0]
		o.skips = skips
		return o
	case slices.ContainsFunc(trees, func(o outcome) bool { return o.returns.OfCaller() || o.halts.Kind != noReturn }):
		return returning(a.codeNotRead(c, last(callee)+" has several overrides, which ask for different things"))
	}
	o := returning(a.skipped(c, last(callee)+"()"))
	o.skips = skips
	return o
}

// skips are the branches of fn on a test of the caller that no revert lies behind (stopping are the others): every caller completes the
// call, and what it does is not the same for all (if (msg.sender != owner) return;, a modifier's if (msg.sender == owner) _;). Each is
// the test and its opposite. Those of the functions it calls are among them.
func (a *answer) skips(fn, body string, stopping map[string]bool) []*Test {
	if a.joined == nil {
		a.joined = map[string]bool{}
		for _, es := range a.out["joins"] {
			for _, e := range es {
				a.joined[e.To] = true
			}
		}
	}
	var out []*Test
	seen := map[string]bool{}
	add := func(ts ...*Test) {
		for _, t := range ts {
			if k := t.key(); !seen[k] { // wrappers that call one function twice, in depth, tell it once
				seen[k] = true
				out = append(out, t)
			}
		}
	}
	for _, b := range a.to("decides at", fn) {
		p := first(a.to("tests", b))
		switch {
		case p == "" || stopping[b] || a.joined[p]: // one another joins is the first half of an a || b: the branch on the whole tells it
			continue
		case a.attr(b, "blockIx") != "0" && len(a.to("after", b)) == 0: // no run comes to it
			continue
		case !a.passedOn(p):
			continue
		case a.looped(b):
			add(a.notRead(p, "a loop tests the caller"))
			continue
		}
		yes, no := a.test(p, true), a.test(p, false)
		switch {
		case yes.unread() || no.unread():
			add(a.notRead(p, "what the call does depends on the caller, in a way that is not told"))
		case yes.Kind == CallerTest && !yes.Lets:
			add(anyOf(no, yes))
		default:
			add(anyOf(yes, no))
		}
	}
	for _, c := range a.to("calls at", fn) {
		add(a.called(c, body).skips...)
	}
	return out
}

func last(name string) string { return name[strings.LastIndexAny(name, "./")+1:] }

// skipped is a condition that is not of the caller and that a call need not come to.
func (a *answer) skipped(at, text string) *Test { return &Test{Kind: Condition, Node: at, Place: text} }

// skippedTest is a call at that a run need not come to, of a function that asks asks, which has or may have a test of the caller.
func (a *answer) skippedTest(at string, asks *Test) *Test {
	t := a.notRead(at, "a call that tests may be skipped")
	if names, ok := asks.lacking(); ok {
		t.lacks = names
		t.Why = "the code of " + strings.Join(names, ", ") + " is not in the index, and its call may be skipped"
	}
	t.files = asks.Missing()
	return t
}

// above are block b and its dominators.
func (a *answer) above(b string) map[string]int {
	out := map[string]int{}
	for ; b != ""; b = first(a.to("after", b)) {
		if _, ok := out[b]; ok {
			break
		}
		out[b] = len(out)
	}
	return out
}

func first(xs []string) string {
	if len(xs) == 0 {
		return ""
	}
	return xs[0]
}

// sides are the branches block b stands past, each with the side taken: its nearest guard, that branch's own, and so on up.
func (a *answer) sides(b string) map[string]bool {
	out := map[string]bool{}
	for near := a.out["past"][b]; len(near) > 0; near = a.out["past"][near[0].To] {
		if k := near[0].EdgeKind; k == "CTrue" || k == "CFalse" {
			out[near[0].To] = k == "CTrue"
		}
	}
	return out
}

func (a *answer) looped(b string) bool { return len(a.out["in loop"][b]) > 0 }

// apart reports whether no run through a block of sides x comes to one of sides y: they take the two sides of one branch, which a
// run comes to once.
func (a *answer) apart(x, y map[string]bool) bool {
	for b, s := range x {
		if t, ok := y[b]; ok && s != t && !a.looped(b) {
			return true
		}
	}
	return false
}

// way is what a run that leaves at return block r passed: the guards r stands past, and the calls that run before it. A stop
// or a call that a run to r may come to or not, as a branch decides, is not told by them: where the caller has a part in it the
// way has a NotRead. With halt, the run ends the whole call in that call, which stands in r: what follows it does not run.
func (a *answer) way(r string, halt *call, stops []string, calls []call, stopping map[string]bool) *Test {
	above, past := a.above(r), a.sides(r)
	follows := func(b string, slot uint32) bool {
		if halt == nil || b == r {
			return halt != nil && slot > halt.slot
		}
		_, under := a.above(b)[r]
		return under
	}
	type placed struct {
		depth int // from r up
		slot  uint32
		t     *Test
	}
	var ps []placed
	for _, b := range slices.Sorted(maps.Keys(past)) { // in one order: where functions call each other, which is read first shows
		side, p := past[b], first(a.to("tests", b))
		switch {
		case p == "":
			ps = append(ps, placed{above[b], ^uint32(0), a.notRead(b, "what the branch tests is not recorded")})
		case !a.looped(b):
			t := a.test(p, side)
			if !stopping[b] && !a.ofCaller(p) {
				t = t.goingOn()
			}
			ps = append(ps, placed{above[b], ^uint32(0), t})
		case a.ofCaller(p):
			ps = append(ps, placed{above[b], ^uint32(0), a.notRead(p, "a loop tests the caller")})
		}
	}
	for i, c := range calls {
		later := follows(c.block, c.slot)
		if halt == &calls[i] {
			ps = append(ps, placed{0, c.slot, c.asks.halts})
			continue
		}
		if later && !a.looped(r) {
			continue
		}
		asks := c.asks.returns
		if d, ok := above[c.block]; ok && !later {
			ps = append(ps, placed{d, c.slot, asks})
			continue
		}
		if a.apart(a.sides(c.block), past) {
			continue
		}
		if asks.Kind == noReturn || asks.Kind == noTest {
			continue // a stop, or no test found
		}
		if asks.refuses != "" && a.tested()[c.at] {
			continue // asked for its answer, by a test the way tells
		}
		switch {
		case a.attr(c.at, "op") == "Operator":
			ps = append(ps, placed{-1, c.slot, a.notRead(c.at, "a test of the caller may be skipped")})
		case asks.OfCaller():
			ps = append(ps, placed{-1, c.slot, a.skippedTest(c.at, asks)})
		default:
			text := "what the body asks"
			if callee := a.attr(c.at, "callee"); callee != "" {
				text = last(callee) + "()"
			}
			ps = append(ps, placed{-1, c.slot, a.skipped(c.at, text)})
		}
	}
	for _, s := range stops {
		if halt != nil && (s == r || follows(s, 0) && !a.looped(r)) {
			continue // the halt itself, or what a run that ends there does not come to
		}
		if ss := a.sides(s); !a.apart(ss, past) {
			ps = append(ps, placed{-1, 0, a.stop(s, ss, past)})
		}
	}
	sort.SliceStable(ps, func(i, j int) bool {
		if ps[i].depth != ps[j].depth {
			return ps[i].depth > ps[j].depth
		}
		if ps[i].slot != ps[j].slot {
			return ps[i].slot < ps[j].slot
		}
		return ps[i].t.key() < ps[j].t.key()
	})
	ts := make([]*Test, len(ps))
	for i, p := range ps {
		ts[i] = p.t
	}
	return all(ts...)
}

// stop is what a stop (a revert) at block s asks of a run that leaves elsewhere and may come to it: of the branches that lead
// to it, those that run does not pass anyway.
func (a *answer) stop(s string, ss, past map[string]bool) *Test {
	var ps []string
	for b, side := range ss {
		if t, ok := past[b]; ok && t == side && !a.looped(b) {
			continue
		}
		if p := first(a.to("tests", b)); p != "" {
			ps = append(ps, p)
		}
	}
	sort.Strings(ps)
	for _, p := range ps {
		if a.ofCaller(p) {
			return a.notRead(p, "a test of the caller may be skipped")
		}
	}
	if len(ps) == 0 {
		return a.notRead(s, "what leads to the revert is not told")
	}
	return a.skipped(ps[0], a.condition(ps[0]))
}

// test is condition p where side lets the call on.
func (a *answer) test(p string, side bool) *Test {
	k := p + "\x00" + strconv.FormatBool(side)
	if t, ok := a.tests[k]; ok {
		return t
	}
	if a.testing[p] {
		return a.notRead(p, "it is tested by a function that calls itself")
	}
	a.testing[p] = true
	t := a.combined(p, side)
	delete(a.testing, p)
	a.tests[k] = t
	return t
}

// combined is test, not made before: of the conditions p joins, or p alone.
func (a *answer) combined(p string, side bool) *Test {
	var ts []*Test
	for _, c := range a.to("joins", p) {
		ts = append(ts, a.test(c, side != (a.attr(p, "pred") == "Not")))
	}
	switch kind := a.attr(p, "pred"); {
	case len(ts) == 0:
		return a.leaf(p, side)
	case (kind == "And") == side || kind == "Not":
		return all(ts...)
	default:
		return anyOf(ts...)
	}
}
