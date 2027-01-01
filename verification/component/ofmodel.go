package component

import (
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// written is a model as the steps of a Question: what it says of locks, and of who runs when. The lock n of the steps is the state n-1.
type written struct {
	of       *model.Model
	question Question
	function []int                         // of each procedure, in the question; -1 for one that has to do with no lock
	at       map[model.Position][]Position // the takes, each once for all that may be known where it runs
	hides    map[Position]model.Position   // the steps of which it is not known what they run
	locks    map[int]bool                  // the states that are taken
	fixed    []map[int]bool                // of each procedure, the states that only it writes, and with constants
	given    map[model.Position][]handover // who is given at the step to others that run it
	once     map[int]model.Position        // the variables that functions made in one share with it and that are written once, with the step that does
	needs    []map[int]bool                // of each procedure, which of these it reads or gives to one that does
}

// handover is a procedure that a step gives to others to run.
type handover struct{ procedure, begin int }

// mostSteps bounds what is written of one function: past it, what a test says of one that comes later is left out.
const mostSteps = 20000

func write(m *model.Model) *written {
	w := &written{of: m, at: map[model.Position][]Position{}, hides: map[Position]model.Position{}, locks: map[int]bool{}, given: map[model.Position][]handover{}, function: make([]int, len(m.Procedures))}
	w.each(func(_ model.Position, st model.Step) {
		if st.Does.Takes() && st.On != model.None {
			w.locks[st.On] = true
		}
	})
	for i, p := range m.Procedures {
		for n, b := range p.Begins {
			if b.At != nil {
				w.given[*b.At] = append(w.given[*b.At], handover{i, n})
			}
		}
	}
	w.flags()
	w.variables()
	matters := w.matters()
	for i := range m.Procedures {
		if w.function[i] = -1; matters[i] {
			w.function[i] = len(w.question.Functions)
			w.question.Functions = append(w.question.Functions, Procedure{Function: m.Procedures[i].Of.Name})
		}
	}
	for i := range m.Procedures {
		if n := w.function[i]; n >= 0 {
			w.question.Functions[n].Steps = w.steps(i)
		}
	}
	return w
}

func (w *written) each(do func(model.Position, model.Step)) {
	for i, p := range w.of.Procedures {
		for b, block := range p.Blocks {
			for s, st := range block.Steps {
				do(model.Position{Procedure: i, Block: b, Step: s}, st)
			}
		}
	}
}

// hidden says whether the run may be of code of the application that is not in the model: which functions it runs is not known, or
// whether they come back.
func (w *written) hidden(r model.Run) bool {
	if r.Open == model.None {
		return false
	}
	is := w.of.Open[r.Open].Reason // of code that is not the application's, what it does is no lock of the application
	return is == model.WhatRuns || is == model.ComesBack
}

// matters says which procedures have a step that takes or gives a lock, waits or may do so, or run one that has, here or beside.
func (w *written) matters() map[int]bool {
	out := map[int]bool{}
	for changed := true; changed; {
		changed = false
		w.each(func(at model.Position, st model.Step) {
			is := st.Does.Takes() || st.Does == model.Wait || st.Waits || st.Does == model.Give && (st.On == model.None || w.locks[st.On]) ||
				slices.ContainsFunc(st.Runs, func(r model.Run) bool { return r.Procedure != model.None && out[r.Procedure] || w.hidden(r) }) ||
				slices.ContainsFunc(w.given[at], func(h handover) bool { return out[h.procedure] })
			if is && !out[at.Procedure] {
				out[at.Procedure], changed = true, true
			}
		})
	}
	return out
}

// flags finds what each run of a procedure writes for itself to know it later, such as that a call is registered to run at the end.
func (w *written) flags() {
	w.fixed = make([]map[int]bool, len(w.of.Procedures))
	for i := range w.fixed {
		w.fixed[i] = map[int]bool{}
		for s, st := range w.of.State {
			if st.Run && st.Is.Kind == model.Truth && st.First != "" && st.Others == model.None {
				w.fixed[i][s] = true
			}
		}
	}
	w.each(func(at model.Position, st model.Step) {
		if st.On == model.None || st.Does == model.Read {
			return
		}
		_, constant := w.constant(at.Procedure, st.Value)
		for i := range w.fixed {
			if i != at.Procedure || st.Does != model.Write || !constant {
				delete(w.fixed[i], st.On)
			}
		}
	})
}

// variables finds what a function has from the one around it: the object that a variable has that is written once, before.
func (w *written) variables() {
	w.once = map[int]model.Position{}
	writes := map[int]int{}
	w.each(func(at model.Position, st model.Step) {
		if st.On != model.None && w.of.State[st.On].Run && st.Does != model.Read {
			w.once[st.On] = at
			writes[st.On]++
		}
	})
	maps.DeleteFunc(w.once, func(s int, at model.Position) bool {
		st := w.of.Procedures[at.Procedure].Blocks[at.Block].Steps[at.Step]
		return writes[s] != 1 || st.Does != model.Write || st.Value == model.None || w.of.State[s].Others != model.None || again(w.of.Procedures[at.Procedure], at.Block)
	})
	w.needs = make([]map[int]bool, len(w.of.Procedures))
	for i := range w.needs {
		w.needs[i] = map[int]bool{}
	}
	for changed := true; changed; {
		changed = false
		add := func(p, s int) {
			if by, ok := w.once[s]; ok && by.Procedure != p && !w.needs[p][s] {
				w.needs[p][s], changed = true, true
			}
		}
		w.each(func(at model.Position, st model.Step) {
			if st.Does == model.Read && st.On != model.None {
				add(at.Procedure, st.On)
			}
			for _, r := range st.Runs {
				if r.Procedure != model.None {
					for s := range w.needs[r.Procedure] {
						add(at.Procedure, s)
					}
				}
			}
			for _, h := range w.given[at] {
				for s := range w.needs[h.procedure] {
					add(at.Procedure, s)
				}
			}
		})
	}
}

// again says whether control may come to the block a second time in one run.
func again(p *model.Procedure, block int) bool {
	seen := map[int]bool{}
	for work := []int{block}; len(work) > 0; work = work[1:] {
		for _, way := range p.Blocks[work[0]].Ways {
			if way.To == block {
				return true
			}
			if way.To != model.None && !seen[way.To] {
				seen[way.To] = true
				work = append(work, way.To)
			}
		}
	}
	return false
}

// variable is what the procedure knows the object by that the variable has.
func (w *written) variable(p, state int) Name {
	if at := w.once[state]; at.Procedure == p {
		return w.name(p, w.of.Procedures[p].Blocks[at.Block].Steps[at.Step].Value)
	}
	return Name{fmt.Sprint("s", state)}
}

func (w *written) constant(p, value int) (is, ok bool) {
	if value == model.None {
		return false, false
	}
	v := w.of.Procedures[p].Values[value]
	return v.Constant == "true", v.Does == model.Constant && (v.Constant == "true" || v.Constant == "false")
}

// name is what the procedure knows the object by.
func (w *written) name(p, value int) Name {
	in := w.of.Procedures[p]
	if value == model.None {
		return nil
	}
	if i := slices.Index(in.Takes, value); i >= 0 {
		return Name{parameter(i)}
	}
	switch v := in.Values[value]; {
	case v.Does == model.OfStep && v.By != nil:
		if st := in.Blocks[v.By.Block].Steps[v.By.Step]; st.Does == model.Read && st.On != model.None {
			if _, ok := w.once[st.On]; ok {
				return w.variable(p, st.On)
			}
		}
	case v.Does == model.Cast:
		return w.name(p, v.Args[0])
	case v.Does == model.Refer && len(v.Args) == 0:
		return Name{one, v.Of.Name + " " + v.Of.Place}
	case v.Does == model.Refer && len(v.Args) == 1:
		if base := w.name(p, v.Args[0]); base != nil {
			return append(slices.Clone(base), v.Of.Name)
		}
	}
	return Name{fmt.Sprint("v", value)}
}

// parameter is the name of what a function is given at the position. Of the object that is at the first a case may say that others use
// it as well.
func parameter(i int) string {
	if i == 0 {
		return self
	}
	return fmt.Sprint("p", i)
}

// whose is the object whose lock it is; nil where that is not known.
func (w *written) whose(p int, st model.Step) Name {
	if w.of.State[st.On].One {
		return Name{one}
	}
	return w.name(p, st.Object)
}

// writing is one procedure as it is written.
type writing struct {
	*written
	p      int
	in     *model.Procedure
	named  map[string]bool // the names that the steps use
	heads  map[int]bool    // the blocks that a round of a loop comes back to
	tested map[int]int     // of a truth, in how many blocks it decides where control goes on, alone or with others
	comes  map[[2]int]int  // of a block and a way of it, its place among those into the block that it leads to
	tests  bool            // what a test says is kept for those that come later
	number map[string]int
	steps  []Step
	from   []model.Position // of each step
}

// known is what is known where control is: of the states in fixed, and of truths.
type known struct{ state, value map[int]bool }

func (k known) with(value int, is bool) known {
	out := known{k.state, maps.Clone(k.value)}
	out.value[value] = is
	return out
}

func (k known) key() string {
	var b strings.Builder
	for _, of := range []map[int]bool{k.state, k.value} {
		b.WriteByte('|')
		for _, n := range slices.Sorted(maps.Keys(of)) {
			fmt.Fprint(&b, n, of[n], " ")
		}
	}
	return b.String()
}

func (w *written) steps(p int) []Step {
	f := &writing{written: w, p: p, in: w.of.Procedures[p], heads: map[int]bool{}, tests: true}
	f.names()
	f.tested, f.comes = map[int]int{}, map[[2]int]int{}
	into := map[int]int{}
	for b, block := range f.in.Blocks {
		in := map[int]bool{}
		for i, way := range block.Ways {
			if way.Kind == model.Back {
				f.heads[way.To] = true
			}
			f.comes[[2]int{b, i}] = into[way.To]
			into[way.To]++
			f.parts(way.When, in)
		}
		for v := range in {
			f.tested[v]++
		}
	}
	for {
		f.number, f.steps, f.from = map[string]int{}, nil, nil
		first := known{map[int]bool{}, map[int]bool{}}
		for s := range w.fixed[p] {
			first.state[s] = w.of.State[s].First == "true"
		}
		f.block(0, first)
		if len(f.steps) <= mostSteps || !f.tests {
			break
		}
		f.tests = false
	}
	return f.shorter()
}

// names are those that the steps know an object by: only of these it matters where one is made anew.
func (f *writing) names() {
	f.named = map[string]bool{}
	use := func(n Name) {
		if len(n) > 0 {
			f.named[n[0]] = true
		}
	}
	for b, block := range f.in.Blocks {
		for s, st := range block.Steps {
			if st.On != model.None && f.locks[st.On] {
				use(f.whose(f.p, st))
			}
			for _, r := range st.Runs {
				if r.Procedure != model.None && f.function[r.Procedure] >= 0 {
					for _, g := range f.run(r.Procedure, r.Passes).Gives {
						use(g.Of)
					}
				}
			}
			for _, h := range f.given[model.Position{Procedure: f.p, Block: b, Step: s}] {
				for _, g := range f.run(h.procedure, f.of.Procedures[h.procedure].Begins[h.begin].Passes).Gives {
					use(g.Of)
				}
			}
		}
	}
}

// add writes a step, whose number is then known to those that come back to it.
func (f *writing) add(at model.Position, s Step) int {
	f.steps, f.from = append(f.steps, s), append(f.from, at)
	return len(f.steps) - 1
}

// parts gives the truth and those that it is made of.
func (f *writing) parts(v int, in map[int]bool) {
	if v == model.None || in[v] {
		return
	}
	in[v] = true
	switch f.in.Values[v].Does {
	case model.Neither, model.Both, model.Either, model.Choice, model.Meet:
		for _, a := range f.in.Values[v].Args {
			f.parts(a, in)
		}
	}
}

// truth is what is known of it.
func (f *writing) truth(v int, k known) (is, ok bool) {
	if v == model.None {
		return false, false
	}
	if is, ok = k.value[v]; ok {
		return is, true
	}
	if is, ok = f.constant(f.p, v); ok {
		return is, true
	}
	of := f.in.Values[v]
	switch of.Does {
	case model.Neither:
		is, ok = f.truth(of.Args[0], k)
		return !is, ok
	case model.Both, model.Either:
		all := true
		for _, a := range of.Args {
			is, ok := f.truth(a, k)
			if ok && is == (of.Does == model.Either) {
				return is, true
			}
			all = all && ok
		}
		return of.Does == model.Both, all
	case model.Choice:
		if is, ok = f.truth(of.Args[0], k); ok {
			if is {
				return f.truth(of.Args[1], k)
			}
			return f.truth(of.Args[2], k)
		}
	}
	return false, false
}

// comesTo is what is known where control comes to the block by that way.
func (f *writing) comesTo(to int, by [2]int, k known) known {
	out := known{k.state, map[int]bool{}}
	if !f.tests {
		return out
	}
	if !f.heads[to] { // in another round it may be another
		maps.Copy(out.value, k.value)
	}
	for v := range f.tested {
		if is := f.in.Values[v]; is.Does == model.Meet && is.Block == to {
			delete(out.value, v)
			if n := f.comes[by]; n < len(is.Args) {
				if t, ok := f.truth(is.Args[n], k); ok {
					out.value[v] = t
				}
			}
		}
	}
	return out
}

// block writes what follows the start of the block, and gives its first step.
func (f *writing) block(b int, k known) int {
	key := fmt.Sprint(b, k.key())
	if n, ok := f.number[key]; ok {
		return n
	}
	at := model.Position{Procedure: f.p, Block: b}
	first := f.add(at, Step{Do: Pass})
	f.number[key] = first
	last := first
	for v, is := range f.in.Values {
		if n := fmt.Sprint("v", v); is.Does == model.Meet && is.Block == b && f.named[n] {
			next := f.add(at, Step{Do: Compute, Name: n})
			f.steps[last].To, last = []int{next}, next
		}
	}
	f.steps[last].To = []int{f.step(b, 0, k)}
	return first
}

// ends is a step at which control stands still for good.
func (f *writing) ends(at model.Position) int {
	n := f.add(at, Step{Do: Pass})
	f.steps[n].To = []int{n}
	return n
}

// fails are the steps that follow where the step fails.
func (f *writing) fails(b, i int, k known) []int {
	var out []int
	for n, way := range f.in.Blocks[b].Ways {
		if (way.Kind == model.Raise || way.Kind == model.Quit) && way.At == i {
			out = append(out, f.way(b, n, k))
		}
	}
	return out
}

func (f *writing) way(b, n int, k known) int {
	way := f.in.Blocks[b].Ways[n]
	at := model.Position{Procedure: f.p, Block: b, Step: len(f.in.Blocks[b].Steps)}
	switch {
	case way.To != model.None:
		return f.block(way.To, f.comesTo(way.To, [2]int{b, n}, k))
	default:
		return f.add(at, Step{Do: End, Raises: way.Kind == model.Raise || way.Kind == model.Quit})
	}
}

// step writes the steps of the block from that one on.
func (f *writing) step(b, i int, k known) int {
	block := f.in.Blocks[b]
	at := model.Position{Procedure: f.p, Block: b, Step: i}
	if i == len(block.Steps) {
		return f.leaves(at, block, k)
	}
	st := block.Steps[i]
	out := Step{Do: Pass, Place: st.Of.Place, Fails: f.fails(b, i, k), Waits: st.Waits}
	after := k
	if st.Value != model.None {
		if _, was := k.value[st.Value]; was {
			after = known{k.state, maps.Clone(k.value)}
			delete(after.value, st.Value)
		}
	}
	var anew []string // the names of what the step makes
	switch st.Does {
	case model.Take, model.Share, model.Try:
		if out.Hidden = st.On == model.None; out.Hidden {
			break
		}
		out.Do, out.Lock, out.Read, out.Of = Take, st.On+1, st.Does == model.Share, f.whose(f.p, st)
		if out.Of == nil {
			out.Of = Name{fmt.Sprint("of ", b, " ", i)}
			anew = append(anew, out.Of[0])
		}
		if st.Does == model.Try {
			n := f.before(at, anew, out)
			take := len(f.steps) - 1
			f.steps[take].Tries = true
			f.steps[take].To = []int{f.step(b, i+1, after.with(st.Value, true))}
			f.steps[take].Else = []int{f.step(b, i+1, after.with(st.Value, false))}
			return n
		}
		n := f.before(at, anew, out)
		take := len(f.steps) - 1
		f.steps[take].To = []int{f.step(b, i+1, after)}
		return n
	case model.Wait:
		out.Waits = true
	case model.Give:
		if st.On != model.None && !f.locks[st.On] {
			break
		}
		out.Do = Give
		if st.On != model.None {
			out.Lock, out.Of = st.On+1, f.whose(f.p, st)
			out.Sure = out.Of != nil
		}
	case model.Write:
		if f.fixed[f.p][st.On] {
			is, _ := f.constant(f.p, st.Value)
			after = known{maps.Clone(k.state), after.value}
			after.state[st.On] = is
		}
	case model.Read:
		if is, ok := k.state[st.On]; ok && st.Value != model.None {
			after = after.with(st.Value, is)
		}
		anew = append(anew, fmt.Sprint("v", st.Value))
	case model.Make, model.Use:
		anew = append(anew, fmt.Sprint("v", st.Value))
	case model.Enter, model.Start:
		out.Runs = f.runs(st)
		for _, r := range st.Runs {
			for _, v := range r.Gives {
				anew = append(anew, fmt.Sprint("v", v))
			}
			out.Hidden = out.Hidden || f.hidden(r)
		}
		switch {
		case !slices.ContainsFunc(out.Runs, func(r Run) bool { return r.Function >= 0 }):
			out.Runs = nil
		case st.Does == model.Start:
			out.Do = Start
		default:
			out.Do, out.Raise, out.Fails = Call, out.Fails, nil
			if len(out.Raise) == 0 {
				out.Raise = []int{f.add(at, Step{Do: End, Raises: true})}
			}
		}
	}
	first := f.add(at, out)
	last := first
	for _, h := range f.given[at] {
		b := f.of.Procedures[h.procedure].Begins[h.begin]
		if f.function[h.procedure] < 0 {
			continue
		}
		next := f.add(at, Step{Do: Start, Place: st.Of.Place, Runs: []Run{f.run(h.procedure, b.Passes)}, Repeats: b.Again})
		f.steps[last].To, last = []int{next}, next
		if b.Again {
			f.steps[last].To = []int{last}
			then := f.add(at, Step{Do: Pass})
			f.steps[last].To, last = append(f.steps[last].To, then), then
		}
	}
	for _, name := range anew {
		if f.named[name] {
			next := f.add(at, Step{Do: Compute, Name: name})
			f.steps[last].To, last = []int{next}, next
		}
	}
	f.steps[last].To = []int{f.step(b, i+1, after)}
	return first
}

// before writes the step that takes a lock, and before it that what these names stand for is not known; it gives the first. Where
// the step fails it has taken nothing.
func (f *writing) before(at model.Position, names []string, s Step) int {
	first := len(f.steps)
	if len(s.Fails) > 0 {
		f.add(at, Step{Do: Pass, Fails: s.Fails, To: []int{first + 1}})
		s.Fails = nil
	}
	for _, n := range names {
		f.add(at, Step{Do: Compute, Name: n, To: []int{len(f.steps) + 1}})
	}
	f.add(at, s)
	return first
}

// leaves writes the ways at the end of the block that what is known leaves open.
func (f *writing) leaves(at model.Position, block model.Block, k known) int {
	n := f.add(at, Step{Do: Pass})
	var to []int
	for i, way := range block.Ways {
		if (way.Kind == model.Raise || way.Kind == model.Quit) && way.At != model.None {
			continue
		}
		then := k
		if way.When != model.None {
			if is, ok := f.truth(way.When, k); ok && is != way.Is {
				continue
			}
			if f.tested[way.When] > 1 { // else nobody asks again
				then = k.with(way.When, way.Is)
			}
		}
		to = append(to, f.way(at.Block, i, then))
	}
	if block.Ends != "" || len(to) == 0 {
		to = append(to, f.ends(at))
	}
	f.steps[n].To = to
	return n
}

func (f *writing) runs(st model.Step) []Run {
	var out []Run
	for _, r := range st.Runs {
		if r.Procedure == model.None || f.function[r.Procedure] < 0 {
			out = append(out, Run{Function: -1})
			continue
		}
		out = append(out, f.run(r.Procedure, r.Passes))
		if r.Open != model.None { // or another one
			out = append(out, Run{Function: -1})
		}
	}
	return out
}

func (f *writing) run(procedure int, passes []int) Run {
	out := Run{Function: f.function[procedure], Gives: []Given{}}
	for i, v := range passes {
		if of := f.name(f.p, v); of != nil {
			out.Gives = append(out.Gives, Given{parameter(i), of})
		}
	}
	for _, s := range slices.Sorted(maps.Keys(f.needs[procedure])) {
		if of := f.variable(f.p, s); of != nil {
			out.Gives = append(out.Gives, Given{fmt.Sprint("s", s), of})
		}
	}
	return out
}

// shorter leaves out the steps that do nothing, and says where the takes are.
func (f *writing) shorter() []Step {
	idle := make([]bool, len(f.steps))
	for i, s := range f.steps {
		idle[i] = i > 0 && s.Do == Pass && !s.Hidden && !s.Waits && !slices.Contains(s.To, i)
	}
	memo := map[int][2][]int{}
	var past func(i int) [2][]int // what follows an idle step: where nothing fails, and where something does
	past = func(i int) [2][]int {
		if !idle[i] {
			return [2][]int{{i}, nil}
		}
		if out, ok := memo[i]; ok {
			return out
		}
		memo[i] = [2][]int{{i}, nil} // control that comes round here does nothing on the way
		var out [2][]int
		for _, n := range f.steps[i].To {
			next := past(n)
			out[0], out[1] = append(out[0], next[0]...), append(out[1], next[1]...)
		}
		for _, n := range f.steps[i].Fails {
			next := past(n)
			out[1] = append(append(out[1], next[0]...), next[1]...)
		}
		memo[i] = out
		return out
	}
	each := func(of []int) (then, fails []int) {
		for _, n := range of {
			next := past(n)
			then, fails = append(then, next[0]...), append(fails, next[1]...)
		}
		return then, fails
	}
	for i := range f.steps {
		if idle[i] {
			continue
		}
		s := &f.steps[i]
		var fails, more []int
		s.To, fails = each(s.To)
		s.Fails, more = each(s.Fails)
		s.Fails = slices.Concat(s.Fails, more, fails)
		s.Else, more = each(s.Else)
		s.Else = append(s.Else, more...)
		s.Raise, more = each(s.Raise)
		s.Raise = append(s.Raise, more...)
	}
	return f.reached()
}

// reached leaves out the steps that control never comes to, and numbers the others.
func (f *writing) reached() []Step {
	number := map[int]int{0: 0}
	order := []int{0}
	for i := 0; i < len(order); i++ {
		s := f.steps[order[i]]
		for _, n := range slices.Concat(s.To, s.Fails, s.Else, s.Raise) {
			if _, ok := number[n]; !ok {
				number[n] = len(order)
				order = append(order, n)
			}
		}
	}
	renumber := func(of []int) []int {
		var out []int
		for _, n := range of {
			if !slices.Contains(out, number[n]) {
				out = append(out, number[n])
			}
		}
		return out
	}
	out := make([]Step, len(order))
	for i, n := range order {
		s := f.steps[n]
		s.To, s.Fails, s.Else, s.Raise = renumber(s.To), renumber(s.Fails), renumber(s.Else), renumber(s.Raise)
		out[i] = s
		if s.Hidden {
			f.hides[Position{f.function[f.p], i}] = f.from[n]
		}
		if s.Do == Take {
			f.at[f.from[n]] = append(f.at[f.from[n]], Position{f.function[f.p], i})
		}
	}
	return out
}
