package bindings

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// Why a call stands in a model without what it runs.
var (
	notAsked       = because{model.NotNeeded, "the check does not depend on what it gives, writes or ends"}
	noStart        = because{model.WhatStarts, "what starts it: no start is known that comes to it"}
	givenOn        = because{model.WhatStarts, "who runs it from here on, where it is kept or given on as a value"}
	notHeld        = because{model.NotAllSteps, "what this function does: its steps are not known here"}
	runsLater      = because{model.NotFollowed, "the function can wait or hands out one value after the other, so its body does not run where it is called"}
	fromCode       = because{model.OtherCode, "what this function gives and changes, and when it fails: it is no code of the application"}
	writesLate     = because{model.NotFollowed, "it may write a state that the check asks for, but control does not come from it to where that is asked"}
	givenOne       = because{model.WhatRuns, "which function runs here: it is handed to this one, and the calls seen here do not say which"}
	onlyTested     = because{model.NotNeeded, "a test rests on what it gives, and it gets nothing that the check is about: both outcomes are taken as possible"}
	mayFailWith    = because{model.NotFollowed, "it gets a value that the check is about and does not leave on purpose for it; whether an operation in it fails with it is not looked at"}
	oneOfMany      = because{model.WhatRuns, "which of these functions runs here, and whether it comes back"}
	callsOne       = because{model.WhatRuns, "whether it comes back: it calls a function that is not known, or one of several"}
	mayFail        = because{model.NotFollowed, "nothing it runs leaves on purpose without coming back; whether one of its operations fails was not followed"}
	notBefore      = because{model.NotFollowed, "what it is given and what the states hold when it is called here, and who else runs then: what comes before this call is not followed"}
	notAbove       = because{model.NotNeeded, "who calls it: that was not looked at, for no check depends on what comes before it"}
	whoElse        = because{model.WhoCalls, "who else calls it than those seen here"}
	whoChanges     = because{model.WhoChanges, "who else changes it than the functions seen here"}
	whoComes       = because{model.WhoCalls, "who else calls the functions that change it"}
	othersToo      = because{model.NotFollowed, "who else calls it: other functions do, they are known, and not followed"}
	notAllWriters  = because{model.NotFollowed, "other functions change it too: they are known, and not followed"}
	notAskedFor    = because{model.NotNeeded, "who else changes it: that was not looked at, for no check asks what it holds"}
	notYetKnown    = because{model.NotOpened, "who changes it: that was not asked yet"}
	notYetCallers  = because{model.NotOpened, "who calls it: that was not asked yet"}
	notYetFollowed = because{model.NotOpened, "what the function that is called here gives and changes: it was not opened yet"}
	noCallee       = because{model.WhatRuns, "which function is called here"}
	notSaid        = because{model.NotStated, "whether the check depends on this: what should hold is to be said first"}
)

// joined makes the model of the chain: each function's indexes become those of the model, and what no step, way or check
// needs is left out.
type joiner struct {
	*chain
	out    *model.Model
	states map[string]int // by the key of a shared one
	opened map[string]int
	asks   bool // a check asks what should hold
	moved  []*moved
	apart  []apart
	quits  map[*part]map[at]bool // the calls in which the actor may end; of a part in which it may
}

// apart is what a call that is not followed may run: what of that leads to one that writes a state may change it.
type apart struct {
	run *model.Run
	of  []named
}

// changing says of the calls that are not followed which states of the model they may change.
func (j *joiner) changing() {
	for _, a := range j.apart {
		for key, leads := range j.leading {
			if at, there := j.states[key]; there && slices.ContainsFunc(a.of, func(f named) bool { return leads[f.key()] }) {
				a.run.Changes = append(a.run.Changes, at)
			}
		}
		slices.Sort(a.run.Changes)
	}
}

// quitting finds the functions of the chain in which the actor may end, and the calls in which it then does.
func (j *joiner) quitting() {
	j.quits = map[*part]map[at]bool{}
	for _, p := range j.parts {
		for _, b := range p.is.Blocks[:p.kept] {
			if slices.ContainsFunc(b.Ways, func(w model.Way) bool { return w.Kind == model.Quit }) {
				j.quits[p] = map[at]bool{}
			}
		}
	}
	for more := true; more; {
		more = false
		for _, q := range j.parts {
			if j.quits[q] == nil {
				continue
			}
			for _, in := range q.into {
				call := in.from.calls[in.at]
				if call.begun || call.message || j.quits[in.from][in.at] {
					continue
				}
				if j.quits[in.from] == nil {
					j.quits[in.from] = map[at]bool{}
				}
				j.quits[in.from][in.at] = true
				more = true
			}
		}
	}
}

