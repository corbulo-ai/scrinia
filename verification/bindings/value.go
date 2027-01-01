package bindings

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/verification/model"
)

var (
	truth     = model.Domain{Kind: model.Truth}
	unbounded = model.Domain{Kind: model.Whole, Signed: true}
	anything  = model.Domain{Kind: model.Other, Nothing: true}
)

const (
	otherGave  = "which value it has here: something that refers to it may have given it another"
	notTold    = "which value it has here: the graph does not say what gave it one"
	neverGiven = "which value it has here: on no way to this place is it given one"
	noneGave   = "which value it has where control comes here by a way on which nothing gives it one"
)

var (
	notUsed       = because{model.NotUsed, "a model does not use yet what this gives"}
	noFractions   = because{model.NotUsed, "numbers with a fraction are not computed yet"}
	noType        = because{model.WhichType, "whether it is a whole number, and of how many digits: the code does not declare it"}
	noOrder       = because{model.OfLanguage, "which of the two comes first, where one is nothing"}
	noNumber      = because{model.OfEntry, "what the operator gives of values that are no whole numbers"}
	noneSaid      = because{model.OfLanguage, "what a variable of its type has that was given no value"}
	notMatched    = because{model.WhichValue, "which of the results of the function this value is"}
	writtenBeside = because{model.WhoChanges, "which value it has here: something refers to it or a function made here writes it, and that may be at any time"}
	notReturned   = because{model.WhichValue, "what the function gives here"}
)

