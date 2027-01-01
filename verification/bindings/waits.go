package bindings

import (
	"context"
	_ "embed"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/verification/model"
)

//go:embed locks.json
var locksFile []byte

// ofLock is what a call that takes a lock does where the graph does not say it. The call waits for as long as it takes. A call
// without a line leaves open what the events leave unsaid.
type ofLock struct {
	Again   model.Fact `json:"again"`
	Behind  model.Fact `json:"behind"`
	Because string     `json:"because"`
}

// locks has them by the function that is called (locks.json).
var locks = func() map[string]ofLock {
	out := map[string]ofLock{}
	if err := json.Unmarshal(locksFile, &out); err != nil {
		panic(fmt.Sprintf("locks.json: %v", err))
	}
	return out
}()

// taking is what is known of the call that takes a lock, whichever of its functions it runs; nothing where they differ.
func (o *placed) taking() ofLock {
	var out ofLock
	for i, to := range o.Callee {
		is := locks[to.Name]
		if is.Because = ""; i > 0 && is != out {
			return ofLock{}
		}
		out = is
	}
	if !o.CalleeComplete {
		return ofLock{}
	}
	return out
}

// Why it is not known of a call that is made while something is had whether it comes back.
var (
	mayWait      = because{model.WhatRuns, "whether it waits for something: it leads to a call of which it is not known which function runs"}
	waitsElse    = because{model.ComesBack, "whether it comes back: it leads to a wait for something that is no lock"}
	waitsForOpen = because{model.WhatRuns, "whether it comes back: it leads to a wait for a lock, and whoever has that calls something of which it is not known which function runs"}
	waitsForFar  = because{model.ComesBack, "whether it comes back: it leads to a wait for a lock, and a function is left with that, and so is one that calls it: which of those that call this one have it is not followed"}
	waitsForElse = because{model.ComesBack, "whether it comes back: it leads to a wait for a lock, and whoever has that may wait for something that is no lock"}
)

// everyone brings in all that act on the state, wherever they stand: any of them may hold up who waits for it.
func (c *chain) everyone(p *part, s int) {
	key := p.states[s].key
	if c.everywhere[key] {
		return
	}
	c.everywhere[key] = true
	c.wantState(p, s)
	c.later(func(ctx context.Context) error {
		if c.writers[key] == nil {
			return nil
		}
		var by []named
		for _, t := range c.writers[key].writers {
			by = append(by, t.Owner)
		}
		if err := c.ahead(ctx, slices.Clone(by)); err != nil {
			return err
		}
		for _, f := range by {
			if _, err := c.add(ctx, f); err != nil && !errors.Is(err, errNoFlow) { // where one has no steps, the state says that not all who change it are here
				return err
			}
		}
		return nil
	})
}

// holding follows what an actor does while it has one of these states: who waits for the state waits for that too.
func (c *chain) holding(p *part) {
	for b, is := range p.is.Blocks {
		for i, st := range is.Steps {
			if st.Does.Takes() && st.On != model.None && c.everywhere[p.states[st.On].key] {
				c.while(p, &at{b, i}, p.states[st.On].key)
			}
		}
	}
}

// while goes from the step on, or from the start of the function, for as long as the actor has the state, into the calls that lead to
// where it waits, and to the callers where the function is left with it. All that it waits for there is asked for as the state is.
func (c *chain) while(p *part, from *at, key string) {
	done := "while " + key
	if from != nil {
		done += fmt.Sprint(" ", *from)
	}
	if p.done[done] {
		return
	}
	p.done[done] = true
	if from == nil {
		c.meanwhile(p, nil, key, nil)
		return
	}
	c.later(func(ctx context.Context) error {
		back, err := c.code.givingBack(ctx, c.ask, p.function, c.states[key].ID, key)
		if err == nil {
			c.meanwhile(p, from, key, back)
		}
		return err
	})
}

