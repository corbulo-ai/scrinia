package component

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/model"
)

// givenBack is what no result about a wait for a lock says anything of: one that has left the functions with it does nothing more in
// the cases that ask for places.
const givenBack = "whoever takes a lock gives it back on every way: that is asked where it is taken"

const noWay = "how control comes here: no way that is known in the function leads to it"

// Waits runs the checks of a model that a wait for a lock ends.
type Waits struct {
	Engine Engine
	States int // the most states of one case that are looked at
	// Watch is told when the engine is asked of locks, and gives what is told of its answer.
	Watch func(locks string) func(functions, steps, states int)
}

// waited is what is taken for known in a case, and with it what the graph does not say of a kind of lock.
type waited struct {
	premise premise
	// strict says that where it is not known whether the holder of a lock may take it again he may not, and that readers
	// wait behind a writer; else that he may, and that they do not.
	strict bool
}

// Check gives what is found of each of the checks, all of the model: that no circle of those that take locks leads to the wait,
// whatever their number; that actors that run at the same time come to wait there for ever; or what else has to be known for it.
func (w Waits) Check(ctx context.Context, m *model.Model, checks []model.Check) ([][]verification.Found, error) {
	of := write(m)
	order := of.orderOf()
	out := make([][]verification.Found, len(checks))
	var ask []int
	var places []Position
	var locks []int
	for i, c := range checks {
		at := of.at[c.At[0]]
		st := m.Procedures[c.At[0].Procedure].Blocks[c.At[0].Block].Steps[c.At[0].Step]
		switch lacks := of.lacks(st, order); {
		case st.On == model.None || !st.Does.Takes():
			out[i] = []verification.Found{{Lacks: append(of.missing([]int{st.Open}), verification.Missing{Kind: verification.Lack(model.NotFollowed), Places: []string{st.Of.Place},
				What: "whether a wait ends that is for something else than a lock that is known"})}}
		case of.isLost(c.At[0]):
			out[i] = []verification.Found{{Lacks: append([]verification.Missing{{Kind: verification.Lack(model.WhichWay), What: noWay, Places: []string{st.Of.Place}}}, lacks...)}}
		case len(at) == 0:
			out[i] = []verification.Found{{Not: "control never comes to it"}}
		default:
			circles := order.circles(st.On + 1)
			if len(lacks) > 0 {
				out[i] = []verification.Found{{Lacks: lacks}}
			} else if len(circles) == 0 {
				out[i] = []verification.Found{{Not: "whoever holds the lock comes to give it back: no circle of locks leads there, whatever the number of those that take them",
					RestsOn: []verification.Assumption{{Text: onlyLocks}, {Text: givenBack}}}}
			}
			if len(circles) > 0 {
				ask, places = append(ask, i), append(places, at...)
				for _, l := range circles {
					if !slices.Contains(locks, l) {
						locks = append(locks, l)
					}
				}
			}
		}
	}
	if len(ask) == 0 {
		return out, nil
	}
	cases := of.cases(places, locks, order.longest(locks), w.States)
	if err := of.question.Check(); err != nil {
		return nil, err
	}
	for _, i := range ask {
		if n := of.question.steps(); n > w.States {
			out[i] = append(out[i], verification.Found{Lacks: []verification.Missing{{Kind: verification.LacksWhole, What: fmt.Sprintf("too large to be looked at whole: %d steps", n)}}})
		}
	}
	if of.question.steps() > w.States {
		return out, nil
	}
	// What may be so is asked only of the waits for which what the application states does not decide it.
	known := slices.IndexFunc(cases, func(c waited) bool { return c.premise == anything })
	left := slices.Clone(ask)
	for _, part := range [][2]int{{0, known}, {known, len(cases)}} {
		q := Question{Functions: of.question.Functions, Cases: slices.Clone(of.question.Cases[part[0]:part[1]])}
		if len(q.Cases) == 0 || len(left) == 0 {
			continue
		}
		var places []Position
		for _, i := range left {
			places = append(places, of.at[checks[i].At[0]]...)
		}
		for i := range q.Cases {
			q.Cases[i].Places = places
		}
		done := w.Watch(of.names(locks))
		answers, err := w.Engine.Ask(ctx, &q)
		if err != nil {
			return nil, fmt.Errorf("the locks %s: %w", of.names(locks), err)
		}
		done(len(q.Functions), q.steps(), answers.States)
		if len(answers.Cases) != len(q.Cases) {
			return nil, fmt.Errorf("the locks %s: %d answers to %d cases", of.names(locks), len(answers.Cases), len(q.Cases))
		}
		left = slices.DeleteFunc(left, func(i int) bool {
			found, decided := of.read(checks[i], &q, cases[part[0]:part[1]], answers)
			if decided && (!found.Never || len(out[i]) == 0) { // what is not known may still make a circle
				out[i] = append(out[i], found)
			}
			return decided
		})
	}
	return out, nil
}

