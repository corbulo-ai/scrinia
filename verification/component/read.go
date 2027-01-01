package component

import (
	"cmp"
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// group is the functions of the model while it is made.
type group struct {
	locks  []syncObject
	lockOf map[string]int // by the graph's identity
	parent []int          // of each lock: another that one acquisition may take as well
	// variable is the variable of the program that holds the lock, by the lock that stands for all that are one with it.
	variable map[int]*syncObject
	settling *settling
	here     []string // the exported functions that are taken to be called by no other module, where a lock above them is relied on
	funs     map[string][]*fun
	calling  map[string][]callersOf // by the name of the function they call
}

// reader asks the graph for functions, as many at once as the run's width allows, each through an Ask no other uses.
type reader struct {
	lim   *capacity.Limits
	asker func() (Ask, error)
	mu    sync.Mutex
	free  []Ask
}

func (r *reader) take() (Ask, error) {
	r.mu.Lock()
	defer r.mu.Unlock()
	if n := len(r.free); n > 0 {
		ask := r.free[n-1]
		r.free = r.free[:n-1]
		return ask, nil
	}
	return r.asker()
}

func (r *reader) give(ask Ask) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.free = append(r.free, ask)
}

// Read finds the order of the locks of the application that asker's Asks answer of.
func Read(ctx context.Context, lim *capacity.Limits, asker func() (Ask, error)) (*Order, error) {
	r := &reader{lim: lim, asker: asker}
	g, err := readGroup(ctx, r)
	if err != nil {
		return nil, fmt.Errorf("the order of the locks: %w", err)
	}
	o := g.order()
	if o.Components, err = g.components(ctx, r, o); err != nil {
		return nil, fmt.Errorf("the circles of locks: %w", err)
	}
	return o, nil
}

func readGroup(ctx context.Context, r *reader) (*group, error) {
	ask, err := r.take()
	if err != nil {
		return nil, err
	}
	locks, err := readLocks(ctx, ask)
	if err != nil {
		return nil, err
	}
	r.give(ask)
	g := &group{locks: locks, lockOf: map[string]int{}, funs: map[string][]*fun{}, calling: map[string][]callersOf{}, parent: make([]int, len(locks)),
		settling: newSettling()}
	takers := map[string]bool{}
	for i, o := range locks {
		g.lockOf[o.ID] = i
		g.parent[i] = i
		for _, e := range slices.Concat(o.Taken.Rows, o.GivenBack.Rows) {
			if e.Owner.runs() {
				takers[e.Owner.Name] = true
			}
		}
	}
	if err := g.readFlows(ctx, r, takers); err != nil {
		return nil, err
	}
	if err := g.readCalled(ctx, r); err != nil {
		return nil, err
	}
	return g, nil
}

// readFlows reads the functions named, and those that call one which returns with a lock changed that it did not take or give
// back before, until there are no more: as many rounds as such calls are deep.
func (g *group) readFlows(ctx context.Context, r *reader, takers map[string]bool) error {
	var answers []*function
	asked := map[string]bool{}
	for next := slices.Sorted(maps.Keys(takers)); len(next) > 0; {
		for _, n := range next {
			asked[n] = true
		}
		read, err := readAll[function](ctx, r, "flows", next)
		if err != nil {
			return err
		}
		var tested []*function
		for _, of := range read {
			for i := range of {
				answers = append(answers, &of[i])
				if of[i].mayHaveFlags() {
					tested = append(tested, &of[i])
				}
			}
		}
		if err := readFlags(ctx, r, tested); err != nil {
			return err
		}
		g.join(answers)
		for more := true; more; {
			g.funs = map[string][]*fun{}
			for _, a := range answers {
				g.funs[a.Name] = append(g.funs[a.Name], g.build(a, true))
			}
			if more, err = g.settling.read(ctx, r); err != nil {
				return err
			}
		}
		g.settle()
		if next, err = g.callers(ctx, r, asked); err != nil {
			return err
		}
	}
	return nil
}

