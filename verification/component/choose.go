package component

import (
	"cmp"
	"context"
	"maps"
	"slices"
)

// chosen are the functions of a component's table.
type chosen struct {
	all []*fun
	// entered are those that may run from outside the others: where nothing of what may hold a lock round them is left out.
	entered map[*fun]bool
	// starters start another thread that comes to one of the entered, whatever way control takes in them.
	starters map[*fun]bool
}

// choose finds the functions that the circles of the component are made of. An actor of a circle holds one of its locks and waits
// for another, or is the writer that readers wait behind. So these are where one of the locks is held on the way to where one is
// taken, and those that take one to write if some take one to read; what they run while they hold one, on the way to a take; those
// that take or give back a lock for their callers; and above them, as long as every call is known and one holds a lock, the
// callers, whose lock may keep a circle from closing. What is left out only takes locks and gives them back: that closes no
// circle, and may keep some from closing, which is why a circle needs to be known to come about before it is said.
//
// more says that some of them had to be read, and the choice has to be made again.
func (g *group) choose(ctx context.Context, r *reader, o *Order, c *Component) (in *chosen, more bool, err error) {
	of := func(lock int) bool { return slices.Contains(c.Locks, o.index[g.root(lock)]) }
	takes := func(s *site) bool { return slices.ContainsFunc(s.takes, func(t taken) bool { return of(t.lock) }) }
	holds := func(f *fun, s *site) bool {
		if s.within() && takes(s) {
			return true
		}
		for t := range f.before[s] {
			if t.at != nil && of(t.lock) {
				return true
			}
		}
		return false
	}
	comes := g.comes(takes)
	core := map[*fun]bool{}
	for _, f := range g.all() {
		for _, s := range f.sites {
			if c.Reads && takes(s) && !s.read ||
				holds(f, s) && (takes(s) && !s.within() || slices.ContainsFunc(g.calledBy(s), func(to *fun) bool { return comes[to] })) {
				core[f] = true
			}
		}
	}
	in = &chosen{starters: map[*fun]bool{}}
	above, err := g.guarded(ctx, r, core)
	if err != nil {
		return nil, false, err
	}
	in.entered = map[*fun]bool{}
	all := map[*fun]bool{}
	for f, guarded := range above {
		all[f] = true
		in.entered[f] = !guarded
	}
	// What they run.
	type visit struct {
		f     *fun
		under bool // one of the locks is held
	}
	seen := map[visit]bool{}
	var work []visit
	for f := range above {
		work = append(work, visit{f: f})
	}
	for len(work) > 0 {
		v := work[len(work)-1]
		work = work[:len(work)-1]
		if seen[v] {
			continue
		}
		seen[v], all[v.f] = true, true
		for _, s := range v.f.sites {
			under := v.under || holds(v.f, s)
			for _, to := range g.calledBy(s) {
				if to != nil && (all[to] || under && comes[to] || len(to.sum.leaves)+len(to.sum.raises)+len(to.sum.frees) > 0) {
					work = append(work, visit{to, under})
				}
			}
		}
	}
	if more, err = g.readWhole(ctx, r, namesOfFuns(slices.Collect(maps.Keys(all)))); more || err != nil {
		return nil, more, err
	}
	if more, err = g.started(ctx, r, o, in, above, all); more || err != nil {
		return nil, more, err
	}
	in.all = slices.SortedFunc(maps.Keys(all), func(a, b *fun) int { return cmp.Or(cmp.Compare(a.name, b.name), cmp.Compare(a.place, b.place)) })
	return in, false, nil
}

// comes are the functions that come by calls to a site that is one asked for.
func (g *group) comes(is func(*site) bool) map[*fun]bool {
	out := map[*fun]bool{}
	callers := map[*fun][]*fun{}
	var work []*fun
	for _, f := range g.all() {
		for _, s := range f.sites {
			if is(s) && !out[f] {
				out[f] = true
				work = append(work, f)
			}
			for _, to := range g.calledBy(s) {
				callers[to] = append(callers[to], f)
			}
		}
	}
	for len(work) > 0 {
		f := work[len(work)-1]
		work = work[:len(work)-1]
		for _, by := range callers[f] {
			if !out[by] {
				out[by] = true
				work = append(work, by)
			}
		}
	}
	return out
}

