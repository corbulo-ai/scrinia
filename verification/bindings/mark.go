package bindings

import (
	"cmp"
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// mark is what the chain of a rule at one of its rows has of it: a state that says whether control came past the row since. It is
// begun behind the row, and the operations that the rule names end or refuse it, wherever in the application they stand.
type mark struct {
	key     string
	state   model.State
	form    model.CheckForm
	name    string
	of      model.Subject // the row
	in      string        // the key of its function
	begins  at            // before which step of that function; its step is atEntry where the row is the function
	begin   model.Step    // with the values of that function
	begunBy *call         // of a row that is a call, that call, in within; else nil
	within  *part
	fails   *model.Open // that it is not known how a call of the row says that it failed; nil where it is, or it says nothing
	ends    map[string]*namedOp
	refuse  map[string]*namedOp
	same    bool
	open    []model.Open // what the rule rests on that no step names
	rests   []string     // what is taken for true for it
	// methods are, of a type of the application, its methods that lead to an operation that the rule names, or to what is not known.
	methods map[string][]named
	// called are the functions that the rule names: who runs one of them without a call of its own does what is named too.
	called map[string]named
	own    map[string]bool      // of these types, those that the application declares
	below  map[string]*reaching // what each function below the calls of the rule leads to
	unsure map[string]bool      // those of which it is not known whether they come to what the rule names
	tested bool                 // the row is of a function that tests alone reach
	at     *model.Position
}

// atEntry is the place before the first step of a block.
const atEntry = -1

// namedOp is an operation that a rule names, and whether it surely runs what is named.
type namedOp struct {
	owner named
	sure  bool
}

// The parts of a rule's arguments that say which operations it names.
const (
	argCallee = "callee"
	argMatch  = "match"
	argSame   = "same"
	argBefore = "before"
	argEffect = "effect"
	argOp     = "op"
	argClaim  = "claim"
	argAssume = "assume"
	// OnlyRaised is what a rule takes for true of failures, whether the graph settles it or a run.
	OnlyRaised = "what fails by its values alone, by an index or for want of an object, is asked by checks of its own and is no way out here"
	// partsUnread is the same for every row, and on whichever way.
	partsUnread = "what the graph could not read of the application has no operation that the rule names"
	// oneGiven is the same for every row too: of each call whose target is chosen when it runs the graph says that there may be others.
	oneGiven  = "a call that runs one of several runs one of those that the graph gives for it"
	endsWith  = "EndsWith" // what a name is compared by where the rule does not say it
	itsResult = "Result"
)

var (
	perhapsNamed = because{model.WhatRuns, "whether this call runs a function that the rule names: it may run others"}
	nobodysName  = because{model.OfEntry, "what the rule names: nothing in the application is called by this name"}
	howItFails   = because{model.OfEntry, "how the call says that it failed: a test rests on what it gives, and the graph does not say which outcome is the failure"}
	oneOfThem    = because{model.WhatRuns, "whether what is called here is one of those that may come to what the rule names"}
	handedOver   = because{model.WhatRuns, "whether a library runs the function that it is handed here: it may come to an operation that the rule names"}
	handedObject = because{model.WhatRuns, "whether a library calls a method of the object that it is handed here: one comes to an operation that the rule names, or may"}
	heldThere    = because{model.WhatRuns, "which functions of the application run here: one is handed over that is not known"}
	leavesBehind = because{model.WhatRuns, "whether the call of the row leaves something that runs later: what it runs is no code of the application"}
	goesOnTo     = because{model.WhatRuns, "whether what the call of the row starts, and what goes on when the call is over, comes to an operation that the rule names"}
	runsLate     = because{model.WhatRuns, "when the function runs that is handed over here: whoever gets it runs it later"}
)

// OfRules makes a model of each rule at each of its rows that the graph's answer does not settle, each with a chain of its own that
// grows. of says which of asked each model is of, and without why the others have none.
func (c *Code) OfRules(ctx context.Context, lim *capacity.Limits, rules []Rule, asked []Asked, asker func() (Ask, error), begun func(row string) func(functions int)) (out *Made, of []int, without map[int]string, err error) {
	var todo []int
	var units []capacity.Unit
	for i, a := range asked {
		if a.Not == "" && !a.Settled {
			todo, units = append(todo, i), append(units, capacity.Unit{Name: a.Row.Name + " " + a.Row.Place})
		}
	}
	type made struct {
		chain *chain
		model *model.Model
		why   string
	}
	by := &many{lim, asker}
	var mu sync.Mutex
	codes := map[file]*Code{} // by what the answers count for
	each, err := together(ctx, by, "models of rules", units, func(ctx context.Context, ask Ask, i int) (made, error) {
		a := asked[todo[i]]
		ended := begun(units[i].Name)
		in := cmp.Or(a.In.Place, a.Row.Place)
		in, _, _ = strings.Cut(in, ":")
		of, err := fileAt(ctx, ask, in)
		if err != nil {
			return made{}, err
		}
		of.Path = ""
		mu.Lock()
		code := codes[of]
		if code == nil {
			code = newCode(c.facts, c.generation)
			code.unread = &unread{is: of, why: map[string]string{}}
			codes[of] = code
		}
		mu.Unlock()
		by := &many{lim, func() (Ask, error) {
			ask, err := asker()
			if err != nil {
				return nil, err
			}
			return code.unread.through(ask), nil
		}}
		ch := newChain(code, by, code.unread.through(ask))
		ch.grows = true
		ch.rows = []model.From{{Query: rules[a.Rule].Text, Generation: c.generation, Row: []model.Subject{a.Row}}}
		why, err := ch.rule(ctx, rules[a.Rule], a)
		var is *model.Model
		if why == "" && err == nil {
			is, err = ch.grow(ctx, nil)
		}
		ended(len(ch.parts))
		switch {
		case err != nil && ctx.Err() == nil:
			return made{why: "no model could be made: " + err.Error()}, nil
		case err != nil:
			return made{}, err
		}
		return made{ch, is, why}, nil
	})
	if err != nil {
		return nil, nil, nil, err
	}
	out, without = &Made{chains: map[*model.Model]*chain{}}, map[int]string{}
	for i, m := range each {
		if m.model == nil {
			without[todo[i]] = m.why
			continue
		}
		out.Models, of, out.chains[m.model] = append(out.Models, m.model), append(of, todo[i]), m.chain
	}
	return out, of, without, nil
}

// Add puts the models behind those that are there, with what they may grow by.
func (m *Made) Add(more *Made) {
	m.Models = append(m.Models, more.Models...)
	maps.Copy(m.chains, more.chains)
}

// rule begins the chain with the function that the row is in, or is. It says why where there can be no model.
func (c *chain) rule(ctx context.Context, r Rule, a Asked) (without string, err error) {
	ctx = c.onlyHere.in(ctx)
	in := functionOf(a.In)
	if a.Row.Type == aFunction {
		in = functionOf(a.Row)
	}
	m := &mark{key: "Rule " + r.Name, name: r.Name, of: a.Row, in: in.key(), form: a.Says.form, methods: map[string][]named{}, own: map[string]bool{}, called: map[string]named{}, below: map[string]*reaching{}, unsure: map[string]bool{}, state: model.State{Of: model.Subject{Type: "Rule", Name: r.Name}, Is: model.Domain{Kind: model.Truth}, First: "false", Others: model.None, Mark: &model.Mark{}}}
	is, err := c.code.function(ctx, c.ask, in)
	if errors.Is(err, errNoFlow) {
		return notHeld.text, nil
	}
	if err != nil {
		return "", err
	}
	m.tested = is.row.TestOnly != nil && *is.row.TestOnly
	of, err := c.code.namedBy(ctx, c.ask, r.Arguments, m)
	if err != nil {
		return "", err
	}
	cut := map[string]*namedOp{}
	if before, is := r.Arguments[argBefore].(map[string]any); is {
		if cut, err = c.code.namedBy(ctx, c.ask, before, m); err != nil {
			return "", err
		}
		if same, _ := before[argSame].(string); same != "" {
			if its, _ := r.Arguments[argSame].(string); its != same {
				return "the rule and its before are not asked of the same object: that is not followed yet", nil
			}
		}
	}
	m.ends, m.refuse = of, cut
	if m.form == model.CheckApart {
		m.ends, m.refuse = cut, of
	}
	for id := range cut { // an operation that is both counts as the one that ends the way
		delete(of, id)
	}
	m.state.Mark.Ends, m.state.Mark.Refuses = len(m.ends) > 0, len(m.refuse) > 0
	same, _ := r.Arguments[argSame].(string)
	if before, is := r.Arguments[argBefore].(map[string]any); is && same != "" && before[argSame] == nil {
		return "the rule is asked of one object, and its before of any: that is not followed yet", nil
	}
	m.same, m.state.One = same != "", same == ""

	c.states[m.key] = m.state.Of
	w, leads := &touchers{whole: true, all: true}, map[string]bool{}
	for _, by := range []map[string]*namedOp{m.ends, m.refuse} {
		for _, id := range slices.Sorted(maps.Keys(by)) {
			w.writers = append(w.writers, touch{ID: id, Owner: by[id].owner})
		}
	}
	for _, t := range w.writers {
		if leads[t.Owner.key()] {
			continue // who leads to one that leads there leads there
		}
		to, err := c.code.leading(ctx, c.ask, t.Owner, m.tested)
		if err != nil {
			return "", err
		}
		for key := range to {
			if key != anyFunction { // of who calls it that is not known, the call says it (hidden)
				leads[key] = true
			}
		}
	}
	c.writers[m.key], c.leading[m.key] = w, leads

	p, err := c.add(ctx, in)
	switch {
	case errors.Is(err, errNoFlow):
		return notHeld.text, nil
	case err != nil:
		return "", err
	}
	if why, err := c.begun(ctx, p, m, a.Row, same); why != "" || err != nil {
		return why, err
	}
	c.mark = m
	from := []named{in}
	if m.begunBy != nil {
		from = slices.Concat(from, m.begunBy.callees, m.begunBy.of.hands)
	}
	if err := c.looksBelow(ctx, from...); err != nil {
		return "", err
	}
	if err := c.goesOn(ctx, m); err != nil {
		return "", err
	}
	c.marked(p)
	c.begins(p)
	return "", nil
}

// begun is the step by which the mark is begun: the first of all where the row is a function, else the one behind the row. A call that
// failed has begun nothing: where it says so by what it gives, the step has that value.
func (c *chain) begun(ctx context.Context, p *part, m *mark, row model.Subject, same string) (without string, err error) {
	m.begin = model.Step{Of: row, Does: model.Opens, Object: model.None, Value: model.None, Open: model.None}
	if row.Type == aFunction {
		m.begins = at{0, atEntry}
		return "", nil
	}
	runs := p.runsAt[row.ID]
	if len(runs) != 1 {
		return "its steps are not known here, or it runs at more than one place", nil
	}
	first := runs[0]
	last, steps := first.step, p.is.Blocks[first.block].Steps
	for last < len(steps) && steps[last].Of.ID == row.ID {
		last++
	}
	m.begins = at{first.block, last}
	call := p.calls[first]
	m.begunBy, m.within = call, p
	if same != "" {
		var taken bool
		if m.state.Mark.Stays, taken, err = c.code.stays(ctx, c.ask, row); err != nil {
			return "", err
		}
		m.state.Mark.Dropped = same == itsResult && !taken
	}
	switch {
	case same == itsResult:
		m.begin.Object = p.at(row.ID)
		if call != nil && len(call.gives) > 0 {
			m.begin.Object = call.gives[0]
		}
	case same != "":
		m.begin.Object = p.worksOn(row.ID)
	}
	if call == nil || !factsOf(c.code.facts, p.is.Language).all(FailuresTravel, FailureGiven) {
		return "", nil
	}
	failed, err := c.code.failures(ctx, c.ask, p.row.named)
	if err != nil {
		return "", err
	}
	for _, o := range p.operations() {
		if (o.ID == row.ID || o.Op == "Extract" && len(o.Operands) == 1 && o.Operands[0].Op.ID == row.ID) && failed[o.ValueIdentity] {
			m.begin.Value = p.at(o.ID)
		}
	}
	if m.begin.Value == model.None && slices.ContainsFunc(p.guards, func(g int) bool {
		on := map[string]bool{}
		p.rest(g, on, map[int]bool{})
		return on[fmt.Sprint("step ", first.block, " ", first.step)]
	}) {
		o := howItFails.open(model.ACall, row)
		m.fails = &o
	}
	return "", nil
}

// worksOn is the value of the object that the operation works on; None where it has none, or none is known. Of a variable it is what the
// graph says that it was given last, also of one that the model reads as a state because something refers to it.
func (f *function) worksOn(id string) int {
	if o := f.operations()[id]; o != nil {
		line, _ := Of(Operations, o.Op)
		if on := cmp.Or(o.operand(receiver, base), o.operand(line.On)); on != "" {
			for is := f.operations()[on]; is != nil && len(is.Definitions) == 1 && is.Definitions[0].Op != nil && !f.referredTo(is); is = f.operations()[on] {
				by := is.Definitions[0]
				if line, _ := Of(Definitions, by.Reason); !line.Keeps || f.at(by.Op.ID) == model.None {
					break
				}
				on = by.Op.ID
			}
			return f.at(on)
		}
	}
	return model.None
}

// referredTo says of the read of a variable whether something else may have written it by then: a function made here writes it, or a
// reference is taken of it from which control can come to the read. One that is taken later, such as for what is run when the function is
// left, has changed nothing.
func (f *function) referredTo(read *placed) bool {
	for _, o := range f.operations() {
		if slices.ContainsFunc(o.Captures, func(k capture) bool { return k.Local == read.Local && k.writes() }) ||
			o.Op == "AddrLocal" && o.Local == read.Local && f.mayFollow(o, read) {
			return true
		}
	}
	return len(f.lacking) > 0
}

// mayFollow says whether control can come from the one operation to the other.
func (f *function) mayFollow(from, to *placed) bool {
	if from.block == to.block && from.at < to.at {
		return true
	}
	seen := map[int]bool{}
	for next := []int{from.block}; len(next) > 0; next = next[1:] {
		for _, w := range f.is.Blocks[next[0]].Ways {
			if w.To == to.block {
				return true
			}
			if w.To != model.None && !seen[w.To] {
				seen[w.To] = true
				next = append(next, w.To)
			}
		}
	}
	return false
}

// marked puts into the set what decides the ways of a function of the chain, for each is one that the rule is asked of, and finds which
// of its calls lead to what is not known.
func (c *chain) marked(p *part) {
	for _, g := range p.guards {
		c.want(p, g)
	}
	leads := c.leading[c.mark.key]
	c.later(func(ctx context.Context) error {
		if err := c.looksBelow(ctx, p.row.named); err != nil {
			return err
		}
		var to []named
		for _, at := range slices.SortedFunc(maps.Keys(p.calls), compareSteps) {
			call := p.calls[at]
			for i, f := range call.callees {
				if call.inside[i] && !leads[f.key()] {
					to = append(to, f)
				}
			}
			for _, f := range call.of.hands {
				if !leads[f.key()] {
					to = append(to, f)
				}
			}
		}
		if err := c.looksBelow(ctx, to...); err != nil {
			return err
		}
		for _, call := range p.calls {
			if !call.whole || len(call.callees) > 1 {
				continue // one of several is not opened to find out (oneOf)
			}
			for i, f := range call.callees {
				if call.inside[i] && c.mark.unsure[f.key()] {
					leads[f.key()] = true
				}
			}
		}
		if err := c.calledOneOf(ctx, p); err != nil {
			return err
		}
		if err := c.comesBackAlways(ctx, p); err != nil {
			return err
		}
		return c.methodsOf(ctx, p)
	})
}

// mayDo says of a function that something runs whether it is one that the rule names, or may come to an operation that it names.
func (c *chain) mayDo(f named) bool {
	_, named := c.mark.called[f.key()]
	return named || c.leading[c.mark.key][f.key()] || c.mark.unsure[f.key()]
}

// comesBackAlways finds the calls of the function that the graph knows no way by which they are left but by coming back. Those that
// lead to what the rule names are followed, and their own ways say it.
func (c *chain) comesBackAlways(ctx context.Context, p *part) error {
	p.quiet = map[at]bool{}
	for _, at := range slices.SortedFunc(maps.Keys(p.calls), compareSteps) {
		call := p.calls[at]
		quiet := call.whole && call.of.NoReturn == "" && call.of.NoReturnOpen == ""
		for i, f := range call.callees {
			if !quiet || !call.inside[i] {
				continue
			}
			leaves, err := c.code.leavingOf(ctx, c.ask, f)
			if err != nil {
				return err
			}
			quiet = !leaves.may && !leaves.any && !c.mayDo(f)
		}
		p.quiet[at] = quiet
	}
	return nil
}

// failsStill takes back of a call that it always comes back where a function that is followed there has a way left by which it fails: what it
// runs when it is left may be what handles the failure too, and then that way counts (counted). Who called has to have one for it, and by
// that it may fail itself.
func (c *chain) failsStill() {
	for next := slices.Clone(c.parts); len(next) > 0; next = next[1:] {
		q := next[0]
		fails := false
		for b := range q.is.Blocks[:q.kept] {
			fails = fails || slices.ContainsFunc(q.counted(q.is.Blocks[b].Ways, b), func(w model.Way) bool { return w.To == model.None && w.Kind == model.Raise })
		}
		if !fails {
			continue
		}
		for _, by := range q.into {
			if by.from.quiet[by.at] {
				by.from.quiet[by.at] = false
				next = append(next, by.from)
			}
		}
	}
}

// counted are the ways that a rule counts. One by a failure that leaves the function counts where a call may be left by one that is
// raised: what fails by its values, a wrong index or nothing where something is needed, has a check of its own, and what the graph
// answers to a rule is without it too. One to code that handles the failure counts always, for that code may do what the rule names.
func (p *part) counted(ways []model.Way, block int) []model.Way {
	return slices.DeleteFunc(slices.Clone(ways), func(w model.Way) bool {
		if w.Kind != model.Raise || w.At == model.None {
			return false
		}
		quiet, call := p.quiet[at{block, w.At}]
		return (!call || quiet) && p.onlyLeaves(w.To, map[int]bool{})
	})
}

// onlyLeaves says that from the block on control does no more than run what is run when the function is left, and leaves it.
func (p *part) onlyLeaves(block int, seen map[int]bool) bool {
	if block == model.None || seen[block] {
		return true
	}
	seen[block] = true
	return !slices.ContainsFunc(p.is.Blocks[block].Ways, func(w model.Way) bool {
		return w.Kind != model.Raise && w.Kind != model.Quit || !p.onlyLeaves(w.To, seen)
	})
}

// runBy says of one of these whether who has an object may run it.
func (c *Code) runBy(key string) bool {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.ofObject[key]
}

// named is the function of the key, of those that leading has found.
func (c *Code) named(key string) named {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.names[key]
}

// methodsOf finds, of the types of the objects that the function hands to a library, the methods that the rule must know of.
func (c *chain) methodsOf(ctx context.Context, p *part) error {
	for _, at := range slices.SortedFunc(maps.Keys(p.calls), compareSteps) {
		for _, o := range p.toLibrary(p.calls[at]) {
			name := declared(o)
			if _, known := c.mark.methods[name]; known || name == "" {
				continue
			}
			of, err := c.code.methodsOf(ctx, c.ask, name)
			if err != nil {
				return err
			}
			c.mark.own[name] = of.own
			if c.mark.methods[name], err = c.mayCome(ctx, of.methods); err != nil {
				return err
			}
		}
	}
	return nil
}

// toLibrary are the values that the call hands to a library of which the graph does not say what the library runs of them: what a
// conversion is made of and the elements of a collection that is made for the call, for these have the type that the value was made with.
func (f *function) toLibrary(call *call) (out []*placed) {
	if !slices.Contains(call.inside, false) || len(call.of.Callbacks) > 0 {
		return nil
	}
	seen := map[string]bool{}
	var add func(id string)
	add = func(id string) {
		o := f.operations()[id]
		if o == nil || seen[id] {
			return
		}
		seen[id] = true
		var of []string
		for _, by := range o.Operands {
			if by.Role == flows || by.Role == stored {
				of = append(of, by.Op.ID)
			}
		}
		if o.Type != "" || len(of) == 0 {
			out = append(out, o)
			return
		}
		for _, id := range of {
			add(id)
		}
	}
	for _, a := range call.of.Arguments {
		if a.Op != nil {
			add(a.Op.ID)
		}
	}
	return out
}

// declared is the name of the type of the value, "" where it has none of its own.
func declared(o *placed) string { return strings.TrimLeft(o.Type, "*") }

// hidden is why the call may run functions of the application, or run them later, that are not among those it is known to run; read is
// what the graph stopped at. It is asked of a rule alone: what such a function does counts there wherever it runs.
func (c *chain) hidden(p *part, call *call) (why because, read string) {
	if c.mark == nil {
		return because{}, ""
	}
	if !call.begun {
		if slices.ContainsFunc(call.of.hands, c.mayDo) {
			return runsLate, ""
		}
		for _, by := range call.of.Callbacks {
			if c.mayDo(by.Function) {
				return handedOver, by.Function.Name
			}
		}
	}
	handed := false // whether what is not known of the callbacks is told by what is handed over
	for _, o := range p.toLibrary(call) {
		functions, all := c.handed(p, p.at(o.ID), map[string]bool{})
		handed = handed || len(functions) > 0
		for _, key := range slices.Sorted(maps.Keys(functions)) {
			if c.mayDo(functions[key]) {
				return handedOver, functions[key].Name
			}
		}
		if form, _ := Of(TypeForms, o.TypeForm); !all && form.IsFunction {
			return handedOver, o.Place
		}
		if methods := c.mark.methods[declared(o)]; len(methods) > 0 {
			return handedObject, methods[0].Name
		}
	}
	if call.of.CallbacksOpen != "" && !handed {
		return heldThere, call.of.CallbacksOpen
	}
	return because{}, ""
}

// marks are the steps of the rule in the function: before each step, those that stand there.
func (j *joiner) marks(p *part) map[at][]model.Step {
	out := map[at][]model.Step{}
	m := j.mark
	if m == nil {
		return out
	}
	if p.row.key() == m.in {
		st := m.begin
		if m.fails != nil {
			st.Open = j.open(*m.fails)
		}
		out[m.begins] = append(out[m.begins], st)
	}
	for _, by := range []struct {
		does model.Action
		of   map[string]*namedOp
	}{{model.End, m.ends}, {model.Refuse, m.refuse}} {
		for _, id := range slices.Sorted(maps.Keys(by.of)) {
			for _, at := range p.runsAt[id] {
				st := model.Step{Of: p.is.Blocks[at.block].Steps[at.step].Of, Does: by.does, Object: model.None, Value: model.None, Open: model.None}
				if m.same {
					st.Object = p.worksOn(id)
				}
				if !by.of[id].sure {
					st.Open = j.open(perhapsNamed.open(model.Callees, st.Of))
				}
				out[at] = append(out[at], st)
			}
		}
	}
	return out
}

// marks puts these steps into the block of the model.
func (m *moved) marks(out *model.Block, block int, steps []model.Step) {
	for _, st := range steps {
		st.On, st.Object, st.Value = m.ruleState(), m.value(st.Object), m.value(st.Value)
		if st.Does == model.Opens {
			m.mark.at = &model.Position{Procedure: m.number, Block: block, Step: len(out.Steps)}
		}
		out.Steps = append(out.Steps, st)
	}
}

func (j *joiner) ruleState() int {
	at, there := j.states[j.mark.key]
	if !there {
		at = len(j.out.State)
		j.out.State, j.states[j.mark.key] = append(j.out.State, j.mark.state), at
	}
	return at
}

// rule puts down the check of the rule, where the chain is of one.
func (j *joiner) rule(lacking []int) error {
	if j.mark == nil {
		return nil
	}
	if j.mark.at == nil {
		return fmt.Errorf("%s: no step of the model is that of the row", j.mark.of.Place)
	}
	k := model.Check{Form: j.mark.form, At: []model.Position{*j.mark.at}, If: model.None, On: j.ruleState(), Source: model.OfQuery, By: j.mark.name, Open: slices.Clone(lacking)}
	for _, o := range j.mark.open {
		k.Open = append(k.Open, j.open(o))
	}
	if j.mark.begunBy != nil { // what it does itself is over when the way begins, but not what it hands on to run later
		if why, read := j.hidden(j.mark.within, j.mark.begunBy); why != (because{}) {
			o := why.open(model.Callees, j.mark.of)
			o.Read = read
			k.Open = append(k.Open, j.open(o))
		}
	}
	k.RestsOn = append(append(slices.Clone(j.mark.rests), OnlyRaised), j.libraries()...)
	if of := j.onlyHere.all(); len(of) > 0 {
		k.RestsOn = append(k.RestsOn, noOther(of)...)
	}
	j.out.Checks = append(j.out.Checks, k)
	return nil
}

// libraries says of the calls in the functions of the chain that run code of libraries alone what is taken for true of them.
func (j *joiner) libraries() (rests []string) {
	calls, unseen, none := map[string]int{}, map[string]int{}, map[string]int{}
	for _, p := range j.parts {
		for at, call := range p.calls {
			is, name := p.oneOf[at], ""
			if is != nil && is.none != "" {
				none[is.none]++
				continue
			}
			switch why, _ := j.hidden(p, call); {
			case slices.Contains(call.inside, true) || why != (because{}) || !call.whole && (is == nil || is.any || len(is.may) > 0 || is.name == ""):
				continue
			case call.whole:
				name = call.callees[0].Name
			default:
				name = is.name
			}
			calls[name]++
			if slices.ContainsFunc(p.toLibrary(call), j.unseen) {
				unseen[name]++
			}
		}
	}
	for _, why := range slices.Sorted(maps.Keys(none)) {
		rests = append(rests, timesEach(map[string]int{why: none[why]}))
	}
	if len(calls) > 0 {
		rests = append(rests, "a library runs no function of the application but those that it is handed: "+timesEach(calls))
	}
	var methods []string
	for key := range j.leading[j.mark.key] {
		if j.code.runBy(key) {
			methods = append(methods, j.code.named(key).Name)
		}
	}
	if len(unseen) > 0 && len(methods) > 0 {
		rests = append(rests, fmt.Sprintf("no object whose type does not stand where it is handed over has a method that comes to what the rule names (%d methods come there, %s first by name): %s",
			len(methods), slices.Min(methods), timesEach(unseen)))
	}
	return rests
}

// unseen says whether the value may be an object of a type of the application that does not stand here.
func (c *chain) unseen(o *placed) bool {
	if form, _ := Of(TypeForms, o.TypeForm); form.IsFunction {
		return false
	}
	basic, _ := Of(BasicTypes, o.Type)
	return basic.Is == "" && !c.mark.own[declared(o)]
}

// timesEach are the names in their order, each with how often it is there.
func timesEach(calls map[string]int) string {
	var names []string
	for _, name := range slices.Sorted(maps.Keys(calls)) {
		if n := calls[name]; n > 1 {
			name = fmt.Sprintf("%s (%d times)", name, n)
		}
		names = append(names, name)
	}
	return strings.Join(names, ", ")
}

// ofType are the methods of the types of a name, and whether the application declares one.
type ofType struct {
	methods []named
	own     bool
}

func (c *Code) methodsOf(ctx context.Context, ask Ask, name string) (ofType, error) {
	return made(ctx, c, c.methods, name, func(ctx context.Context) (ofType, error) {
		var data struct {
			Types list[struct {
				Place     string `json:"place"`
				Functions list[struct {
					named
					Kind string `json:"kind"`
				}] `json:"usedByFunctions"`
			}] `json:"types"`
		}
		if err := read(ctx, ask, "methods", map[string]string{"name": name}, &data); err != nil {
			return ofType{}, fmt.Errorf("the methods of %s: %w", name, err)
		}
		var out ofType
		for _, t := range data.Types.Rows {
			out.own = out.own || t.Place != ""
			for _, f := range t.Functions.Rows {
				if kind, _ := Of(FunctionKinds, f.Kind); kind.OfObject {
					out.methods = append(out.methods, f.named)
				}
			}
		}
		return out, nil
	})
}

func calleesOf(arguments map[string]any) []string {
	if one, is := arguments[argCallee].(string); is {
		return []string{one}
	}
	return texts(arguments[argCallee])
}

// naming is what an operation is asked by that calls one of these, or is of what the arguments of a rule say: the graph takes a name for
// the end of one, and for that of a call, where a rule says nothing else, and a variable that is null for nothing said.
func naming(arguments map[string]any, callees []string) map[string]any {
	in := map[string]any{argEffect: arguments[argEffect], argOp: arguments[argOp]}
	if len(callees) == 0 {
		return in
	}
	in[argCallee], in[argMatch] = callees, arguments[argMatch]
	if in[argMatch] == nil {
		in[argMatch] = endsWith
	}
	if in[argOp] == nil {
		in[argOp] = calls()
	}
	return in
}

// namedBy are the operations that the arguments name, by their ids, as the graph finds them. What it does not know of them is an open
// part of the rule, and so is a name that nothing has.
func (c *Code) namedBy(ctx context.Context, ask Ask, arguments map[string]any, m *mark) (map[string]*namedOp, error) {
	type rows struct {
		Ops list[struct {
			touch
			CalleeComplete bool    `json:"calleeComplete"`
			Callee         []named `json:"callee"`
		}] `json:"ops"`
	}
	names := calleesOf(arguments)
	each := [][]string{names}
	if len(names) > 1 {
		each = nil
		for _, n := range names { // each by itself, to know of one that nothing has
			each = append(each, []string{n})
		}
	}
	out := map[string]*namedOp{}
	is := map[string]named{} // the functions that have one of the names
	var nobodys []string
	for _, some := range each {
		in, there := naming(arguments, some), false
		if len(some) > 0 {
			functions, err := c.matching(ctx, ask, some[0], in[argMatch])
			if err != nil {
				return nil, err
			}
			for _, f := range functions {
				is[f.key()], there = f, true
			}
		}
		var data rows
		if err := read(ctx, ask, "marked", in, &data); err != nil {
			return nil, fmt.Errorf("the operations of the rule %s: %w", m.name, err)
		}
		for _, why := range data.Ops.LeftOut {
			if !slices.Contains(m.rests, why) {
				m.rests = append(m.rests, why)
			}
		}
		more := slices.DeleteFunc(slices.Clone(data.Ops.Gaps), func(g gap) bool { line, _ := Of(Gaps, g.Kind); return line.Itself })
		if !data.Ops.Complete && (len(more) > 0 || len(data.Ops.Gaps) == 0) {
			// A call on the way of the row says of itself where it is not known what it runs, and a function on it where it is not whole.
			if !slices.Contains(m.rests, partsUnread) {
				m.rests = append(m.rests, partsUnread)
			}
		}
		if len(data.Ops.Rows) == 0 && len(some) > 0 && !there {
			nobodys = append(nobodys, some[0])
		}
		for _, o := range data.Ops.Rows {
			sure := len(some) == 0 || o.CalleeComplete && len(o.Callee) == 1
			if !sure && len(o.Callee) > 0 && !slices.ContainsFunc(o.Callee, func(f named) bool { _, has := is[f.key()]; return !has }) {
				if sure = true; !o.CalleeComplete && !slices.Contains(m.rests, oneGiven) {
					m.rests = append(m.rests, oneGiven)
				}
			}
			if had := out[o.ID]; had != nil {
				sure = sure || had.sure
			}
			out[o.ID] = &namedOp{owner: o.Owner, sure: sure}
		}
	}
	switch {
	case len(nobodys) > 0 && len(nobodys) == len(names):
		m.open = append(m.open, nobodysName.open(model.Places, model.Subject{Type: "Name", Name: strings.Join(nobodys, ", ")}))
	case len(nobodys) > 0: // it ends no way and is reached by none, but it may be a slip of the pen
		m.rests = append(m.rests, "nothing in the application is called "+strings.Join(nobodys, ", ")+", which the rule names too")
	}
	if op := texts(arguments["op"]); arguments["effect"] == nil && (len(op) == 0 || slices.Contains(op, calls()[0])) {
		maps.Copy(m.called, is)
	}
	return out, nil
}

// callsAt are the variables that ask for the calls at a place.
type callsAt struct {
	Place string   `json:"place"`
	Op    []string `json:"op"`
}

// stays says whether the graph knows all places that the value of the operation goes to.
func (c *Code) stays(ctx context.Context, ask Ask, of model.Subject) (stays, taken bool, err error) {
	type row struct {
		ID         string `json:"id"`
		ResultUsed *bool  `json:"resultUsed"`
		Reach      struct {
			Complete bool `json:"complete"`
		} `json:"reach"`
	}
	var data struct {
		At list[row] `json:"at"`
	}
	if err := read(ctx, ask, "goes", callsAt{of.Place, calls()}, &data); err != nil {
		return false, true, fmt.Errorf("where %s goes: %w", of.Name, err)
	}
	i := slices.IndexFunc(data.At.Rows, func(r row) bool { return r.ID == of.ID })
	if i < 0 {
		return false, true, nil
	}
	is := data.At.Rows[i]
	return is.Reach.Complete, is.ResultUsed == nil || *is.ResultUsed, nil
}

// calls are the kinds of operations that run a function.
func calls() []string { return []string{"Call", "OpaqueCall"} }

// matching are the functions that have the name.
func (c *Code) matching(ctx context.Context, ask Ask, name string, match any) ([]named, error) {
	var data struct {
		Functions list[named] `json:"functions"`
	}
	if err := read(ctx, ask, "matching", map[string]any{"name": name, argMatch: match}, &data); err != nil {
		return nil, fmt.Errorf("the functions called %s: %w", name, err)
	}
	return data.Functions.Rows, nil
}
