package bindings

import (
	"cmp"
	"fmt"
	"math/big"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// act is what a step is made of, before the values are.
type act struct {
	of     *placed
	does   model.Action
	state  int
	defers bool    // it is written that the call has to run
	on     *placed // the operation that names what is worked on
	event  string  // the event that says it
	open   because // what is not known of what it is done to
	read   string  // what the graph stopped at
	waits  bool    // the actor may wait here for what another one does, and does is no such thing
}

// lay puts down the steps of the operation, without their values: a value may be given by a step that comes after it.
func (b *builder) lay(block int, o *placed) error {
	b.steps[o.ID] = at{block, len(b.is.Blocks[block].Steps)}
	if line, _ := Of(CallModes, o.Mode); line.Later {
		if s, ok := b.deferred[o.ID]; ok {
			b.step(block, act{of: o, does: model.Write, state: s, defers: true})
		} else {
			b.step(block, act{of: o, does: model.Use, state: model.None})
		}
		return nil
	}
	acts, err := b.actsOf(o)
	if o.waits() && !slices.ContainsFunc(acts, func(a act) bool { return a.does.Takes() || a.does == model.Wait }) {
		if len(acts) == 0 {
			acts = []act{{of: o, does: model.Use, state: model.None}}
		}
		acts[len(acts)-1].waits = true
	}
	if len(acts) > 0 {
		b.runsAt[o.ID] = append(b.runsAt[o.ID], b.steps[o.ID])
	}
	for _, a := range acts {
		b.step(block, a)
	}
	return err
}

func (b *builder) step(block int, a act) {
	steps := &b.is.Blocks[block].Steps
	b.acts[at{block, len(*steps)}] = a
	st := model.Step{Of: a.of.subject(), Does: a.does, On: a.state, Object: model.None, Value: model.None, Open: model.None, Waits: a.waits}
	if a.state == model.None && (a.does == model.Forget || a.does == model.Write) {
		a.open = cmp.Or(a.open, because{model.WhichObject, "what it changes"})
	}
	if a.open != (because{}) {
		o := a.open.open(model.AValue, st.Of)
		o.Read = a.read
		st.Open = b.openAt(o, fmt.Sprint("of ", a.open.text, " ", st.Of.ID))
	}
	if a.does.Takes() {
		is := a.of.taking()
		st.Again, st.Behind = is.Again, is.Behind
	}
	*steps = append(*steps, st)
}

// waits says whether an effect of the operation is that an actor may wait there for what another one does.
func (o *placed) waits() bool {
	return slices.ContainsFunc(o.Effect, func(e string) bool { line, _ := Of(Effects, e); return line.Waits })
}

// actsOf are the steps that the operation takes when it runs. A call is entered first: where it fails, none of the others is
// done.
func (b *builder) actsOf(o *placed) ([]act, error) {
	var out []act
	mode, ok := Of(CallModes, o.Mode)
	if !ok && o.isCall() {
		return nil, unknownWord(CallModes, o.Mode, o.Place)
	}
	first := act{of: o, does: model.Enter, state: model.None}
	starts := mode.Acts == model.Start
	for i, e := range o.Events {
		if slices.ContainsFunc(o.Events[:i], func(x event) bool { return x.Kind == e.Kind }) {
			continue
		}
		e.Object = o.objectOf(e.Kind)
		line, ok := Of(Events, e.Kind)
		if !ok {
			return nil, unknownWord(Events, e.Kind, o.Place)
		}
		switch line.Acts {
		case "":
			continue
		case model.Start:
			starts = true
			if e.Object == nil {
				if mode.Acts != model.Start { // what the call starts is an object that somebody may wait for
					first.open, first.read = because{model.WhichObject, "which thread, pool or other object is started here"}, e.Why
				}
				continue
			}
		}
		s, on := model.None, b.ops[o.operand(receiver)]
		if e.Object == nil && line.Acts == model.Opens { // it is what the call gives, and the graph names that as the call
			e.Object, on = &object{ID: o.ID}, nil
			s = b.stateOf("SyncObject "+o.ID, model.State{Of: o.subject(), Is: model.Domain{Kind: model.Truth}, First: "false"}, "SyncObject "+o.ID)
			b.states[s].made = true
		} else if e.Object != nil {
			is := model.State{Of: model.Subject{Type: syncObject, ID: e.Object.ID, Name: e.Object.Name, Place: e.Object.Place}, Is: model.Domain{Kind: model.Truth}, First: "false",
				One: e.Object.Kind == "PackageVariable"}
			if line.Acts == model.Count || line.Acts == model.Wait || line.Acts == model.Start {
				is.Is, is.First = unbounded, "0"
			}
			s = b.stateOf("SyncObject "+e.Object.ID, is, "SyncObject "+e.Object.ID)
		}
		a := act{of: o, does: line.Acts, state: s, on: on, event: e.Kind}
		if s == model.None {
			a.open, a.read = because{model.WhichObject, "which lock, channel, group or other object this is done to"}, e.Why
		}
		if line.Acts == model.Start {
			first = a
			continue
		}
		out = append(out, a)
	}
	for _, t := range o.StoreTouches {
		line, ok := Of(StoreModes, t.Mode)
		if !ok {
			return nil, unknownWord(StoreModes, t.Mode, o.Place)
		}
		out = append(out, act{of: o, does: line.Acts, state: b.stateOf("StoreCollection "+t.Collection.ID, model.State{
			Of: model.Subject{Type: "StoreCollection", ID: t.Collection.ID, Name: t.Collection.Name}, Is: anything, One: true, Several: true}, "StoreCollection "+t.Collection.ID)})
	}
	if o.isCall() || starts {
		if starts {
			first.does = model.Start
		}
		return append([]act{first}, out...), nil
	}
	if a := b.touches(o); a.does != "" {
		out = append(out, a)
	}
	if len(out) == 0 {
		out = []act{{of: o, does: model.Use, state: model.None}}
	}
	return out, nil
}

// objectOf is the object that the event is of. Where the graph names several for one act, a field and what was put into it,
// it is the field: whoever else acts on the object comes by it too.
func (o *placed) objectOf(kind string) *object {
	var out *object
	for _, e := range o.Events {
		if e.Kind == kind && e.Object != nil && (out == nil || out.Kind == "Made" && e.Object.Kind != "Made") {
			out = e.Object
		}
	}
	return out
}

// touches is what an operation that is no call does to a field, a variable or the elements of a collection; it does "" where
// it does nothing to one.
func (b *builder) touches(o *placed) act {
	line := o.line()
	if line.Acts == "" {
		return b.sharing(o)
	}
	a := act{of: o, does: line.Acts, state: model.None}
	of := b.ops[o.operand(base, flows)]
	switch line.Of {
	case OfField, OfApplication:
		a.on = of
		if o.Field != nil {
			a.state = b.field(o, "")
		}
	case OfReference:
		if of != nil && of.Field != nil {
			a.on, a.state = b.ops[of.operand(base)], b.field(of, "")
		}
	case OfElements:
		if through := b.loopsOver(o); through != nil {
			of = through
		}
		if of == nil {
			break
		}
		if a.on = b.ops[of.operand(base)]; of.Field != nil {
			a.state = b.field(of, "elements of ")
			break
		}
		a.on = of
		a.state = b.stateOf("", model.State{Of: of.subject(), Is: anything, Several: true}, "elements "+cmp.Or(of.ValueIdentity, of.ID))
		return a
	}
	if a.does == model.Write && a.state == model.None { // it is not known what the place is that is written to
		a.does = model.Forget
	}
	return a
}

// field is the state of the field or the variable that the operation names, or of what is in the collection that it holds.
func (b *builder) field(o *placed, part string) int {
	f := o.Field
	key := part + "Field " + f.Name + " " + f.Place
	return b.stateOf(key, model.State{Of: model.Subject{Type: "Field", Name: part + f.Name, Place: f.Place}, Is: anything,
		One: o.line().Of == OfApplication, Several: part != "", Once: part == "" && f.ReadOnly != nil && *f.ReadOnly}, key)
}

// operand is the last operand of the first of the roles that any has; "" where none has one.
func (o *placed) operand(roles ...string) string {
	for _, role := range roles {
		for i := len(o.Operands) - 1; i >= 0; i-- {
			if o.Operands[i].Role == role {
				return o.Operands[i].Op.ID
			}
		}
	}
	return ""
}

// first is the first operand of the role; "" where there is none.
func (o *placed) first(role string) string {
	for _, x := range o.Operands {
		if x.Role == role {
			return x.Op.ID
		}
	}
	return ""
}

// callOf is what the operation may run.
func (b *builder) callOf(o *placed) *call {
	if c := b.runs[o.ID]; c != nil {
		return c
	}
	mode, _ := Of(CallModes, o.Mode)
	c := &call{of: o, whole: o.CalleeComplete && len(o.Callee) > 0, gaps: o.CalleeGaps, args: map[int]*placed{}, passes: map[int]int{}, on: model.None, given: model.None, begun: mode.Acts == model.Start}
	if o.RunsAs != "" {
		line, _ := Of(CallRuns, o.RunsAs)
		c.message = line.Message
		if line.Here {
			c.receiver = b.this()
		}
	} else if o.RunsAsOpen != "" {
		c.apart = "whether it runs as a message of its own: " + o.RunsAsOpen
	}
	for _, to := range o.Callee {
		c.callees, c.inside = append(c.callees, to), append(c.inside, to.Place != "")
	}
	if len(c.callees) == 0 || !slices.Contains(c.inside, true) {
		if by := b.begins(o); by != nil {
			c.callees, c.inside, c.whole, c.begun = by.hands, slices.Repeat([]bool{true}, len(by.hands)), len(by.hands) == 1, true
			c.receiver = b.boundTo(by)
			b.runs[o.ID] = c
			return c
		}
	}
	bound := false
	for _, a := range o.Arguments {
		bound = bound || len(a.Binds) > 0 || a.Form != "Positional" || a.Op == nil
		c.inOrder = append(c.inOrder, b.ops[a.Op.id()])
		for _, to := range a.Binds {
			if to.Position != nil && a.Form != "Spread" {
				c.args[*to.Position] = b.ops[a.Op.id()]
			}
		}
	}
	if bound {
		c.inOrder = nil
	}
	if c.receiver == nil {
		c.receiver = b.ops[o.operand(receiver)]
	}
	b.runs[o.ID] = c
	return c
}

// this is the parameter that is the object the function works on; nil where it has none.
func (b *builder) this() *placed {
	for _, ops := range b.blocks {
		for _, o := range ops {
			if o.Op == "Param" && o.Parameter != nil && o.Parameter.Position == nil {
				return o
			}
		}
	}
	return nil
}

// fill gives the steps of the block their values.
func (b *builder) fill(block int) {
	for i := range b.is.Blocks[block].Steps {
		a, ok := b.acts[at{block, i}]
		if !ok {
			continue
		}
		st := &b.is.Blocks[block].Steps[i]
		switch {
		case a.does == model.Enter || a.does == model.Start:
			c := b.callOf(a.of)
			for n, arg := range c.args {
				if arg != nil {
					c.passes[n] = b.value(arg)
				}
			}
			for _, arg := range c.inOrder {
				v := model.None
				if arg != nil {
					v = b.value(arg)
				}
				c.ordered = append(c.ordered, v)
			}
			if c.receiver != nil {
				c.on = b.value(c.receiver)
			}
			if by := b.ops[a.of.operand(callee)]; by != nil && a.of.Dispatch == "FunctionValue" {
				c.given = b.value(by)
			}
			b.calls[at{block, i}] = c
			if a.on != nil && a.state != model.None {
				st.Object = b.owner(a.on, b.value(a.on))
			}
			continue
		case a.defers:
			st.Value = b.constant(truth, "true")
			continue
		}
		if a.on != nil && a.on.Op != "FuncRef" {
			if st.Object = b.value(a.on); a.event != "" {
				st.Object = b.owner(a.on, st.Object)
			}
		}
		switch a.does {
		case model.Read, model.Make:
			if !a.of.isCall() {
				st.Value = b.value(a.of)
			}
		case model.Write:
			if by := b.ops[a.of.operand("RoleStored")]; by != nil && !a.of.isCall() {
				st.Value = b.value(by)
			} else if a.of.Op == "Param" {
				st.Value = b.value(a.of)
			}
		case model.Try:
			st.Value = b.value(a.of)
		case model.Opens:
			if st.Value = b.failedWith(a.of); st.Object == model.None { // it is what the call gives
				if by := b.partsOf(a.of)[0]; !b.failed[by.ValueIdentity] {
					st.Object = b.value(by)
				}
			}
			if line, _ := Of(Events, a.event); st.Value == model.None && st.Open == model.None {
				st.Open = b.openAt(because{model.OfEntry, line.Unsaid}.open(line.Form, a.of.subject()), "reports "+a.of.ID)
			}
		case model.Count:
			if line, _ := Of(Events, a.event); line.Adds != "" {
				st.Value = b.constant(unbounded, line.Adds)
			} else if by := b.ops[a.of.operand("RoleArg")]; by != nil {
				st.Value = b.value(by)
			}
		case model.Use:
			if a.of.Op != "Cleanup" && !a.of.assigns() {
				st.Value = b.value(a.of)
			} else if by := b.ops[a.of.operand(stored)]; by != nil && by.isCall() { // a rule may be asked of what it gives, whoever reads the variable
				b.value(by)
			}
		}
	}
}

// owner is the object that has what the operation names in a field, for that is whose state it is: of a lock that is read or
// addressed in a field the object with the field. v is the operation's own value.
func (b *builder) owner(o *placed, v int) int {
	if by := b.is.Values[v].By; by != nil {
		if read := b.acts[at{by.Block, by.Step}]; read.does == model.Read && read.on != nil {
			return b.value(read.on)
		}
	}
	if of := b.ops[o.operand(base)]; o.Field != nil && of != nil {
		return b.value(of)
	}
	return v
}

// failedWith is the value that the call reports its failure by, where the graph says which: nothing where it did not fail.
func (b *builder) failedWith(o *placed) int {
	for _, m := range b.partsOf(o) {
		if b.failed[m.ValueIdentity] {
			return b.value(m)
		}
	}
	return model.None
}

// partsOf are the operations that take one result each of the call, in order; the call itself where none does.
func (b *builder) partsOf(o *placed) []*placed {
	var out []*placed
	for _, ops := range b.blocks {
		for _, x := range ops {
			if x.Op == "Extract" && len(x.Operands) == 1 && x.Operands[0].Op.ID == o.ID {
				out = append(out, x)
			}
		}
	}
	if len(out) == 0 {
		return []*placed{o}
	}
	return out
}

// check puts down what should hold at the operation.
func (b *builder) check(o *placed) error {
	stands := b.steps[o.ID]
	if line, _ := Of(Operations, o.Op); o.MayPanic == nil && !line.Plain {
		v := b.unknown(o.subject(), truth, model.AValue, because{model.WhetherFails, "whether it can fail here"}, "fails "+o.ID)
		b.checks = append(b.checks, check{form: model.CheckNever, at: stands, of: o, truth: v, values: []int{v}, state: model.None, by: notStated})
	}
	for _, p := range o.MayPanic {
		line, ok := Of(Failures, p)
		if !ok {
			return unknownWord(Failures, p, o.Place)
		}
		for _, form := range line.Checks {
			v, _ := b.fails(o, line)
			b.checks = append(b.checks, check{form: form, at: stands, of: o, truth: v, values: []int{v}, state: model.None, by: p})
		}
	}
	for block, steps := range b.is.Blocks {
		for i := range steps.Steps {
			a := b.acts[at{block, i}]
			if a.of != o || a.event == "" {
				continue
			}
			line, _ := Of(Events, a.event)
			for _, form := range line.Checks {
				c := check{form: form, at: at{block, i}, of: o, truth: model.None, state: a.state, by: a.event}
				if st := b.is.Blocks[block].Steps[i]; st.Open != model.None {
					c.open = append(c.open, st.Open)
				}
				if a.does != model.Opens && line.Unsaid != "" && !slices.Contains(line.Harmless, form) {
					c.open = append(c.open, b.unsaid(o, a.event, line))
				}
				if a.state == model.None {
					c.open = append(c.open, b.openAt(because{model.WhichObject, "which object it is of"}.open(model.SameObject, o.subject()), "object "+o.ID))
				}
				b.checks = append(b.checks, c)
			}
		}
	}
	for _, r := range o.CallRoles {
		line, ok := Of(Roles, r.Kind)
		if !ok {
			return unknownWord(Roles, r.Kind, o.Place)
		}
		for _, form := range line.Checks {
			c := check{form: form, at: stands, of: o, truth: model.None, state: model.None, by: r.Kind, passed: r.Arguments}
			known := len(r.Arguments) > 0
			for _, n := range r.Arguments {
				var by *placed
				if n >= 0 && n < len(o.Arguments) {
					by = b.ops[o.Arguments[n].Op.id()]
				}
				if by != nil {
					c.values = append(c.values, b.value(by))
				} else {
					known = false
				}
			}
			if !known {
				c.open = append(c.open, b.openAt(because{model.WhichValue, "which value is passed"}.open(model.AValue, o.subject()), "passed "+o.ID))
			}
			b.checks = append(b.checks, c)
		}
	}
	return nil
}

// notStated is of a check that no entry of the graph's lists says: what an operation can fail for was not worked out.
const notStated = "not stated"

// unsaid is what the line of the event leaves open: one question for each function of a library that does it.
func (b *builder) unsaid(o *placed, event string, line Binding) int {
	of := o.subject()
	if c := b.calls[b.steps[o.ID]]; c != nil && len(c.callees) == 1 && c.whole {
		of = c.callees[0].subject()
	}
	return b.openAt(because{model.OfEntry, line.Unsaid}.open(line.Form, of), "unsaid "+event+" "+cmp.Or(of.Key, of.Name, of.ID))
}

// failure is the truth that the operation itself fails; exactly says that it fails if that holds and only then, which a call does not:
// what it runs may fail too.
func (b *builder) failure(o *placed) (v int, exactly bool) {
	v = model.None
	for _, p := range o.MayPanic {
		line, _ := Of(Failures, p)
		is, ok := b.fails(o, line)
		if !ok {
			return model.None, false
		}
		if v == model.None {
			v = is
		} else if v != is {
			v = b.make(model.Value{Does: model.Either, Is: truth, Args: []int{v, is}})
		}
	}
	return v, v != model.None && !o.isCall()
}

// fails is the truth that the operation fails in one way; false where nothing says exactly when.
func (b *builder) fails(o *placed, line Binding) (int, bool) {
	unknown := func(why because) (int, bool) {
		if line.Lacks != "" {
			why.Reason = model.NotUsed
		}
		return b.add(model.Value{Of: o.subject(), Does: model.Unknown, Is: truth, Open: b.openAt(why.open(model.AValue, o.subject()), "fails "+line.Entry+" "+o.ID)}, "fails "+line.Entry+" "+o.ID), false
	}
	why := line.unsaid()
	if line.Finds && b.ops[o.operand(flows)] != nil {
		return b.not(o.subject(), b.there(o)), true
	}
	if line.Fails == nil {
		return unknown(cmp.Or(why, because{model.WhetherFails, "whether it fails in this way when control comes here"}))
	}
	if line.Fails.Does == model.Exceeds {
		v := b.value(o)
		if b.is.Values[v].Is.Kind != model.Whole {
			return unknown(noType)
		}
		return b.make(model.Value{Does: model.Exceeds, Is: truth, Args: []int{v}}), line.Unsaid == "" && line.Overflow == model.Stops
	}
	var of []*placed
	for _, x := range o.Operands {
		if slices.ContainsFunc(o.Operands, func(y operand) bool { return y.Op.ID == o.operand(line.Fails.Of...) && y.Role == x.Role }) {
			if b.ops[x.Op.ID] == nil {
				return unknown(because{model.WhichValue, "which value it fails for"})
			}
			of = append(of, b.ops[x.Op.ID])
		}
	}
	if len(of) == 0 {
		return unknown(because{model.WhichValue, "which value it fails for"})
	}
	if !line.Fails.Each {
		of = of[len(of)-1:]
	}
	out, sure := model.None, true
	if line.Fails.Than == ThanZero && !line.Fails.Each {
		for _, x := range o.Operands {
			switch p := b.ops[x.Op.ID]; {
			case p == nil:
				sure = false
			case b.is.Values[b.value(p)].Is.Kind == model.NoNumber:
				return b.constant(truth, "false"), true // it is no operation on numbers
			case b.is.Values[b.value(p)].Is.Kind != model.Whole: // of a fraction a division by 0 may give a number that is none
				sure = false
			}
		}
	}
	for _, x := range of {
		is := b.compares(o, line.Fails.Does, line.Fails.Than, "", b.value(x))
		if is == model.None {
			return unknown(cmp.Or(why, because{model.WhetherFails, "whether it fails in this way"}))
		}
		if more := line.Fails.Besides; more != nil {
			also := b.compares(o, more.Does, more.Than, more.Limit, b.value(x))
			if v := b.is.Values[also]; v.Does == model.Constant && v.Constant == "false" {
				return is, true
			}
			ask := func() int { return b.asked(truth, model.SameObject, more.Ask) }
			if more.Limit != "" {
				ask = func() int {
					return b.unknown(o.subject(), truth, model.AValue, because{model.WhetherFails, more.Ask}, "besides "+line.Entry+" "+o.ID)
				}
			}
			also = b.make(model.Value{Does: model.Both, Is: truth, Args: []int{also, ask()}})
			is = b.make(model.Value{Does: model.Either, Is: truth, Args: []int{is, also}})
		}
		if out == model.None {
			out = is
		} else {
			out = b.make(model.Value{Does: model.Either, Is: truth, Args: []int{out, is}})
		}
	}
	if in := b.ops[o.operand(base)]; line.Fails.Than == ThanLength && in != nil && o.failsBy(func(l Binding) bool { return l.Fails != nil && l.Fails.Than == ThanNothing }) {
		if there := b.nothingIs(model.Subject{}, false, b.value(in), AnyNothing); b.is.Values[there].Does != model.Constant { // where it is nothing, it fails for that
			out = b.make(model.Value{Does: model.Both, Is: truth, Args: []int{there, out}})
		}
	}
	return out, sure
}

// compares is the comparison of the value with what the failure is said against; None where a model has none of it.
func (b *builder) compares(o *placed, does model.Operation, than, limit string, v int) int {
	is := b.is.Values[v]
	switch than {
	case ThanNothing:
		return b.nothingIs(model.Subject{}, does == model.Eq, v, AnyNothing)
	case ThanZero:
		if is.Is.Kind == model.NoNumber {
			return b.constant(truth, "false")
		}
		if is.Is.Kind == model.Truth { // where a truth counts as a number, false is 0
			return b.not(model.Subject{}, v)
		}
		if n, whole := new(big.Int).SetString(is.Constant, 10); whole && is.Does == model.Constant && does == model.Lt {
			return b.constant(truth, strconv.FormatBool(n.Sign() < 0))
		}
		return b.make(model.Value{Does: does, Is: truth, Args: []int{b.asNumber(v), b.zero(unbounded)}})
	case ThanLimit:
		if is.Is.Kind == model.NoNumber {
			return b.constant(truth, "false")
		}
		return b.make(model.Value{Does: does, Is: truth, Args: []int{b.asNumber(v), b.asked(unbounded, model.AValue, limit)}})
	case ThanLength:
		in := b.ops[o.operand(base)]
		if in == nil || is.Is.Kind == model.NoNumber {
			return model.None
		}
		return b.make(model.Value{Does: does, Is: truth, Args: []int{b.asNumber(v), b.length(in, o)}})
	}
	return model.None
}

// passed is the value that the call passes at the position in the callee's Takes. The graph binds no argument of a call
// through a function value: there the arguments go to the parameters in order, where the function works on no object, which
// such a call may pass as the first of them.
func (f *function) passed(c *call, n int) int {
	if !f.own && c.given != model.None && f.plain[n] && n < len(c.ordered) {
		return c.ordered[n]
	}
	if f.own {
		if n == 0 {
			return c.on
		}
		n--
	}
	if v, ok := c.passes[n]; ok {
		return v
	}
	return model.None
}

func compareSteps(x, y at) int {
	if x.block != y.block {
		return x.block - y.block
	}
	return x.step - y.step
}
