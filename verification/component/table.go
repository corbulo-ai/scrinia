package component

import (
	"context"
	"maps"
	"slices"
	"strings"
)

// Component is some locks that circles go through, each reached from each, and the functions that have to do with them.
type Component struct {
	Locks []int // in Order.Locks
	// Around are the other locks that the functions take: they may keep a circle from closing.
	Around    []int
	Functions []Procedure // the locks of their steps are counted from 1: Order.Locks[0] is the lock 1
	// Entered are the functions that may run from outside the others.
	Entered []int
	// Starters are those that start another thread which comes to one of the Entered, or stand for what runs several at once.
	Starters []int
	Reached  []int // of both, those that an entry of the application is known to reach
	Reads    bool  // one of the locks is taken to read
	Longest  int   // the most locks in a shortest circle through two of them, one taken while the other is held
	// Unknown is said of the functions of which it is not known how control goes through them.
	Unknown []Unknown
}

// table is what the procedures of a component are made from.
type table struct {
	g      *group
	index  map[int]int // of the locks of the group in Order.Locks
	number map[*fun]int
	in     []*fun
}

// lock is the number of the lock in the table.
func (t *table) lock(of int) int { return t.index[t.g.root(of)] + 1 }

// matters says whether the site has a step.
func (t *table) matters(s *site) bool {
	_, runs := t.functions(s.runs)
	_, starts := t.functions(s.starts)
	return len(s.takes)+len(s.frees)+len(s.mayFree) > 0 || s.hidden || runs || starts && s.beside
}

// functions are the numbers of those that each call may run, -1 for one that is not in the table; some: one of them is.
func (t *table) functions(of []callee) (numbers [][]int, some bool) {
	for _, c := range of {
		var one []int
		for _, f := range t.g.find(c) {
			n, ok := t.number[f]
			if !ok {
				n = -1
			}
			some = some || ok
			one = append(one, n)
		}
		numbers = append(numbers, one)
	}
	return numbers, some
}