func (c *chain) model(from []model.From, lacks []model.Open) (*model.Model, error) {
	j := &joiner{chain: c, out: &model.Model{From: from}, states: map[string]int{}, opened: map[string]int{}}
	c.offers = map[string]func(){}
	if c.mark != nil {
		c.mark.at = nil // of the model that was before
		c.failsStill()
	}
	for _, p := range c.parts {
		j.asks = j.asks || slices.ContainsFunc(p.checks, func(k check) bool { return k.form == model.CheckAsked })
	}
	var lacking, sinks []int
	for _, p := range c.parts {
		for _, o := range p.lacking {
			lacking = append(lacking, j.open(p.function.open[o]))
		}
		if p.undoes && slices.ContainsFunc(c.parts, (*part).handles) { // what is undone is only seen by who goes on after the failure
			lacking = append(lacking, j.open(because{model.OfLanguage, "whether a failure undoes what was written before it"}.open(model.ACall, p.is.Of)))
		}
	}
	j.quitting()
	for _, p := range c.parts {
		sinks = append(sinks, j.part(p, lacking)...)
	}
	for _, n := range sinks { // a value from outside comes from one of these, or from none
		var from []model.Position
		for _, s := range c.sources {
			at := j.moved[s.in.number].position(s.at)
			if !slices.Contains(from, at) && at != j.out.Checks[n].At[0] {
				from = append(from, at)
			}
		}
		j.out.Checks[n].At = append(from, j.out.Checks[n].At...)
	}
	if err := j.rule(lacking); err != nil {
		return nil, err
	}
	j.changing()
	j.before()
	j.handedOver()
	j.askedOnce()
	for _, o := range lacks {
		j.out.Lacks = append(j.out.Lacks, j.open(o))
	}
	if err := j.out.Sound(); err != nil {
		return nil, fmt.Errorf("the model is not sound: %w", err)
	}
	return j.out, nil
}

// before says, where the chain grows, of which states it can be asked who of those that call a function changes them before.
func (j *joiner) before() {
	if !j.grows {
		return
	}
	for n, p := range j.parts {
		for _, key := range slices.Sorted(maps.Keys(j.leading)) {
			s, there := j.states[key]
			if !there || !p.starts || p.above || p.done[key] || j.mark != nil && key == j.mark.key { // a mark is of this run of the function
				continue
			}
			j.out.Procedures[n].Before = append(j.out.Procedures[n].Before, s)
			j.more(model.Before(n, s), func() {
				j.later(func(ctx context.Context) error {
					err := j.up(ctx, p, key)
					p.done[key] = true
					return err
				})
			})
		}
	}
}

// askedOnce makes one of the checks that ask what should hold of a state: it is asked of all that is done to it together.
func (j *joiner) askedOnce() {
	var out []model.Check
	at := map[int]int{}
	for _, k := range j.out.Checks {
		if k.Form == model.CheckAsked && k.On != model.None {
			if n, there := at[k.On]; there {
				out[n].At = append(out[n].At, k.At...)
				continue
			}
			at[k.On] = len(out)
		}
		out = append(out, k)
	}
	j.out.Checks = out
}

// open is the open part in the model, one with any other that says the same of the same.
func (j *joiner) open(o model.Open) int {
	if j.asks && o.Reason == model.NotNeeded { // of a check that only asks what should hold nobody knows that yet
		o.Reason, o.Why = notSaid.Reason, notSaid.text
	}
	if o.Said == "" {
		if name, is := strings.CutPrefix(o.About[0].Name, "Call "); is {
			line, _ := Of(Operations, "Call")
			o.Said = fmt.Sprintf(line.Said, name)
		}
	}
	key := fmt.Sprint(o)
	if at, ok := j.opened[key]; ok {
		return at
	}
	j.out.Open = append(j.out.Open, o)
	j.opened[key] = len(j.out.Open) - 1
	return j.opened[key]
}

func (j *joiner) begins(open bool, o model.Open) int {
	if !open {
		return model.None
	}
	return j.open(o)
}

