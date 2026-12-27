package callertest

import (
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The code of a library is not in the graph. What a function of one asks is told by the conditions its summary states
// (query.CallSummary), over what it is handed: at the call, the call's own operands stand there.

// libraryCall is a call of a library's function: what a condition's inputs are there.
type libraryCall struct {
	*answer
	at     string            // the call
	callee string            // its function's name
	x      map[uint32]string // its operands by slot: 1 the receiver, 3 and on the arguments
	given  string            // the body it is handed, of a modifier; "" for none
	own    []string          // of an entry: the places it writes the caller to
	entry  bool              // code outside calls it: its arguments are the caller's to choose
}

// summarised are the outcomes of call c by each of its summaries; none where it has none.
func (a *answer) summarised(c, given string) []outcome {
	var out []outcome
	for _, s := range a.library[c] {
		l := &libraryCall{answer: a, at: c, callee: unsigned(last(s.Callee)), x: a.operands("operand", c), given: given}
		if s.Returns == nil {
			t := returning(l.notTold(s))
			if given != "" {
				t = under(t.whole, a.function(given, ""))
			}
			out = append(out, t)
			continue
		}
		o := returning(l.condition(s.Returns))
		if b := l.body(); b.halts.Kind != noReturn { // the body ends the whole call where the modifier runs it
			when := l.notTold(s)
			for _, cb := range s.Callbacks {
				if cb.When != nil && cb.Method == "" && l.isBody(cb.Input) {
					when = l.condition(cb.When)
				}
			}
			o.halts = all(when, b.halts)
			o.whole = anyOf(o.returns, o.halts)
		}
		o.skips = append(slices.Clone(l.body().skips), l.decides(s)...)
		out = append(out, o)
	}
	return out
}

// unsigned is a function's name without its parameters, which one of several of a name is called with.
func unsigned(name string) string {
	name, _, _ = strings.Cut(name, "(")
	return name
}

// Entry is the tree of a library's function that code outside calls on a contract, of its summary s. Its parameters are named by their
// position: the summary holds no names.
func Entry(s *query.CallSummary) *Test {
	l := entryOf(s)
	if s.Returns == nil {
		return l.notTold(s)
	}
	t := l.condition(s.Returns)
	if t.OfCaller() || t.Kind == noReturn {
		return t
	}
	return all(append([]*Test{t}, l.decides(s)...)...)
}

// entryOf is a call from outside of the function that s is the summary of.
func entryOf(s *query.CallSummary) *libraryCall {
	l := &libraryCall{answer: newAnswer(&query.Section{}), callee: unsigned(last(s.Callee)), entry: true}
	for _, w := range s.Stores {
		if w.Kind == query.LibraryStores && l.holdsCaller(w.Left) {
			l.own = append(l.own, l.place(w.Right))
		}
	}
	return l
}

// decides is the not read test that the callee's branches on the caller of which both sides go on are: the summary tells that there are some, and
// not which.
func (l *libraryCall) decides(s *query.CallSummary) []*Test {
	if s.Decides == nil || !l.ofCaller(s.Decides) && !l.readsStored(s.Decides) {
		return nil
	}
	return []*Test{l.unread("what " + l.callee + " does depends on the caller, in a way that is not told")}
}

// under is what body b asks where a test of its own stands before it.
func under(t *Test, b outcome) outcome {
	return outcome{returns: all(t, b.returns), halts: all(t, b.halts), whole: all(t, b.whole), skips: b.skips}
}

// notTold is summary s that states no condition: made by a reader of its language that reads none, or of a body not read; or none, as
// the generation holds no summaries.
func (l *libraryCall) notTold(s *query.CallSummary) *Test {
	if s.Absent != "" {
		return l.unreadCode("what " + l.callee + " asks is not told: " + s.Absent)
	}
	return l.unreadCode("what " + l.callee + " asks is not told: its library's summary states no condition")
}

func (l *libraryCall) unread(why string) *Test {
	t := l.notRead(l.at, why)
	t.part = why
	return t
}

// unreadCode is unread of code (answer.codeNotRead).
func (l *libraryCall) unreadCode(why string) *Test {
	t := l.unread(why)
	t.unreadCode = true
	return t
}

func (l *libraryCall) body() outcome {
	if l.given == "" {
		return returning(&Test{Kind: noTest})
	}
	return l.function(l.given, "")
}

// isBody reports whether input k is the body handed in.
func (l *libraryCall) isBody(k int32) bool {
	return l.given != "" && k >= 0 && slices.Contains(l.to("the body", l.x[uint32(k)+3]), l.given)
}

// condition is condition c of the summary at the call.
func (l *libraryCall) condition(c *query.LibraryCondition) *Test {
	ts := make([]*Test, len(c.Parts))
	for i, p := range c.Parts {
		ts[i] = l.condition(p)
	}
	switch c.Kind {
	case query.LibraryAllOf:
		return all(ts...)
	case query.LibraryAnyOf:
		return anyOf(ts...)
	case query.LibraryTest:
		return l.test(c)
	}
	v := c.Left
	switch {
	case v == nil:
		return l.unread("a condition in " + l.callee + " is not told")
	case v.Kind == query.LibraryResult && v.Name == "" && len(v.Of) > 0 && v.Of[0].Kind == query.LibraryInput && l.isBody(v.Of[0].Input):
		return l.body().returns
	case v.Kind == query.LibraryResult && len(v.Of) > 0 && v.Of[0].Kind == query.LibraryInput && v.Of[0].Input == query.InputReceiver:
		return l.unreadCode(l.callee + " calls " + unsigned(v.Name) + " of the contract, whose code decides")
	}
	return l.unread("a condition in " + l.callee + " on " + l.text(&Test{}, v) + " is not told")
}

// test is a Test of the summary: of the caller in one of the forms an identity is tested in, of something else, or not read.
func (l *libraryCall) test(c *query.LibraryCondition) *Test {
	side := c.Side
	left, right, op := c.Left, c.Right, ""
	if right != nil {
		op = c.Op
	}
	written := l.text(&Test{}, left)
	if right != nil {
		written += " " + op + " " + l.text(&Test{}, right)
	}
	if l.readsStored(left) || l.readsStored(right) {
		return l.unread(written + " in " + l.callee + " reads what this call may have written the caller to")
	}
	t := &Test{Node: l.at, Side: &side, part: written}
	if l.identified(t, left, right, op) {
		return t
	}
	if l.ofCaller(left) || l.ofCaller(right) {
		return l.unread("how the caller has a part in " + written + " is not told")
	}
	return &Test{Kind: Condition, Node: l.at, Side: &side, part: written, Place: written}
}

// identified fills t where the test is one of the forms an identity is tested in (answer.identified, over a summary's values).
func (l *libraryCall) identified(t *Test, left, right *query.LibraryValue, op string) bool {
	t.Kind, t.TellsApart, t.Lets = CallerTest, true, *t.Side != (op == "Ne")
	who, other := l.identity(left), l.identity(right)
	switch {
	case who != "" && other != "" && who != other:
		t.Form, t.Whose = AnyKey, Caller
		return op == "Eq" || op == "Ne"
	case (who != "") != (other != ""):
		if who == "" {
			who, left, right = other, right, left
		}
		if right == nil || right.Kind != query.LibraryLiteral && l.unknown(right) {
			return false
		}
		t.Form, t.Whose, t.Place = Equal, who, l.text(t, right)
		if x := l.operand(right.Input); right.Kind == query.LibraryInput && x != "" {
			t.Place = l.sought(t, x)
		}
		l.text(t, left)
		return op == "Eq" || op == "Ne"
	case who != "":
		return false
	}
	if right != nil && l.keyed(left) == "" {
		left, right, op = right, left, turned(op)
	}
	if t.Whose = l.keyed(left); t.Whose == "" || l.unknown(left) || l.unknown(right) {
		return false
	}
	t.Form, t.Place = Member, l.text(t, left)
	if right != nil {
		t.Operator, t.Against, t.Lets = op, l.text(t, right), *t.Side
	}
	return true
}

// operand is the call's operand that input k is; "" where the answer has none.
func (l *libraryCall) operand(k int32) string {
	if k == query.InputReceiver {
		return l.x[1]
	}
	if k < 0 {
		return ""
	}
	return l.x[uint32(k)+3]
}

// identity is whose identity v is ("" for nobody's).
func (l *libraryCall) identity(v *query.LibraryValue) Whose {
	if v == nil {
		return ""
	}
	if v.Kind == query.LibraryInput && v.Input >= 0 {
		return l.answer.identity(l.operand(v.Input))
	}
	if v.Kind == query.LibraryResult && strings.HasSuffix(v.Pkg, ":builtin") {
		switch v.Recv + "." + v.Name {
		case "msg.sender":
			return Caller
		case "tx.origin":
			return Signer
		}
	}
	return ""
}

// keyed is whose identity v is read under: a key of an entry on the way to it.
func (l *libraryCall) keyed(v *query.LibraryValue) Whose {
	for v != nil && len(v.Of) > 0 && (v.Kind == query.LibraryElement || v.Kind == query.LibraryField) {
		if v.Kind == query.LibraryElement && len(v.Of) > 1 {
			if w := l.identity(v.Of[1]); w != "" {
				return w
			}
		}
		v = v.Of[0]
	}
	if v != nil && v.Kind == query.LibraryInput && v.Input >= 0 && l.operand(v.Input) != "" {
		return l.answer.keyed(l.operand(v.Input))
	}
	return ""
}

// unknown reports whether something in v is not told: code that is not read, a method of the contract's own, an operand the
// answer does not have.
func (l *libraryCall) unknown(v *query.LibraryValue) bool {
	if v == nil {
		return false
	}
	switch v.Kind {
	case query.LibraryInput:
		return v.Input != query.InputReceiver && !l.entry && l.operand(v.Input) == ""
	case query.LibraryResult:
		if len(v.Of) > 0 && v.Of[0].Kind == query.LibraryInput && v.Of[0].Input == query.InputReceiver {
			return true
		}
	case query.LibraryField, query.LibraryElement, query.LibraryLiteral:
	default: // computed in a form not told, or from code that is not read
		return true
	}
	return slices.ContainsFunc(v.Of, l.unknown)
}

// ofCaller reports whether the caller has a part in v, or may have one, as something in it is not told.
func (l *libraryCall) ofCaller(v *query.LibraryValue) bool {
	if v == nil {
		return false
	}
	switch {
	case l.identity(v) != "":
		return true
	case v.Kind == query.LibraryInput && v.Input >= 0:
		return !l.entry && (l.operand(v.Input) == "" || l.answer.ofCaller(l.operand(v.Input)))
	case v.Kind == query.LibraryMade: // over what it is computed from
		return slices.ContainsFunc(v.Of, l.ofCaller)
	}
	return l.unknown(v) || slices.ContainsFunc(v.Of, l.ofCaller)
}

// text is v as a reader of the contract would write it, with the call's operands for the parameters.
func (l *libraryCall) text(t *Test, v *query.LibraryValue) string {
	switch l.identity(v) {
	case Caller, Signer:
		if v.Kind != query.LibraryInput {
			return strings.ToLower(string(l.identity(v)))
		}
	}
	of := make([]string, len(v.Of))
	for i, o := range v.Of {
		of[i] = l.text(t, o)
	}
	switch v.Kind {
	case query.LibraryInput:
		switch x := l.operand(v.Input); {
		case v.Input == query.InputReceiver:
			return "this"
		case l.entry:
			return "argument " + strconv.Itoa(int(v.Input))
		case x != "":
			return l.answer.text(t, x)
		}
	case query.LibraryField:
		if len(of) == 0 || of[0] == "this" {
			return v.Name
		}
		return of[0] + "." + v.Name
	case query.LibraryElement:
		return of[0] + "[" + strings.Join(of[1:], ", ") + "]"
	case query.LibraryLiteral:
		return v.Text
	case query.LibraryResult:
		if len(of) > 0 && of[0] == "this" {
			of = of[1:]
		}
		return unsigned(v.Name) + "(" + strings.Join(of, ", ") + ")"
	case query.LibraryMade:
		if len(of) == 0 {
			return "a value of constants"
		}
		return "a value of " + strings.Join(of, ", ")
	}
	return "…"
}
