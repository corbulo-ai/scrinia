package component

import (
	"cmp"
	"slices"
	"strconv"
	"strings"
)

// steps makes a Procedure of a function: of what it does only the steps stay that take, give back, or lead to a function of the
// table that does, and control goes from each to those that may be next.
type steps struct {
	t       *table
	f       *fun
	nodes   []*node
	at      map[spot]int
	work    []spot
	compute int
}

// spot is a place in the function with what is known there. That is little, so the places stay few.
type spot struct {
	block    int
	op       int    // of the block; after them its cleanups; -1: the deferred calls run and control takes the way
	way      int    // of the block, where op is -1; -1: raised
	known    facts  // of the flags that are tested from here on
	deferred string // the deferred calls registered so far, by their places among the sites of the function
	raises   bool   // of an end
	end      bool
}

// node is a step, or a place where nothing happens. next, fail, or, raise are nodes, those of its step's To, Fails, Else and Raise.
type node struct {
	step                  *Step
	next, fail, or, raise []int
}

// raised is the way out of a function that a failure takes which nothing in it catches.
var raised = way{to: -1, raises: true, unwinds: true}

func (t *table) procedure(f *fun) Procedure {
	c := &steps{t: t, f: f, at: map[spot]int{}}
	first := c.to(spot{})
	for len(c.work) > 0 {
		s := c.work[len(c.work)-1]
		c.work = c.work[:len(c.work)-1]
		c.follow(s)
	}
	return Procedure{Function: f.name, Steps: c.connect(first)}
}

// to is the node of the place.
func (c *steps) to(s spot) int {
	n, ok := c.at[s]
	if !ok {
		n = c.add(nil)
		c.at[s] = n
		c.work = append(c.work, s)
	}
	return n
}

func (c *steps) add(s *Step) int {
	c.nodes = append(c.nodes, &node{step: s})
	return len(c.nodes) - 1
}

// follow finds what happens at the place.
func (c *steps) follow(s spot) {
	n := c.nodes[c.at[s]]
	if s.end {
		n.step = &Step{Do: End, Raises: s.raises}
		return
	}
	b := c.f.blocks[s.block]
	switch {
	case s.op < 0 && s.way < 0:
		c.unwind(s, n, raised)
	case s.op < 0:
		c.unwind(s, n, b.out[s.way])
	case s.op < len(b.ops):
		c.does(s, n, b.ops[s.op])
	case s.op < len(b.ops)+len(b.cleanups):
		c.cleans(s, n, b.cleanups[s.op-len(b.ops)])
	default:
		for i, w := range b.out {
			if !w.middle {
				n.next = append(n.next, c.leaves(s, i, w)...)
			}
		}
		if len(b.ops) == 0 {
			n.fail = c.fails(s)
		}
	}
}

func (c *steps) does(s spot, n *node, o step) {
	then := s
	then.op++
	switch {
	case o.fails:
		n.next, n.fail = []int{c.to(then)}, c.fails(s)
	case o.renews != "":
		n.step = &Step{Do: Compute, Name: o.renews}
		n.next = []int{c.to(then)}
	case o.site == nil:
		then.known = then.known.with(o.flag, o.truth)
		n.next = []int{c.to(then)}
	case o.site.deferred:
		if c.t.matters(o.site) && !slices.Contains(c.registered(s), o.site) {
			then.deferred += strconv.Itoa(slices.Index(c.f.sites, o.site)) + " "
		}
		n.next = []int{c.to(then)}
	case !c.t.matters(o.site):
		n.next, n.fail = []int{c.to(then)}, c.fails(s)
	default:
		or := then
		if o.site.tries {
			then.known, or.known = then.known.with(o.site.outcome(), true), or.known.with(o.site.outcome(), false)
		}
		raise := c.fails(s)
		if len(raise) == 0 && len(o.site.runs) > 0 {
			raise = c.leaves(s, -1, raised)
		}
		c.runs(n, o.site, []int{c.to(then)}, []int{c.to(or)}, raise)
	}
}