func (j *joiner) state(p *part, s int) int {
	if s == model.None {
		return model.None
	}
	is := p.states[s] // a copy
	key := is.key
	if key == "" {
		key = fmt.Sprintf("%d of %d", s, p.number)
	}
	if at, ok := j.states[key]; ok {
		return at
	}
	is.Others = j.others(p, s, &is)
	j.out.State = append(j.out.State, is.State)
	j.states[key] = len(j.out.State) - 1
	return j.states[key]
}

// others is the open part that says who changes the state besides the functions of the chain: the graph does not know them all, or
// not all that call them, or they are known and not followed.
func (j *joiner) others(p *part, s int, is *state) int {
	if is.own {
		return model.None
	}
	form, why, read, more := model.Places, whoChanges, "", ""
	w := j.writers[is.key]
	_, asked := j.chain.states[is.key]
	switch {
	case is.key != "" && !asked:
		if why = notAskedFor; j.grows {
			why, more = notYetKnown, j.more("who changes "+is.key, func() { j.known(p, s) })
		}
	case w == nil:
	case !w.whole:
		for _, g := range w.gaps {
			_, read = whyOf(g)
		}
	case j.leading[is.key][anyFunction] && !is.atHome(w):
		form, why = model.Callees, whoComes
	case slices.ContainsFunc(w.writers, func(t touch) bool { return j.by[t.Owner.key()] == nil }):
		if why = notAllWriters; j.grows && !j.all[is.key] {
			more = j.more("all that comes to who changes "+is.key, func() { j.whole(is.key) })
		}
	case j.waits && !is.atHome(w): // that was not asked, for any of them is taken to run at any time
		form, why = model.Callees, whoComes
	default:
		return model.None
	}
	o := why.open(form, is.Of)
	o.Read, o.More = read, more
	return j.open(o)
}

// atHome says whether only the function that declares the variable writes it: whoever else calls that one makes another variable.
func (is *state) atHome(w *touchers) bool {
	return is.Run && !slices.ContainsFunc(w.writers, func(t touch) bool { return !t.reads && t.Owner.key() != is.Of.Key })
}

// moved is a function on its way into the model.
type moved struct {
	*joiner
	of     *part
	to     *model.Procedure
	values map[int]int
	steps  map[at]int
	number int
}

// blocks are those of the function that stand in the model.
func (m *moved) blocks() []model.Block {
	if len(m.quits[m.of]) == 0 {
		return m.of.is.Blocks[:m.of.kept]
	}
	return m.of.is.Blocks
}

