package component

import (
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/verification"
	"github.com/corbulo-ai/scrinia/verification/bindings"
)

// onlyLocks is what no result of the order of the locks says anything of.
const onlyLocks = "nothing but locks is looked at: that there is no circle of locks does not say that control never stands still while it holds one, waiting for something else"

// asked is a component with what the engine found of it.
type asked struct {
	of       *Component
	question *Question
	answers  *Answers // nil: it was too large to be asked
}

// steps are those of the functions of the question.
func (q *Question) steps() int {
	n := 0
	for _, f := range q.Functions {
		n += len(f.Steps)
	}
	return n
}

// found is what the order says of a lock, and the engine of its component where a circle goes through it. The conditions are
// the map's, of the place that the lock is.
func (o *Order) found(lock int, conditions []string, of *asked) []verification.Found {
	lacks := o.unknown(lock)
	if standing, _ := o.Of(lock); standing != InCircle {
		if len(lacks.Lacks) > 0 {
			return []verification.Found{lacks}
		}
		safe := verification.Found{Not: "no circle of locks goes through it, whatever the number of those that take them"}
		for _, text := range conditions { // of a place that the engine is not asked of, the rule does not add them
			safe.RestsOn = append(safe.RestsOn, verification.Assumption{Text: text})
		}
		safe.RestsOn = append(safe.RestsOn, o.restsOn(lock)...)
		return []verification.Found{safe}
	}
	for _, u := range of.of.Unknown {
		lacks.Lacks = append(lacks.Lacks, verification.Missing{Kind: verification.LacksTaken, Places: []string{u.Place},
			What: "Broken if this function takes the locks " + o.names(of.of.Locks) + " in a circle: " + u.Reason})
	}
	var out []verification.Found
	if of.answers == nil {
		out = append(out, verification.Found{Lacks: []verification.Missing{{Kind: verification.LacksWhole, What: "too large to be looked at whole: " + o.size(of)}}})
	} else {
		out = o.answered(lock, of)
	}
	if len(lacks.Lacks) > 0 {
		out = append(slices.DeleteFunc(out, func(f verification.Found) bool { return f.Never }), lacks)
	}
	return out
}

func (o *Order) size(of *asked) string {
	return fmt.Sprintf("%d functions, %d steps, with the locks %s", len(of.question.Functions), of.question.steps(), o.names(of.of.Locks))
}

func (o *Order) name(lock int) string { return o.Locks[lock].Objects[0].Name }

func (o *Order) names(locks []int) string {
	var out []string
	for _, l := range locks {
		out = append(out, o.name(l))
	}
	return strings.Join(out, ", ")
}

// unknown is what runs while the lock is held, or one taken while it is, and may take any: of the lock itself with each place where
// it is held that leads there, and of the others only which they are, since each says the same of itself.
func (o *Order) unknown(lock int) verification.Found {
	var out verification.Found
	leads := map[string][]Unknown{} // by the place where the lock is held
	var calls []string              // the nearest unknown one first, as in Unknown
	for _, u := range o.Locks[lock].Unknown {
		at := u.Place
		if hops := u.Way.Hops(); len(hops) > 0 {
			at = hops[0].Place
		}
		if leads[at] == nil {
			calls = append(calls, at)
		}
		leads[at] = append(leads[at], u)
		if out.Through == nil {
			out.Way, out.Through = u.through(o.name(lock))
		}
	}
	for _, at := range calls {
		u, places := leads[at][0], map[string]bool{}
		for _, u := range leads[at] {
			places[u.Place] = true
		}
		because := u.Reason
		if hops := u.Way.Hops(); len(hops) > 0 {
			many := fmt.Sprintf("%d places", len(places))
			if len(places) == 1 {
				many = "1 place"
			}
			because = fmt.Sprintf("it leads to %s where that is not known, the nearest in %s at %s: %s", many, hops[len(hops)-1].Function, u.Place, u.Reason)
		}
		out.Lacks = append(out.Lacks, verification.Missing{Kind: verification.LacksTaken, Places: []string{at}, What: fmt.Sprintf(
			"Broken if what runs here while %s is held takes it again, or a lock under which it is taken: %s", o.name(lock), because)})
	}
	var inside []int
	var places []string
	for _, l := range o.after(lock) {
		if of := o.Locks[l]; l != lock && len(of.Unknown) > 0 {
			inside = append(inside, l)
			if at := of.Objects[0].Place; at != "" {
				places = append(places, at)
			}
		}
	}
	if len(inside) > 0 {
		out.Lacks = append(out.Lacks, verification.Missing{Kind: verification.LacksTaken, Places: places, What: fmt.Sprintf(
			"Broken if what runs while one of the locks %s is held, each taken while %s is, takes %s again, or a lock under which it is taken; the calls are given with these locks",
			o.names(inside), o.name(lock), o.name(lock))})
	}
	return out
}

