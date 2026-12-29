package component

import (
	"maps"
	"slices"
	"strings"
)

// taken is a lock a function holds, or may hold: where it was taken, or with no such place that the caller may hold it.
type taken struct {
	at       *site // nil: by the caller
	lock     int
	instance string
	deferred string // the deferred calls registered since that give it back
}

// holding is every lock that may be held at a place of a function.
type holding map[taken]bool

// summary is what a call of a function does to the locks its caller holds.
type summary struct {
	leaves holding        // taken in it and not given back where it returns
	raises holding        // the same where it is left by a failure
	frees  map[taken]bool // of the caller's, given back on every way to its return
}

// facts are the variables of a function whose truth is known on a way: the number of each, and its truth.
type facts string

// state is what may be held at a place, by what is known on the way there.
type state map[facts]holding

// add adds what may be held on another way, and says whether that is new.
func (s state) add(known facts, h holding) bool {
	if s[known] == nil {
		s[known] = maps.Clone(h)
		return true
	}
	if within(h, s[known]) {
		return false
	}
	maps.Copy(s[known], h)
	return true
}

// follow finds the locks that may be held before each site of f, and what a call of f does, by what is known so far of
// the functions it calls.
func (g *group) follow(f *fun) summary {
	enter := holding{}
	for back := range f.gives {
		enter[back] = true
	}
	f.before = map[*site]holding{}
	in := make([]state, len(f.blocks))
	in[0] = state{"": enter}
	sum := summary{leaves: holding{}, raises: holding{}, frees: map[taken]bool{}}
	out, freed := holding{}, map[taken]bool{}
	for work := []int{0}; len(work) > 0; {
		i := work[0]
		work = work[1:]
		end, middle := state{}, state{}
		for _, known := range slices.Sorted(maps.Keys(in[i])) {
			g.through(f, f.blocks[i], known, maps.Clone(in[i][known]), freed, end, middle)
		}
		for _, w := range f.blocks[i].out {
			from := end
			if w.middle {
				from = middle
			}
			for _, known := range slices.Sorted(maps.Keys(from)) {
				h, possible := w.passes(known, from[known])
				switch {
				case !possible:
				case w.to >= 0:
					if in[w.to] == nil {
						in[w.to] = state{}
					}
					if in[w.to].add(known.only(f.blocks[w.to].reads), h) && !slices.Contains(work, w.to) {
						work = append(work, w.to)
					}
				case w.raises:
					own(h, sum.raises)
				default:
					maps.Copy(out, h)
				}
			}
		}
	}
	own(out, sum.leaves)
	for back := range freed {
		if !out[back] {
			sum.frees[back] = true
		}
	}
	return sum
}

func within(s, in holding) bool {
	for t := range s {
		if !in[t] {
			return false
		}
	}
	return true
}

// own adds to the locks of to those of s that the function took itself.
func own(s, to holding) {
	for t := range s {
		if t.at != nil {
			t.deferred = ""
			to[t] = true
		}
	}
}

// passes gives what is held where control comes out of the way, and whether it can take it by what is known.
func (w way) passes(known facts, h holding) (holding, bool) {
	for _, n := range w.needs {
		if truth, ok := known.of(n.flag); ok && truth != n.truth {
			return nil, false
		}
	}
	out := holding{}
	for t := range h {
		if w.unwinds && t.deferred != "" { // what was registered has run
			continue
		}
		if t.at != nil && t.at.tries && slices.Contains(w.refused, t.at.id) {
			continue
		}
		out[t] = true
	}
	return out, true
}

// through adds what is held at the end of the block to end, and to middle what may be held where a failure leaves it from
// its middle. freed collects what is given back of the caller's.
func (g *group) through(f *fun, b *run, known facts, s holding, freed map[taken]bool, end, middle state) {
	for _, o := range b.ops {
		switch {
		case o.fails:
			middle.add(known, s)
		case o.renews != "":
			s = s.renewed(o.renews)
		case o.site == nil:
			known = known.with(o.flag, o.truth)
		case o.site.deferred:
			s = g.register(o.site, s)
		default:
			after, raised := g.pass(f, o.site, s, freed)
			if raised != nil {
				middle.add(known, raised)
			}
			s = after
		}
	}
	for _, c := range b.cleanups {
		after, _ := g.pass(f, c.site, s, freed)
		maps.DeleteFunc(after, func(t taken, _ bool) bool { return registered(t, c.site) }) // whatever its name is now
		if !c.always {                                                                      // a way on which it was not registered does not run it
			for t := range s {
				if !after[t] && !registered(t, c.site) {
					after[t] = true
				}
			}
		}
		s = after
	}
	end.add(known, s)
	if len(b.ops) == 0 {
		middle.add(known, s)
	}
}

func registered(t taken, at *site) bool { return strings.Contains(t.deferred, at.id+" ") }

// register notes at each lock that the deferred call gives back that it is registered.
func (g *group) register(at *site, s holding) holding {
	out := maps.Clone(s)
	for back := range g.givenBackBy(at) {
		for _, t := range matching(s, back) {
			if !registered(t, at) {
				delete(out, t)
				t.deferred += at.id + " "
				out[t] = true
			}
		}
	}
	return out
}

// givenBackBy is what running the site gives back: of several functions one runs, so what each of them does.
func (g *group) givenBackBy(at *site) map[taken]bool {
	out := map[taken]bool{}
	for i, f := range g.calledBy(at) {
		theirs := map[taken]bool{}
		if f != nil {
			for back := range f.sum.frees {
				back.instance = at.outside(back.instance)
				theirs[back] = true
			}
		}
		if i == 0 {
			out = theirs
		}
		maps.DeleteFunc(out, func(back taken, _ bool) bool { return !theirs[back] })
	}
	for _, back := range at.frees {
		out[back] = true
	}
	return out
}

// pass gives the locks held after the site runs, and those that may be held where it fails: a lock is not taken then, and
// given back.
func (g *group) pass(f *fun, at *site, s holding, freed map[taken]bool) (after, raised holding) {
	if f.before[at] == nil {
		f.before[at] = holding{}
	}
	maps.Copy(f.before[at], s)
	if at.within() {
		return maps.Clone(s), s
	}
	after = maps.Clone(s)
	for back := range g.givenBackBy(at) {
		ts := matching(after, back)
		for _, t := range ts {
			delete(after, t)
		}
		if !ofFunction(after, back.lock) && len(ts) == 0 && after[back] {
			delete(after, back)
			freed[back] = true
		}
	}
	if len(at.takes)+len(at.frees) > 0 {
		raised = maps.Clone(after)
		for _, t := range at.takes {
			after[t] = true
		}
		return after, raised
	}
	raised = maps.Clone(s)
	for _, c := range g.calledBy(at) {
		if c == nil {
			continue
		}
		for t := range c.sum.leaves {
			t.instance = at.outside(t.instance)
			after[t] = true
		}
		for t := range c.sum.raises {
			t.instance = at.outside(t.instance)
			raised[t] = true
		}
	}
	return after, raised
}

// ofFunction says whether the function may hold the lock by an acquisition of its own.
func ofFunction(s holding, lock int) bool {
	for t := range s {
		if t.at != nil && t.lock == lock {
			return true
		}
	}
	return false
}

// matching are the locks of s that giving back the lock back gives back: those known to be it. Any other stays held:
// more is held then than is.
func matching(s holding, back taken) []taken {
	var out []taken
	for t := range s {
		if t.at != nil && t.lock == back.lock && sameInstance(t.instance, back.instance) {
			out = append(out, t)
		}
	}
	return out
}