func (j *joiner) part(p *part, lacking []int) (sinks []int) {
	m := &moved{joiner: j, of: p, values: map[int]int{}, steps: map[at]int{}, number: len(j.out.Procedures),
		to: &model.Procedure{Of: p.is.Of, Language: p.is.Language, Callers: model.None, Message: p.messages, Reached: p.row.Reached != nil && *p.row.Reached}}
	j.out.Procedures, j.moved = append(j.out.Procedures, m.to), append(j.moved, m)
	marks := j.marks(p)
	for b, is := range m.blocks() {
		named := map[int]bool{}
		for _, w := range m.waysOf(b) {
			named[w.At] = true
		}
		n := len(marks[at{b, atEntry}])
		for i, st := range is.Steps {
			n += len(marks[at{b, i}])
			if st.Does != model.Use || st.Waits || named[i] || p.asked[at{b, i}] {
				m.steps[at{b, i}] = n
				n++
			}
		}
	}
	for _, v := range p.is.Takes {
		m.to.Takes = append(m.to.Takes, m.value(v))
	}
	for b, is := range m.blocks() {
		out := model.Block{ID: is.ID, Ends: is.Ends}
		m.marks(&out, b, marks[at{b, atEntry}])
		for i, st := range is.Steps {
			m.marks(&out, b, marks[at{b, i}])
			if _, kept := m.steps[at{b, i}]; !kept {
				continue
			}
			st.On, st.Object, st.Value = j.state(p, st.On), m.value(st.Object), m.value(st.Value)
			if st.Open != model.None {
				st.Open = j.open(p.function.open[st.Open])
			}
			if call := p.calls[at{b, i}]; call != nil {
				st.Runs = m.runs(at{b, i}, call)
				if st.Does == model.Start {
					m.failing(st.Runs)
				}
			}
			out.Steps = append(out.Steps, st)
		}
		m.marks(&out, b, marks[at{b, len(is.Steps)}])
		for _, w := range m.waysOf(b) {
			if w.At != model.None {
				w.At = m.steps[at{b, w.At}]
			}
			w.When = m.value(w.When)
			w.Gives = slices.Clone(w.Gives)
			for i, v := range w.Gives {
				w.Gives[i] = m.value(v)
			}
			out.Ways = append(out.Ways, w)
		}
		for i := range is.Steps {
			if !j.quits[p][at{b, i}] {
				continue
			}
			to, deferred := p.quitsFrom[b]
			if !deferred {
				to = p.quits
			}
			out.Ways = append(out.Ways, model.Way{To: to, Kind: model.Quit, When: model.None, At: m.steps[at{b, i}]})
		}
		m.to.Blocks = append(m.to.Blocks, out)
	}
	for _, e := range p.row.Entries.Rows {
		m.to.Begins = append(m.to.Begins, model.Begin{Of: model.Subject{Type: "Entry", Name: e.Kind, Place: e.Place}, Again: e.Concurrent != nil && *e.Concurrent, Open: j.begins(e.Concurrent == nil,
			because{model.WhoCalls, "whether it can begin again while an earlier run of it goes on"}.open(model.AValue, model.Subject{Type: "Entry", Name: e.Kind, Place: e.Place}))})
	}
	by := p.apart
	if by == nil && !p.above {
		by = p.besides
	}
	if by != nil {
		of := model.Subject{Type: "Op", ID: by.ID, Name: "a call", Place: by.Place}
		m.to.Begins = append(m.to.Begins, model.Begin{Of: of, Open: j.begins(true, notBefore.open(model.AValue, of))})
	}
	switch {
	case j.grows && p.starts && !p.above:
		o := notYetCallers.open(model.Callees, p.is.Of)
		o.More = j.more(fmt.Sprint("who calls ", p.number), func() { j.later(func(ctx context.Context) error { return j.up(ctx, p, "") }) })
		m.to.Callers = j.open(o)
	case p.others != model.None:
		m.to.Callers = j.open(p.open[p.others])
	case !p.row.entered():
		m.to.Callers = j.open(whoElse.open(model.Callees, p.is.Of))
	case len(m.to.Begins) == 0 && len(p.into) == 0 && p.above:
		m.to.Callers = j.open(because{model.WhoCalls, "who calls it: neither a call nor an entry is known"}.open(model.Callees, p.is.Of))
	case len(m.to.Begins) == 0 && len(p.into) == 0:
		m.to.Begins = append(m.to.Begins, model.Begin{Of: p.is.Of, Open: j.begins(true, notAbove.open(model.Callees, p.is.Of))})
	}
	for _, k := range p.checks {
		if k.at.block >= len(m.to.Blocks) { // of a deferred call where the actor ends in the function, which it does not
			continue
		}
		c := model.Check{Form: k.form, If: m.value(k.truth), On: j.state(p, k.state), Source: model.Vocabulary, By: k.by, Open: slices.Clone(lacking)}
		switch k.by {
		case "":
			c.Source = model.OfQuery
		case notStated:
			c.By = ""
		}
		if k.form == model.CheckEnded && k.state != model.None && p.states[k.state].made && !j.ends(p.states[k.state].key) {
			var by []model.Subject
			j.takers(p, k.of, map[string]bool{}, &by)
			o := because{model.WhatEnds, "which operation gives back what was taken here"}.open(model.Places, k.of.subject())
			o.Offers = by
			c.Open = append(c.Open, j.open(o))
		}
		for _, o := range k.open {
			c.Open = append(c.Open, j.open(p.function.open[o]))
		}
		for _, o := range k.starts {
			c.Open = append(c.Open, j.open(o))
		}
		c.At = []model.Position{m.position(k.at)}
		if k.form == model.CheckNotFrom {
			c.Arguments = k.passed
			sinks = append(sinks, len(j.out.Checks))
		}
		j.out.Checks = append(j.out.Checks, c)
	}
	return sinks
}

// ends says whether a function of the chain ends what the state is of.
func (j *joiner) ends(key string) bool {
	return slices.ContainsFunc(j.parts, func(p *part) bool {
		return slices.ContainsFunc(p.is.Blocks, func(b model.Block) bool {
			return slices.ContainsFunc(b.Steps, func(st model.Step) bool {
				return slices.Contains([]model.Action{model.Give, model.End, model.Keep, model.Undo}, st.Does) && st.On != model.None && p.states[st.On].key == key
			})
		})
	})
}