// cleans runs a deferred call at the end of a block, if it was registered.
func (c *steps) cleans(s spot, n *node, d cleanup) {
	then := s
	then.op++
	before := c.registered(s)
	i := slices.Index(before, d.site)
	if i < 0 {
		n.next = []int{c.to(then)}
		return
	}
	then.deferred = c.without(before, i)
	next := []int{c.to(then)}
	c.runs(n, d.site, next, next, next)
}

// unwind runs the deferred calls that are registered, the last one first, and takes the way.
func (c *steps) unwind(s spot, n *node, w way) {
	before := c.registered(s)
	if len(before) == 0 {
		n.next = []int{c.to(c.target(s, w))}
		return
	}
	then := s
	then.deferred = c.without(before, len(before)-1)
	next := []int{c.to(then)}
	c.runs(n, before[len(before)-1], next, next, next)
}

func (c *steps) registered(s spot) []*site {
	var out []*site
	for _, one := range strings.Fields(s.deferred) {
		if i, err := strconv.Atoi(one); err == nil {
			out = append(out, c.f.sites[i])
		}
	}
	return out
}

func (c *steps) without(registered []*site, i int) string {
	var b strings.Builder
	for j, s := range registered {
		if j != i {
			b.WriteString(strconv.Itoa(slices.Index(c.f.sites, s)) + " ")
		}
	}
	return b.String()
}

// fails are the nodes where control goes when what is at the place fails.
func (c *steps) fails(s spot) []int {
	var out []int
	for i, w := range c.f.blocks[s.block].out {
		if w.middle {
			out = append(out, c.leaves(s, i, w)...)
		}
	}
	return out
}

// leaves is the node where the way leads from the place, none if what is known there does not let it be taken.
func (c *steps) leaves(s spot, i int, w way) []int {
	for _, n := range w.needs {
		if truth, ok := s.known.of(n.flag); ok && truth != n.truth {
			return nil
		}
	}
	if w.unwinds && s.deferred != "" {
		return []int{c.to(spot{block: s.block, op: -1, way: i, known: s.known, deferred: s.deferred})}
	}
	return []int{c.to(c.target(s, w))}
}

func (c *steps) target(s spot, w way) spot {
	if w.to < 0 {
		return spot{end: true, raises: w.raises}
	}
	return spot{block: w.to, known: s.known.only(c.f.blocks[w.to].reads), deferred: s.deferred}
}

// runs makes the steps of a call, the first of them n: what it gives back, what it takes, what it runs, and what it starts.
func (c *steps) runs(n *node, s *site, next, or, raise []int) {
	var all []*Step
	place := s.place
	unclearly := func(of string) Name { // a name of its own, for another object each time
		if !strings.HasPrefix(of, unclear) {
			return Name(strings.Split(of, field))
		}
		c.compute++
		name := unclear + strconv.Itoa(c.compute)
		all = append(all, &Step{Do: Compute, Place: place, Name: name})
		return Name{name}
	}
	give := func() {
		for _, t := range s.frees {
			if lock := c.t.lock(t.lock); strings.HasPrefix(t.instance, unclear) {
				all = append(all, &Step{Do: Give, Place: place, Lock: lock})
			} else {
				all = append(all, &Step{Do: Give, Place: place, Lock: lock, Of: unclearly(t.instance), Sure: true})
			}
		}
		for _, l := range s.mayFree {
			if l == noLock {
				all = append(all, &Step{Do: Give, Place: place})
			} else {
				all = append(all, &Step{Do: Give, Place: place, Lock: c.t.lock(l)})
			}
		}
	}
	if !s.within() {
		give()
	}
	if s.hidden {
		all = append(all, &Step{Do: Pass, Place: place, Hidden: true})
	}
	for _, t := range s.takes {
		of := unclearly(t.instance)
		all = append(all, &Step{Do: Take, Place: place, Lock: c.t.lock(t.lock), Of: of, Read: s.read, Tries: s.tries})
	}
	if called, some := c.t.functions(s.runs); some {
		var runs []Run
		for i, r := range called {
			on := s.called(here)
			if i < s.handed {
				on = unclear
			}
			for _, f := range r {
				if f < 0 {
					runs = append(runs, Run{Function: f})
				} else {
					runs = append(runs, Run{Function: f, Of: unclearly(on)})
				}
			}
		}
		all = append(all, &Step{Do: Call, Place: place, Runs: distinct(runs)})
	}
	if s.within() {
		give()
	}
	if called, some := c.t.functions(s.starts); some && s.beside {
		on := s.called(here)
		if s.lent {
			on = unclear
		}
		for _, r := range called {
			if !slices.ContainsFunc(r, func(f int) bool { return f >= 0 }) {
				continue
			}
			var runs []Run
			for _, f := range r {
				if f < 0 {
					runs = append(runs, Run{Function: f})
				} else {
					runs = append(runs, Run{Function: f, Of: unclearly(on)})
				}
			}
			all = append(all, &Step{Do: Start, Place: place, Runs: distinct(runs)})
		}
	}
	at := n
	failed := false // the ways of a failure are taken care of
	after := func() {
		m := c.add(nil)
		at.next = append(at.next, m)
		at = c.nodes[m]
	}
	for _, one := range all {
		if one.Do == Take && !s.within() { // where it fails the lock is not taken
			at.fail, failed = raise, true
			after()
		}
		at.step = one
		call := at
		if one.Do == Take && one.Tries {
			at.or = or
		}
		after()
		if one.Do == Call && !s.within() {
			call.raise, failed = raise, true
		} else if one.Do == Call { // it gives the lock back first
			call.raise = slices.Clone(call.next)
		}
	}
	at.next = slices.Clone(next)
	if !failed {
		at.fail = raise
	}
}