// through is the way from where the lock is taken to the call.
func (u Unknown) through(lock string) (way []string, steps []verification.Step) {
	in := u.Held.Function
	steps = append(steps, verification.Step{Function: in, Place: u.Held.Place, Does: "takes " + lock})
	for _, h := range u.Way.Hops() {
		steps = append(steps, verification.Step{Function: in, Place: h.Place})
		in = h.Function
	}
	return placesOf(append(steps, verification.Step{Function: in, Place: u.Place}))
}

func placesOf(steps []verification.Step) ([]string, []verification.Step) {
	var way []string
	for _, s := range steps {
		way = append(way, s.Place)
	}
	return slices.Compact(way), steps
}

// restsOn is what the order takes for true of the lock and of those taken while it is held. That the graph knows where the lock
// itself is taken is a condition of the map.
func (o *Order) restsOn(lock int) []verification.Assumption {
	out := []verification.Assumption{{Text: onlyLocks}}
	add := func(text string, places ...string) {
		for i := range out {
			if out[i].Text == text {
				for _, p := range places {
					if !slices.Contains(out[i].Places, p) {
						out[i].Places = append(out[i].Places, p)
					}
				}
				return
			}
		}
		out = append(out, verification.Assumption{Text: text, Places: places})
	}
	of := o.after(lock)
	if !slices.Contains(of, lock) {
		of = append([]int{lock}, of...)
	}
	for _, l := range of {
		at := o.Locks[l]
		if !at.AllTaken && l != lock {
			add(o.name(l) + " is taken only where the graph knows")
		}
		if !at.AllWrites {
			add("only the code that the graph knows gives the fields that lead to " + o.name(l) + " a value")
		}
		for _, name := range at.Others {
			add("no other module brings a type of its own for " + name)
		}
		if len(at.Here) > 0 {
			add(bindings.NoOtherCalls(at.Here))
		}
		for _, w := range at.Early {
			add("what leads to "+o.name(l)+" is written here before others can read it: "+w.Because, w.Place)
		}
	}
	return out
}

// bad says how far an answer is from Safe.
type bad int

const (
	safe bad = iota
	gap
	broken
)

// reading is what is found where one of the forms is so.
type reading struct {
	form
	is     bad
	found  verification.Found
	circle *Circle
}

// answered is what the engine found of the lock. Each form is a reading of what the graph does not say of a kind of lock: what
// comes out the same in all is so, and where one is worse than another the fact that decides between them is missing.
func (o *Order) answered(lock int, of *asked) []verification.Found {
	var readings []reading
	for _, f := range of.of.forms() {
		readings = append(readings, o.read(lock, f, of))
	}
	best := slices.MinFunc(readings, func(a, b reading) int { return int(a.is) - int(b.is) }).is
	if best == safe && !slices.ContainsFunc(readings, func(r reading) bool { return r.is != safe }) {
		return []verification.Found{readings[0].found}
	}
	is := func(f form) bad {
		return readings[slices.IndexFunc(readings, func(r reading) bool { return r.form == f })].is
	}
	var out []verification.Found
	for _, r := range readings {
		if r.is == safe {
			continue
		}
		var needs []verification.Missing
		if r.circle != nil {
			again, behind := r.form, r.form
			again.again = !r.again
			behind.yields = !r.yields
			byAgain, byBehind := is(again) < r.is, of.of.Reads && is(behind) < r.is
			if !byAgain && !byBehind && best < r.is { // only both together make a difference
				byAgain, byBehind = true, of.of.Reads
			}
			if byAgain {
				needs = append(needs, o.needsAgain(of.question, r, is(again)))
			}
			if byBehind {
				needs = append(needs, o.needsBehind(of.question, r, is(behind)))
			}
		}
		r.found.Needs = append(needs, r.found.Needs...)
		only := "Broken if "
		if len(r.found.Needs) > 1 {
			only = "Broken on the way shown only if "
		}
		for i := range r.found.Needs {
			r.found.Needs[i].What = only + r.found.Needs[i].What
		}
		out = append(out, r.found)
	}
	return out
}