func (m *moved) position(at at) model.Position {
	return model.Position{Procedure: m.number, Block: at.block, Step: m.steps[at]}
}

// value is the value in the model, with those it is made of.
func (m *moved) value(v int) int {
	if v == model.None {
		return model.None
	}
	if at, ok := m.values[v]; ok {
		return at
	}
	at := len(m.to.Values)
	m.values[v] = at
	is := m.of.is.Values[v]
	m.to.Values = append(m.to.Values, model.Value{})
	is.Args = slices.Clone(is.Args)
	for i, a := range is.Args {
		is.Args[i] = m.value(a)
	}
	if is.Open != model.None {
		is.Open = m.open(m.of.function.open[is.Open])
	}
	if is.By != nil {
		by := m.position(atStep{is.By.Block, is.By.Step})
		is.By = &by
	}
	m.to.Values[at] = is
	return at
}

// runs are what the call may run: each function that is followed, and one for all that are not.
func (m *moved) runs(at at, c *call) []model.Run {
	var out []model.Run
	why, read := because{}, ""
	whole := c.whole
	var given map[string]named
	var offered []model.Subject
	var beside []named
	if c.given != model.None {
		if functions, all := m.handed(m.of, c.given, map[string]bool{}); all && len(functions) > 0 {
			given, whole = functions, true
			for _, key := range slices.Sorted(maps.Keys(functions)) { // the graph may not know of one that it runs here
				if !slices.ContainsFunc(c.callees, func(to named) bool { return to.key() == key }) {
					whole, offered, beside = false, append(offered, functions[key].subject()), append(beside, functions[key])
				}
			}
		}
	}
	for i, to := range c.callees {
		if _, is := given[to.key()]; given != nil && !is {
			continue // no run of the model gives it that function
		}
		q := m.by[to.key()]
		if !m.of.runs[at][i] {
			why, offered, beside = cmp.Or(why, m.unfollowed(at, c, i)), append(offered, to.subject()), append(beside, to)
			continue
		}
		r := model.Run{Procedure: q.number, Message: c.message, Raises: model.None, Open: model.None, Fails: model.None, Passes: make([]int, len(q.is.Takes))}
		for n := range r.Passes {
			r.Passes[n] = m.value(q.passed(c, n))
		}
		r.Gives = m.gives(c, q)
		out = append(out, r)
	}
	form := model.ACall
	about := c.of.subject()
	hidden, of := m.hidden(m.of, c)
	is, may := m.of.oneOf[at], m.mayRun(at, c)
	switch {
	case hidden != (because{}):
		form, why, read = model.Callees, hidden, of
	case len(may) > 0:
		form, why, offered = model.Callees, oneOfThem, nil
		for _, f := range may {
			offered = append(offered, f.subject())
		}
	case !whole && is != nil && !is.any:
		why = cmp.Or(why, fromCode)
	case !whole:
		form, why = model.Callees, noCallee
		for _, g := range c.gaps {
			why, read = whyOf(g)
		}
		why.Reason = model.WhatRuns                              // it may be any function, whatever the graph stopped at
		if line, _ := Of(Operations, c.of.Op); line.Open != "" { // what stands at the call is then a word, and no function
			offered = nil
		}
	case why == (because{}):
		return out
	}
	more := ""
	if names, do := m.wanted(m.of, at); m.grows && len(do) > 0 {
		if why = notYetFollowed; len(may) == 0 {
			form = model.ACall
		}
		more = m.more(fmt.Sprint("the call in ", m.of.number, ": ", strings.Join(names, ", ")), func() {
			for _, then := range do {
				then()
			}
		})
	}
	o := why.open(form, about)
	o.Offers, o.Read, o.More = offered, read, more
	r := model.Run{Procedure: model.None, Raises: model.None, Open: m.open(o), Fails: model.None, Own: c.on != model.None}
	for _, v := range m.of.given(c) {
		r.Passes = append(r.Passes, m.value(v))
	}
	for _, v := range c.gives {
		r.Gives = append(r.Gives, m.value(v))
	}
	out = append(out, r)
	m.apart = append(m.apart, apart{run: &out[len(out)-1], of: beside})
	return out
}