// readFlags asks of the functions given which assignments the variables they test have their values from.
func readFlags(ctx context.Context, r *reader, of []*function) error {
	return ordered(ctx, r, len(of), func(i int) string { return of[i].Name },
		func(ctx context.Context, ask Ask, i int) (map[string][]string, error) {
			return readValuesOf(ctx, ask, of[i].Name)
		},
		func(i int, values map[string][]string) { of[i].valuesOf = values })
}

// callers are the functions that call one which changes the locks its caller holds, and were not asked for.
func (g *group) callers(ctx context.Context, r *reader, asked map[string]bool) ([]string, error) {
	var changing []string
	for _, f := range g.all() {
		if len(f.sum.leaves)+len(f.sum.raises)+len(f.sum.frees) == 0 || slices.Contains(changing[max(len(changing)-1, 0):], f.name) {
			continue
		}
		changing = append(changing, f.name)
	}
	if err := g.readCallers(ctx, r, changing); err != nil {
		return nil, err
	}
	found := map[string]bool{}
	for _, name := range changing {
		for _, c := range g.calling[name] {
			for _, f := range g.funs[name] {
				known, here := c.known()
				f.callable, f.here = f.callable || !known, append(f.here, here...)
			}
			for _, site := range c.Callers.Rows {
				if site.Owner.runs() && !asked[site.Owner.Name] {
					found[site.Owner.Name] = true
				}
			}
		}
	}
	return slices.Sorted(maps.Keys(found)), nil
}

// readCalled reads what runs while a lock may be held, call by call.
func (g *group) readCalled(ctx context.Context, r *reader) error {
	seen := map[string]bool{}
	next := map[string]bool{}
	reach := func(s *site) {
		for _, c := range s.runs {
			next[c.Name] = true
		}
	}
	for _, f := range g.all() {
		for s, before := range f.before {
			if s.within() || slices.ContainsFunc(slices.Collect(maps.Keys(before)), func(t taken) bool { return t.at != nil }) {
				reach(s)
			}
		}
	}
	for len(next) > 0 {
		var unread []string
		level := slices.Sorted(maps.Keys(next))
		for _, n := range level {
			if _, ok := g.funs[n]; !ok {
				unread = append(unread, n)
			}
			seen[n] = true
		}
		read, err := readAll[function](ctx, r, "calls", unread)
		if err != nil {
			return err
		}
		for i, of := range read {
			g.funs[unread[i]] = []*fun{}
			for j := range of {
				g.funs[unread[i]] = append(g.funs[unread[i]], g.build(&of[j], false))
			}
		}
		next = map[string]bool{}
		for _, n := range level {
			for _, f := range g.funs[n] {
				for _, s := range f.sites {
					reach(s)
				}
			}
		}
		maps.DeleteFunc(next, func(n string, _ bool) bool { return seen[n] })
	}
	return nil
}

// readAll asks an operation of the document for each name, and gives the answers in the order of the names.
func readAll[F any](ctx context.Context, r *reader, operation string, names []string) ([][]F, error) {
	out := make([][]F, len(names))
	err := ordered(ctx, r, len(names), func(i int) string { return names[i] },
		func(ctx context.Context, ask Ask, i int) ([]F, error) {
			return readFunctions[F](ctx, ask, operation, names[i])
		},
		func(i int, f []F) { out[i] = f })
	if err != nil {
		return nil, err
	}
	return out, nil
}

// ordered asks n questions, as many at once as the width allows, and takes the answers in their order. A unit holds no
// memory of the budget: an answer is of one function.
func ordered[A any](ctx context.Context, r *reader, n int, name func(i int) string, ask func(ctx context.Context, ask Ask, i int) (A, error), take func(i int, a A)) error {
	units := make([]capacity.Unit, n)
	for i := range units {
		units[i] = capacity.Unit{Name: name(i)}
	}
	return capacity.Ordered(ctx, r.lim, capacity.QuestionMemory, "verification component", units, nil,
		func(ctx context.Context, i int) (A, error) {
			with, err := r.take()
			if err != nil {
				var none A
				return none, err
			}
			defer r.give(with)
			return ask(ctx, with, i)
		},
		func(i int, a A) error {
			take(i, a)
			return nil
		})
}