func (c *chain) meanwhile(p *part, from *at, key string, back map[at]string) {
	steps, leaves := p.until(from, key, back)
	for _, at := range steps {
		st := p.is.Blocks[at.block].Steps[at.step]
		if (st.Does.Takes() || st.Does == model.Wait) && st.On != model.None {
			c.under(key, p.states[st.On].key)
			c.everyone(p, st.On)
		}
		if p.calls[at] == nil || st.Does != model.Enter {
			continue
		}
		c.later(func(ctx context.Context) error {
			return c.into(p, at, func(i int, to named) (bool, error) {
				if is := c.states[key]; is.Type == syncObject {
					leads, why, err := c.code.comesBack(ctx, c.ask, to, is.ID)
					if why != (because{}) {
						p.refuse(at, i, why)
					}
					return leads, err // what does not lead back to it is no wait of others for whoever has it
				}
				by, err := c.code.waitedIn(ctx, c.ask, to)
				if err == nil && by.open {
					p.refuse(at, i, mayWait)
				}
				return err == nil && (by.other || len(by.objects) > 0), err
			}, func(q *part) { c.while(q, nil, key) })
		})
	}
	if leaves && from != nil {
		c.above(p, func(by into) {
			if call := by.from.calls[by.at]; call == nil || !call.begun { // who starts another actor does not have what that one has
				c.while(by.from, &by.at, key)
			}
		})
	}
}

func (c *chain) under(key, waited string) {
	if c.waitedUnder[key] == nil {
		c.waitedUnder[key] = map[string]bool{}
	}
	c.waitedUnder[key][waited] = true
}

// until are the steps that control may come to from that one on, or from the start of the function, before the actor gives back what
// it has: at once, or by a call that is registered to run when the function is left. leaves says that it may leave the function before.
// back are the calls that give it back, with the variable that has the object there: they count where the object is of that one, or where
// the function does not say of which object it took it.
func (f *function) until(from *at, key string, back map[at]string) (steps []at, leaves bool) {
	type place struct {
		block, step int
		registered  bool
	}
	first, object := place{}, model.None
	tried := model.None
	if from != nil {
		st := f.is.Blocks[from.block].Steps[from.step]
		first, object = place{block: from.block, step: from.step + 1}, st.Object
		if st.Does == model.Try {
			tried = st.Value
		}
	}
	gives := func(st model.Step) bool {
		return st.Does == model.Give && st.On != model.None && f.states[st.On].key == key
	}
	of := f.variableOf(object)
	returns := func(at at) bool {
		by, does := back[at]
		return does && (object == model.None || of != "" && by == of)
	}
	seen, listed := map[place]bool{}, map[at]bool{}
	for next := []place{first}; len(next) > 0; {
		here := next[len(next)-1]
		next = next[:len(next)-1]
		if seen[here] {
			continue
		}
		seen[here] = true
		block, given := f.is.Blocks[here.block], false
		for i := here.step; i < len(block.Steps) && !given; i++ {
			st := block.Steps[i]
			if at := (at{here.block, i}); !listed[at] {
				listed[at] = true
				steps = append(steps, at)
			}
			given = from != nil && (gives(st) && (st.Object == object || st.Object == model.None || object == model.None) || returns(at{here.block, i}))
			if st.Does == model.Write && st.On != model.None && f.states[st.On].own {
				for b, block := range f.is.Blocks {
					for i, later := range block.Steps {
						here.registered = here.registered || later.Of.ID == st.Of.ID && (gives(later) || returns(at{b, i}))
					}
				}
			}
		}
		if given {
			continue
		}
		for _, w := range block.Ways {
			switch {
			case tried != model.None && w.When == tried && !w.Is:
			case w.To != model.None:
				next = append(next, place{block: w.To, registered: here.registered})
			case w.Kind == model.Leave:
				leaves = leaves || !here.registered
			}
		}
	}
	slices.SortFunc(steps, compareSteps)
	return steps, leaves
}

// givingBack are the calls in the function of one that gives the object back on every way by which it is left.
func (c *Code) givingBack(ctx context.Context, ask Ask, f *function, id, key string) (map[at]string, error) {
	all, err := c.syncObjects(ctx, ask)
	if err != nil || all[id] == nil {
		return nil, err
	}
	out := map[at]string{}
	for at, call := range f.calls {
		if !call.whole || len(call.callees) != 1 || !call.inside[0] || call.begun ||
			!slices.ContainsFunc(all[id].writers, func(t touch) bool { return t.Owner.key() == call.callees[0].key() }) {
			continue
		}
		g, err := c.function(ctx, ask, call.callees[0])
		if errors.Is(err, errNoFlow) {
			continue
		}
		if err != nil {
			return nil, err
		}
		if by, always := g.alwaysGives(key); always && !g.later {
			out[at] = by
		}
	}
	return out, nil
}