// read is what the engine found of the lock in one form, by the weakest premise that a circle needs.
func (o *Order) read(lock int, f form, of *asked) reading {
	q := of.question
	by := map[premise]int{}
	for i, c := range q.Cases {
		if c.Again == f.again && c.Yields == f.yields {
			by[c.premise()] = i
		}
	}
	for p := range premises {
		i, ok := by[p]
		if !ok {
			continue
		}
		c := of.answers.Cases[i].Of(lock + 1)
		if c == nil {
			continue
		}
		out := reading{form: f, is: broken, circle: c, found: q.circle(c, o.name)}
		need := func(kind verification.Lack, what string, places []string) {
			out.is = gap
			out.found.Needs = append(out.found.Needs, verification.Missing{Kind: kind, What: what, Places: places})
		}
		first := q.first(c)
		switch {
		case p != stated && len(first) > 1:
			who := strings.Join(q.named(first), " and ")
			if one := slices.Compact(slices.Clone(first)); len(one) == 1 {
				who = fmt.Sprintf("%d calls of %s", len(first), q.named(one)[0])
			}
			need(verification.LacksTogether, who+", or others that take these locks in the same way, run at the same time on one object", q.waits(c))
		case p != stated && (p == together || !slices.Contains(of.of.Reached, first[0])):
			need(verification.LacksReach, "an entry of the application reaches "+q.named(first)[0], q.waits(c))
		}
		if p == anything {
			need(verification.LacksObject, q.same(c, o.name), q.holds(c))
		}
		if places := q.Chosen(&q.Cases[i], c); len(places) > 0 {
			need(verification.LacksWay, "the code goes the way shown at each of these places, where a test, a loop or the function that is called may decide otherwise", places)
		}
		if places := q.Hidden(c); len(places) > 0 {
			need(verification.LacksTaken, "what runs at these places takes no lock that keeps the others away", places)
		}
		return out
	}
	i, ok := by[anything]
	if !ok {
		return reading{form: f, is: gap, found: verification.Found{Lacks: []verification.Missing{{Kind: verification.LacksReach,
			What: "who begins the functions that take " + o.name(lock)}}}}
	}
	if cut := of.answers.Cases[i].Cut; cut != "" {
		return reading{form: f, is: gap, found: verification.Found{Undecided: "TLC did not look at everything (" + cut + "): " + o.size(of)}}
	}
	c := q.Cases[i]
	return reading{form: f, found: verification.Found{Never: true, RestsOn: append([]verification.Assumption{{Text: fmt.Sprintf(
		"it was looked at with %d that run at the same time and %d objects, and not with more", c.Actors, c.Objects)}}, o.restsOn(lock)...)}}
}

// premise is what the case takes for known.
func (c Case) premise() premise {
	switch {
	case !c.Known:
		return anything
	case c.Shares:
		return together
	}
	return stated
}

// same says of which locks of the circle it is taken for true that they are one: each that is waited for, and the one held.
func (q *Question) same(c *Circle, name func(lock int) string) string {
	var out []string
	for _, w := range c.waiting() {
		for _, h := range c.Held {
			if s := q.step(w.At); s.Lock == h.Lock && slices.Contains(w.For, h.Actor) {
				one := fmt.Sprintf("the %s taken at %s is the same object as the %s held since %s", name(s.Lock-1), s.Place, name(h.Lock-1), q.step(h.At).Place)
				if !slices.Contains(out, one) {
					out = append(out, one)
				}
			}
		}
	}
	return strings.Join(out, ", and ")
}