// mayRun are those of several that the call runs which may come to what the rule names, and which the model does not follow there.
func (m *moved) mayRun(at at, c *call) []named {
	is := m.of.oneOf[at]
	if is == nil {
		return nil
	}
	return slices.DeleteFunc(slices.Clone(is.may), func(f named) bool {
		i := slices.IndexFunc(c.callees, func(to named) bool { return to.key() == f.key() })
		return i >= 0 && m.of.runs[at][i]
	})
}

// waysOf are the ways of the block that the model has.
func (m *moved) waysOf(block int) []model.Way {
	if m.mark == nil {
		return m.of.is.Blocks[block].Ways
	}
	return m.of.counted(m.of.is.Blocks[block].Ways, block)
}

// failing says of each started actor that a failure may leave that it is not known what this does to the others: the facts of
// the language are of a failure that goes to who called.
func (m *moved) failing(runs []model.Run) {
	for i, r := range runs {
		if r.Procedure == model.None || !m.chain.parts[r.Procedure].fails() {
			continue
		}
		language := m.of.is.Language
		o := because{model.OfLanguage, failsBeside}.open(model.ACall, model.Subject{Type: "Language", Name: language})
		o.Said = "the language " + language
		runs[i].Fails = m.open(o)
	}
}

// handles says whether the function goes on after a failure.
func (p *part) handles() bool {
	return slices.ContainsFunc(p.is.Blocks[:p.kept], func(b model.Block) bool {
		return slices.ContainsFunc(b.Ways, func(w model.Way) bool { return w.To != model.None && w.Kind == model.Raise })
	})
}

// fails says whether a failure may leave the function.
func (p *part) fails() bool {
	return slices.ContainsFunc(p.is.Blocks[:p.kept], func(b model.Block) bool {
		return slices.ContainsFunc(b.Ways, func(w model.Way) bool { return w.To == model.None && w.Kind == model.Raise })
	})
}

func (m *moved) unfollowed(at at, c *call, i int) because {
	if !c.inside[i] {
		return fromCode
	}
	late := because{}
	if c.given != model.None {
		late = givenOne
	}
	for _, leads := range m.leading {
		if leads[c.callees[i].key()] && late == (because{}) {
			late = writesLate
		}
	}
	if late == (because{}) && slices.ContainsFunc(c.gives, func(v int) bool { return m.of.tests[v] }) {
		late = onlyTested
	}
	return cmp.Or(m.of.refused[at][i], late, notAsked)
}

// gives are the values that get the results of the function, by position; a value that is of none of them alone is not known.
func (m *moved) gives(c *call, q *part) []int {
	n := 0
	for _, b := range q.is.Blocks {
		for _, w := range b.Ways {
			if w.To == model.None && w.Kind == model.Leave {
				n = len(w.Gives)
			}
		}
	}
	out := make([]int, n)
	for i := range out {
		out[i] = model.None
	}
	if c.parts && len(c.gives) == n || !c.parts && n == 1 {
		for i, v := range c.gives {
			out[i] = m.value(v)
		}
		return out
	}
	for _, v := range c.gives {
		if v == model.None {
			continue
		}
		at := m.value(v)
		is := &m.to.Values[at]
		is.Does, is.By = model.Unknown, nil
		is.Open = m.open(notMatched.open(model.AValue, is.Of))
	}
	return out
}

// takers are the calls that get what the operation gave, in its function and in those that this one gives it to: one of
// them may give it back.
func (j *joiner) takers(p *part, of *placed, seen map[string]bool, out *[]model.Subject) {
	call := p.callOfStep(of)
	if seen[of.ID] || call == nil {
		return
	}
	seen[of.ID] = true
	thing := func(v int) bool { return v != model.None && slices.Contains(call.gives, v) }
	for _, at := range slices.SortedFunc(maps.Keys(p.calls), compareSteps) {
		if by := p.calls[at]; slices.ContainsFunc(p.given(by), thing) && by.of != of && !slices.Contains(*out, by.of.subject()) {
			*out = append(*out, by.of.subject())
		}
	}
	for _, b := range p.is.Blocks {
		for _, w := range b.Ways {
			if w.To == model.None && w.Kind == model.Leave && slices.ContainsFunc(w.Gives, thing) {
				for _, in := range p.into {
					j.takers(in.from, in.from.calls[in.at].of, seen, out)
				}
				return
			}
		}
	}
}