func (w *written) lockName(lock int) string { return w.of.State[lock].Of.Name }

func (w *written) names(locks []int) string {
	var out []string
	for _, l := range slices.Sorted(slices.Values(locks)) {
		out = append(out, w.lockName(l-1))
	}
	return strings.Join(out, ", ")
}

func (w *written) again(at Position) bool {
	return w.takeOf(at).Again == model.Yes
}

// takeOf is the step of the model that a take is of.
func (w *written) takeOf(p Position) model.Step {
	for at, all := range w.at {
		if slices.Contains(all, p) {
			return w.of.Procedures[at.Procedure].Blocks[at.Block].Steps[at.Step]
		}
	}
	return model.Step{}
}

// missing are the open parts as what a result lacks.
func (w *written) missing(open []int) []verification.Missing {
	var out []verification.Missing
	for _, o := range open {
		if o == model.None {
			continue
		}
		is := w.of.Open[o]
		m := verification.Missing{Kind: verification.Lack(is.Reason), What: is.Why}
		if at := is.About[0].Place; at != "" {
			m.Places = []string{at}
		}
		if !slices.ContainsFunc(out, func(n verification.Missing) bool {
			return n.Kind == m.Kind && n.What == m.What && slices.Equal(n.Places, m.Places)
		}) {
			out = append(out, m)
		}
	}
	return out
}

// lacks is what is not known of who may hold the lock, or one that its holder waits for: others that take one, and what runs
// while one is held. That others may call the functions seen here changes nothing: each is taken to run at any time.
func (w *written) lacks(st model.Step, order *waitGraph) []verification.Missing {
	if st.On == model.None {
		return nil
	}
	lock := st.On + 1
	var out []verification.Missing
	locks := order.after(lock)
	locks[lock] = true
	for l := range w.of.State {
		if !locks[l+1] {
			continue
		}
		if o := w.of.State[l].Others; o != model.None && w.of.Open[o].Reason != model.WhoCalls {
			out = append(out, w.missing([]int{o})...)
		}
		if at := w.lostUnder(l+1, order); len(at) > 0 {
			out = append(out, verification.Missing{Kind: verification.Lack(model.WhichWay), What: noWay, Places: at})
		}
		if at := order.waits[l+1]; len(at) > 0 {
			out = append(out, verification.Missing{Kind: verification.LacksWait, Places: w.placesOf(at), What: fmt.Sprintf(
				"Broken if what is waited for here while %s is held does not come, or only after somebody has taken it", w.lockName(l))})
		}
		out = append(out, w.hiddenUnder(l, order.unknown[l+1])...)
	}
	return out
}

// hiddenUnder are the calls while the lock is held of which it is not known what they do, as what is missing: together those of which
// it is not known which function runs, with the functions that the graph names for them, and together those of a known function of
// which the same is not known.
func (w *written) hiddenUnder(lock int, at []Position) []verification.Missing {
	type those struct {
		names []string
		at    []Position
	}
	by := map[string]*those{}
	for _, p := range at {
		from := w.hides[p]
		runs := w.of.Procedures[from.Procedure].Blocks[from.Block].Steps[from.Step].Runs
		for _, r := range runs {
			if !w.hidden(r) {
				continue
			}
			is, why := w.of.Open[r.Open], "which function runs is not known"
			if is.Form != model.Callees {
				why = "of the function that runs it is not known " + is.Why
			}
			if by[why] == nil {
				by[why] = &those{}
			}
			by[why].at = append(by[why].at, p)
			for _, o := range is.Offers {
				by[why].names = append(by[why].names, o.Name)
			}
			for _, other := range runs {
				if is.Form == model.Callees && other.Procedure != model.None {
					by[why].names = append(by[why].names, w.of.Procedures[other.Procedure].Of.Name)
				}
			}
		}
	}
	var out []verification.Missing
	for _, why := range slices.Sorted(maps.Keys(by)) {
		what := fmt.Sprintf("Broken if what runs here while %s is held takes it again, or a lock under which it is taken: %s", w.lockName(lock), why)
		if names := slices.Compact(slices.Sorted(slices.Values(by[why].names))); len(names) > 0 {
			what += "; the graph names " + strings.Join(names, ", ")
		}
		out = append(out, verification.Missing{Kind: verification.LacksTaken, Places: w.placesOf(by[why].at), What: what})
	}
	return out
}

// lost is a step that takes a lock, or leads to one that does, and to which no way of its function leads: the code is there, so a way
// is missing, and with it what is held there.
type lost struct {
	at       model.Position
	function int // of the question
	lock     int // that it takes; 0 where it leads to another
	place    string
}