// variableOf is the variable shared with other functions that has the object, by its key, where it never has another one.
func (f *function) variableOf(object int) string {
	for _, v := range f.shared {
		for id := range v.given {
			if at, ok := f.valueAt[id]; v.once && ok && at == object && object != model.None {
				return v.key
			}
		}
	}
	return ""
}

// alwaysGives says whether the function gives the object back on every way, and which variable has it: none if they are several.
func (f *function) alwaysGives(key string) (of string, always bool) {
	seen, first := map[int]bool{}, true
	for next := []int{0}; len(next) > 0; next = next[1:] {
		if seen[next[0]] {
			continue
		}
		seen[next[0]] = true
		steps := f.is.Blocks[next[0]].Steps
		if i := slices.IndexFunc(steps, func(st model.Step) bool {
			return st.Does == model.Give && st.On != model.None && f.states[st.On].key == key
		}); i >= 0 {
			if by := f.variableOf(steps[i].Object); first {
				of, first = by, false
			} else if by != of {
				of = ""
			}
			continue
		}
		for _, w := range f.is.Blocks[next[0]].Ways {
			if w.To == model.None {
				return "", false
			}
			next = append(next, w.To)
		}
	}
	return of, !first
}

// inCircles finds the states that an actor may have while it waits for one, and by others for the first again. Whether anybody ever
// waits so depends on who runs at the same time, and on what: so of these all are in the model that lead to a step on them.
func (c *chain) inCircles() {
	for _, key := range slices.Sorted(maps.Keys(c.everywhere)) {
		if c.leadsBack(key) {
			for _, p := range slices.Clone(c.parts) {
				if slices.ContainsFunc(p.states, func(s state) bool { return s.key == key }) {
					c.fromTheStart(p, nil)
				}
			}
		}
	}
}

func (c *chain) leadsBack(key string) bool {
	seen := map[string]bool{}
	for next := slices.Collect(maps.Keys(c.waitedUnder[key])); len(next) > 0; next = next[1:] {
		if next[0] == key {
			return true
		}
		if !seen[next[0]] {
			seen[next[0]] = true
			next = slices.AppendSeq(next, maps.Keys(c.waitedUnder[next[0]]))
		}
	}
	return false
}

// fromTheStart brings in how the application comes to the function: a way from an entry, over calls and over those that give a function to
// others to run. One way shows that it runs; that it runs only once shows where all callers are there. So these come too, as long as they
// are not more than the functions that the locks led to: the model is then at most twice as large.
func (c *chain) fromTheStart(p *part, way map[string]bool) {
	const done = "from the start"
	if p.done[done] {
		return
	}
	p.done[done] = true
	if c.around < 0 {
		c.around = len(c.parts)
	}
	if way == nil {
		c.unreached = append(c.unreached, p.row.named)
	}
	for s, is := range p.states { // which object it is that the function has from the one around it
		if is.Run && slices.ContainsFunc(p.shared, func(v *variable) bool { return v.key == is.key }) {
			c.wantState(p, s)
		}
	}
	c.later(func(ctx context.Context) error {
		if way == nil && c.ways[p.row.key()] == nil { // for all of this round
			ways, err := c.code.waysTo(ctx, c.ask, c.unreached)
			if err != nil {
				return err
			}
			maps.Copy(c.ways, ways)
			c.unreached = nil
		}
		if way == nil {
			way = c.ways[p.row.key()]
		}
		callers, err := c.code.callersOf(ctx, c.ask, p.row.named)
		if err != nil {
			return err
		}
		beside := map[string]bool{}
		for _, by := range callers.Callers.Rows {
			if !way[by.ID] && c.by[by.Owner.key()] == nil {
				beside[by.Owner.key()] = true
			}
		}
		if len(beside) > c.around {
			p.only = way
		} else {
			c.around -= len(beside)
		}
		next := func(q *part, at at) {
			if way[q.is.Blocks[at.block].Steps[at.step].Of.ID] {
				c.fromTheStart(q, way)
			} else {
				c.fromTheStart(q, nil)
			}
		}
		c.begins(p)
		c.above(p, func(by into) { next(by.from, by.at) })
		c.later(func(context.Context) error {
			c.later(func(context.Context) error {
				for _, by := range p.handed {
					next(by.from, by.at)
				}
				return nil
			})
			return nil
		})
		return nil
	})
}

