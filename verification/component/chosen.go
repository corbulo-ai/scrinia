package component

import (
	"slices"
)

// Chosen are the places where control has to take one of several ways, or to run one of several functions, for the circle to come
// about, where the steps do not say what decides. A step needs no choice where control comes to it on every way through its
// function on which nothing fails. The steps that are looked at are those the circle is made of: each actor's take that it waits
// at, the take of each lock that another waits for, the calls that lead to both, and, where actors are started, the starts; and
// that the lock is not given back on another way from its take to the wait.
func (q *Question) Chosen(of *Case, c *Circle) []string {
	r := q.replay(c)
	var needed []*deed
	need := func(d *deed) {
		if d != nil && !slices.Contains(needed, d) {
			needed = append(needed, d)
		}
	}
	var out []string
	choice := func(place string) {
		if !slices.Contains(out, place) {
			out = append(out, place)
		}
	}
	for _, w := range r.waits {
		need(w)
		for _, h := range c.Held {
			if h.Actor != w.actor || !q.waitedFor(c, h) {
				continue
			}
			take := r.take(h)
			if take == nil {
				continue
			}
			need(take)
			for _, place := range q.givenBetween(take, w, h.Lock) {
				choice(place)
			}
		}
	}
	if of.Known && !of.Shares {
		for i := 0; i < len(needed); i++ {
			need(r.startOf(q, needed[i].actor))
		}
	}
	for _, d := range needed {
		for _, l := range d.chain {
			s := q.step(l.at)
			steps := q.Functions[l.at.Function].Steps
			if len(s.Runs) > 1 || avoided(steps, []int{0}, s) || l.again && !s.Repeats && avoided(steps, following(s), s) {
				choice(s.Place)
			}
		}
	}
	slices.Sort(out)
	return out
}

// Hidden are the places on the way to the circle where a lock may be taken that the graph does not name: it may be one that keeps
// the circle from coming about.
func (q *Question) Hidden(c *Circle) []string {
	var out []string
	for _, m := range c.Moves {
		if s := q.step(m.At); s.Hidden && !slices.Contains(out, s.Place) {
			out = append(out, s.Place)
		}
	}
	slices.Sort(out)
	return out
}

func (q *Question) step(p Position) Step { return q.Functions[p.Function].Steps[p.Step] }

// deed is a step that an actor made on the way, or waits at.
type deed struct {
	actor int
	chain []link // the functions it was in, the outermost first, and the step it was at in each
}

type link struct {
	in    int // each time a function runs has its own number
	at    Position
	again bool // it was at the step before, in the same run
}

func (d *deed) at() Position { return d.chain[len(d.chain)-1].at }

// replayed is the way to a circle, with the functions that each actor was in.
type replayed struct {
	deeds []*deed
	waits []*deed // of Circle.waiting
}

func (q *Question) replay(c *Circle) replayed {
	type run struct {
		link
		seen []int
	}
	var out replayed
	in := map[int][]run{}
	runs := 0
	does := func(actor int, at Position, depth int) *deed {
		of := in[actor]
		of = of[:min(depth, len(of))]
		if len(of) == depth && of[depth-1].at.Function != at.Function {
			of = of[:depth-1]
		}
		for len(of) < depth {
			runs++
			of = append(of, run{link: link{in: runs}})
		}
		top := &of[depth-1]
		top.at, top.again = at, slices.Contains(top.seen, at.Step)
		top.seen = append(top.seen, at.Step)
		d := &deed{actor: actor}
		for _, r := range of {
			d.chain = append(d.chain, r.link)
		}
		if q.step(at).Do == End {
			of = of[:depth-1]
		}
		in[actor] = of
		return d
	}
	for _, m := range c.Moves {
		out.deeds = append(out.deeds, does(m.Actor, m.At, m.Depth))
	}
	for _, w := range c.waiting() {
		out.waits = append(out.waits, does(w.Actor, w.At, w.Depth))
	}
	return out
}

// take is the step that took the lock, the last one there, nil if the actor held it before.
func (r replayed) take(h Held) *deed {
	for _, d := range slices.Backward(r.deeds) {
		if d.actor == h.Actor && d.at() == h.At {
			return d
		}
	}
	return nil
}