func (w *written) losses() (out []lost) {
	for i, p := range w.of.Procedures {
		if w.function[i] < 0 {
			continue
		}
		seen := map[int]bool{0: true}
		for work := []int{0}; len(work) > 0; work = work[1:] {
			for _, way := range p.Blocks[work[0]].Ways {
				if way.To != model.None && !seen[way.To] {
					seen[way.To] = true
					work = append(work, way.To)
				}
			}
		}
		for b, block := range p.Blocks {
			for n, st := range block.Steps {
				is := lost{at: model.Position{Procedure: i, Block: b, Step: n}, function: w.function[i], place: st.Of.Place}
				if st.Does.Takes() && st.On != model.None {
					is.lock = st.On + 1
				} else if !slices.ContainsFunc(st.Runs, func(r model.Run) bool {
					return r.Procedure != model.None && w.function[r.Procedure] >= 0 || r.Open != model.None && w.of.Open[r.Open].Reason == model.WhatRuns
				}) {
					continue
				}
				if !seen[b] {
					out = append(out, is)
				}
			}
		}
	}
	return out
}

func (w *written) isLost(at model.Position) bool {
	return slices.ContainsFunc(w.losses(), func(l lost) bool { return l.at == at })
}

// lostUnder are the places of these steps under which the lock may be held, or that take it.
func (w *written) lostUnder(lock int, order *waitGraph) []string {
	var out []string
	for _, l := range w.losses() {
		if l.lock == lock || order.holds[l.function][lock] {
			out = append(out, l.place)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

func (w *written) placesOf(of []Position) []string {
	var out []string
	for _, p := range of {
		out = append(out, w.question.step(p).Place)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// cases are what is asked, from what the model states to what may be so: the first that has a circle says what else it needs.
func (w *written) cases(places []Position, locks []int, longest, states int) []waited {
	q := &w.question
	of := Case{Actors: max(2, longest) + 1, Objects: max(2, longest), Places: places, States: states} // one more, that waits for those of the circle
	unknown := false
	var may, waits []int // the locks of which it is known that the holder may take them again, and that a reader waits behind a writer
	var maybe, perhaps []int
	add := func(to *[]int, lock int) {
		if !slices.Contains(*to, lock) {
			*to = append(*to, lock)
		}
	}
	for at := range w.at {
		st := w.of.Procedures[at.Procedure].Blocks[at.Block].Steps[at.Step]
		switch st.Again {
		case model.Yes:
			add(&may, st.On+1)
		case "":
			unknown = true
			add(&maybe, st.On+1)
		}
		if st.Does != model.Share {
			continue
		}
		if slices.Contains(locks, st.On+1) && of.Actors == max(2, longest)+1 {
			of.Actors++
		}
		switch st.Behind {
		case model.Yes:
			add(&waits, st.On+1)
		case "":
			unknown = true
			add(&perhaps, st.On+1)
		}
	}
	for _, l := range []*[]int{&may, &waits, &maybe, &perhaps} {
		slices.Sort(*l)
	}
	is := w.beginnings()
	var out []waited
	for p := range premises {
		for _, strict := range []bool{false, true} {
			if strict && !unknown && p != anything || !strict && p == anything {
				continue
			}
			c := of
			c.Known, c.Shares, c.Doubts = p != anything, p == together, p != anything
			c.AgainAt, c.YieldsAt = slices.Concat(may, maybe), waits
			if strict {
				c.AgainAt, c.YieldsAt = may, slices.Concat(waits, perhaps)
			}
			switch p {
			case stated:
				c.Begins, c.Repeats = is.once, is.often
			case together:
				c.Begins, c.Repeats = join(is.once, is.others), join(is.often, is.others)
			case anything:
				c.Begins = is.any
			}
			if is.starts && p != anything {
				c.Actors++
			}
			if len(c.Begins) == 0 {
				continue
			}
			q.Cases = append(q.Cases, c)
			out = append(out, waited{p, strict})
		}
	}
	return out
}

// beginnings are the functions with which an actor may begin.
type beginnings struct {
	once, often []int // the application begins them, once or any number at a time
	others      []int // others may, or nothing seen here runs them
	any         []int // all of these, and those that a step starts
	starts      bool  // a step starts one
}

func (w *written) beginnings() beginnings {
	var out beginnings
	run := map[int]bool{}
	for _, f := range w.question.Functions {
		for _, s := range f.Steps {
			for _, r := range s.Runs {
				if r.Function < 0 {
					continue
				}
				if run[r.Function] = true; s.Do == Start {
					out.starts = true
					out.any = join(out.any, []int{r.Function})
				}
			}
		}
	}
	for i, p := range w.of.Procedures {
		n := w.function[i]
		if n < 0 {
			continue
		}
		others := p.Callers != model.None || len(p.Begins) == 0 && !run[n]
		for _, b := range p.Begins {
			switch {
			case b.At != nil && b.Open == model.None:
			case b.Open != model.None:
				others = true
			case b.Again:
				out.often = join(out.often, []int{n})
			default:
				out.once = join(out.once, []int{n})
			}
		}
		if others {
			out.others = append(out.others, n)
		}
	}
	if len(out.once) == 0 {
		out.once = out.often
	}
	out.any = join(out.any, join(join(out.once, out.often), out.others))
	return out
}

func join(a, b []int) []int {
	out := slices.Concat(a, b)
	slices.Sort(out)
	return slices.Compact(out)
}

// read is what the engine found of the check, by the weakest premise with which one comes to wait there for ever. It is decided too
// where it was found that nobody does with all that others may do.
func (w *written) read(c model.Check, q *Question, cases []waited, answers *Answers) (found verification.Found, decided bool) {
	places := w.at[c.At[0]]
	var last int
	for i, of := range cases {
		last = i
		var circle *Circle
		for _, p := range places {
			if circle = answers.Cases[i].At(p); circle != nil {
				circle = circle.upTo(p)
				break
			}
		}
		if circle == nil {
			continue
		}
		out := q.circle(circle, w.lockName)
		need := func(kind verification.Lack, what string, places []string) {
			out.Needs = append(out.Needs, verification.Missing{Kind: kind, What: "Broken if " + what, Places: places})
		}
		var unsaid []string
		for _, wait := range circle.waiting() {
			if st := w.takeOf(wait.At); st.Again == "" {
				unsaid = append(unsaid, st.Of.Place)
			}
		}
		if len(unsaid) > 0 {
			need(verification.Lack(model.OfEntry), "the call waits for as long as another has the lock, and does not fail or end without it", unsaid)
		}
		if of.strict {
			var again, behind []string
			for _, wait := range circle.waiting() {
				if st := w.takeOf(wait.At); slices.Contains(wait.For, wait.Actor) && st.Again == "" {
					again = append(again, st.Of.Place)
				} else if st.Does == model.Share && st.Behind == "" {
					behind = append(behind, st.Of.Place)
				}
			}
			if len(again) > 0 {
				need(verification.LacksAgain, "the holder of the lock may not take it again; Safe if it may", again)
			}
			if len(behind) > 0 {
				need(verification.LacksBehind, "a reader waits behind a writer that waits; Safe if it does not", behind)
			}
		}
		if of.premise != stated {
			first := q.first(circle)
			if len(first) > 1 {
				who := strings.Join(q.named(first), " and ")
				if one := slices.Compact(slices.Clone(first)); len(one) == 1 {
					who = fmt.Sprintf("%d calls of %s", len(first), q.named(one)[0])
				}
				need(verification.LacksTogether, who+", or others that take these locks in the same way, run at the same time on one object", q.waits(circle))
			} else {
				need(verification.LacksReach, "an entry of the application reaches "+q.named(first)[0], q.waits(circle))
			}
		}
		if of.premise == anything {
			need(verification.LacksObject, q.same(circle, w.lockName), q.holds(circle))
		}
		if places := q.Chosen(&q.Cases[i], circle); len(places) > 0 {
			need(verification.LacksWay, "the code goes the way shown at each of these places, where a test, a loop or the function that is called may decide otherwise", places)
		}
		return out, true
	}
	if cut := answers.Cases[last].Cut; cut != "" {
		return verification.Found{Undecided: "TLC did not look at everything (" + cut + ")"}, cases[last].premise == anything
	}
	is := q.Cases[last]
	return verification.Found{Never: true, RestsOn: []verification.Assumption{
		{Text: fmt.Sprintf("it was looked at with %d that run at the same time and %d objects, and not with more", is.Actors, is.Objects)}, {Text: onlyLocks}, {Text: givenBack}}}, cases[last].premise != stated
}

// upTo is the circle with only those behind it that lead from the wait at the step to it.
func (c *Circle) upTo(at Position) *Circle {
	out := *c
	out.Behind = nil
	if slices.ContainsFunc(c.Waits, func(w Wait) bool { return w.At == at }) {
		return &out
	}
	first := slices.IndexFunc(c.Behind, func(w Wait) bool { return w.At == at })
	for work := []Wait{c.Behind[first]}; len(work) > 0; work = work[1:] {
		out.Behind = append(out.Behind, work[0])
		for _, w := range c.Behind {
			if slices.Contains(work[0].For, w.Actor) && !slices.ContainsFunc(slices.Concat(out.Behind, work), func(x Wait) bool { return x.Actor == w.Actor }) {
				work = append(work, w)
			}
		}
	}
	return &out
}
