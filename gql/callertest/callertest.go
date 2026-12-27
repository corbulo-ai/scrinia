// Package callertest shapes the answer of the stored question caller-tests, asked from one function, into the tree of
// tests a call of it must pass to complete. It asks nothing: every fact is
// a row of that one answer.
//
// A function completes at one of its returns: AnyOf its returns, each AllOf the guards its block stands past and the calls
// that run before it, each call by the tree of the function it runs. Assembly's return and stop, and selfdestruct, complete the whole
// call where they stand, in whatever function that is: nothing its callers ask afterwards is asked. A test of the caller of
// which both sides go on stands with its opposite, as it decides what the call does: AnyOf(caller Equal owner, all but caller Equal owner). Under a
// modifier the function is a call of the modifier given the body, and the modifier's placeholder is that body. What a call to another
// contract tests is not entered: there the caller is this contract.
package callertest

import (
	"slices"
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// Query is the name of the stored question Shape reads.
const Query = "caller-tests"

// Kind is what a node of the tree says.
type Kind string

// The kinds. A NotRead is never "no test".
const (
	AllOf      Kind = "AllOf"      // every one of Tests stands on the way
	AnyOf      Kind = "AnyOf"      // there are several ways, and one of Tests stands on each
	CallerTest Kind = "CallerTest" // the identity of the caller or signer is tested
	Condition  Kind = "Condition"  // something else is tested
	NotRead    Kind = "NotRead"    // a test may stand here that the answer does not tell; Why says why
	// noTest is a way on which no test was found. In an answer it stands in an AnyOf alone, beside what the other ways ask
	noTest Kind = "NoTest"
	// noReturn is that no way comes to an end that keeps what the call did. It stands alone, and in no answer (NeverReturns)
	noReturn Kind = "noReturn"
)

// Form is how an identity is tested.
type Form string

// The forms.
const (
	Equal  Form = "Equal"  // it equals what Place holds
	Member Form = "Member" // the entry Place holds under it is read
	Asked  Form = "Asked"  // another contract is asked, given it
	AnyKey Form = "AnyKey" // the caller is the signer: any key, no contract
)

// Whose is whose identity is tested.
type Whose string

// The identities.
const (
	Caller Whose = "Caller" // who called (msg.sender)
	Signer Whose = "Signer" // who signed the transaction (tx.origin)
)

// Test is a node of the tree.
type Test struct {
	Kind  Kind
	Tests []*Test
	// Node is the answer's node the test stands at: its condition, or the call or block of a NotRead.
	Node string
	// Side is the side of the condition as written that lets the call on; nil where the condition may be skipped.
	Side *bool
	Why  string

	Form  Form
	Whose Whose
	// Lets is true where who is found passes, false where all others do.
	Lets bool
	// Place is where the identity is looked for, as written: owner, roles[ADMIN].has[caller]. A key or a base of several
	// candidates lists them ("ADMIN | LISTED"); TellsApart is then false: which call gives which value is not told.
	Place      string
	Decls      []string // the declarations Place reads, by node
	lacks      []string // the functions whose code is not in the index, of a NotRead for that alone
	files      []string // the source files declaring such functions, of a NotRead they have a part in
	part       string   // tells the tests of one library call apart
	asks       string   // the call to another contract whose answer an Asked tests
	refuses    string   // the call to another contract that refuses by reverting, of an Asked whose answer nothing tests
	Against    string   // what the entry or the answer is compared with ("" for its truth)
	Operator   string   // the comparison's operator, where Against is given
	TellsApart bool
	unreadCode bool    // of a NotRead, that it stands for code: it may revert always, or end the whole call well
	over       []*Test // of a noReturn, the unread code its runs come to
	goesOn     bool    // of a Condition, that both sides of its branch go on, and no revert is below either
}

// Found reports whether the tree holds something: a test, a condition, or what is not read.
func (t *Test) Found() bool { return t.Kind != noTest && t.Kind != noReturn }

// NeverReturns is true where every way was read and each ends in a revert, false where a way was found that returns or ends the whole
// call well, and nil where code that is not read decides it.
func (t *Test) NeverReturns() *bool {
	if t.behindUnread() {
		return nil
	}
	never := t.Kind == noReturn
	return &never
}

// behindUnread reports whether code that is not read stands on every way of t.
func (t *Test) behindUnread() bool {
	if t.Kind == AnyOf {
		return !slices.ContainsFunc(t.Tests, func(c *Test) bool { return !c.behindUnread() })
	}
	return t.unreadCode || slices.ContainsFunc(t.Tests, (*Test).behindUnread)
}

// codeUnread are the NotRead of t that stand for code.
func (t *Test) codeUnread() []*Test {
	out := slices.Clone(t.over)
	if t.unreadCode {
		out = append(out, t)
	}
	for _, c := range t.Tests {
		out = append(out, c.codeUnread()...)
	}
	return out
}

// told is the tree t of a whole function as an answer has it: where no way that was read comes to a good end, the code that is not read
// and may make one is what is found.
func (t *Test) told() *Test {
	if t.Kind == noReturn && len(t.over) > 0 {
		return all(t.over...)
	}
	return t
}

// allGoOn reports whether t is made of conditions alone whose two sides go on.
func (t *Test) allGoOn() bool {
	return t.Kind == Condition && t.goesOn || len(t.Tests) > 0 && !slices.ContainsFunc(t.Tests, func(c *Test) bool { return !c.allGoOn() })
}

// goingOn is t with its conditions marked goesOn. Trees are shared: it is another one.
func (t *Test) goingOn() *Test {
	c := *t
	c.goesOn = c.Kind == Condition
	c.Tests = make([]*Test, len(t.Tests))
	for i, x := range t.Tests {
		c.Tests[i] = x.goingOn()
	}
	return &c
}

// Complete reports whether nothing was left unread: no NotRead is in the tree, and no test has values that are not told apart.
func (t *Test) Complete() bool {
	return t.Kind != NotRead && (t.Kind != CallerTest || t.TellsApart) && !slices.ContainsFunc(t.Tests, func(c *Test) bool { return !c.Complete() })
}

// OfCaller reports whether the tree has a test of the caller, or one that may be.
func (t *Test) OfCaller() bool {
	return t.Kind == NotRead || t.Kind == CallerTest || slices.ContainsFunc(t.Tests, (*Test).OfCaller)
}

// asksCaller reports whether the tree has a test of the caller that is told.
func (t *Test) asksCaller() bool {
	return t.Kind == CallerTest || slices.ContainsFunc(t.Tests, (*Test).asksCaller)
}

// unread reports whether a test may stand in t that is not told.
func (t *Test) unread() bool {
	return t.Kind == NotRead || slices.ContainsFunc(t.Tests, (*Test).unread)
}

// Missing are the source files, by name as imported, of the functions the tree does not read as their code is not in the index.
func (t *Test) Missing() []string {
	out := slices.Clone(t.files)
	for _, c := range t.Tests {
		out = append(out, c.Missing()...)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// lacking are the functions whose code is not in the index, where that alone hides whether the tree tests the caller.
func (t *Test) lacking() ([]string, bool) {
	if t.Kind == CallerTest || t.Kind == NotRead && len(t.lacks) == 0 {
		return nil, false
	}
	out := slices.Clone(t.lacks)
	for _, c := range t.Tests {
		names, ok := c.lacking()
		if !ok {
			return nil, false
		}
		out = append(out, names...)
	}
	slices.Sort(out)
	return slices.Compact(out), true
}

// String is the tree in one line.
func (t *Test) String() string {
	switch t.Kind {
	case noTest:
		return "no test found"
	case noReturn:
		return "never returns"
	}
	return t.written()
}

// written is a node of the tree in one line.
func (t *Test) written() string {
	switch t.Kind {
	case AllOf, AnyOf:
		parts := make([]string, len(t.Tests))
		for i, c := range t.Tests {
			parts[i] = c.written()
		}
		return string(t.Kind) + "(" + strings.Join(parts, ", ") + ")"
	case CallerTest:
		s := strings.ToLower(string(t.Whose)) + " "
		if !t.Lets {
			s = "all but " + s
		}
		s += string(t.Form)
		if t.Place != "" {
			s += " " + t.Place
		}
		if t.Against != "" {
			s += " " + t.Operator + " " + t.Against
		}
		if !t.TellsApart {
			s += " (which call gives which value is not told apart)"
		}
		return s
	case Condition:
		switch {
		case t.Side == nil:
			return "where " + t.Place + " (may be skipped)"
		case *t.Side:
			return "where " + t.Place
		}
		return "where not " + t.Place
	case NotRead:
		return "NotRead(" + t.Why + ")"
	}
	return string(t.Kind)
}

// key tells tests apart: the same condition on the same side, or the same node not read for the same reason, is one test.
func (t *Test) key() string {
	switch t.Kind {
	case AllOf, AnyOf:
		ks := make([]string, len(t.Tests))
		for i, c := range t.Tests {
			ks[i] = c.key()
		}
		sort.Strings(ks)
		return string(t.Kind) + "(" + strings.Join(ks, ",") + ")"
	case noTest, noReturn:
		return string(t.Kind)
	}
	side := "?"
	if t.Side != nil {
		side = map[bool]string{true: "+", false: "-"}[*t.Side]
	}
	return side + t.Node + "/" + string(t.Kind) + "/" + t.part
}

// all is AllOf ts: one of them that is noReturn is all, noTest adds nothing, and a test twice is one.
func all(ts ...*Test) *Test {
	answered := map[string]bool{}
	var over []*Test
	never := false
	for _, t := range ts {
		if t.asks != "" {
			answered[t.asks] = true
		}
		over = append(over, t.codeUnread()...)
		never = never || t.Kind == noReturn
	}
	if never {
		return &Test{Kind: noReturn, over: over}
	}
	return join(AllOf, noTest, slices.DeleteFunc(slices.Clone(ts), func(t *Test) bool { return answered[t.refuses] })) // the answer of that call is tested here
}

// anyOf is AnyOf ts, where noReturn adds nothing. One that is noTest stays beside the others, last: a test of some ways alone would read as
// one of every way. What some ways ask there of a branch whose sides both go on is no test on the way (goesOn).
func anyOf(ts ...*Test) *Test {
	var over []*Test
	for _, t := range ts {
		over = append(over, t.over...)
	}
	t := join(AnyOf, noReturn, ts)
	if t.Kind == noReturn {
		return &Test{Kind: noReturn, over: over}
	}
	if t.Kind != AnyOf {
		return t
	}
	i := slices.IndexFunc(t.Tests, func(c *Test) bool { return c.Kind == noTest })
	if i < 0 {
		return t
	}
	free := t.Tests[i]
	rest := slices.DeleteFunc(slices.Clone(t.Tests), func(c *Test) bool { return c.Kind == noTest || c.allGoOn() })
	if len(rest) == 0 {
		return free
	}
	return &Test{Kind: AnyOf, Tests: append(rest, free)}
}

// join is kind of ts, those that are none left out.
func join(kind, none Kind, ts []*Test) *Test {
	var out []*Test
	seen := map[string]bool{}
	for _, t := range ts {
		parts := []*Test{t}
		if t.Kind == kind {
			parts = t.Tests
		}
		for _, p := range parts {
			if p.Kind == none {
				continue
			}
			if k := p.key(); !seen[k] {
				seen[k] = true
				out = append(out, p)
			}
		}
	}
	switch len(out) {
	case 0:
		return &Test{Kind: none}
	case 1:
		return out[0]
	}
	return &Test{Kind: kind, Tests: out}
}

// ways is AnyOf the ways through a function. What every way asks is asked once, before the rest; two ways that differ
// in one condition alone, with its two sides, are one way without it.
func ways(ws []*Test) *Test {
	sets := make([][]*Test, 0, len(ws))
	for _, w := range ws {
		if w.Kind == AllOf {
			sets = append(sets, w.Tests)
		} else {
			sets = append(sets, []*Test{w})
		}
	}
	for merged := true; merged; {
		merged = false
	pairs:
		for i := range sets {
			for j := i + 1; j < len(sets); j++ {
				if rest, ok := withoutSides(sets[i], sets[j]); ok {
					sets[i], sets, merged = rest, slices.Delete(sets, j, j+1), true
					break pairs
				}
			}
		}
	}
	if len(sets) == 0 {
		return &Test{Kind: noReturn}
	}
	count := map[string]int{}
	for _, s := range sets {
		for _, t := range s {
			count[t.key()]++
		}
	}
	var common, rests []*Test
	for i, s := range sets {
		var rest []*Test
		for _, t := range s {
			if count[t.key()] < len(sets) {
				rest = append(rest, t)
			} else if i == 0 {
				common = append(common, t)
			}
		}
		rests = append(rests, all(rest...))
	}
	return all(append(common, anyOf(rests...))...)
}

// withoutSides is what two ways ask when they differ only in the side of one condition.
func withoutSides(a, b []*Test) ([]*Test, bool) {
	if len(a) != len(b) {
		return nil, false
	}
	have := map[string]bool{}
	for _, t := range b {
		have[t.key()] = true
	}
	var rest []*Test
	var odd *Test
	for _, t := range a {
		switch {
		case have[t.key()]:
			rest = append(rest, t)
		case odd != nil || t.Side == nil:
			return nil, false
		default:
			odd = t
		}
	}
	if odd == nil {
		return rest, true
	}
	other := *odd
	side := !*odd.Side
	other.Side = &side
	return rest, have[other.key()]
}

// LibraryCalls are the handles of the answer's calls of which no code is in the index: Shape reads their summaries.
func LibraryCalls(s *query.Section) []string {
	a := newAnswer(s)
	var out []string
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if len(a.to("stands in", n.ID)) > 0 && a.attr(n.ID, "op") == "Call" && a.attr(n.ID, "internalCall") == "yes" &&
			!strings.Contains(a.attr(n.ID, "callee"), ":builtin.") {
			out = append(out, n.Handle)
		}
	}
	return out
}

// Shape is the tree of the function at node start of the answer s. library are the library summaries at its calls, by handle.
func Shape(s *query.Section, start string, library map[string][]*query.CallSummary) *Test {
	a := newAnswer(s)
	for i := range s.Nodes {
		if of := library[s.Nodes[i].Handle]; len(of) > 0 {
			a.library[s.Nodes[i].ID] = of
		}
	}
	o := a.function(start, "")
	if t := o.whole.told(); t.OfCaller() || t.Kind == noReturn {
		return t
	}
	// no test of the caller stands on a way: what the call does is decided by those whose sides both go on
	return all(append([]*Test{o.whole}, o.skips...)...)
}