// taken is the operand with that number.
func (o *placed) taken(n int) string {
	if n < len(o.Operands) {
		return o.Operands[n].Op.ID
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
	switch o.line().Gives {
	case model.Cast:
		if v := b.asserted(o); v != model.None {
			return v
		}
	case model.KeyOf:
		if of := b.loopsOver(o); of != nil {
			return b.add(model.Value{Of: o.subject(), Does: model.KeyOf, Is: b.domain(o), Args: b.keyOf(o, of), Open: model.None}, "op "+o.ID)
		}
	case model.Refer:
		args := b.operands(o)
		return b.add(model.Value{Of: o.subject(), Does: model.Refer, Is: model.Domain{Kind: model.Other}, Args: args, Open: model.None}, fmt.Sprintf("refers %v %s %s", args, o.subject().Name, o.ValueIdentity))
	}
	switch o.Op {
	case "Param":
		if !o.takesPart() {
			return b.unknown(o.subject(), b.domain(o), model.AValue, because{model.WhichValue, "which of the parameters this is"}, "op "+o.ID)
		}
		return b.add(model.Value{Of: o.subject(), Does: model.Parameter, Is: b.domain(o), Open: model.None}, "op "+o.ID)
	case "Use":
		return b.used(o)
	case "Define", "Assign":
		if by := b.ops[o.operand("RoleStored")]; by != nil {
			return b.value(by)
		}
	case "Literal":
		return b.literal(o)
	case "Zero":
		is := b.domain(o)
		if v := b.noneGiven(is); v != model.None {
			return v
		}
		if _, basic := KindOf(o.Type); !basic && is.Nothing && o.Width == "" { // no number, whose width the graph would say
			return b.add(model.Value{Of: o.subject(), Does: model.Default, Is: is, Open: model.None}, "op "+o.ID)
		}
	case "Operator":
		if v := b.operator(o); v != model.None {
			return v
		}
	case "Convert":
		if v := b.converted(o); v != model.None {
			return v
		}
	case "Merge":
		if vs := b.byWay(o.block, o.Inputs, false, o.subject(), b.domain(o)); o.Inputs != nil && len(vs) > 0 {
			return b.together(o.block, vs, b.domain(o), o.subject())
		}
	case "Call", "OpaqueCall":
		if v := b.given(o, o, 0); v != model.None {
			return v
		}
	case "Extract":
		if by := b.ops[o.operand(flows)]; by != nil {
			if v := b.part(by, o, slices.Index(b.partsOf(by), o)); v != model.None {
				return v
			}
		}
	}
	return b.other(o)
}

// noneGiven is the value that a variable of the domain has that was given none; None where the graph does not say it.
func (b *builder) noneGiven(of model.Domain) int {
	switch of.Kind {
	case model.Whole, model.Number:
		return b.zero(of)
	case model.Truth:
		return b.constant(of, "false")
	}
	return model.None
}

// part is the value that the operation o takes from by, as the one with the number n of those that are taken. Where only one is
// taken, and it may be the truth that comes second, the graph does not say which it is.
func (b *builder) part(by, o *placed, n int) int {
	if by.isCall() {
		return b.given(by, o, n)
	}
	if by.line().Missing == "" {
		return model.None
	}
	is := b.domain(o)
	if n == 0 && len(b.partsOf(by)) == 1 && is.Kind == model.Truth {
		return b.unknown(o.subject(), truth, model.AValue, notMatched, "op "+o.ID)
	}
	switch {
	case n == 1:
		return b.there(by)
	case by.line().Gives != model.Cast:
		return b.value(by)
	}
	none := b.noneGiven(is)
	if none == model.None {
		none = b.unknown(o.subject(), is, model.AValue, noneSaid, "none "+o.ID)
	}
	return b.make(model.Value{Of: o.subject(), Does: model.Choice, Is: is, Args: []int{b.there(by), b.cast(o, b.value(b.ops[by.operand(flows)]), is), none}})
}

// there is the truth that the collection has the element that is read, that the channel gave a value, or that the value is of the type that is
// asked for.
func (b *builder) there(o *placed) int {
	line := o.line()
	if line.Finds {
		return b.value(o)
	}
	return b.unknown(o.subject(), truth, model.AValue, because{model.OfEntry, cmp.Or(line.Missing, notThere)}, "there "+cmp.Or(o.ValueIdentity, o.ID))
}

// asserted is the value of a test of a type: the truth of it, or the value that is of the type past it.
func (b *builder) asserted(o *placed) int {
	of := b.ops[o.operand(flows)]
	switch {
	case of == nil:
		return model.None
	case o.failsBy(func(l Binding) bool { return l.Finds }):
		return b.cast(o, b.value(of), b.domain(o))
	case b.domain(o).Kind == model.Truth:
		return b.there(o)
	}
	return model.None
}

// cast is the value v known by the type of the domain. A type that can hold another may hold a nothing of that and be something itself.
func (b *builder) cast(o *placed, v int, is model.Domain) int {
	out := model.Value{Of: o.subject(), Does: model.Cast, Is: is, Args: []int{v}, Open: model.None}
	if known := b.is.Values[v]; known.Is.Nothing && known.Is.Kind == model.Other {
		out.Open = b.ofLanguage(model.SameObject, holdsNothing)
	} else if is.Kind == model.Other {
		out.Is.Nothing = known.Is.Nothing
	}
	return b.add(out, fmt.Sprintf("cast %d %v", v, is))
}

// ofLanguage is an open part that is one for all of a language.
func (b *builder) ofLanguage(form model.OpenForm, why string) int {
	o := because{model.OfLanguage, why}.open(form, model.Subject{Type: "Language", Name: b.is.Language})
	o.Said = "the language " + b.is.Language
	return b.openAt(o, "language "+why)
}

// asked is a value that is one for all of a language, and that somebody has to say.
func (b *builder) asked(is model.Domain, form model.OpenForm, why string) int {
	of := model.Subject{Type: "Language", Name: b.is.Language}
	return b.add(model.Value{Of: of, Does: model.Unknown, Is: is, Open: b.ofLanguage(form, why)}, "asked "+why)
}

// loopsOver is what the loop goes through that the operation takes a key or an element from.
func (b *builder) loopsOver(o *placed) *placed {
	if loop := b.ops[o.operand(base)]; loop != nil {
		return b.ops[loop.operand(flows)]
	}
	return nil
}

// keyOf is what the key is computed from that the loop over the collection gives: the collection and, where the keys are the numbers
// from 0 on, whether the loop goes on and what they are below.
func (b *builder) keyOf(o, of *placed) []int {
	loop, out := b.ops[o.operand(base)], []int{b.value(of)}
	switch line, _ := Of(IterSources, loop.IterSource); {
	case line.Counted && b.is.Values[out[0]].Is.Kind == model.Whole:
		return append(out, b.value(loop), out[0])
	case line.Numbered && of.keepsLength():
		return append(out, b.value(loop), b.length(of, o))
	}
	return out
}

// given is the value that the call gives as its result n, taken by the operation o; None where the call does not run here.
func (b *builder) given(by, o *placed, n int) int {
	first, laid := b.steps[by.ID]
	if !laid || b.acts[first].does != model.Enter {
		return model.None
	}
	c := b.callOf(by)
	c.parts = by != o
	v := b.add(model.Value{Of: o.subject(), Does: model.OfStep, Is: b.domain(o), By: &model.Position{Block: first.block, Step: first.step}, Open: model.None}, "op "+o.ID)
	for len(c.gives) <= n {
		c.gives = append(c.gives, model.None)
	}
	c.gives[n] = v
	return v
}

// domain is what the type of the operation says of its value. A type that does not bind says it of a literal alone.
func (b *builder) domain(o *placed) model.Domain {
	if is := o.line().Is; is != "" {
		return model.Domain{Kind: is}
	}
	kind, known := KindOf(o.Type)
	nothing := !b.facts.all(TypesAndNothing, TypeRulesOut)
	if !b.binds {
		if o.Op != "Literal" {
			return model.Domain{Kind: model.Other, Nothing: nothing}
		}
		if kind == model.Whole {
			return unbounded
		}
	}
	if !known {
		return model.Domain{Kind: model.Other, Named: o.Type, Nothing: nothing}
	}
	out := model.Domain{Kind: kind, Nothing: nothing && kind == model.NoNumber} // where a text is never nothing, no check asks it
	if kind != model.Whole {
		return out
	}
	line, _ := Of(BasicTypes, o.Type)
	out.Signed = !line.Signless
	switch o.Width {
	case "platform":
		out.Bits = []int{32, 64}
	default:
		n, err := strconv.Atoi(o.Width)
		if err != nil {
			return model.Domain{Kind: model.Other, Named: o.Type, Nothing: nothing}
		}
		out.Bits = []int{n}
	}
	return out
}

// literal is the constant that is written, or an unknown value where it is none of its type in every width.
func (b *builder) literal(o *placed) int {
	of, s := b.domain(o), ""
	if o.Literal != nil {
		s = *o.Literal
	}
	ok := o.Literal != nil
	if !ok && b.empty[o.ID] {
		if of.Kind != model.NoNumber {
			of = model.Domain{Kind: model.NoNumber}
		}
		return b.constant(of, "")
	}
	switch of.Kind {
	case model.Whole:
		ok = of.Holds(s)
	case model.Number:
		_, ok = new(big.Rat).SetString(s)
	case model.Truth:
		s = strings.ToLower(s)
		ok = s == "true" || s == "false"
	case model.Other:
		if slices.Contains(nothings, s) {
			return b.nothing()
		}
	}
	if !ok {
		return b.other(o)
	}
	if s == model.Nothing { // a text that reads so is there, and is not the constant of no value
		s = strconv.Quote(s)
	}
	return b.constant(of, s)
}

// as is the value v in the domain: v where it is of it, a constant where that has a place in it, else None.
func (b *builder) as(v int, of model.Domain) int {
	switch is := b.is.Values[v]; {
	case is.Is.Same(of):
		return v
	case is.Does == model.Constant && of.Kind == model.Whole && is.Is.Kind != model.NoNumber && is.Is.Kind != model.Truth && of.Holds(is.Constant):
		return b.constant(of, is.Constant)
	}
	return model.None
}

// other is the value of an operation of which the model computes none: what the step finds in a state, what is not known, or,
// where the graph says that it is the same as another's, that one's.
func (b *builder) other(o *placed) int {
	args := b.operands(o)
	if first := b.first(o); first != nil && !b.changes(o, args) {
		return b.value(first)
	}
	stands, laid := b.steps[o.ID]
	is := b.domain(o)
	if parts := b.partsOf(o); o.Type == "" && len(parts) > 1 {
		is = b.domain(parts[0])
	}
	line := o.line()
	is.Nothing = is.Nothing && !line.New && line.Acts != model.Make
	if laid && (b.acts[stands].does == model.Read || b.acts[stands].does == model.Make) {
		return b.found(o, is)
	}
	why := b.whyNot(o, line)
	if o.Op == "Operator" {
		if line.Mirrored != "" {
			is = truth
		} else if line.Does == model.Length && len(args) == 1 {
			if by := b.ops[o.Operands[0].Op.ID]; by != nil && by.Op != "Literal" {
				return b.length(by, o)
			}
		}
	}
	form := line.Form
	if form == "" {
		form = model.AValue
	}
	return b.add(model.Value{Of: o.subject(), Does: model.Unknown, Is: is, Args: args,
		Open: b.openAt(why.open(form, o.subject()), "value op "+o.ID)}, "op "+o.ID)
}

// found is what the step of the operation finds or makes.
func (b *builder) found(o *placed, is model.Domain) int {
	stands := b.steps[o.ID]
	var holds []int
	if b.acts[stands].does == model.Make {
		for _, x := range o.Operands {
			if by := b.ops[x.Op.ID]; x.Role == "RoleStored" && by != nil && b.precedes(by, o) {
				holds = append(holds, b.value(by))
			}
		}
	}
	return b.add(model.Value{Of: o.subject(), Does: model.OfStep, Is: is, Args: holds, By: &model.Position{Block: stands.block, Step: stands.step}, Open: model.None}, "op "+o.ID)
}

// line is that of the operation in the table: of an operator or a conversion its own.
func (o *placed) line() Binding {
	list, entry := Operations, o.Op
	switch o.Op {
	case "Operator":
		list, entry = Operators, o.Sub
	case "Convert":
		list, entry = Conversions, o.Sub
	}
	line, _ := Of(list, entry)
	return line
}

// failsBy says whether the operation may fail in a way whose line is so.
func (o *placed) failsBy(is func(Binding) bool) bool {
	return slices.ContainsFunc(o.MayPanic, func(way string) bool {
		line, _ := Of(Failures, way)
		return is(line)
	})
}

// whyNot is why the model has no value of the operation.
func (b *builder) whyNot(o *placed, line Binding) because {
	if line.Does != "" && line.Does != model.Length && line.Lacks == "" {
		kinds := []model.Kind{b.domain(o).Kind}
		for _, x := range o.Operands {
			if p := b.ops[x.Op.ID]; p != nil {
				kinds = append(kinds, b.is.Values[b.value(p)].Is.Kind)
			}
		}
		switch {
		case slices.Contains(kinds, model.Number):
			return noFractions
		case slices.Contains(kinds, model.Other):
			return noType
		}
		return noNumber
	}
	return cmp.Or(line.unsaid(), notUsed)
}

// changes says whether the operation may give another result where it is computed again from the same args, which the graph
// gives one identity: an operator on what is no number and no truth reads what the object holds then. Of a length the
// graph's identity says that it is the same.
func (b *builder) changes(o *placed, args []int) bool {
	line, _ := Of(Operators, o.Sub)
	return o.Op == "Operator" && line.Does != model.Length && slices.ContainsFunc(args, func(v int) bool {
		return !slices.Contains([]model.Kind{model.Whole, model.Number, model.Truth}, b.is.Values[v].Is.Kind)
	})
}

// operands are the values of what the operation uses.
func (b *builder) operands(o *placed) []int {
	var out []int
	for _, x := range o.Operands {
		if p := b.ops[x.Op.ID]; p != nil && b.precedes(p, o) && p.Op != "FuncRef" {
			out = append(out, b.value(p))
		}
	}
	return out
}

// first is the first operation that has always run before o and computes the same value as the graph has it, nil for none.
func (b *builder) first(o *placed) *placed {
	var out *placed
	for _, m := range b.members[o.ValueIdentity] {
		if m != o && m.Op != "Use" && b.precedes(m, o) && (out == nil || b.precedes(m, out)) {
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

// used is the value of a local where it is read: the one that the graph says it was given.
func (b *builder) used(o *placed) int {
	if stands := b.steps[o.ID]; b.acts[stands].does == model.Read && b.acts[stands].of == o {
		return b.found(o, b.domain(o))
	}
	why := because{model.WhichValue, notTold}
	if o.Definitions != nil && len(o.Definitions) == 0 {
		why.text = neverGiven
	}
	if len(o.Definitions) == 1 {
		by := o.Definitions[0]
		if line, _ := Of(Definitions, by.Reason); !line.Keeps {
			why = line.unsaid()
		} else if b.loose[o.Local] {
			why = writtenBeside
		} else if v := b.givenBy(by.given, b.domain(o)); v != model.None {
			return v
		}
	}
	return b.unknown(o.subject(), b.domain(o), model.AValue, why, "op "+o.ID)
}

// givenBy is the value that something gives in this function, None where nothing does.
func (b *builder) givenBy(g given, is model.Domain) int {
	if g.Op != nil && b.ops[g.Op.ID] != nil {
		return b.value(b.ops[g.Op.ID])
	}
	if g.Join != nil && b.joins[g.Join.ID] != nil {
		return b.joinedAt(b.joins[g.Join.ID], is)
	}
	return model.None
}

// joinedAt is the value of a local at the start of a block that control reaches by several ways.
func (b *builder) joinedAt(j *join, is model.Domain) int {
	key := "join " + j.ID
	if v, ok := b.values[key]; ok {
		return v
	}
	of := model.Subject{Type: "Block", ID: b.is.Blocks[j.block].ID, Name: j.Local, Place: b.placeOf(j.block)}
	v := model.None
	if len(b.order.Back[j.block]) > 0 { // it rests on what a round of the loop makes of it, so it is there before that is
		v = b.add(model.Value{Of: of, Does: model.Meet, Is: is, Block: j.block, Open: model.None}, key)
		b.values[key] = v
	}
	switch vs := b.byWay(j.block, j.Inputs, j.Recovered, of, is); {
	case v != model.None:
		b.is.Values[v].Args, b.is.Values[v].Is = vs, b.joined(vs, is)
	case len(vs) == 0:
		v = b.unknown(of, is, model.AValue, because{model.WhichValue, noneGave}, key)
	default:
		v = b.together(j.block, vs, is, of)
	}
	b.values[key] = v
	return v
}

// byWay are the values that something has at the start of the block, one for each way into it in the order of the ways. In code
// that runs after a failure it has any one of them: which came last before the failure is not known.
func (b *builder) byWay(block int, in []input, anyOf bool, of model.Subject, is model.Domain) []int {
	from := func(x input) int {
		if v := b.givenBy(x.given, is); v != model.None {
			return v
		}
		return b.unknown(of, is, model.AValue, because{model.WhichValue, noneGave}, fmt.Sprintf("none %s %s", x.From, of.Name))
	}
	last, seen := model.None, map[int]bool{}
	if anyOf {
		for i, x := range in {
			v := from(x)
			if seen[v] {
				continue
			}
			if seen[v] = true; last == model.None {
				last = v
				continue
			}
			at := of
			if x.Op != nil {
				at = b.ops[x.Op.ID].subject()
			}
			which := b.unknown(at, truth, model.AValue, because{model.WhichValue, fmt.Sprintf("whether this is the last value that %s was given before the failure", of.Name)}, fmt.Sprintf("last %d %d %s", block, i, of.Name))
			last = b.make(model.Value{Of: of, Does: model.Choice, Is: b.joined([]int{v, last}, is), Args: []int{which, v, last}})
		}
	}
	var out []int
	for at, ws := range b.ways {
		for _, w := range ws {
			if w.to != block {
				continue
			}
			v := last
			if i := slices.IndexFunc(in, func(x input) bool { return x.From == b.is.Blocks[at].ID }); !anyOf {
				if i < 0 || w.at != model.None {
					v = b.unknown(of, is, model.AValue, because{model.WhichValue, noneGave}, fmt.Sprintf("none %d %s", at, of.Name))
				} else {
					v = from(in[i])
				}
			}
			out = append(out, v)
		}
	}
	return out
}

// together is the value that is vs[i] where control came by the way i into the block.
func (b *builder) together(block int, vs []int, of model.Domain, subject model.Subject) int {
	if len(slices.Compact(slices.Clone(vs))) == 1 {
		return vs[0]
	}
	return b.add(model.Value{Of: subject, Does: model.Meet, Is: b.joined(vs, of), Args: vs, Block: block, Open: model.None}, fmt.Sprintf("meet %d %v", block, vs))
}

// joined is the one domain that the values have: the one given, their own, or that of anything. A constant that has a place
// in it is of it.
func (b *builder) joined(vs []int, of model.Domain) model.Domain {
	for _, to := range []model.Domain{of, b.is.Values[vs[0]].Is} {
		if to.Kind != model.Other && !slices.ContainsFunc(vs, func(v int) bool {
			is := b.is.Values[v]
			return !is.Is.Same(to) && (is.Does != model.Constant || to.Kind != model.Whole || is.Is.Kind == model.NoNumber || is.Is.Kind == model.Truth || !to.Holds(is.Constant))
		}) {
			return to
		}
	}
	return anything
}

// converted is the value of a conversion, None where the model has none for it.
func (b *builder) converted(o *placed) int {
	if len(o.Operands) == 0 {
		return model.None
	}
	from := b.ops[o.Operands[0].Op.ID]
	if from == nil {
		return model.None
	}
	if kind, _ := KindOf(o.Type); kind == model.Truth && o.line().Counts {
		return b.holds(b.value(from), o.subject(), "op "+o.ID)
	}
	of, by, v := b.domain(o), o.line(), b.value(from)
	if by.Keeps {
		if by.Unsaid == "" {
			return v
		}
		return b.cast(o, v, of)
	}
	if by.Does != model.Resize || of.Kind != model.Whole {
		return model.None
	}
	if b.is.Values[v].Is.Kind == model.Truth {
		return v // its number is 1 or 0, by whether it holds
	}
	if as := b.as(v, of); as != model.None {
		return as
	}
	if b.is.Values[v].Is.Kind != model.Whole {
		return model.None
	}
	return b.make(model.Value{Of: o.subject(), Does: model.Resize, Is: of, Args: []int{v}, Overflow: b.overflow(o, of)})
}

// overflow is what the operation does where its result has no place in the domain.
func (b *builder) overflow(o *placed, of model.Domain) model.Overflow {
	switch {
	case len(of.Bits) == 0:
		return model.Never
	case o.MayPanic == nil: // it is not known whether it fails
		return model.AnyValue
	case o.failsBy(func(l Binding) bool { return l.Overflow == model.Stops }):
		return model.Stops
	case o.failsBy(func(l Binding) bool { return l.Overflow == model.WrapsStops }):
		return model.WrapsStops
	case b.facts.all(WholeNumbers, DigitsLost), b.facts.all(WholeNumbers, DigitsLostSignless) && !of.Signed:
		return model.Wraps // where the language fails, an operation that the graph does not say to fail is an unchecked one
	}
	return model.AnyValue
}

// operator is the value of an operator, None where the model has none for it.
func (b *builder) operator(o *placed) int {
	var args []int
	for _, x := range o.Operands {
		p := b.ops[x.Op.ID]
		if p == nil {
			return model.None
		}
		args = append(args, b.value(p))
	}
	by, ok := Of(Operators, o.Sub)
	two := len(args) == 2
	kind := func(i int) model.Kind { return b.is.Values[args[i]].Is.Kind }
	switch {
	case !ok:
		return model.None
	case by.OfTruths == model.Neither && len(args) == 1:
		return b.not(model.Subject{}, b.holds(args[0], o.subject(), "op "+o.ID))
	case two && (b.isNothing(args[0]) || b.isNothing(args[1])):
		switch {
		case by.Gives == model.Same || by.Does == model.Eq || by.Does == model.Ne || by.Loose:
			return b.withNothing(o, by, args[0], args[1])
		case by.Mirrored != "": // some languages count nothing as 0 in an order, so it is no question whether the other is nothing
			return b.unknownOf(o.subject(), truth, model.AValue, noOrder, args, "op "+o.ID)
		}
		return model.None
	case by.Gives == model.Same && two:
		if args[0] == args[1] {
			return b.constant(truth, "true")
		}
		return b.make(model.Value{Of: o.subject(), Does: model.Same, Is: truth, Args: args})
	case by.Mirrored != "" && two:
		return b.compared(o, by.Does, args[0], args[1])
	case by.OfTruths != "" && two && kind(0) == model.Truth && kind(1) == model.Truth:
		return b.make(model.Value{Does: by.OfTruths, Is: truth, Args: args})
	}
	does, of := by.Does, b.domain(o)
	if !b.binds && !slices.ContainsFunc(args, func(v int) bool { return b.is.Values[v].Is.Kind != model.Whole }) {
		of = unbounded
	}
	if by.Sized && len(of.Bits) == 0 {
		does = ""
	}
	if does == "" || does == model.Length || of.Kind != model.Whole || two == (does == model.Neg || does == model.Not) || len(args) > 2 {
		return model.None
	}
	overflow := b.overflow(o, of)
	switch does {
	case model.Shl, model.Shr, model.UShr:
		// A count at or over the width gives another result in each language.
		count := b.is.Values[args[1]]
		narrowest := model.Domain{Kind: model.Whole, Bits: []int{slices.Min(of.Bits)}}
		n, err := strconv.Atoi(count.Constant)
		if count.Does != model.Constant || count.Is.Kind != model.Whole || err != nil || n < 0 || n >= narrowest.Bits[0] {
			return model.None
		}
		args[1] = b.constant(narrowest, count.Constant)
		if args[0] = b.as(args[0], of); args[0] == model.None {
			return model.None
		}
		if does != model.Shl {
			overflow = model.Never
		}
		return b.computed(o, does, of, args, overflow)
	case model.Rem, model.Min, model.Max, model.And, model.Or, model.Xor, model.AndNot, model.Not:
		overflow = model.Never
	}
	for i := range args {
		if args[i] = b.as(args[i], of); args[i] == model.None {
			return model.None
		}
	}
	return b.computed(o, does, of, args, overflow)
}

// withNothing is what the operator gives of the two, of which one is nothing.
func (b *builder) withNothing(o *placed, by Binding, left, right int) int {
	of := o.taken(1)
	if b.isNothing(left) {
		left, of = right, o.taken(0)
	}
	which := AnyNothing
	if p := b.ops[of]; p != nil && p.Literal != nil && by.Open == "" {
		which = *p.Literal
	}
	return b.nothingIs(o.subject(), !by.Denies, left, which)
}

// nothingIs is the truth that the value is nothing, or that it is not. Where the language has two values that say that there is
// none, one that is compared with one of them may still be the other; which is "" where both are asked for.
func (b *builder) nothingIs(of model.Subject, equal bool, v int, which string) int {
	is := b.is.Values[v]
	if made := is.By != nil && b.acts[at{is.By.Block, is.By.Step}].does == model.Make; made || is.Does != model.Constant && is.Is.Kind == model.Other && !is.Is.Nothing {
		return b.constant(truth, strconv.FormatBool(!equal))
	}
	out := b.make(model.Value{Of: of, Does: model.Eq, Is: truth, Args: []int{v, b.nothing()}})
	if which != AnyNothing && !b.facts.all(Nothings, OneNothing) {
		one := b.unknown(is.Of, truth, model.AValue, because{model.WhichValue, whichNothing}, fmt.Sprint("nothing ", v, " ", which))
		out = b.make(model.Value{Of: of, Does: model.Both, Is: truth, Args: []int{out, one}})
	}
	if equal {
		return out
	}
	return b.not(of, out)
}

func (b *builder) computed(o *placed, does model.Operation, of model.Domain, args []int, overflow model.Overflow) int {
	return b.make(model.Value{Of: o.subject(), Does: does, Is: of, Args: args, Overflow: overflow})
}

// compared is the truth of a comparison, None where the model has none for the two.
func (b *builder) compared(o *placed, does model.Operation, left, right int) int {
	of, by := b.is.Values[left], b.is.Values[right]
	equality := does == model.Eq || does == model.Ne
	if of.Is.Kind == model.Other && by.Is.Kind == model.Other && of.Is.Named != "" && of.Is.Named == by.Is.Named {
		left, right = b.asNumber(left), b.asNumber(right)
		of, by = b.is.Values[left], b.is.Values[right]
	}
	switch {
	case of.Is.Kind == model.Truth && by.Is.Kind == model.Truth && equality:
		if of.Does == model.Constant {
			left, by = right, of
		}
		if by.Does != model.Constant {
			return model.None
		}
		if (by.Constant == "true") == (does == model.Eq) {
			return left
		}
		return b.not(o.subject(), left)
	case of.Is.Kind == model.Truth || by.Is.Kind == model.Truth:
		return model.None
	case of.Is.Kind == model.NoNumber && by.Is.Kind == model.NoNumber && of.Does == model.Constant && by.Does == model.Constant && equality:
		return b.constant(truth, strconv.FormatBool((of.Constant == by.Constant) == (does == model.Eq)))
	case of.Is.Kind == model.Whole && by.Is.Kind == model.Whole && len(of.Is.Bits) > 0 && len(by.Is.Bits) > 0 && !of.Is.Same(by.Is):
		if as := b.as(right, of.Is); as != model.None {
			right = as
		} else if left = b.as(left, by.Is); left == model.None {
			return model.None
		}
	case (of.Is.Kind == model.Other || by.Is.Kind == model.Other) && !b.facts.all(OperatorsRunCode, OperatorOnly):
		// What is no number may answer the same question differently each time, by code of its own.
		return b.add(model.Value{Of: o.subject(), Does: does, Is: truth, Args: []int{left, right}, Open: model.None}, "op "+o.ID)
	}
	return b.make(model.Value{Of: o.subject(), Does: does, Is: truth, Args: []int{left, right}})
}

// asNumber is the value where it is known to be used as a number, or compared with one of its own type: a constant of a type
// that the graph only names is then the number it reads as.
func (b *builder) asNumber(v int) int {
	if of := b.is.Values[v]; of.Does == model.Constant && of.Is.Kind == model.Other {
		if _, ok := new(big.Rat).SetString(of.Constant); ok {
			return b.constant(model.Domain{Kind: model.Number}, of.Constant)
		}
	}
	return v
}

// holds is the truth of the value v as a condition, as the language counts it, where at tells the condition or operation
// that asks it. Of anything but a number and a truth it is another each time it is asked: the value stays the same object
// where what it holds is changed.
func (b *builder) holds(v int, of model.Subject, at string) int {
	kind := b.is.Values[v].Is.Kind
	switch {
	case kind == model.Truth:
		return v
	case b.isNothing(v):
		return b.constant(truth, "false")
	case kind == model.Whole && b.facts.all(Truths, WholeIfNotZero),
		kind == model.Number && b.facts.all(Truths, NumberIfNotZero):
		// 0 is not true, every other number is. One that is no number (NaN) is true in these, and differs from 0.
		return b.make(model.Value{Does: model.Ne, Is: truth, Args: []int{v, b.zero(unbounded)}})
	}
	why, does, args := because{model.OfLanguage, "whether the value counts as true"}, model.Unknown, []int{v}
	if b.facts.all(Truths, WholeIfNotZero) && b.facts.all(Truths, NumberIfNotZero) { // where it is a number, that is so of it too
		why, does, args = because{model.OfLanguage, "whether the value counts as true where it is no number"}, model.Ne, []int{v, b.zero(unbounded)}
	}
	counts := b.unknownOf(of, truth, model.ACall, why, args, "truth "+at)
	b.is.Values[counts].Does = does
	if !b.is.Values[v].Is.Nothing {
		return counts
	}
	return b.make(model.Value{Does: model.Both, Is: truth, Args: []int{b.not(of, b.nothingIs(of, true, v, AnyNothing)), counts}}) // nothing counts as true in no language
}

// truthOf is the truth of a condition where control leaves the block from. A part of it that cannot be read is an open truth
// at its place, and so is one whose own parts the document does not ask, for it asks no deeper than it is written: a part
// that was left out would say something else than the code.
func (b *builder) truthOf(c *condition, from int) int {
	at := "condition " + strconv.Itoa(from) + " " + c.ID
	if v, ok := b.truths[at]; ok {
		return v
	}
	of := model.Subject{Type: "Condition", ID: c.ID, Name: strings.TrimSpace(c.Kind + " " + c.Operator), Place: c.Place}
	line, known := Of(Conditions, c.Kind)
	v, form := model.None, cmp.Or(line.Form, model.AValue)
	why := cmp.Or(line.unsaid(), notUsed)
	switch {
	case !known:
		why = because{model.NotUsed, "the table has no meaning for " + c.Kind}
	case line.Entry == "Not" || line.Entry == "And" || line.Entry == "Or":
		if len(c.Children) == 0 || line.Entry == "Not" && len(c.Children) != 1 {
			why = because{model.NotUsed, "the condition has more levels than are read"}
			break
		}
		parts := make([]int, len(c.Children))
		for i := range c.Children {
			parts[i] = b.truthOf(&c.Children[i], from)
		}
		if v = parts[0]; line.Entry == "Not" {
			v = b.not(of, v)
			break
		}
		does := model.Both
		if line.Entry == "Or" {
			does = model.Either
		}
		for _, part := range parts[1:] {
			v = b.make(model.Value{Of: of, Does: does, Is: truth, Args: []int{v, part}})
		}
	case line.Entry == "Compare":
		if o := b.comparison(c); o != nil {
			v = b.holds(b.value(o), of, at)
		} else {
			why = because{model.WhichValue, "what is compared here"}
		}
	case len(c.Operands) == 1 && b.ops[c.Operands[0].ID] != nil:
		o := b.ops[c.Operands[0].ID]
		switch {
		case line.Keeps:
			v = b.holds(b.value(o), of, at)
		case line.Nothing != "":
			v = b.nothingIs(of, true, b.value(o), line.Nothing)
		case line.Finds && line.By == "":
			v = b.there(o)
		case line.Finds:
			if by := b.takenBy(from, o, line.By); by != nil {
				v = b.there(by)
			}
		}
		if v == model.None {
			of.ID, of.Place = o.ID, c.Place // it is asked of the value
		}
	}
	if v == model.None {
		v = b.add(model.Value{Of: of, Does: model.Unknown, Is: truth, Open: b.openAt(why.open(form, of), "value "+at)}, at)
	}
	b.truths[at] = v
	return v
}

// comparison is the operation that computes a comparison of a condition, nil where not exactly one does. The condition
// gives a constant as text, which does not tell the number 0 from the text "0"; the operation has its type.
func (b *builder) comparison(c *condition) *placed {
	var found []*placed
	operand := func(o *placed, slot int) string {
		if slot < len(o.Operands) {
			return o.Operands[slot].Op.ID
		}
		return ""
	}
	is := func(o *placed, slot, tested int) bool {
		if tested < len(c.Operands) {
			return operand(o, slot) == c.Operands[tested].ID
		}
		p := b.ops[operand(o, slot)]
		return p != nil && p.Op == "Literal" && (c.Literal == nil && p.Literal == nil || c.Literal != nil && p.Literal != nil && *p.Literal == *c.Literal)
	}
	if len(c.Operands) == 0 {
		return nil
	}
	compares, _ := Of(Operators, c.Operator)
	for _, o := range b.users[c.Operands[0].ID] {
		if (o.Sub == c.Operator && is(o, 0, 0) && is(o, 1, 1)) || (compares.Mirrored != "" && o.Sub == compares.Mirrored && is(o, 1, 0) && is(o, 0, 1)) {
			found = append(found, o)
		}
	}
	if len(found) != 1 {
		return nil
	}
	return found[0]
}

// takenBy is the operation of that kind in the block that takes the value of o; nil where not exactly one does.
func (b *builder) takenBy(block int, o *placed, kind string) *placed {
	var found *placed
	for _, p := range b.blocks[block] {
		if p.Op == kind && p.operand(flows) == o.ID {
			if found != nil {
				return nil
			}
			found = p
		}
	}
	return found
}

// not is the truth that v is not so.
func (b *builder) not(of model.Subject, v int) int {
	if is := b.is.Values[v]; is.Does == model.Constant {
		return b.constant(truth, strconv.FormatBool(is.Constant != "true"))
	}
	return b.make(model.Value{Of: of, Does: model.Neither, Is: truth, Args: []int{v}})
}

// make is the value v, which is one with any other made of the same.
func (b *builder) make(v model.Value) int {
	v.Open = model.None
	return b.add(v, fmt.Sprintf("%s %v %v %q %s", v.Does, v.Is, v.Args, v.Constant, v.Overflow))
}

func (b *builder) constant(of model.Domain, literal string) int {
	return b.make(model.Value{Does: model.Constant, Is: of, Constant: literal})
}

func (b *builder) zero(of model.Domain) int { return b.constant(of, "0") }

func (b *builder) nothing() int {
	return b.constant(anything, model.Nothing)
}

func (b *builder) isNothing(v int) bool {
	is := b.is.Values[v]
	return is.Does == model.Constant && is.Is.Kind == model.Other && is.Constant == model.Nothing
}

// unknown is a value that is not known, and why.
func (b *builder) unknown(of model.Subject, is model.Domain, form model.OpenForm, why because, key string) int {
	return b.unknownOf(of, is, form, why, nil, key)
}

func (b *builder) unknownOf(of model.Subject, is model.Domain, form model.OpenForm, why because, args []int, key string) int {
	if at, ok := b.made[key]; ok {
		return at
	}
	return b.add(model.Value{Of: of, Does: model.Unknown, Is: is, Args: args, Open: b.openAt(why.open(form, of), "value "+key)}, key)
}

// add is the value v, which is one with any other of the same key.
func (b *builder) add(v model.Value, key string) int {
	if at, ok := b.made[key]; ok {
		return at
	}
	b.is.Values = append(b.is.Values, v)
	b.made[key] = len(b.is.Values) - 1
	return len(b.is.Values) - 1
}