// waysTo are, for each of the functions, by its key, the calls on a way by which an entry comes to it; none where the graph knows no way,
// or where the function is itself the entry. It is one question for all that nobody has asked for yet.
func (c *Code) waysTo(ctx context.Context, ask Ask, of []named) (map[string]map[string]bool, error) {
	out := map[string]map[string]bool{}
	var anew []named
	c.mu.Lock()
	for _, f := range of {
		if way, there := c.reached[f.key()]; there {
			out[f.key()] = way
		} else if !slices.ContainsFunc(anew, func(g named) bool { return g.key() == f.key() }) {
			anew = append(anew, f)
		}
	}
	c.mu.Unlock()
	if len(anew) == 0 {
		return out, nil
	}
	type reachedRow struct {
		named
		Reachable struct {
			Path []struct {
				ID string `json:"id"`
			} `json:"path"`
		} `json:"reachable"`
	}
	var given, asked strings.Builder
	variables, data := map[string]string{}, map[string]struct {
		list[reachedRow]
	}{}
	for i, f := range anew {
		file, _, _ := strings.Cut(f.Place, ":")
		fmt.Fprintf(&given, "$n%d: String! $f%d: String ", i, i)
		fmt.Fprintf(&asked, "  a%d: functions(named: $n%d, in: $f%d, match: Exact, tests: true) { ...reached }\n", i, i, i)
		variables[fmt.Sprint("n", i)] = f.Name
		if file != "" {
			variables[fmt.Sprint("f", i)] = file
		}
	}
	text, err := json.Marshal(variables)
	if err != nil {
		return nil, fmt.Errorf("asking for the ways from an entry: %w", err)
	}
	if err := answer(ctx, ask, "query reached("+given.String()+") {\n"+asked.String()+"}\n"+reachedFragment, "reached", text, &data); err != nil {
		return nil, fmt.Errorf("by which way an entry comes to %d functions: %w", len(anew), err)
	}
	for i, f := range anew {
		row, err := one(data[fmt.Sprint("a", i)].Rows, f, func(r *reachedRow) named { return r.named })
		if err != nil {
			return nil, err
		}
		way := map[string]bool{}
		for _, o := range row.Reachable.Path {
			way[o.ID] = true
		}
		out[f.key()] = way
	}
	c.mu.Lock()
	maps.Copy(c.reached, out)
	c.mu.Unlock()
	return out, nil
}

const reachedFragment = `fragment reached on FunctionList { total complete rows(first: 100000) { name place stableKey reachable { path { id } } } }`

// handover is a call by which a function gives another one to who runs it later.
type handover struct {
	from  *part
	at    at
	place string
	of    *placed // the operation that is the function, as a value
}

// handsOver is the operation by which the call passes the function on; nil where it does not.
func (q *part) handsOver(call *call, p *part) *placed {
	for _, a := range call.of.Arguments {
		if a.Op == nil {
			continue
		}
		if is := q.functions[a.Op.ID]; is != nil && is.all && len(is.of) == 1 && is.of[0].key() == p.row.key() {
			return q.operations()[a.Op.ID]
		}
	}
	return nil
}

// handedOver says of each entry of the procedure where the model has the step that makes it one, and the object that the function
// works on, where it is bound to one.
func (j *joiner) handedOver() {
	for _, m := range j.moved {
		for i := range m.to.Begins {
			b := &m.to.Begins[i]
			n := slices.IndexFunc(m.of.handed, func(h handover) bool { return h.place == b.Of.Place })
			if n < 0 {
				continue
			}
			by := m.of.handed[n]
			from := j.moved[by.from.number]
			at := from.position(by.at)
			b.At, b.Passes = &at, slices.Repeat([]int{model.None}, len(m.of.is.Takes))
			if on := by.of.operand(bound); m.of.own && on != "" {
				b.Passes[0] = from.value(by.from.at(on))
			}
		}
	}
}
