package bindings

import (
	"context"
	"errors"
	"fmt"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// chain follows what the checks of a model depend on: a set of values and states, and whether control comes back. It starts
// where the checks stand. It goes down into a function that is called where a value of the set is one that it gives, where it
// or what it calls writes a state of the set, or where the set asks whether control comes back from it; and up to the callers
// where the set holds a parameter of a function that the chain did not come down into, or a state as at its start. Every
// other call stands in the model by its name and why it was not followed.
type chain struct {
	code    *Code
	many    *many
	ask     Ask
	parts   []*part
	by      map[string]*part
	todo    []next
	gets    []getting
	states  map[string]model.Subject   // the shared states of the set, by key
	writers map[string]*touchers       // of them; nil where the graph does not say who
	leading map[string]map[string]bool // of them the functions that write it or whose calls lead to one that does
	sources []source                   // what comes from outside in the functions that have a check of where a value comes from
	held    map[string]bool            // of the states those that are asked for on every way out of a function too
	// grows says that the chain comes to another function, and asks who changes a state, only where it is asked for that: it has
	// the functions that the checks stand in, and its model names in model.Open.More and model.Procedure.Before what it may be
	// asked for. offers is what is then done, by these names.
	grows  bool
	apart  bool // it asks with an Ask of its own, and no longer with that of its start
	offers map[string]func()
	all    map[string]bool // where it grows, the states of which all that leads to who writes them is followed, by key
	rows   []model.From
	lacks  []model.Open
	// waits says that the checks are of waits: then what is done while something is had is followed, and not who changes it before.
	waits     bool
	ways      map[string]map[string]bool // of a function, the calls on a way by which an entry comes to it
	unreached []named                    // the functions of which it is still to be asked
	around    int                        // how many callers beside these ways may still be brought in: as many as there were functions where the first way was asked for; before that it is below 0
	// everywhere are, of the states, those of which all that act on them are asked for, wherever they stand, and waitedUnder those that
	// an actor may wait for while it has one of these.
	everywhere  map[string]bool
	waitedUnder map[string]map[string]bool
	mark        *mark  // of a rule at one of its rows, which has a chain of its own; nil of any other
	onlyHere    others // the interfaces of which it takes the implementations in the application for all
}

// next is something to follow: the function it leads into, where that is known before, and what is then done.
type next struct {
	into *named
	do   func(ctx context.Context) error
	// ahead asks what do will ask, so that it is there by then: what is wrong with an answer is said where it is needed.
	ahead func(ctx context.Context, ask Ask)
	about string // the function that it asks about, for an error
	// back is asked of the functions to before that (Code.comesBack): whether they may lead to a wait for the object back.
	back string
	to   []named
}

// getting is a call that gets a value of the set, and one of its callees: whether it leaves for what it gets, or whether its
// result, where a test rests on that, depends on it.
type getting struct {
	in     *part
	at     at
	i      int
	result int // None: whether it leaves
}

type source struct {
	in *part
	at at
}

// part is a function of the chain.
type part struct {
	*function
	number  int
	starts  bool                   // a check stands in it, or the chain came up to it: its callers are what comes before
	need    map[int]bool           // the values of the set
	tests   map[int]bool           // those that a test rests on which decides whether control comes there, or with what
	params  map[int]bool           // the positions of the set
	asked   map[at]bool            // steps that a check or a source names
	runs    map[at]map[int]bool    // of each call the callees that are followed
	refused map[at]map[int]because // why a callee of one is not
	into    []into                 // the calls of the chain that run it
	handed  []handover             // those that give it to others to run
	above   bool                   // all its callers are in the chain, or it is said which are not
	only    map[string]bool        // where not all its callers are brought in, the calls of those that are
	apart   *touch                 // a call of it that cannot be followed
	besides *touch                 // a call of it that is not followed, for the function it is in writes no state that is asked for
	open    []model.Open           // what the chain adds
	others  int                    // of open, that others call it; None
	checks  []check
	done    map[string]bool
	waits   []*wait
	oneOf   map[at]*oneOf
	quiet   map[at]bool // of a rule: the calls that always come back, but for an operation in what they run that fails by its values
}

// wait is what follows a call of a function that is a value, once a call of the chain gives it that function.
type wait struct {
	at   at
	to   int // of the callees
	then func(ctx context.Context) error
	done bool
}

// atStep is at, for where a step is called that.
type atStep = at

type into struct {
	from *part
	at   at
}

func newChain(code *Code, many *many, ask Ask) *chain {
	return &chain{code: code, many: many, ask: ask, by: map[string]*part{}, states: map[string]model.Subject{}, writers: map[string]*touchers{}, leading: map[string]map[string]bool{}, held: map[string]bool{}, all: map[string]bool{},
		around: -1, ways: map[string]map[string]bool{}, everywhere: map[string]bool{}, waitedUnder: map[string]map[string]bool{}}
}

// add is the function in the chain.
func (c *chain) add(ctx context.Context, of named) (*part, error) {
	if p := c.by[of.key()]; p != nil {
		return p, nil
	}
	f, err := c.code.function(ctx, c.ask, of)
	if err != nil {
		return nil, err
	}
	p := &part{function: f, number: len(c.parts), need: map[int]bool{}, tests: map[int]bool{}, params: map[int]bool{}, asked: map[at]bool{}, runs: map[at]map[int]bool{}, refused: map[at]map[int]because{}, others: model.None, done: map[string]bool{}}
	c.parts = append(c.parts, p)
	c.by[of.key()] = p
	for _, key := range slices.Sorted(maps.Keys(c.states)) {
		c.inPart(p, key)
	}
	if c.mark != nil {
		c.marked(p)
	}
	return p, nil
}

// stands puts a check into the chain, and what it depends on into the set.
func (c *chain) stands(p *part, k check) {
	p.checks = append(p.checks, k)
	p.asked[k.at] = true
	if k.form == model.CheckNotFrom { // the graph follows the value itself, so nothing beyond the function is needed for it
		c.from(p, k.values)
		return
	}
	c.begins(p)
	for _, v := range k.values {
		c.want(p, v)
	}
	switch {
	case k.form == model.CheckEnded:
		key := ""
		if k.state != model.None {
			c.wantState(p, k.state)
			key = p.states[k.state].key
		}
		c.held[key] = key != ""
		c.comesBack(p, &k.at, k.state, key)
		c.leaves(p, p.steps[k.of.ID])
	case k.form == model.CheckWaits && k.state != model.None:
		c.everyone(p, k.state)
	}
}

// from notes what comes from outside in the function itself, of the values and of all that they are made of there.
func (c *chain) from(p *part, values []int) {
	seen := map[int]bool{model.None: true}
	source := func(at at) {
		c.sources = append(c.sources, source{p, at})
		p.asked[at] = true
	}
	for next := slices.Clone(values); len(next) > 0; next = next[1:] {
		if seen[next[0]] {
			continue
		}
		seen[next[0]] = true
		is := p.is.Values[next[0]]
		next = append(next, is.Args...)
		switch is.Does {
		case model.Parameter:
			if len(p.row.Entries.Rows) > 0 {
				source(p.steps[is.Of.ID])
			}
		case model.OfStep:
			at := at{is.By.Block, is.By.Step}
			if st := p.is.Blocks[at.block].Steps[at.step]; st.Does == model.Read {
				next = append(next, st.Object)
			}
			if call := p.calls[at]; call != nil {
				if call.outside() {
					source(at)
				}
				next = append(next, p.given(call)...)
			}
		}
	}
}

// begins says that the chain does not come down into the function: what comes before it is with its callers.
func (c *chain) begins(p *part) {
	if p.starts {
		return
	}
	p.starts = true
	if len(p.params) > 0 && !c.grows {
		c.asking(p, c.callersOf(p), func(ctx context.Context) error { return c.up(ctx, p, "") })
	}
	for _, key := range slices.Sorted(maps.Keys(c.states)) {
		if !c.follows(key) {
			continue
		}
		c.later(func(ctx context.Context) error { return c.up(ctx, p, key) })
	}
}

// run follows until nothing is left to follow. What is asked for one round is asked side by side; the chain is made of it one
// after another, so that it is the same however long each answer takes.
func (c *chain) run(ctx context.Context) error {
	for {
		for len(c.todo) > 0 {
			round := c.todo
			c.todo = nil
			var asks []func(ctx context.Context, ask Ask)
			var about []string
			into := map[string]bool{}
			for _, n := range round {
				if n.ahead != nil {
					asks, about = append(asks, n.ahead), append(about, n.about)
				}
				if n.into != nil && c.by[n.into.key()] == nil && !into[n.into.key()] {
					into[n.into.key()] = true
					asks, about = append(asks, func(ctx context.Context, ask Ask) { _, _ = c.code.function(ctx, ask, *n.into) }), append(about, n.into.Name)
				}
			}
			if len(asks) > 1 { // all at once, for the round waits for the longest of them
				if _, err := together(aheadOfNeed(ctx), c.many, "what a chain asks next", unitsOf(about), func(ctx context.Context, ask Ask, i int) (bool, error) {
					asks[i](ctx, ask)
					return true, ctx.Err()
				}); err != nil {
					return err
				}
			}
			if err := c.comingBack(ctx, round); err != nil {
				return err
			}
			for _, n := range round {
				if err := ctx.Err(); err != nil {
					return fmt.Errorf("following what the checks depend on: %w", err)
				}
				if err := n.do(ctx); err != nil {
					return err
				}
			}
		}
		for _, p := range c.parts {
			c.guarded(p)
			if c.grows {
				c.given(p)
			} else {
				for _, at := range slices.SortedFunc(maps.Keys(p.calls), compareSteps) {
					c.getting(p, at)
				}
				c.answered(p)
			}
			c.changed(p)
			c.waited(p)
			c.holding(p)
		}
		c.inCircles()
		if err := c.tested(ctx); err != nil {
			return err
		}
		if len(c.todo) == 0 {
			return nil
		}
	}
}

func (c *chain) later(do func(ctx context.Context) error) { c.todo = append(c.todo, next{do: do}) }

// asking is later for what begins with a question.
func (c *chain) asking(p *part, ahead func(ctx context.Context, ask Ask), do func(ctx context.Context) error) {
	c.todo = append(c.todo, next{do: do, ahead: ahead, about: p.row.Name})
}

// callersOf asks for the callers of the function ahead, and where all of them are brought in for the steps of each.
func (c *chain) callersOf(p *part) func(ctx context.Context, ask Ask) {
	return func(ctx context.Context, ask Ask) {
		callers, err := c.code.callersOf(ctx, ask, p.row.named)
		if err != nil || p.above { // made keeps the error for who needs it
			return
		}
		var into []named
		for _, by := range callers.Callers.Rows {
			if p.only == nil || p.only[by.ID] {
				into = append(into, by.Owner)
			}
		}
		if len(into) == 1 {
			_, _ = c.code.function(ctx, ask, into[0])
			return
		}
		_ = c.ahead(ctx, into)
	}
}

// ahead asks for the functions that are not in the chain yet, side by side.
func (c *chain) ahead(ctx context.Context, functions []named) error {
	return c.many.each(ctx, "functions of a chain", slices.DeleteFunc(functions, func(f named) bool { return c.by[f.key()] != nil }), func(ctx context.Context, ask Ask, f named) error {
		_, err := c.code.function(ctx, ask, f)
		return err
	})
}

// follows says whether all that leads to who writes the state is followed.
func (c *chain) follows(key string) bool { return !c.grows || c.all[key] }

// more offers what may be asked of the chain under the name.
func (c *chain) more(name string, do func()) string {
	c.offers[name] = do
	return name
}

// grow follows what is asked for, by the names that its last model has.
func (c *chain) grow(ctx context.Context, what []string) (*model.Model, error) {
	ctx = c.onlyHere.in(ctx)
	for _, name := range what {
		do := c.offers[name]
		if do == nil {
			return nil, fmt.Errorf("%q was asked for, and the model does not name it", name)
		}
		do()
	}
	if err := c.run(ctx); err != nil {
		return nil, err
	}
	return c.model(c.rows, c.lacks)
}

// wanted is, where the chain grows, what a call was not followed for yet: for what it gives, for what it changes, and for
// what it refuses or answers of the values of the set. why has a name for each of do.
func (c *chain) wanted(p *part, at at) (why []string, do []func()) {
	call := p.calls[at]
	if !slices.Contains(call.inside, true) {
		return nil, nil
	}
	add := func(name string, then func()) { why, do = append(why, name), append(do, then) }
	for n, v := range call.gives {
		name := fmt.Sprint("gives ", at, " ", n)
		if v != model.None && p.need[v] && !p.done[name] {
			add(name, func() {
				p.done[name] = true
				for i := range call.callees {
					if call.inside[i] {
						c.follow(p, at, i, func(ctx context.Context) error { return c.result(ctx, p, at, i, n, true) })
					}
				}
			})
		}
		if name := fmt.Sprint("answered ", v); v != model.None && p.tests[v] && c.answers(p, v) {
			add(name, func() { c.answering(p, v) })
		}
	}
	for _, key := range slices.Sorted(maps.Keys(c.leading)) {
		if name := fmt.Sprint("changed ", at, " ", key); !p.done[name] && c.mayWrite(p, at, key) {
			add(name, func() { c.changing(p, at, key) })
		}
	}
	if c.asks(p, at) {
		add(fmt.Sprint("tested ", at), func() { c.getting(p, at) })
	}
	return why, do
}

// given puts what the followed calls of the function give into the set, where the chain grows and that is of it.
func (c *chain) given(p *part) {
	for _, at := range slices.SortedFunc(maps.Keys(p.runs), compareSteps) {
		for n, v := range p.calls[at].gives {
			for _, i := range slices.Sorted(maps.Keys(p.runs[at])) {
				if name := fmt.Sprint("given ", at, " ", n, " ", i); v != model.None && p.need[v] && !p.done[name] {
					p.done[name] = true
					c.later(func(ctx context.Context) error { return c.result(ctx, p, at, i, n, true) })
				}
			}
		}
	}
}

// known asks who writes the state, and what leads to them.
func (c *chain) known(p *part, s int) {
	is := p.states[s]
	c.states[is.key] = is.Of
	c.asking(p, func(ctx context.Context, ask Ask) { _, _ = c.code.writes(ctx, ask, p, is) }, func(ctx context.Context) error {
		if err := c.askWriters(ctx, p, is); err != nil {
			return err
		}
		for _, q := range slices.Clone(c.parts) {
			c.inPart(q, is.key)
		}
		return c.askLeading(ctx, is.key)
	})
}

// whole has all followed that leads to who writes the state.
func (c *chain) whole(key string) {
	c.all[key] = true
	for _, p := range slices.Clone(c.parts) {
		c.inPart(p, key)
	}
}

// want puts a value into the set, with those it is computed from.
func (c *chain) want(p *part, v int) {
	if v == model.None || p.need[v] {
		return
	}
	p.need[v] = true
	is := p.is.Values[v]
	for _, a := range is.Args {
		c.want(p, a)
	}
	switch is.Does {
	case model.Meet:
		for _, b := range p.is.Blocks {
			for _, w := range b.Ways {
				if w.To == is.Block {
					c.test(p, w.When)
				}
			}
		}
	case model.Parameter:
		n := slices.Index(p.is.Takes, v)
		if n < 0 || p.params[n] {
			return
		}
		p.params[n] = true
		for _, in := range p.into {
			c.want(in.from, p.passed(in.from.calls[in.at], n))
		}
		if !c.grows {
			c.asking(p, c.callersOf(p), func(ctx context.Context) error { return c.up(ctx, p, "") })
		}
	case model.OfStep:
		at := at{is.By.Block, is.By.Step}
		st := p.is.Blocks[at.block].Steps[at.step]
		if st.Does == model.Read {
			c.wantState(p, st.On)
			return
		}
		call := p.calls[at]
		if call == nil {
			return
		}
		n := slices.Index(call.gives, v)
		for i := range call.callees {
			if call.inside[i] {
				if !c.grows {
					c.follow(p, at, i, func(ctx context.Context) error { return c.result(ctx, p, at, i, n, true) })
				}
			}
		}
	}
}

// test puts a value that a test rests on into the set. What a step finds or a call gives stands there for itself: a test of it
// goes both ways, and the same value has gone the same way before. A call is followed for it only where it gets a value of the
// set, for its answer may then be about that one (tested).
func (c *chain) test(p *part, v int) {
	if v == model.None || p.tests[v] {
		return
	}
	p.tests[v] = true
	is := p.is.Values[v]
	for _, a := range is.Args {
		c.test(p, a)
	}
	if is.Does == model.Meet {
		for _, b := range p.is.Blocks {
			for _, w := range b.Ways {
				if w.To == is.Block {
					c.test(p, w.When)
				}
			}
		}
	}
}

// answered notes a call whose result a test rests on, where it gets a value of the set.
func (c *chain) answered(p *part) {
	for _, v := range slices.Sorted(maps.Keys(p.tests)) {
		if c.answers(p, v) {
			c.answering(p, v)
		}
	}
}

func (c *chain) answers(p *part, v int) bool {
	is := p.is.Values[v]
	if is.Does != model.OfStep || p.done[fmt.Sprint("answered ", v)] {
		return false
	}
	call := p.calls[at{is.By.Block, is.By.Step}]
	return call != nil && slices.ContainsFunc(p.given(call), p.about)
}

func (c *chain) answering(p *part, v int) {
	p.done[fmt.Sprint("answered ", v)] = true
	by := p.is.Values[v].By
	at := at{by.Block, by.Step}
	call := p.calls[at]
	for i := range call.callees {
		if call.inside[i] {
			c.gets = append(c.gets, getting{p, at, i, slices.Index(call.gives, v)})
		}
	}
}

// about says whether the value is one of the set that may be another in another run.
func (p *part) about(v int) bool {
	return v != model.None && p.need[v] && p.is.Values[v].Does != model.Constant
}

// follow does what follows the call to its callee i: at once, or where the function that is called is a value, once a call of
// the chain is known to give that function.
func (c *chain) follow(p *part, at at, i int, then func(ctx context.Context) error) {
	if p.calls[at].given == model.None {
		c.todo = append(c.todo, next{into: &p.calls[at].callees[i], do: then})
		return
	}
	p.waits = append(p.waits, &wait{at: at, to: i, then: then})
}

// waited goes on with the calls of functions that calls of the chain have given since.
func (c *chain) waited(p *part) {
	for _, w := range p.waits {
		if w.done {
			continue
		}
		call := p.calls[w.at]
		handed, _ := c.handed(p, call.given, map[string]bool{})
		if _, is := handed[call.callees[w.to].key()]; is {
			w.done = true
			c.later(w.then)
		}
	}
}

// handed are the functions that the value may be in the runs of the chain, by key; all says that it is no other.
func (c *chain) handed(p *part, v int, seen map[string]bool) (functions map[string]named, all bool) {
	functions, all = map[string]named{}, true
	key := fmt.Sprint(p.number, " ", v)
	if v == model.None || seen[key] {
		return functions, v != model.None
	}
	seen[key] = true
	add := func(q *part, v int) {
		more, whole := c.handed(q, v, seen)
		maps.Copy(functions, more)
		all = all && whole
	}
	is := p.is.Values[v]
	switch is.Does {
	case model.Parameter:
		n := slices.Index(p.is.Takes, v)
		all = !p.starts && n >= 0
		for _, in := range p.into {
			add(in.from, p.passed(in.from.calls[in.at], n))
		}
	case model.Meet, model.Choice:
		args := is.Args
		if is.Does == model.Choice {
			args = args[1:]
		}
		for _, a := range args {
			add(p, a)
		}
	default:
		is, known := p.functions[is.Of.ID]
		if !known {
			return functions, false
		}
		for _, f := range is.of {
			functions[f.key()] = f
		}
		all = is.all
	}
	return functions, all
}

// given are the values that the call has: the object that it works on, and its arguments.
func (f *function) given(call *call) []int {
	var out []int
	if call.on != model.None {
		out = append(out, call.on)
	}
	for _, a := range call.of.Arguments {
		if a.Op != nil {
			if v := f.at(a.Op.ID); v != model.None {
				out = append(out, v)
			}
		}
	}
	return out
}

// at is the value of the operation where the function has one; None else.
func (f *function) at(id string) int {
	if v, ok := f.valueAt[id]; ok {
		return v
	}
	return model.None
}

func (c *call) outside() bool { return c.of.outside() }

// outside says whether what the operation gives is chosen outside the program.
func (o *placed) outside() bool {
	for _, r := range o.CallRoles {
		if line, _ := Of(Roles, r.Kind); line.Outside {
			return true
		}
	}
	return slices.ContainsFunc(o.Effect, func(e string) bool { line, _ := Of(Effects, e); return line.Outside })
}

// down follows a call into its callee i; nil where that cannot be, which the callee then says where the call is made.
func (c *chain) down(ctx context.Context, p *part, at at, i int) (*part, error) {
	call := p.calls[at]
	if call.apart != "" {
		p.refuse(at, i, because{model.WhatRuns, call.apart})
		return nil, nil //nolint:nilnil // likewise
	}
	q, err := c.add(ctx, call.callees[i])
	if errors.Is(err, errNoFlow) {
		p.refuse(at, i, notHeld)
		return nil, nil //nolint:nilnil // the call stands in the model as one that is not followed, with the reason
	}
	if err != nil {
		return nil, err
	}
	if q.later && p.is.Blocks[at.block].Steps[at.step].Does != model.Start {
		p.refuse(at, i, runsLater)
		return nil, nil //nolint:nilnil // likewise
	}
	if p.runs[at] == nil {
		p.runs[at] = map[int]bool{}
	}
	if !p.runs[at][i] {
		p.runs[at][i] = true
		q.into = append(q.into, into{p, at})
		for _, n := range slices.Sorted(maps.Keys(q.params)) {
			c.want(p, q.passed(call, n))
		}
	}
	return q, nil
}

func (p *part) refuse(at at, i int, why because) {
	if p.refused[at] == nil {
		p.refused[at] = map[int]because{}
	}
	if p.refused[at][i] == (because{}) {
		p.refused[at][i] = why
	}
}

// result follows a call for its result n, with what decides which of its results it gives. inSet says that the result is of the
// set; else only a test rests on it.
func (c *chain) result(ctx context.Context, p *part, at at, i, n int, inSet bool) error {
	q, err := c.down(ctx, p, at, i)
	if err != nil || q == nil {
		return err
	}
	leaves := 0
	for _, b := range q.is.Blocks {
		for _, w := range b.Ways {
			if w.To == model.None && w.Kind == model.Leave {
				leaves++
				switch {
				case n < 0 || n >= len(w.Gives):
				case inSet:
					c.want(q, w.Gives[n])
				default:
					c.test(q, w.Gives[n])
				}
			}
		}
	}
	if leaves > 1 {
		for _, g := range q.guards {
			c.test(q, g)
		}
	}
	return nil
}

// changesBefore says whether the function that the call is in writes the state, itself or by another call, before that call.
func (c *chain) changesBefore(ctx context.Context, by touch, key string) (bool, error) {
	if !c.leading[key][by.Owner.key()] {
		return false, nil
	}
	f, err := c.code.function(ctx, c.ask, by.Owner)
	if errors.Is(err, errNoFlow) {
		return true, nil
	}
	if err != nil {
		return false, err
	}
	to, there := f.steps[by.ID]
	if !there {
		return true, nil
	}
	for b, is := range f.is.Blocks {
		for i, st := range is.Steps {
			at := at{b, i}
			changes := st.On != model.None && f.states[st.On].key == key && st.Does != model.Read
			if call := f.calls[at]; call != nil && at != to {
				changes = slices.ContainsFunc(call.callees, func(n named) bool { return c.leading[key][n.key()] })
			}
			if changes && f.reaches(at, func(next atStep) bool { return next == to }, false) {
				return true, nil
			}
		}
	}
	return false, nil
}

// up brings in those that call the function: all, for what they pass; or, where a state is given, those that change it before
// they call. Of the others the model says that the function begins there.
func (c *chain) up(ctx context.Context, p *part, key string) error {
	if !p.starts || p.above || key != "" && p.done[key] || slices.ContainsFunc(p.shared, func(v *variable) bool { return v.key == key && v.home.key() == p.row.key() }) {
		return nil // a variable that the function declares is new in each run of it
	}
	if c.waits && key != "" { // who has something while it calls the function is followed from where it was taken
		return nil
	}
	callers, err := c.code.callersOf(ctx, c.ask, p.row.named)
	if err != nil {
		return err
	}
	if p.others == model.None && (!callers.Callers.Complete || !p.row.entered()) {
		o := whoElse.open(model.Callees, p.is.Of)
		for _, g := range callers.Callers.Gaps {
			_, o.Read = whyOf(g)
		}
		p.others = p.say(o)
	}
	if key == "" {
		p.above = true
	} else {
		p.done[key] = true
	}
	var into []named
	before := map[string]bool{} // the calls before which the state may be changed
	for _, by := range callers.Callers.Rows {
		if key != "" {
			if before[by.ID], err = c.changesBefore(ctx, by, key); err != nil {
				return err
			}
		}
		if key == "" && (p.only == nil || p.only[by.ID]) || before[by.ID] {
			into = append(into, by.Owner)
		}
	}
	if err := c.ahead(ctx, into); err != nil {
		return err
	}
	for _, by := range callers.Callers.Rows {
		if key == "" && p.only != nil && !p.only[by.ID] {
			if p.others == model.None {
				p.others = p.say(othersToo.open(model.Callees, p.is.Of))
			}
			continue
		}
		if key != "" && !before[by.ID] {
			if p.besides == nil {
				p.besides = &by
			}
			continue
		}
		q, err := c.add(ctx, by.Owner)
		if errors.Is(err, errNoFlow) {
			p.others = p.say(because{model.NotAllSteps, "what it does before it calls the function: its steps are not known here"}.open(model.ACall, by.Owner.subject()))
			continue
		}
		if err != nil {
			return err
		}
		c.begins(q)
		at, ok := q.steps[by.ID]
		call := q.calls[at]
		i := -1
		if call != nil {
			i = slices.IndexFunc(call.callees, func(n named) bool { return n.key() == p.row.key() })
		}
		if ok && call != nil && i < 0 && slices.ContainsFunc(p.row.Entries.Rows, func(e entry) bool { return e.Place == by.Place }) {
			if of := q.handsOver(call, p); of != nil {
				p.handed = append(p.handed, handover{q, at, by.Place, of})
				continue
			}
		}
		if ok && i < 0 {
			if start, n, is := q.startOf(by.ID, p); is {
				at, i = start, n
			}
		}
		if !ok || i < 0 {
			o := because{model.WhatRuns, "whether this call runs the function " + p.is.Of.Name + ", or another one"}.open(model.Callees, model.Subject{Type: "Op", ID: by.ID, Place: by.Place})
			o.Said = "a call"
			if call != nil {
				o.About = []model.Subject{call.of.subject()}
			}
			p.others = p.say(o)
			continue
		}
		switch to, err := c.down(ctx, q, at, i); {
		case err != nil:
			return err
		case to == nil:
			p.apart = &by
		}
	}
	return nil
}

func (p *part) say(o model.Open) int {
	p.open = append(p.open, o)
	return len(p.open) - 1
}

// wantState puts a state of the function into the set.
func (c *chain) wantState(p *part, s int) {
	if s == model.None {
		return
	}
	is := p.states[s]
	if is.key == "" {
		if key := fmt.Sprintf("own %d", s); !p.done[key] {
			p.done[key] = true
			c.written(p, func(on int) bool { return on == s })
		}
		return
	}
	if _, there := c.states[is.key]; there || c.grows {
		return
	}
	c.states[is.key] = is.Of
	c.asking(p, func(ctx context.Context, ask Ask) { _, _ = c.code.writes(ctx, ask, p, is) }, func(ctx context.Context) error {
		if err := c.askWriters(ctx, p, is); err != nil {
			return err
		}
		for _, q := range slices.Clone(c.parts) {
			c.inPart(q, is.key)
		}
		return nil
	})
}

// askWriters asks who writes the state of the function; of one that the graph does not say it of nothing is noted.
func (c *chain) askWriters(ctx context.Context, p *part, is state) error {
	w, err := c.code.writes(ctx, c.ask, p, is)
	if err == nil && w != nil {
		c.writers[is.key] = w
	}
	return err
}

// writes are those who write the state of the function; nil where the graph does not say it.
func (c *Code) writes(ctx context.Context, ask Ask, p *part, is state) (*touchers, error) {
	if i := slices.IndexFunc(p.shared, func(v *variable) bool { return v.key == is.key }); i >= 0 {
		return c.writersOf(ctx, ask, p.shared[i])
	}
	if is.Of.Type == "Field" && is.key == "Field "+is.Of.Name+" "+is.Of.Place || is.Of.Type == syncObject {
		return c.touching(ctx, ask, is.Of)
	}
	return nil, nil
}

// askLeading asks what leads to those who write the state by its calls.
func (c *chain) askLeading(ctx context.Context, key string) error {
	w := c.writers[key]
	if w == nil || c.leading[key] != nil {
		return nil
	}
	var by []named
	seen := map[string]bool{}
	for _, t := range w.writers {
		if !seen[t.Owner.key()] {
			seen[t.Owner.key()] = true
			by = append(by, t.Owner)
		}
	}
	leads, err := c.code.leadingToAny(ctx, c.ask, by)
	if err != nil {
		return err
	}
	c.leading[key] = leads
	return nil
}

// written puts what the function writes to a state into the set.
func (c *chain) written(p *part, of func(on int) bool) {
	for _, b := range p.is.Blocks {
		for _, st := range b.Steps {
			if st.On != model.None && of(st.On) && st.Does != model.Read {
				c.want(p, st.Value)
			}
		}
	}
}

// inPart looks for a state of the set in a function of the chain: what it writes to it, and what those that call it have
// written before. What its calls write is followed with what comes after them (changed).
func (c *chain) inPart(p *part, key string) {
	if slices.ContainsFunc(p.states, func(s state) bool { return s.key == key }) { // most functions have few of the states, and many steps
		c.written(p, func(on int) bool { return p.states[on].key == key })
	}
	if !c.follows(key) {
		return
	}
	c.later(func(ctx context.Context) error {
		if c.writers[key] == nil {
			return nil
		}
		if c.waits {
			return nil
		}
		if err := c.askLeading(ctx, key); err != nil {
			return err
		}
		return c.up(ctx, p, key)
	})
}

// changed follows the calls of the function, and the actors that it starts, that may write a state of the set before the place
// where the set asks for it.
func (c *chain) changed(p *part) {
	for _, at := range slices.SortedFunc(maps.Keys(p.calls), compareSteps) {
		for _, key := range slices.Sorted(maps.Keys(c.leading)) {
			done := fmt.Sprint("changed ", at, " ", key)
			if p.done[done] || !c.follows(key) || !c.mayWrite(p, at, key) || !c.comesTo(p, at, key) {
				continue
			}
			c.changing(p, at, key)
		}
	}
}

func (c *chain) changing(p *part, at at, key string) {
	p.done[fmt.Sprint("changed ", at, " ", key)] = true
	c.later(func(context.Context) error {
		return c.into(p, at, func(_ int, to named) (bool, error) { return c.leading[key][to.key()], nil }, nil)
	})
}

func (c *chain) mayWrite(p *part, at at, key string) bool {
	call := p.calls[at]
	for i, to := range call.callees {
		if call.inside[i] && c.leading[key][to.key()] {
			return true
		}
	}
	return false
}

// comesTo says whether control can come from the step to where the set asks for the state: a step that a check names, a read
// of it, a call that is followed, or the way out to a function that follows this one.
func (c *chain) comesTo(p *part, from at, key string) bool {
	return p.reaches(from, func(at at) bool {
		st := p.is.Blocks[at.block].Steps[at.step]
		return p.asked[at] || p.runs[at] != nil || st.Does == model.Read && st.On != model.None && p.states[st.On].key == key && p.need[st.Value]
	}, len(p.into) > 0 || c.held[key])
}

// into follows the call to each callee of which that is so, and does then with it.
func (c *chain) into(p *part, at at, is func(i int, to named) (bool, error), then func(*part)) error {
	call := p.calls[at]
	for i, to := range call.callees {
		if !call.inside[i] {
			continue
		}
		if so, err := is(i, to); err != nil {
			return err
		} else if !so {
			continue
		}
		c.follow(p, at, i, func(ctx context.Context) error {
			q, err := c.down(ctx, p, at, i)
			if q != nil && then != nil {
				then(q)
			}
			return err
		})
	}
	return nil
}

// comesBack follows the calls that control comes to while what was begun at the step is not ended, where they may be left on
// purpose without coming back. Any other says why it was not followed. A nil step is the start of the function. Where the function
// can be left before, the same is asked of who called it, for a state that others have too.
func (c *chain) comesBack(p *part, from *at, on int, shared string) {
	key := fmt.Sprint("back ", from != nil)
	if from != nil {
		key = fmt.Sprint("back ", *from)
	}
	if p.done[key] {
		return
	}
	p.done[key] = true
	c.later(func(ctx context.Context) error {
		if err := c.askLeading(ctx, shared); err != nil {
			return err
		}
		calls, leaves := p.before(from, on, c.leading[shared])
		if from != nil && leaves && shared != "" { // whoever called the function may end it
			c.above(p, func(by into) {
				c.comesBack(by.from, &by.at, slices.IndexFunc(by.from.states, func(s state) bool { return s.key == shared }), shared)
			})
		}
		for _, at := range calls {
			if err := c.stops(ctx, p, at); err != nil {
				return err
			}
		}
		return nil
	})
}

// stops follows the call where it may not come back. One that starts another actor always does.
func (c *chain) stops(ctx context.Context, p *part, at at) error {
	if p.is.Blocks[at.block].Steps[at.step].Does == model.Start {
		return nil
	}
	return c.into(p, at, func(i int, to named) (bool, error) {
		if call := p.calls[at]; call.given == model.None && (len(call.callees) != 1 || !call.whole) {
			p.refuse(at, i, oneOfMany)
			return false, nil
		}
		leaves, err := c.code.leavingOf(ctx, c.ask, to)
		if err != nil || leaves.may {
			return leaves.may, err
		}
		if leaves.any {
			p.refuse(at, i, callsOne)
		} else {
			p.refuse(at, i, mayFail)
		}
		return false, nil
	}, func(q *part) { c.comesBack(q, nil, model.None, "") })
}

// above brings in who calls the function, and goes on with each call of it.
func (c *chain) above(p *part, then func(by into)) {
	c.asking(p, c.callersOf(p), func(ctx context.Context) error {
		if err := c.up(ctx, p, ""); err != nil {
			return err
		}
		c.later(func(context.Context) error {
			for _, by := range p.into {
				then(by)
			}
			return nil
		})
		return nil
	})
}

// before are the calls that control can come to from the step before it comes to one that ends the state, or that makes sure
// that a call which ends it runs when the function is left; leaves says that it can leave the function before that. A call of a
// function that leads to one that acts on the state is taken for one that may end it. A way on which the step has begun nothing is none.
func (f *function) before(from *at, state int, leading map[string]bool) (calls []at, leaves bool) {
	start := at{}
	if from != nil {
		start = at{from.block, from.step + 1}
	}
	ends := func(does model.Action, on int) bool {
		return state != model.None && on == state && slices.Contains([]model.Action{model.Give, model.End, model.Keep, model.Undo}, does)
	}
	seen := map[at]bool{}
	next := []at{start}
	for len(next) > 0 {
		at := next[len(next)-1]
		next = next[:len(next)-1]
		if seen[at] {
			continue
		}
		seen[at] = true
		steps := f.is.Blocks[at.block].Steps
		ended := false
		for i := at.step; i < len(steps) && !ended; i++ {
			here := atStep{at.block, i}
			ended = ends(steps[i].Does, steps[i].On)
			if steps[i].Does == model.Write && f.states[steps[i].On].key == "" { // a deferred call is registered
				for _, b := range f.is.Blocks {
					for _, later := range b.Steps {
						ended = ended || later.Of.ID == steps[i].Of.ID && ends(later.Does, later.On)
					}
				}
			}
			if call := f.calls[here]; call != nil {
				if !slices.Contains(calls, here) {
					calls = append(calls, here)
				}
				ended = ended || slices.ContainsFunc(call.callees, func(to named) bool { return leading[to.key()] })
			}
		}
		if ended {
			continue
		}
		for _, w := range f.is.Blocks[at.block].Ways {
			if from != nil && w.When != model.None && !w.Is {
				if st := f.is.Blocks[from.block].Steps[from.step]; st.Does == model.Try && st.Value == w.When {
					continue
				}
			}
			if w.To != model.None {
				next = append(next, atStep{w.To, 0})
			}
			leaves = leaves || w.To == model.None && w.Kind == model.Leave
		}
	}
	slices.SortFunc(calls, compareSteps)
	return calls, leaves
}

// leaves follows what was begun up to the callers where the function gives it to them: it is then for them to end it.
func (c *chain) leaves(p *part, at at) {
	call, key := p.calls[at], fmt.Sprint("leaves ", at)
	if call == nil || p.done[key] {
		return
	}
	p.done[key] = true
	for _, b := range p.is.Blocks {
		for _, w := range b.Ways {
			if w.To == model.None && w.Kind == model.Leave && slices.ContainsFunc(w.Gives, func(v int) bool { return v != model.None && slices.Contains(call.gives, v) }) {
				c.above(p, func(by into) { c.leaves(by.from, by.at) })
				return
			}
		}
	}
}

func (f *function) callOfStep(o *placed) *call { return f.calls[f.steps[o.ID]] }

// guarded puts into the set what decides a way of the function, where it rests on what a value of the set rests on too: a
// test of something else says nothing of it.
func (c *chain) guarded(p *part) {
	roots := map[string]bool{}
	seen := map[int]bool{}
	for v := range p.need {
		p.rest(v, roots, seen)
	}
	for _, g := range p.guards {
		if p.tests[g] {
			continue
		}
		on := map[string]bool{}
		p.rest(g, on, map[int]bool{})
		for r := range on {
			if roots[r] {
				c.test(p, g)
				break
			}
		}
	}
}

// asks says of a call that it was not noted yet, and gets a value of the set before control comes to where the set asks: it may
// leave for some of the values, and control then comes past it only with the others.
func (c *chain) asks(p *part, at at) bool {
	call := p.calls[at]
	if p.done[fmt.Sprint("tested ", at)] || !slices.Contains(call.inside, true) || p.is.Blocks[at.block].Steps[at.step].Does == model.Start || !p.leadsToAsked(at, c.grows) {
		return false
	}
	return p.about(call.on) || slices.ContainsFunc(slices.Collect(maps.Values(call.passes)), p.about)
}

// getting notes the call where that is so.
func (c *chain) getting(p *part, at at) {
	if !c.asks(p, at) {
		return
	}
	p.done[fmt.Sprint("tested ", at)] = true
	call := p.calls[at]
	for i := range call.callees {
		if call.inside[i] {
			c.gets = append(c.gets, getting{p, at, i, model.None})
		}
	}
}

// tested follows those of the calls that get a value of the set whose callee leaves on purpose for what it gets, or gives what
// depends on it. What it tests is of the set too.
func (c *chain) tested(ctx context.Context) error {
	gets := c.gets
	c.gets = nil
	units := make([]capacity.Unit, len(gets))
	for i, g := range gets {
		units[i].Name = g.in.calls[g.at].callees[g.i].Name
	}
	type found struct{ depends, any bool }
	of, err := together(ctx, c.many, "functions that get a value of a chain", units, func(ctx context.Context, ask Ask, i int) (found, error) {
		g := gets[i]
		call := g.in.calls[g.at]
		by := &asking{code: c.code, many: c.many, ask: ask, seen: map[string]bool{}, own: c.grows}
		gets := func(f *function, n int) bool { return g.in.about(f.passed(call, n)) }
		if g.result != model.None {
			is, err := by.answers(ctx, call.callees[g.i], g.result, gets)
			return found{depends: is}, err
		}
		is, err := by.leaves(ctx, call.callees[g.i], gets)
		return found{is, by.any}, err
	})
	if err != nil {
		return err
	}
	for i, g := range gets {
		if !of[i].depends {
			switch {
			case g.result != model.None:
			case of[i].any:
				g.in.refuse(g.at, g.i, callsOne)
			default:
				g.in.refuse(g.at, g.i, mayFailWith)
			}
			continue
		}
		c.follow(g.in, g.at, g.i, func(ctx context.Context) error {
			if g.result != model.None {
				return c.result(ctx, g.in, g.at, g.i, g.result, false)
			}
			q, err := c.down(ctx, g.in, g.at, g.i)
			if q == nil {
				return err
			}
			for n, v := range q.is.Takes {
				if g.in.about(q.passed(g.in.calls[g.at], n)) {
					c.want(q, v)
				}
			}
			return err
		})
	}
	return nil
}

// leadsToAsked says whether control can come from the step to one that a check names, or to a call that is followed: in the function, or
// where back holds in one that runs it, once it has come back.
func (p *part) leadsToAsked(from at, back bool) bool { return p.leads(from, back, map[into]bool{}) }

func (p *part) leads(from at, back bool, seen map[into]bool) bool {
	after := back && slices.ContainsFunc(p.into, func(by into) bool {
		if seen[by] {
			return false
		}
		seen[by] = true
		return by.from.leads(by.at, back, seen)
	})
	return p.reaches(from, func(at at) bool { return p.asked[at] || p.runs[at] != nil }, after)
}

// reaches says whether control can come from the step to a later one of which that is so, or, where that counts, out of the
// function.
func (f *function) reaches(from at, is func(at) bool, out bool) bool {
	seen := map[int]bool{}
	first := from.step + 1
	for next := []int{from.block}; len(next) > 0; next = next[1:] {
		b := f.is.Blocks[next[0]]
		for i := first; i < len(b.Steps); i++ {
			if is(at{next[0], i}) {
				return true
			}
		}
		first = 0
		for _, w := range b.Ways {
			switch {
			case w.To == model.None:
				if out {
					return true
				}
			case !seen[w.To]:
				seen[w.To] = true
				next = append(next, w.To)
			}
		}
	}
	return false
}

// rest gathers what the value rests on in the end: parameters, what steps give, states, and what is not known.
func (f *function) rest(v int, on map[string]bool, seen map[int]bool) {
	if seen[v] {
		return
	}
	seen[v] = true
	is := f.is.Values[v]
	switch is.Does {
	case model.Parameter, model.Unknown, model.OfStep, model.KeyOf, model.Refer:
		on[fmt.Sprint("value ", v)] = true
		if is.By != nil {
			st := f.is.Blocks[is.By.Block].Steps[is.By.Step]
			if st.Does == model.Read && st.On != model.None {
				on[fmt.Sprint("state ", st.On)] = true
			} else {
				on[fmt.Sprint("step ", is.By.Block, " ", is.By.Step)] = true
			}
			if call := f.calls[atStep{is.By.Block, is.By.Step}]; call != nil { // what is given may rest on what is passed
				for _, a := range f.given(call) {
					f.rest(a, on, seen)
				}
			}
		}
	}
	for _, a := range is.Args {
		f.rest(a, on, seen)
	}
}