// guarded are the functions given and those above them, true for one of which every call is known and is made with a lock held or
// by another such one. Only above these is it worth looking: a lock held by some callers keeps nothing from the others.
func (g *group) guarded(ctx context.Context, r *reader, core map[*fun]bool) (map[*fun]bool, error) {
	type call struct {
		by   *fun
		held bool
	}
	calls := map[*fun][]call{}
	out := map[*fun]bool{}
	taken := map[*fun][]string{} // to be called by no other module
	next := slices.Collect(maps.Keys(core))
	for len(next) > 0 {
		if err := g.readCallers(ctx, r, namesOfFuns(next)); err != nil {
			return nil, err
		}
		var above []*fun
		for _, f := range next {
			of := g.callersOf(f)
			out[f] = true
			for _, c := range of {
				known, here := c.known()
				taken[f] = append(taken[f], here...)
				if !known || len(c.Entry) > 0 {
					out[f] = false
					break
				}
				for _, row := range c.Callers.Rows {
					if !row.Owner.runs() {
						continue
					}
					by, s := g.site(row)
					if s == nil || !slices.Contains(g.calledBy(s), f) {
						out[f] = false
						break
					}
					held := s.within()
					for t := range by.before[s] {
						held = held || t.at != nil
					}
					calls[f] = append(calls[f], call{by, held})
				}
			}
			if out[f] = out[f] && len(calls[f]) > 0; !out[f] { // nobody that is known calls it: it begins by itself, if it runs
				delete(calls, f)
			}
			for _, c := range calls[f] {
				if _, ok := out[c.by]; !ok {
					out[c.by] = false
					above = append(above, c.by)
				}
			}
		}
		next = above
	}
	for changed := true; changed; {
		changed = false
		for f, is := range out {
			if is && slices.ContainsFunc(calls[f], func(c call) bool { return !c.held && !out[c.by] }) {
				out[f], changed = false, true
			}
		}
	}
	for f, is := range out {
		if is {
			g.here = append(g.here, taken[f]...)
		}
	}
	// Those above one that is not guarded are of no use, but for another.
	keep := map[*fun]bool{}
	for work := slices.Collect(maps.Keys(core)); len(work) > 0; {
		f := work[len(work)-1]
		work = work[:len(work)-1]
		if _, ok := keep[f]; ok {
			continue
		}
		keep[f] = out[f]
		if out[f] {
			for _, c := range calls[f] {
				work = append(work, c.by)
			}
		}
	}
	return keep, nil
}

// site finds the call of a list of callers among the functions read, nil where it is not.
func (g *group) site(row callSite) (*fun, *site) {
	for _, f := range g.funs[row.Owner.Name] {
		for _, s := range f.sites {
			if s.id == row.ID {
				return f, s
			}
		}
	}
	return nil, nil
}

// started adds the functions that start another thread which comes to one of those above, and what is between. A circle that needs
// a start is said to come about only if no way through the functions avoids it, so a call that does not lead there on every way,
// or may run another function, is not followed. A start is taken in all the same: it says that the two may run beside each other.
func (g *group) started(ctx context.Context, r *reader, o *Order, in *chosen, above, all map[*fun]bool) (more bool, err error) {
	to := map[*fun][]*fun{} // what each leads to
	starters := map[*fun]bool{}
	seen := map[*fun]bool{}
	next := slices.Collect(maps.Keys(above))
	for _, f := range next {
		seen[f] = true
	}
	for len(next) > 0 {
		if err := g.readCallers(ctx, r, namesOfFuns(next)); err != nil {
			return false, err
		}
		names := map[string]bool{}
		for _, f := range next {
			for _, c := range g.callersOf(f) {
				for _, row := range c.Callers.Rows {
					if row.Owner.runs() {
						names[row.Owner.Name] = true
					}
				}
			}
		}
		if more, err := g.readWhole(ctx, r, slices.Collect(maps.Keys(names))); more || err != nil {
			return more, err
		}
		var found []*fun
		for _, name := range slices.Sorted(maps.Keys(names)) {
			for _, by := range g.funs[name] {
				p := g.table(o, next).procedure(by)
				for _, s := range p.Steps {
					if s.Do != Start && (s.Do != Call || len(s.Runs) != 1 || avoided(p.Steps, []int{0}, s)) {
						continue
					}
					for _, run := range s.Runs {
						if run.Function >= 0 {
							to[by] = append(to[by], next[run.Function])
						}
					}
					starters[by] = starters[by] || s.Do == Start
					if !seen[by] {
						seen[by] = true
						found = append(found, by)
					}
				}
			}
		}
		next = found
	}
	work := slices.Collect(maps.Keys(starters))
	work = slices.DeleteFunc(work, func(f *fun) bool { return !starters[f] })
	for _, f := range work {
		in.starters[f] = true
	}
	for len(work) > 0 {
		f := work[len(work)-1]
		work = work[:len(work)-1]
		for _, t := range to[f] {
			if !all[t] && !slices.Contains(work, t) {
				work = append(work, t)
			}
		}
		all[f] = true
	}
	return false, nil
}
