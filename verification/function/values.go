package function

import (
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/verification/bindings"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// The graph's words for how an operation may overflow.
const (
	overflows        = "Overflow"
	overflowsByBuild = "OverflowChecked"
)

var (
	truth     = Domain{Kind: Truth}
	unbounded = Domain{Kind: Whole, Signed: true}
	anything  = Domain{Kind: Other, Nothing: true}
	mirrored  = map[string]string{"Eq": "Eq", "Ne": "Ne", "Lt": "Gt", "Le": "Ge", "Gt": "Lt", "Ge": "Le"}
	// reads are the operations that read what others may write.
	reads = []string{"FieldRead", "ElemRead", "GlobalRead", "Load"}
	// calls are the operations whose value a call gives, or one of its results.
	calls = []string{"Call", "OpaqueCall", "Extract"}
)

// comparison is the comparison an operator is, "" where it is none.
func comparison(operator string) Operation {
	if b, _ := bindings.Of(bindings.Operators, operator); slices.Contains([]Operation{Eq, Ne, Lt, Le, Gt, Ge}, b.Does) {
		return b.Does
	}
	return ""
}

// value is the value of an operation.
func (b *builder) value(o *placed) int {
	if v, ok := b.values[o.ID]; ok {
		return v
	}
	v := b.valueOf(o)
	b.values[o.ID] = v
	return v
}

func (b *builder) valueOf(o *placed) int {
	switch text(o.Op) {
	case "Param":
		return b.unknown(Value{Does: Parameter, Of: b.domain(o), Name: text(o.Local), ID: o.ID, Places: []string{o.Place}}, "op "+o.ID)
	case "Use":
		return b.used(o)
	case "Literal":
		return b.literal(o, b.domain(o), text(o.Literal))
	case "Zero":
		switch of := b.domain(o); of.Kind {
		case Whole, Number:
			return b.zero(of)
		case Truth:
			return b.constant(of, "false")
		}
	case "Operator":
		if v := b.operator(o); v != none {
			return v
		}
	case "Convert":
		if v := b.converted(o); v != none {
			return v
		}
	case "Merge":
		if v := b.merged(o); v != none {
			return v
		}
	}
	return b.other(o)
}

// domain is what the type of the operation says of its value. A type that does not bind says it of a literal alone.
func (b *builder) domain(o *placed) Domain {
	name := text(o.Type)
	kind, known := bindings.KindOf(name)
	if !b.binds {
		if text(o.Op) != "Literal" {
			return Domain{Kind: Other}
		}
		if kind == Whole {
			return unbounded
		}
	}
	if !known {
		return Domain{Kind: Other, Named: name}
	}
	out := Domain{Kind: kind}
	if kind != Whole {
		return out
	}
	out.Signed = name != "Uint"
	switch width := text(o.Width); width {
	case "platform":
		out.Bits = []int{32, 64}
	default:
		n, err := strconv.Atoi(width)
		if err != nil {
			return Domain{Kind: Other, Named: name}
		}
		out.Bits = []int{n}
	}
	return out
}

// literal is the constant s of the domain, or an unknown value where s is none of it in every width.
func (b *builder) literal(o *placed, of Domain, s string) int {
	ok := true
	switch of.Kind {
	case Whole:
		ok = of.Holds(s)
	case Number:
		_, ok = new(big.Rat).SetString(s)
	case Truth:
		ok = s == "true" || s == "false"
	}
	if !ok {
		return b.other(o)
	}
	return b.constant(of, s)
}

// as is the value v in the domain: v where it is of it, a constant where that has a place in it, else none.
func (b *builder) as(v int, of Domain) int {
	switch is := b.Values[v]; {
	case is.Of.Same(of):
		return v
	case is.Does == Constant && of.Kind == Whole && is.Of.Kind != NoNumber && is.Of.Kind != Truth && of.Holds(is.Constant):
		return b.constant(of, is.Constant)
	}
	return none
}

// other is the unknown value of an operation of which the model reads none, or one the graph alone says is the same as
// another's: then it is that one's.
func (b *builder) other(o *placed) int {
	args := b.operands(o)
	if first := b.first(o); first != nil && !b.changes(o, args) {
		v := b.value(first)
		if o.reads() {
			b.Values[v].Places = append(b.Values[v].Places, o.Place)
		}
		return v
	}
	v := Value{Of: b.domain(o), Cause: NotRead, Args: args, Name: o.what(), Source: strings.TrimSpace(text(o.Op) + " " + text(o.Sub)), Places: []string{o.Place}}
	switch text(o.Op) {
	case "ConstructCollection":
		if !b.binds {
			v.Of = Domain{Kind: NoNumber}
		}
	case "Operator":
		if comparison(text(o.Sub)) != "" {
			v.Of = truth
		} else if o.measures() && len(args) == 1 && v.Of.Kind == Whole {
			v.Does, v.Cause = Length, ""
			if of := b.ops[o.operandAt(0)]; b.Values[args[0]].Does != Unknown && (of == nil || text(of.Op) != "Literal") {
				v.Args = nil // the length is that of what it holds now, which the value does not say
			}
		}
	}
	return b.unknown(v, "op "+o.ID)
}

// changes says whether the operation may give another result where it is computed again from the same args, which the graph
// gives one identity: an operator on what is no number and no truth reads what the object holds then. Of a length the
// graph's identity says that it is the same.
func (b *builder) changes(o *placed, args []int) bool {
	return text(o.Op) == "Operator" && !o.measures() && slices.ContainsFunc(args, func(v int) bool {
		return !slices.Contains([]Kind{Whole, Number, Truth}, b.Values[v].Of.Kind)
	})
}

// measures says whether the operator gives a length.
func (o *placed) measures() bool {
	by, _ := bindings.Of(bindings.Operators, text(o.Sub))
	return by.Does == Length
}

// operands are the values of what the operation uses.
func (b *builder) operands(o *placed) []int {
	var out []int
	for _, x := range o.Operands {
		if p := b.ops[x.Op.ID]; p != nil && b.precedes(p, o) && text(p.Op) != "FuncRef" {
			out = append(out, b.value(p))
		}
	}
	return out
}

// first is the first operation that has always run before o and computes the same value as the graph has it, nil for none.
func (b *builder) first(o *placed) *placed {
	var out *placed
	for _, m := range b.members[text(o.ValueIdentity)] {
		if m != o && text(m.Op) != "Use" && b.precedes(m, o) && (out == nil || b.precedes(m, out)) {
			out = m
		}
	}
	return out
}

// precedes says whether p has always run when control is at o.
func (b *builder) precedes(p, o *placed) bool {
	if p.block == o.block {
		return p.at < o.at
	}
	return b.order.Before(model.EndOf(p.block), model.StartOf(o.block))
}

// reads says whether the operation reads what others may write.
func (o *placed) reads() bool {
	return slices.Contains(reads, text(o.Op))
}

// what is the variable or field the operation names.
func (o *placed) what() string {
	switch {
	case o.Access != nil && o.Access.Path != "":
		return o.Access.Path
	case o.Field != nil:
		return o.Field.Name
	}
	return text(o.Local)
}

// used is the value of a local where it is read. The identity the graph gives a read is that of the one operation that
// gave the value; its own where other code may have given one; and one of no operation where several did.
func (b *builder) used(o *placed) int {
	unknown := func(why Cause) int {
		return b.unknown(Value{Of: b.domain(o), Cause: why, Name: text(o.Local), Source: "Use", Places: []string{o.Place}}, "op "+o.ID)
	}
	identity := text(o.ValueIdentity)
	number, ofOne := strings.CutPrefix(identity[strings.LastIndexByte(identity, '#')+1:], "value")
	if number == o.number || identity == "" {
		return unknown(OtherCode)
	}
	if by := b.first(o); by != nil {
		return b.value(by)
	}
	for _, m := range b.members[identity] {
		switch text(m.Op) {
		case "Use":
		case "Literal": // it is the same wherever it stands
			return b.value(m)
		default:
			return unknown(NoValue)
		}
	}
	if !ofOne {
		return unknown(OtherCode)
	}
	name := text(o.Local)
	v := b.before(o.block, o.at, name)
	if v == none {
		return unknown(NoValue)
	}
	for _, place := range b.firsts[name] {
		if first := (Assigned{Name: name, Place: place}); !slices.Contains(b.Values[v].First, first) {
			b.Values[v].First = append(b.Values[v].First, first)
		}
	}
	return v
}

// before is the value of the name before the operation at of the block, where several assignments gave it. The graph does
// not publish which operations give a variable its value: an assignment to the name may be one to another variable of
// that name, whose declaration is no operation. So where the name had a value, it has the new one or the old one.
func (b *builder) before(block, at int, name string) int {
	for i := at - 1; i >= 0; i-- {
		if o := b.blocks[block][i]; o.gives() && text(o.Local) == name {
			return b.given(o, name)
		}
	}
	return b.atStart(block, name)
}

func (b *builder) given(o *placed, name string) int {
	key := "given " + o.ID
	if v, ok := b.values[key]; ok {
		return v
	}
	var v int
	if kind := text(o.Op); kind == "Define" || kind == "Assign" {
		if by := b.ops[o.operandAt(1)]; by != nil && b.precedes(by, o) {
			v = b.value(by)
		} else {
			v = b.unknown(Value{Of: Domain{Kind: Other}, Cause: NotRead, Name: name, Source: kind, Places: []string{o.Place}}, key)
		}
	} else {
		v = b.value(o)
	}
	if old := b.before(o.block, o.at, name); old == none {
		b.firsts[name] = append(b.firsts[name], o.Place)
	} else if old != v {
		which := b.unknown(Value{Of: truth, Cause: WhichOne, Name: name, Source: text(o.Op), Places: []string{o.Place}}, "which "+o.ID)
		both, of := b.joined([]int{v, old}, b.types[name])
		v = b.make(Value{Does: Choice, Of: of, Args: append([]int{which}, both...), Name: name})
	}
	b.values[key] = v
	return v
}

// atStart is the value of the name at the start of the block.
func (b *builder) atStart(block int, name string) int {
	at := held{block, name}
	if v, ok := b.held[at]; ok {
		return v
	}
	v := b.meet(block, name)
	b.held[at] = v
	return v
}

func (b *builder) meet(block int, name string) int {
	unknown := func(why Cause, from int) int {
		return b.unknown(Value{Of: b.types[name], Cause: why, Name: name, Places: placesOf(b.placeOf(from))}, fmt.Sprintf("%s %d %s", why, from, name))
	}
	for in := range b.loops[block] {
		if b.assigns[in][name] {
			return unknown(ByLoop, block)
		}
	}
	var vs []int
	missing := 0
	for _, w := range b.order.Ways[block] {
		var v int
		switch {
		case w.From == Nowhere:
			v = unknown(FromNowhere, block)
		case w.Raises && b.assigns[w.From][name]:
			v = unknown(ByRaise, w.From)
		default:
			v = b.before(w.From, len(b.blocks[w.From]), name)
		}
		if v == none {
			missing++
			v = unknown(NoValue, w.From)
		}
		vs = append(vs, v)
	}
	if missing == len(vs) {
		return none
	}
	return b.together(block, vs, b.types[name], name)
}

// together is the value that is vs[i] where control came by the block's way i.
func (b *builder) together(block int, vs []int, of Domain, name string) int {
	vs, of = b.joined(vs, of)
	if len(slices.Compact(slices.Clone(vs))) == 1 {
		return vs[0]
	}
	return b.unknown(Value{Does: Meet, Of: of, Args: vs, Block: block, Name: name}, fmt.Sprintf("meet %d %v", block, vs))
}

// joined are the values in one domain: the one given, their own, or that of anything.
func (b *builder) joined(vs []int, of Domain) (in []int, one Domain) {
	for _, to := range []Domain{of, b.Values[vs[0]].Of} {
		if to.Kind == Other {
			continue
		}
		var out []int
		for _, v := range vs {
			if v = b.as(v, to); v != none {
				out = append(out, v)
			}
		}
		if len(out) == len(vs) {
			return out, to
		}
	}
	return vs, Domain{Kind: Other}
}

// merged is the value of an expression whose parts are computed on several ways: that of && and ||, and of a choice. Each
// way brings the part computed last on it.
func (b *builder) merged(o *placed) int {
	ways := b.order.Ways[o.block]
	if len(b.order.Back[o.block]) > 0 || len(ways) != len(o.Operands) {
		return none
	}
	var vs []int
	taken := map[*placed]bool{}
	for _, w := range ways {
		if w.From == Nowhere || w.Raises {
			return none
		}
		var last *placed
		for _, x := range o.Operands {
			p := b.ops[x.Op.ID]
			if p == nil {
				return none
			}
			if (p.block == w.From || b.order.Before(model.EndOf(p.block), model.StartOf(w.From))) && (last == nil || b.precedes(last, p)) {
				last = p
			}
		}
		if last == nil || taken[last] {
			return none
		}
		taken[last] = true
		vs = append(vs, b.value(last))
	}
	return b.together(o.block, vs, b.domain(o), "")
}

// converted is the value of a conversion, none where the model has none for it.
func (b *builder) converted(o *placed) int {
	from := b.ops[o.operandAt(0)]
	if from == nil {
		return none
	}
	if kind, _ := bindings.KindOf(text(o.Type)); text(o.Sub) == "Coerce" && kind == Truth {
		return b.holds(b.value(from), "op "+o.ID)
	}
	of := b.domain(o)
	if by, _ := bindings.Of(bindings.Conversions, text(o.Sub)); by.Does != Resize || of.Kind != Whole {
		return none
	}
	v := b.value(from)
	if b.Values[v].Of.Kind == Truth {
		return v // its number is 1 or 0, by whether it holds
	}
	if as := b.as(v, of); as != none {
		return as
	}
	if b.Values[v].Of.Kind != Whole {
		return none
	}
	return b.make(Value{Does: Resize, Of: of, Args: []int{v}, Overflow: b.overflow(o, of)})
}

// overflow is what the operation does where its result has no place in the domain.
func (b *builder) overflow(o *placed, of Domain) Overflow {
	switch {
	case len(of.Bits) == 0:
		return Never
	case o.MayPanic == nil: // it is not known whether it fails
		return AnyValue
	case slices.Contains(o.MayPanic, overflows):
		return Stops
	case slices.Contains(o.MayPanic, overflowsByBuild):
		return WrapsStops
	case b.says.all("Wraps", "Fails", "FailsOrWraps"), b.says.all("UndefinedWhenSigned") && !of.Signed:
		return Wraps // where the language fails, an operation that the graph does not say to fail is an unchecked one
	}
	return AnyValue
}

// operator is the value of an operator, none where the model has none for it.
func (b *builder) operator(o *placed) int {
	var args []int
	for slot := range o.Operands {
		p := b.ops[o.operandAt(slot)]
		if p == nil {
			return none
		}
		args = append(args, b.value(p))
	}
	by, _ := bindings.Of(bindings.Operators, text(o.Sub))
	two := len(args) == 2
	switch {
	case by.OfTruths == Neither && len(args) == 1:
		return b.make(Value{Does: Neither, Of: truth, Args: []int{b.holds(args[0], "op "+o.ID)}})
	case comparison(by.Entry) != "" && two:
		return b.compared(o, by.Does, args[0], args[1])
	case by.OfTruths != "" && two && b.Values[args[0]].Of.Kind == Truth && b.Values[args[1]].Of.Kind == Truth:
		return b.make(Value{Does: by.OfTruths, Of: truth, Args: args})
	}
	does, of := by.Does, b.domain(o)
	if !b.binds && !slices.ContainsFunc(args, func(v int) bool { return b.Values[v].Of.Kind != Whole }) {
		of = unbounded
	}
	if by.Sized && len(of.Bits) == 0 {
		does = ""
	}
	if does == "" || of.Kind != Whole || two == (does == Neg || does == Not) || len(args) > 2 {
		return none
	}
	overflow := b.overflow(o, of)
	switch does {
	case Shl, Shr, UShr:
		// A count at or over the width gives another result in each language.
		count := b.Values[args[1]]
		narrowest := Domain{Kind: Whole, Bits: []int{slices.Min(of.Bits)}}
		n, err := strconv.Atoi(count.Constant)
		if count.Does != Constant || count.Of.Kind != Whole || err != nil || n < 0 || n >= narrowest.Bits[0] {
			return none
		}
		args[1] = b.constant(narrowest, count.Constant)
		if args[0] = b.as(args[0], of); args[0] == none {
			return none
		}
		if does != Shl {
			overflow = Never
		}
		return b.make(Value{Does: does, Of: of, Args: args, Overflow: overflow})
	case Rem, Min, Max, And, Or, Xor, AndNot, Not:
		overflow = Never
	}
	for i := range args {
		if args[i] = b.as(args[i], of); args[i] == none {
			return none
		}
	}
	return b.make(Value{Does: does, Of: of, Args: args, Overflow: overflow})
}

// compared is the truth of a comparison, none where the model has none for the two.
func (b *builder) compared(o *placed, does Operation, left, right int) int {
	of, by := b.Values[left], b.Values[right]
	if of.Of.Kind == Other && by.Of.Kind == Other && of.Of.Named != "" && of.Of.Named == by.Of.Named {
		left, right = b.number(left), b.number(right)
		of, by = b.Values[left], b.Values[right]
	}
	switch {
	case of.Of.Kind == Truth && by.Of.Kind == Truth && (does == Eq || does == Ne):
		if of.Does == Constant {
			left, of, by = right, by, of
		}
		if by.Does != Constant {
			return none
		}
		if (by.Constant == "true") == (does == Eq) {
			return left
		}
		return b.make(Value{Does: Neither, Of: truth, Args: []int{left}})
	case of.Of.Kind == Truth || by.Of.Kind == Truth || of.Of.Kind == NoNumber || by.Of.Kind == NoNumber:
		return none
	case of.Of.Kind == Whole && by.Of.Kind == Whole && !of.Of.Same(by.Of):
		if as := b.as(right, of.Of); as != none {
			right = as
		} else if left = b.as(left, by.Of); left == none {
			return none
		}
	case of.Of.Kind == Other || by.Of.Kind == Other:
		// What is no number may answer the same question differently each time.
		return b.unknown(Value{Does: does, Of: truth, Args: []int{left, right}}, "op "+o.ID)
	}
	return b.make(Value{Does: does, Of: truth, Args: []int{left, right}})
}

// number is the value v where it is compared with one of its own type: a constant of a type the graph only names is
// then the number it reads as.
func (b *builder) number(v int) int {
	if of := b.Values[v]; of.Does == Constant {
		if _, ok := new(big.Rat).SetString(of.Constant); ok {
			return b.constant(Domain{Kind: Number}, of.Constant)
		}
	}
	return v
}

// holds is the truth of the value v as a condition, as the language counts it, where at tells the condition or operation
// that asks it. Of anything but a number and a truth it is another each time it is asked: the value stays the same object
// where what it holds is changed.
func (b *builder) holds(v int, at string) int {
	says, kind := b.says.truth, b.Values[v].Of.Kind
	switch {
	case kind == Truth:
		return v
	case kind == Whole && slices.Contains([]string{"NotZero", "NotZeroOrEmptyText", "TypeDecides"}, says),
		kind == Number && slices.Contains([]string{"NotZero", "TypeDecides"}, says):
		// 0 is not true, every other number is. One that is no number (NaN) is true in these, and differs from 0.
		return b.make(Value{Does: Ne, Of: truth, Args: []int{v, b.zero(unbounded)}})
	case kind == Other && slices.Contains([]string{"NotZero", "TypeDecides"}, says):
		// Whether it is no number, and nothing or empty instead, is for the comparison to say.
		return b.unknown(Value{Does: Ne, Of: truth, Args: []int{v, b.zero(unbounded)}}, "truth "+at)
	}
	return b.unknown(Value{Of: truth, Cause: Untold, Source: "Truth", Args: []int{v}, Places: b.Values[v].Places}, "truth "+at)
}

// truthOf is the truth of a condition where control leaves the block from.
func (b *builder) truthOf(c *condition, from int) int {
	at := "condition " + strconv.Itoa(from) + " " + c.ID
	if v, ok := b.truths[at]; ok {
		return v
	}
	v := none
	switch kind := text(c.Kind); {
	case kind == "Not" && len(c.Children) == 1:
		v = b.make(Value{Does: Neither, Of: truth, Args: []int{b.truthOf(&c.Children[0], from)}})
	case (kind == "And" || kind == "Or") && len(c.Children) == 2:
		does := Both
		if kind == "Or" {
			does = Either
		}
		v = b.make(Value{Does: does, Of: truth, Args: []int{b.truthOf(&c.Children[0], from), b.truthOf(&c.Children[1], from)}})
	case kind == "Compare":
		if o := b.comparison(c); o != nil {
			v = b.holds(b.value(o), at)
		}
	case (kind == "Truth" || kind == "Truthy") && len(c.Operands) == 1:
		if o := b.ops[c.Operands[0].ID]; o != nil {
			v = b.holds(b.value(o), at)
		}
	}
	if v == none {
		v = b.unknown(Value{Of: truth, Cause: Untold, Source: strings.TrimSpace(text(c.Kind) + " " + text(c.Operator)), Places: placesOf(c.Place)}, at)
	}
	b.truths[at] = v
	return v
}

// comparison is the operation that computes a comparison of a condition, nil where not exactly one does. The condition
// gives a constant as text, which does not tell the number 0 from the text "0"; the operation has its type.
func (b *builder) comparison(c *condition) *placed {
	var found []*placed
	operator := text(c.Operator)
	is := func(o *placed, slot, tested int) bool {
		if tested < len(c.Operands) {
			return o.operandAt(slot) == c.Operands[tested].ID
		}
		p := b.ops[o.operandAt(slot)]
		return p != nil && c.Literal != nil && text(p.Op) == "Literal" && text(p.Literal) == *c.Literal
	}
	if len(c.Operands) == 0 {
		return nil
	}
	for _, o := range b.users[c.Operands[0].ID] {
		sub := text(o.Sub)
		if (sub == operator && is(o, 0, 0) && is(o, 1, 1)) || (sub == mirrored[operator] && is(o, 1, 0) && is(o, 0, 1)) {
			found = append(found, o)
		}
	}
	if len(found) != 1 {
		return nil
	}
	return found[0]
}