// join makes one lock of those that one acquisition may take.
func (g *group) join(answers []*function) {
	for _, a := range answers {
		for i := range a.Ops.Rows {
			first := -1
			for _, e := range a.Ops.Rows[i].Events {
				if e.Object == nil || !takes(e.Kind) {
					continue
				}
				lock, ok := g.lockOf[e.Object.ID]
				if !ok {
					continue
				}
				if first >= 0 {
					g.parent[max(g.root(first), g.root(lock))] = min(g.root(first), g.root(lock))
				}
				first = lock
			}
		}
	}
	g.variable = map[int]*syncObject{}
	inObject := map[int]bool{}
	for i := range g.locks {
		switch root := g.root(i); g.locks[i].Kind {
		case "PackageVariable":
			if g.variable[root] == nil {
				g.variable[root] = &g.locks[i]
			} else { // the name of the one would be that of the other
				inObject[root] = true
			}
		case "Field":
			inObject[root] = true
		}
	}
	for root := range inObject {
		delete(g.variable, root)
	}
}

// root is the lock that stands for all that are one with it.
func (g *group) root(lock int) int {
	for g.parent[lock] != lock {
		lock = g.parent[lock]
	}
	return lock
}

// all are the functions read, by name and place.
func (g *group) all() []*fun {
	var out []*fun
	for _, of := range g.funs {
		out = append(out, of...)
	}
	slices.SortFunc(out, func(a, b *fun) int { return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.place, b.place)) })
	return out
}

// calledBy are the functions that run in the call, before it returns: nil for one that was not read.
func (g *group) calledBy(at *site) []*fun {
	var out []*fun
	for _, c := range at.runs {
		out = append(out, g.find(c)...)
	}
	return out
}

// find gives the function of the name at the place, or all of the name where none is there: nil where there is none.
func (g *group) find(c callee) []*fun {
	all := g.funs[c.Name]
	for _, f := range all {
		if c.Place != nil && f.place == *c.Place {
			return []*fun{f}
		}
	}
	if len(all) == 0 {
		return []*fun{nil}
	}
	return all
}

// settle finds what each function read with its flow does to the locks of its callers. It starts from what gives most
// locks back and takes none, and only takes back from that: what is held only grows, so it ends.
func (g *group) settle() {
	all := g.all()
	for changed := true; changed; {
		changed = false
		for _, f := range all {
			for _, s := range f.sites {
				before := len(f.gives)
				for _, back := range s.frees {
					if ofCaller(back.instance) {
						f.gives[back] = true
					}
				}
				for _, c := range g.calledBy(s) {
					if c == nil {
						continue
					}
					for _, back := range slices.Collect(maps.Keys(c.gives)) {
						if back.instance = s.outside(back.instance); ofCaller(back.instance) {
							f.gives[back] = true
						}
					}
				}
				changed = changed || len(f.gives) > before
			}
		}
	}
	for _, f := range all {
		f.sum = summary{leaves: holding{}, raises: holding{}, frees: maps.Clone(f.gives)}
	}
	for changed := true; changed; {
		changed = false
		for _, f := range all {
			s := g.follow(f)
			n := len(f.sum.leaves) + len(f.sum.raises) - len(f.sum.frees)
			maps.Copy(f.sum.leaves, s.leaves)
			maps.Copy(f.sum.raises, s.raises)
			maps.DeleteFunc(f.sum.frees, func(back taken, _ bool) bool { return !s.frees[back] })
			changed = changed || n != len(f.sum.leaves)+len(f.sum.raises)-len(f.sum.frees)
		}
	}
}