// waitedFor says whether one of the circle waits for its holder to give the lock back.
func (q *Question) waitedFor(c *Circle, h Held) bool {
	return slices.ContainsFunc(c.waiting(), func(w Wait) bool { return q.step(w.At).Lock == h.Lock && slices.Contains(w.For, h.Actor) })
}

// startOf is the step that started the actor, nil for the one that was there first.
func (r replayed) startOf(q *Question, actor int) *deed {
	own := func(d *deed) bool { return d.actor == actor }
	first := slices.IndexFunc(r.deeds, own)
	before, function := r.deeds, 0
	if first >= 0 {
		before, function = r.deeds[:first], r.deeds[first].chain[0].at.Function
	} else if i := slices.IndexFunc(r.waits, own); i >= 0 {
		function = r.waits[i].chain[0].at.Function
	}
	for i := len(before) - 1; i >= 0; i-- {
		if s := q.step(before[i].at()); s.Do == Start && slices.ContainsFunc(s.Runs, func(to Run) bool { return to.Function == function }) {
			return before[i]
		}
	}
	return nil
}

// following are the steps that follow where nothing fails.
func following(s Step) []int { return slices.Concat(s.To, s.Else) }

// same says whether the two are one operation of the program, which has a step for each thing that may be known where it runs.
func same(a, b Step) bool { return a.Do == b.Do && a.Place == b.Place && a.Lock == b.Lock }

// avoided says whether control may leave the function, or never go on, from the steps given and not come to the step.
func avoided(steps []Step, from []int, to Step) bool {
	seen := make([]bool, len(steps))
	for work := slices.Clone(from); len(work) > 0; {
		i := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[i] || same(steps[i], to) {
			continue
		}
		seen[i] = true
		next := following(steps[i])
		if steps[i].Do == End || len(next) == 1 && next[0] == i {
			return true
		}
		work = append(work, next...)
	}
	return false
}

// givenBetween are the places where the lock may be given back on a way from its take to the wait, or before the function that
// takes it returns.
func (q *Question) givenBetween(take, wait *deed, lock int) []string {
	d := 0
	for d < len(take.chain)-1 && d < len(wait.chain)-1 && take.chain[d] == wait.chain[d] {
		d++
	}
	var out []string
	if take.chain[d].in == wait.chain[d].in {
		out = q.given(take.chain[d].at, func(i int, s Step) bool { return i == wait.chain[d].at.Step }, lock)
	}
	for _, l := range take.chain[d+1:] {
		out = append(out, q.given(l.at, func(_ int, s Step) bool { return s.Do == End }, lock)...)
	}
	return out
}

// given are the steps that may give the lock back on a way in the function from one step to one that is an end.
func (q *Question) given(from Position, end func(int, Step) bool, lock int) []string {
	steps := q.Functions[from.Function].Steps
	reach := func(from []int, stop func(int, Step) bool) []bool {
		seen := make([]bool, len(steps))
		for work := slices.Clone(from); len(work) > 0; {
			i := work[len(work)-1]
			work = work[:len(work)-1]
			if !seen[i] {
				if seen[i] = true; !stop(i, steps[i]) {
					work = append(work, following(steps[i])...)
				}
			}
		}
		return seen
	}
	stop := func(i int, s Step) bool { return i == from.Step || end(i, s) }
	var out []string
	for i, on := range reach(following(steps[from.Step]), stop) {
		if !on || stop(i, steps[i]) || !q.gives(steps[i], lock, map[int]bool{}) {
			continue
		}
		for j, ends := range reach(following(steps[i]), stop) {
			if ends && end(j, steps[j]) {
				out = append(out, steps[i].Place)
				break
			}
		}
	}
	return out
}

// gives says whether the step, or a function it runs, may give the lock back.
func (q *Question) gives(s Step, lock int, seen map[int]bool) bool {
	if s.Do == Give {
		return s.Lock == lock || s.Lock == 0
	}
	if s.Do != Call {
		return false
	}
	return slices.ContainsFunc(s.Runs, func(r Run) bool {
		if r.Function < 0 || seen[r.Function] {
			return false
		}
		seen[r.Function] = true
		return slices.ContainsFunc(q.Functions[r.Function].Steps, func(s Step) bool { return q.gives(s, lock, seen) })
	})
}
