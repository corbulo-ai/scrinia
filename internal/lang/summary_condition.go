package lang

import (
	"crypto/sha256"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// SummaryCondition is what must hold for a callee to return, or to invoke an input: a tree. A condition the
// tree cannot express is LibCondNotRead in its place, never left out. What code states is told: a branch that raises on one
// side, a call that may stop, a checked subtraction. The other checks a language makes at an op by itself (a nil value, an
// index, a division) are not: LibrarySummary.Panics says that one may stop there. A callee whose caller awaits it returns
// when its code ends.
type SummaryCondition struct {
	Kind  model.LibraryConditionKind
	Parts []*SummaryCondition // AllOf, AnyOf
	Op    model.OperatorKind  // a Test's comparison; OperatorInvalid: the truth of Left
	Left  *SummaryValue       // a Test's value; of a NotRead, what may have a part in it (nil: nothing the callee is handed or reads)
	Right *SummaryValue       // a Test's other value; nil for a truth
	Side  bool                // the Test's outcome that lets the run on
	name  string              // key(), once asked
}

// SummaryValue is a value a condition tests, as an expression over the callee's inputs.
type SummaryValue struct {
	Kind  model.LibraryValueKind
	Input int32           // LibValueInput
	Name  CalleeName      // LibValueField, LibValueResult
	Slot  uint32          // LibValueResult: which result
	Text  string          // LibValueLiteral
	Of    []*SummaryValue // its operands
	// size counts the values of the expression, and key tells it apart; both are set by newSummaryValue
	size int
	key  string
	// closure is, of an Unknown value, the closure it is: a call of it asks what its body asks
	closure *condClosure
}

// condClosure is a closure as a value: what its body asks to return, over its parameters and what it captured (captureInput).
type condClosure struct {
	asks     *SummaryCondition
	captured []*SummaryValue
	besides  []*SummaryCondition // what running it does that no condition tells
	stores   []SummaryStore      // what running it writes (opsummary_store.go)
}

// captureInput numbers capture position pos among the inputs of a closure's body: past those a callable has.
func captureInput(pos uint32) int32 { return model.InputNone - 1 - int32(pos) }

func closureValue(made condClosure) *SummaryValue {
	v := *summaryUnknown()
	v.closure = &made
	k := "closure " + made.asks.key()
	for i := range made.stores {
		k += made.stores[i].key() + made.stores[i].When.key()
	}
	for _, c := range made.captured {
		k += c.key
		v.size += c.size
	}
	v.size += made.asks.size()
	v.key = digest(k)
	return &v
}

// called is what a call of the closure handed args asks.
func (c *condClosure) called(args []*SummaryValue) *SummaryCondition {
	return c.asks.with(c.actual(args))
}

// actual is what each input of the closure's body is at a call handed args.
func (c *condClosure) actual(args []*SummaryValue) func(int32) *SummaryValue {
	return func(k int32) *SummaryValue {
		if pos := int(captureInput(0) - k); pos >= 0 && pos < len(c.captured) {
			return c.captured[pos]
		}
		if k >= 0 && int(k) < len(args) {
			return args[k]
		}
		if k == model.InputReceiver {
			return summaryInputValue(k) // it runs on the object the code that makes it runs on
		}
		return summaryUnknown()
	}
}

// newSummaryValue is v with its size and key.
func newSummaryValue(v SummaryValue) *SummaryValue {
	v.size = 1
	var b strings.Builder
	fmt.Fprintf(&b, "%d %d %q %q %q %d %q", v.Kind, v.Input, v.Name.Pkg, v.Name.Recv, v.Name.Name, v.Slot, v.Text)
	if len(v.Of) > 0 {
		b.WriteByte('(')
		for _, o := range v.Of {
			v.size += o.size
			b.WriteString(o.key)
			b.WriteByte(',')
		}
		b.WriteByte(')')
	}
	v.key = digest(b.String())
	return &v
}

// digest names a form by a fixed number of bytes, so that a form over others is named in proportion to their number and not to
// their sizes.
func digest(s string) string {
	h := sha256.Sum256([]byte(s))
	return string(h[:16])
}

// unknown reports whether code that is not read has a part in v.
func (v *SummaryValue) unknown() bool {
	return v != nil && (v.Kind == model.LibValueUnknown || slices.ContainsFunc(v.Of, (*SummaryValue).unknown))
}

func summaryUnknown() *SummaryValue {
	return newSummaryValue(SummaryValue{Kind: model.LibValueUnknown})
}

func summaryInputValue(k int32) *SummaryValue {
	return newSummaryValue(SummaryValue{Kind: model.LibValueInput, Input: k})
}

// summaryMade is a value computed from vs in a form not told: over the values that are not themselves made, each once.
// Constants say nothing there; nil when nothing else is left.
func summaryMade(vs ...*SummaryValue) *SummaryValue {
	seen := map[string]bool{}
	var of []*SummaryValue
	var add func(vs []*SummaryValue)
	add = func(vs []*SummaryValue) {
		for _, v := range vs {
			switch {
			case v == nil || v.Kind == model.LibValueLiteral:
			case v.Kind == model.LibValueMade:
				add(v.Of)
			case !seen[v.key]:
				seen[v.key] = true
				of = append(of, v)
			}
		}
	}
	add(vs)
	if len(of) == 0 {
		return nil
	}
	return newSummaryValue(SummaryValue{Kind: model.LibValueMade, Of: of})
}

// Conditions that ask nothing, and that nothing meets.
func conditionAlways() *SummaryCondition { return &SummaryCondition{Kind: model.LibCondAllOf} }
func conditionNever() *SummaryCondition  { return &SummaryCondition{Kind: model.LibCondAnyOf} }

// conditionNotRead is a condition not told, in which vs may have a part.
func conditionNotRead(vs ...*SummaryValue) *SummaryCondition {
	return &SummaryCondition{Kind: model.LibCondNotRead, Left: summaryMade(vs...)}
}

// conditionAsked is what the call of something the callee was handed asks, whose result is v: not told here, but by whoever
// knows what was handed.
func conditionAsked(v *SummaryValue) *SummaryCondition {
	return &SummaryCondition{Kind: model.LibCondNotRead, Left: v}
}

// handed reports whether c is not told here for being the call of something handed in (conditionAsked).
func (c *SummaryCondition) handed() bool {
	return c.Kind == model.LibCondNotRead && c.Left != nil && c.Left.Kind == model.LibValueResult
}

// Always reports whether c asks nothing.
func (c *SummaryCondition) Always() bool { return c.Kind == model.LibCondAllOf && len(c.Parts) == 0 }

// Never reports whether nothing meets c.
func (c *SummaryCondition) Never() bool { return c.Kind == model.LibCondAnyOf && len(c.Parts) == 0 }

// Complete reports whether every condition of the tree is told, and none tests a value from code that is not read.
func (c *SummaryCondition) Complete() bool {
	if c.Kind == model.LibCondNotRead || c.Left.unknown() || c.Right.unknown() {
		return false
	}
	for _, p := range c.Parts {
		if !p.Complete() {
			return false
		}
	}
	return true
}

// key tells conditions apart.
func (c *SummaryCondition) key() string {
	if c.name != "" {
		return c.name
	}
	var b strings.Builder
	fmt.Fprintf(&b, "%d %d %t", c.Kind, c.Op, c.Side)
	for _, v := range []*SummaryValue{c.Left, c.Right} {
		b.WriteByte('|')
		if v != nil {
			b.WriteString(v.key)
		}
	}
	for _, p := range c.Parts {
		b.WriteString("{" + p.key() + "}")
	}
	c.name = digest(b.String())
	return c.name
}

// size is how many conditions and values the tree has.
func (c *SummaryCondition) size() int {
	n := 1
	for _, v := range []*SummaryValue{c.Left, c.Right} {
		if v != nil {
			n += v.size
		}
	}
	for _, p := range c.Parts {
		n += p.size()
	}
	return n
}

// values are the values the tree's conditions read.
func (c *SummaryCondition) values() []*SummaryValue {
	vs := []*SummaryValue{c.Left, c.Right}
	for _, p := range c.Parts {
		vs = append(vs, p.values()...)
	}
	return vs
}

// allConditions holds when every one of cs does; conditions not told become one, over what has a part in any of them.
func allConditions(cs ...*SummaryCondition) *SummaryCondition {
	var parts []*SummaryCondition
	seen := map[string]bool{}
	var unread []*SummaryValue
	open := false
	var add func(cs []*SummaryCondition) bool
	add = func(cs []*SummaryCondition) bool {
		for _, c := range cs {
			switch {
			case c.Never():
				return false
			case c.Kind == model.LibCondAllOf:
				if !add(c.Parts) {
					return false
				}
			case c.Kind == model.LibCondNotRead && !c.handed():
				open, unread = true, append(unread, c.Left)
			default:
				if k := c.key(); !seen[k] {
					seen[k] = true
					parts = append(parts, c)
				}
			}
		}
		return true
	}
	if !add(cs) {
		return conditionNever()
	}
	if open {
		parts = append(parts, conditionNotRead(unread...))
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return &SummaryCondition{Kind: model.LibCondAllOf, Parts: parts}
}

// anyCondition holds when one of cs does. What the alternatives ask first and alike is asked once, before the rest, so a
// body's returns take rows in proportion to its guards; two alternatives that differ only in the side of one test are one
// without it.
func anyCondition(cs ...*SummaryCondition) *SummaryCondition {
	ways := make([][]*SummaryCondition, 0, len(cs))
	for _, c := range cs {
		switch {
		case c.Never():
		case c.Kind == model.LibCondAnyOf:
			for _, p := range c.Parts {
				ways = append(ways, conditionParts(p))
			}
		default:
			ways = append(ways, conditionParts(c))
		}
	}
	return joinWays(ways)
}

func conditionParts(c *SummaryCondition) []*SummaryCondition {
	if c.Kind == model.LibCondAllOf {
		return c.Parts
	}
	return []*SummaryCondition{c}
}

func joinWays(ways [][]*SummaryCondition) *SummaryCondition {
	if len(ways) == 0 {
		return conditionNever()
	}
	type group struct {
		first *SummaryCondition
		rest  [][]*SummaryCondition
	}
	var groups []*group
	at := map[string]*group{}
	for _, w := range ways {
		if len(w) == 0 {
			return conditionAlways()
		}
		k := w[0].key()
		if at[k] == nil {
			at[k] = &group{first: w[0]}
			groups = append(groups, at[k])
		}
		at[k].rest = append(at[k].rest, w[1:])
	}
	type way struct{ first, rest *SummaryCondition }
	var out []way
	sides := map[string]int{} // a test's two sides with one rest
	for _, g := range groups {
		x := way{g.first, joinWays(g.rest)}
		if x.first.Kind == model.LibCondTest {
			other := *x.first
			other.Side, other.name = !other.Side, ""
			if i, ok := sides[other.key()+"&"+x.rest.key()]; ok {
				out[i] = way{first: x.rest, rest: conditionAlways()}
				continue
			}
			sides[x.first.key()+"&"+x.rest.key()] = len(out)
		}
		out = append(out, x)
	}
	parts := make([]*SummaryCondition, 0, len(out))
	for _, x := range out {
		c := allConditions(x.first, x.rest)
		switch {
		case c.Always():
			return c
		case c.Kind == model.LibCondAnyOf:
			parts = append(parts, c.Parts...)
		default:
			parts = append(parts, c)
		}
	}
	if len(parts) == 1 {
		return parts[0]
	}
	return &SummaryCondition{Kind: model.LibCondAnyOf, Parts: parts}
}

// with is value v of a callee at a call handing input k the value actual(k).
func (v *SummaryValue) with(actual func(int32) *SummaryValue) *SummaryValue {
	if v == nil {
		return nil
	}
	if v.Kind == model.LibValueInput {
		return actual(v.Input)
	}
	if v.closure != nil {
		captured := make([]*SummaryValue, len(v.closure.captured))
		for i, c := range v.closure.captured {
			captured[i] = c.with(actual)
		}
		made := *v.closure
		made.captured = captured
		return closureValue(made)
	}
	if len(v.Of) == 0 {
		return v
	}
	of := make([]*SummaryValue, len(v.Of))
	for i, o := range v.Of {
		of[i] = o.with(actual)
		if of[i] == nil {
			of[i] = summaryUnknown()
		}
	}
	if v.Kind == model.LibValueMade {
		return summaryMade(of...)
	}
	n := *v
	n.Of = of
	return newSummaryValue(n)
}

// with is condition c of a callee at a call handing input k the value actual(k).
func (c *SummaryCondition) with(actual func(int32) *SummaryValue) *SummaryCondition {
	n := *c
	n.name = ""
	n.Left, n.Right = c.Left.with(actual), c.Right.with(actual)
	if c.handed() {
		of := n.Left.Of[0]
		if of.closure != nil && n.Left.Name == (CalleeName{}) {
			return of.closure.called(n.Left.Of[1:])
		}
		for (of.Kind == model.LibValueField || of.Kind == model.LibValueElement) && len(of.Of) > 0 {
			of = of.Of[0]
		}
		if of.Kind == model.LibValueInput {
			return &n
		}
		return conditionNotRead(summaryUnknown()) // the callable of this body hands it a function of its own
	}
	if c.Kind == model.LibCondNotRead {
		return conditionNotRead(n.Left)
	}
	if len(c.Parts) == 0 {
		return &n
	}
	n.Parts = make([]*SummaryCondition, len(c.Parts))
	for i, p := range c.Parts {
		n.Parts[i] = p.with(actual)
	}
	if c.Kind == model.LibCondAllOf {
		return allConditions(n.Parts...)
	}
	return anyCondition(n.Parts...)
}

// String prints the value: input 0, field owner of the receiver, an element base[key], a callee's result name(args).
func (v *SummaryValue) String() string {
	of := make([]string, len(v.Of))
	for i, o := range v.Of {
		of[i] = o.String()
	}
	switch v.Kind {
	case model.LibValueInput:
		if v.Input == model.InputReceiver {
			return "self"
		}
		return "in" + strconv.Itoa(int(v.Input))
	case model.LibValueField:
		if len(of) == 0 {
			return v.Name.Name
		}
		return of[0] + "." + v.Name.Name
	case model.LibValueElement:
		return of[0] + "[" + strings.Join(of[1:], ", ") + "]"
	case model.LibValueLiteral:
		return v.Text
	case model.LibValueResult:
		s := v.Name.Name + "(" + strings.Join(of, ", ") + ")"
		if v.Slot > 0 {
			s += "#" + strconv.Itoa(int(v.Slot))
		}
		return s
	case model.LibValueMade:
		return "made(" + strings.Join(of, ", ") + ")"
	case model.LibValueInvalid, model.LibValueUnknown:
	}
	return "?"
}

func operatorText(op model.OperatorKind) string {
	if s, ok := map[model.OperatorKind]string{model.OperatorEq: "==", model.OperatorNe: "!=", model.OperatorLt: "<", model.OperatorLe: "<=",
		model.OperatorGt: ">", model.OperatorGe: ">="}[op]; ok {
		return s
	}
	return op.String()
}

// String prints the tree in one line.
func (c *SummaryCondition) String() string {
	parts := make([]string, len(c.Parts))
	for i, p := range c.Parts {
		parts[i] = p.String()
	}
	switch {
	case c.Always():
		return "always"
	case c.Never():
		return "never"
	case c.Kind == model.LibCondAllOf:
		return "all(" + strings.Join(parts, "; ") + ")"
	case c.Kind == model.LibCondAnyOf:
		return "any(" + strings.Join(parts, "; ") + ")"
	case c.Kind == model.LibCondNotRead:
		if c.Left == nil {
			return "not read"
		}
		return "not read of " + c.Left.String()
	}
	s := c.Left.String()
	if c.Right != nil {
		s += " " + operatorText(c.Op) + " " + c.Right.String()
	}
	if !c.Side {
		return "not(" + s + ")"
	}
	return s
}