func (o *Order) needsAgain(q *Question, r reading, other bad) verification.Missing {
	may, instead := "may not take it again", "may"
	if r.again {
		may, instead = "may take it again", "may not"
	}
	return verification.Missing{Kind: verification.LacksAgain, Places: q.holds(r.circle),
		What: "the holder of a lock (" + o.taken(q, r.circle) + ") " + may + otherwise(other, instead)}
}

func (o *Order) needsBehind(q *Question, r reading, other bad) verification.Missing {
	waits, instead := "waits behind a writer that waits", "does not"
	if !r.yields {
		waits, instead = "does not wait behind a writer that waits", "does"
	}
	return verification.Missing{Kind: verification.LacksBehind, Places: q.waits(r.circle),
		What: "a second read lock (" + o.taken(q, r.circle) + ") " + waits + otherwise(other, instead)}
}

func otherwise(is bad, so string) string {
	if is != safe {
		return ""
	}
	return "; Safe if it " + so
}

// circle is the way to it: of each of those that wait for each other, where it takes the lock that another waits for, and where
// it waits; first where one starts the other.
func (q *Question) circle(c *Circle, name func(lock int) string) verification.Found {
	r := q.replay(c)
	var steps []verification.Step
	names := map[int]string{}
	for i := range q.Functions {
		names[i] = q.Functions[i].Function
	}
	var number []int // of the actors, by their order here
	add := func(d *deed, does string) {
		if !slices.Contains(number, d.actor) {
			number = append(number, d.actor)
		}
		for i, l := range d.chain {
			step := verification.Step{Function: names[l.at.Function], Place: q.step(l.at).Place, Actor: slices.Index(number, d.actor) + 1}
			if i == len(d.chain)-1 {
				step.Does = does
			}
			if !slices.Contains(steps, step) {
				steps = append(steps, step)
			}
		}
	}
	for _, w := range r.waits {
		if start := r.startOf(q, w.actor); start != nil {
			add(start, "starts "+names[w.chain[0].at.Function])
		}
	}
	for _, w := range r.waits {
		for _, h := range c.Held {
			if h.Actor != w.actor || !q.waitedFor(c, h) {
				continue
			}
			if take := r.take(h); take != nil {
				add(take, "takes "+name(h.Lock-1))
			}
		}
		add(w, "waits for "+name(q.step(w.at()).Lock-1))
	}
	if len(number) == 1 {
		for i := range steps {
			steps[i].Actor = 0
		}
	}
	out := verification.Found{As: names[r.waits[0].chain[0].at.Function]}
	out.Way, out.Through = placesOf(steps)
	return out
}

// first are the functions that those of the circle begin in, one for each of these.
func (q *Question) first(c *Circle) []int {
	var out []int
	for _, w := range q.replay(c).waits {
		out = append(out, w.chain[0].at.Function)
	}
	slices.Sort(out)
	return out
}

func (q *Question) named(functions []int) []string {
	var out []string
	for _, f := range functions {
		out = append(out, q.Functions[f].Function)
	}
	return out
}

// waits are the places where those of the circle wait.
func (q *Question) waits(c *Circle) []string {
	var out []string
	for _, w := range c.waiting() {
		out = append(out, q.step(w.At).Place)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// holds are the places where the locks waited for were taken, and where those of the circle wait.
func (q *Question) holds(c *Circle) []string {
	out := q.waits(c)
	for _, h := range c.Held {
		if q.waitedFor(c, h) {
			out = append(out, q.step(h.At).Place)
		}
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// taken are the names of the locks waited for.
func (o *Order) taken(q *Question, c *Circle) string {
	var of []int
	for _, w := range c.Waits {
		of = append(of, q.step(w.At).Lock-1)
	}
	slices.Sort(of)
	return o.names(slices.Compact(of))
}