func distinct(runs []Run) []Run {
	slices.SortFunc(runs, func(a, b Run) int { return cmp.Or(cmp.Compare(a.Function, b.Function), slices.Compare(a.Of, b.Of)) })
	return slices.CompactFunc(runs, func(a, b Run) bool { return a.Function == b.Function && slices.Equal(a.Of, b.Of) })
}

// connect leaves out the places where nothing happens, and counts the steps from the first one on.
func (c *steps) connect(first int) []Step {
	number := map[int]int{}
	var order []int
	place := func(n int) int {
		if _, ok := number[n]; !ok {
			number[n] = len(order)
			order = append(order, n)
		}
		return number[n]
	}
	stop := -1 // control stays there: the process ends, or it goes round without a step
	// follows are the steps that control comes to from the nodes, and of them those only by a failure.
	follows := func(from []int) (to, fails []int) {
		var found [2][]int
		var seen [2]map[int]bool
		next := slices.Clone(from)
		for i := range found {
			seen[i] = map[int]bool{}
			var failed []int
			for len(next) > 0 {
				n := next[len(next)-1]
				next = next[:len(next)-1]
				if seen[0][n] || seen[i][n] {
					continue
				}
				seen[i][n] = true
				if c.nodes[n].step != nil {
					found[i] = append(found[i], n)
					continue
				}
				next = append(next, c.nodes[n].next...)
				failed = append(failed, c.nodes[n].fail...)
				if i > 0 {
					next = append(next, c.nodes[n].fail...)
				}
			}
			next = failed
		}
		if len(found[0]) == 0 {
			if stop < 0 {
				stop = c.add(&Step{Do: Pass})
				c.nodes[stop].next = []int{stop}
			}
			found[0] = []int{stop}
		}
		numbers := func(of []int) []int {
			slices.Sort(of)
			var out []int
			for _, n := range of {
				out = append(out, place(n))
			}
			slices.Sort(out)
			return out
		}
		return numbers(found[0]), numbers(found[1])
	}
	all := func(from []int) []int { return slices.Concat(follows(from)) }
	if c.nodes[first].step == nil {
		n := c.add(&Step{Do: Pass})
		c.nodes[n].next = []int{first}
		first = n
	}
	place(first)
	var out []Step
	for i := 0; i < len(order); i++ {
		n := c.nodes[order[i]]
		s := *n.step
		if s.Do != End {
			s.To, s.Fails = follows(n.next)
			if len(n.fail) > 0 { // the step itself fails after it has done what it does
				for _, f := range all(n.fail) {
					if !slices.Contains(s.To, f) && !slices.Contains(s.Fails, f) {
						s.Fails = append(s.Fails, f)
					}
				}
			}
		}
		if s.Tries {
			s.Else = all(n.or)
		}
		if s.Do == Call {
			s.Raise = all(n.raise)
		}
		out = append(out, s)
	}
	return out
}