// components finds them, and reads what of their functions was not read for the order: how control goes through each, and who
// calls it.
func (g *group) components(ctx context.Context, r *reader, o *Order) ([]*Component, error) {
	var out []*Component
	done := map[int]bool{}
	for l := range o.Locks {
		standing, circle := o.Of(l)
		if done[l] || standing != InCircle {
			continue
		}
		c := &Component{Locks: circle, Longest: o.longest(circle)}
		for _, of := range circle {
			done[of] = true
		}
		for _, of := range circle {
			c.Reads = c.Reads || slices.ContainsFunc(o.Locks[of].Taken, func(a Acquisition) bool { return a.Read })
		}
		if err := g.fill(ctx, r, o, c); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, nil
}

func (g *group) fill(ctx context.Context, r *reader, o *Order, c *Component) error {
	var in *chosen
	for more := true; more; {
		var err error
		if in, more, err = g.choose(ctx, r, o, c); err != nil {
			return err
		}
	}
	t := g.table(o, in.all)
	for i, f := range t.in {
		if f.unknown != "" {
			c.Unknown = append(c.Unknown, Unknown{Place: f.place, Reason: f.unknown})
		}
		c.Functions = append(c.Functions, t.procedure(f))
		if in.entered[f] {
			c.Entered = append(c.Entered, i)
		}
		if in.starters[f] {
			c.Starters = append(c.Starters, i)
		}
		if (in.entered[f] || in.starters[f]) && g.reached(f) {
			c.Reached = append(c.Reached, i)
		}
	}
	for i, f := range t.in {
		if !g.several(f) {
			continue
		}
		// One registration of a handler is one object, on which several requests run at once: as many as a circle needs.
		p := Procedure{Function: f.name}
		for n := range max(2, c.Longest) {
			p.Steps = append(p.Steps, Step{Do: Start, Place: f.place, Runs: []Run{{Function: i, Of: Name{self}}}, To: []int{n + 1}})
		}
		p.Steps = append(p.Steps, Step{Do: End})
		c.Starters, c.Reached = append(c.Starters, len(c.Functions)), append(c.Reached, len(c.Functions))
		c.Functions = append(c.Functions, p)
	}
	c.owners()
	around := map[int]bool{}
	for _, p := range c.Functions {
		for _, s := range p.Steps {
			if s.Do == Take && !slices.Contains(c.Locks, s.Lock-1) {
				around[s.Lock-1] = true
			}
		}
	}
	c.Around = slices.Sorted(maps.Keys(around))
	return nil
}

func (g *group) table(o *Order, in []*fun) *table {
	t := &table{g: g, index: o.index, in: in, number: map[*fun]int{}}
	for i, f := range in {
		t.number[f] = i
	}
	return t
}

// owners names a lock by the object it is a part of, where the steps name it only as that part: no two objects have it, and one
// has one of it. The engine has fewer objects to tell apart then.
func (c *Component) owners() {
	part := map[int]string{} // by the lock
	each := func(do func(*Step)) {
		for i := range c.Functions {
			for j := range c.Functions[i].Steps {
				if s := &c.Functions[i].Steps[j]; len(s.Of) > 0 && !strings.HasPrefix(s.Of[0], unclear) {
					do(s)
				}
			}
		}
	}
	each(func(s *Step) {
		last := ""
		if n := s.Of[len(s.Of)-1]; len(s.Of) > 1 && strings.HasPrefix(n, inside) {
			last = n
		}
		if was, ok := part[s.Lock]; ok && was != last {
			last = ""
		}
		part[s.Lock] = last
	})
	each(func(s *Step) {
		if part[s.Lock] != "" {
			s.Of = s.Of[:len(s.Of)-1]
		}
	})
}

func namesOfFuns(of []*fun) []string {
	var out []string
	for _, f := range of {
		out = append(out, f.name)
	}
	slices.Sort(out)
	return slices.Compact(out)
}

// readCallers asks who calls the functions named, where that was not asked yet.
func (g *group) readCallers(ctx context.Context, r *reader, names []string) error {
	unread := slices.DeleteFunc(slices.Clone(names), func(n string) bool { _, ok := g.calling[n]; return ok })
	read, err := readAll[callersOf](ctx, r, "callers", unread)
	if err != nil {
		return err
	}
	for i, of := range read {
		g.calling[unread[i]] = of
	}
	return nil
}

// readWhole reads with its flow each function named that was not read so, and says whether there was one.
func (g *group) readWhole(ctx context.Context, r *reader, names []string) (some bool, err error) {
	var unread []string
	for _, n := range names {
		if fs, ok := g.funs[n]; !ok || slices.ContainsFunc(fs, func(f *fun) bool { return f.blocks == nil }) {
			unread = append(unread, n)
		}
	}
	slices.Sort(unread)
	unread = slices.Compact(unread)
	if len(unread) == 0 {
		return false, nil
	}
	read, err := readAll[function](ctx, r, "flows", unread)
	if err != nil {
		return false, err
	}
	for more := true; more; {
		for i, of := range read {
			g.funs[unread[i]] = nil
			for j := range of {
				g.funs[unread[i]] = append(g.funs[unread[i]], g.build(&of[j], true))
			}
		}
		if more, err = g.settling.read(ctx, r); err != nil {
			return false, err
		}
	}
	return true, nil
}

// callersOf are the callers of the very function, which may have others of its name.
func (g *group) callersOf(f *fun) []callersOf {
	var out []callersOf
	for _, c := range g.calling[f.name] {
		if text(c.Place) == f.place {
			out = append(out, c)
		}
	}
	return out
}

// reached says whether an entry besides the tests is known to reach the function.
func (g *group) reached(f *fun) bool {
	return slices.ContainsFunc(g.callersOf(f), func(c callersOf) bool { return holds(c.Reached) && !holds(c.Tests) })
}

// several says whether the function is a handler of which several run at once.
func (g *group) several(f *fun) bool {
	return slices.ContainsFunc(g.callersOf(f), func(c callersOf) bool {
		return slices.ContainsFunc(c.Entries.Rows, func(e entry) bool { return holds(e.Concurrent) && e.Exact })
	})
}

// longest is the number of locks in the longest of the shortest circles through two of them of which one is taken while the other
// is held.
func (o *Order) longest(of []int) int {
	out := 1
	for _, from := range of {
		for _, p := range o.Locks[from].Next {
			if !slices.Contains(of, p.Lock) || p.Lock == from {
				continue
			}
			far := map[int]int{p.Lock: 1}
			for work := []int{p.Lock}; len(work) > 0; {
				l := work[0]
				work = work[1:]
				for _, q := range o.Locks[l].Next {
					if _, ok := far[q.Lock]; !ok {
						far[q.Lock] = far[l] + 1
						work = append(work, q.Lock)
					}
				}
			}
			out = max(out, far[from])
		}
	}
	return out
}
