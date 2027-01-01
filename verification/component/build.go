package component

import (
	"cmp"
	"slices"
	"strings"
)

// build makes the function of the graph's answer. A call that has nothing to do with locks is left out where only the
// calls were asked for.
func (g *group) build(a *function, flowing bool) *fun {
	f := &fun{name: a.Name, place: text(a.Place), gives: map[taken]bool{}}
	if !a.Ops.whole() || !a.Ops.Complete {
		f.unknown = "the calls of the function are not all known"
	}
	n := namesOf(a, g.settling)
	byID := map[string]*site{}
	for i := range a.Ops.Rows {
		s := g.siteOf(f, &a.Ops.Rows[i], n)
		if !flowing && len(s.takes)+len(s.frees)+len(s.runs) == 0 && s.unknown == "" {
			continue
		}
		f.sites = append(f.sites, s)
		byID[s.id] = s
	}
	f.started()
	if flowing {
		f.blocks = f.runs(a.Flow, a.flags(), byID, n.values)
	}
	return f
}

// started gives a call that starts what its object was made with the functions handed to the call that made it.
func (f *fun) started() {
	for _, s := range f.sites {
		if !s.beside || len(s.starts) > 0 || !strings.HasPrefix(s.receiver, value) {
			continue
		}
		for _, made := range f.sites {
			if made.lent && !made.beside && sameInstance(made.receiver, s.receiver) {
				s.starts, s.lent = append(s.starts, made.starts...), true
			}
		}
	}
}

// siteOf reads a call.
func (g *group) siteOf(f *fun, c *call, n names) *site {
	s := &site{id: c.ID, in: f, place: c.Place, own: holds(c.OwnCall), deferred: text(c.Mode) == modeDefer, receiver: unclear}
	operands := map[int]string{}
	for _, o := range c.Operands {
		operands[o.Slot] = o.Op.ID
	}
	const receiverSlot, firstArgument = 1, 3
	on, called := operands[receiverSlot]
	if called {
		s.receiver, s.rests = n.of(on, nil)
	} else {
		on = operands[firstArgument]
	}
	if text(c.Mode) == modeSpawn {
		s.starts, s.beside = c.Callee, true
		return s
	}
	locks := false
	for _, e := range c.Events {
		s.beside = s.beside || e.Kind == spawns || e.Kind == schedules
	}
	waits, writes := false, false
	for _, e := range c.Events {
		taking := takes(e.Kind)
		if !taking && e.Kind != lockRelease && e.Kind != readRelease {
			continue
		}
		locks = true
		waiting := e.Kind == lockAcquire || e.Kind == readAcquire
		waits = waits || waiting
		writes = writes || e.Kind == lockAcquire || e.Kind == lockTry
		lock, known := noLock, false
		if e.Object != nil {
			lock, known = g.lockOf[e.Object.ID]
		}
		if !known {
			switch {
			case waiting:
				s.unknown, s.hidden = "it may take a lock that is not known", true
			case !taking:
				s.mayFree = append(s.mayFree, noLock)
			}
			continue
		}
		t := taken{lock: g.root(lock)}
		var rests []declaration
		t.instance, rests = n.of(on, g.variable[t.lock])
		s.rests = append(s.rests, rests...)
		if taking {
			t.at = s
			if !slices.Contains(s.takes, t) {
				s.takes = append(s.takes, t)
			}
		} else if certain := e.Exact || text(e.Why) == instanceOpen && t.instance != one; !certain {
			s.mayFree = append(s.mayFree, t.lock)
		} else if !slices.Contains(s.frees, t) {
			s.frees = append(s.frees, t)
		}
	}
	if len(s.takes) > 0 { // where it may do one or the other, what may stand in more ways
		s.read, s.tries = !writes, !waits
	}
	var later []callee
	for _, h := range c.Callbacks {
		switch text(h.When) {
		case "Later", "Repeated":
			later = append(later, h.Function)
		default:
			s.runs = append(s.runs, h.Function)
		}
	}
	s.handed = len(s.runs)
	if len(s.frees) > 1 { // one of them is given back, and which is not known
		for _, t := range s.frees {
			s.mayFree = append(s.mayFree, t.lock)
		}
		s.frees = nil
	}
	s.starts, s.lent = later, len(later) > 0
	var outside []string
	for _, to := range c.Callee {
		switch {
		case to.Place == nil:
			outside = append(outside, to.Name)
		case slices.ContainsFunc(later, to.is) || slices.ContainsFunc(s.runs, to.is):
		case s.beside:
			s.starts = append(s.starts, to)
		default:
			s.runs = append(s.runs, to)
		}
	}
	if locks {
		return s
	}
	switch {
	case !c.CalleeComplete && len(c.OtherModules) > 0 && len(c.Callee) > 0:
		s.others = c.OtherModules
	case !c.CalleeComplete:
		s.unknown = "it may call functions that are not known: " + joined(c.CalleeGaps)
	case (len(outside) > 0 || len(c.Callee) == 0) && c.Library != nil && len(c.Library.Gaps) > 0:
		s.unknown = "what the library does in " + strings.Join(outside, ", ") + " is not known: " + strings.Join(c.Library.Gaps, ", ")
	case len(outside) > 0 && c.CallbacksOpen != nil:
		s.unknown = strings.Join(outside, ", ") + " may run a function that is not known: " + *c.CallbacksOpen
	}
	return s
}

func joined(gaps []reason) string {
	var out []string
	for _, r := range gaps {
		out = append(out, r.Reason)
	}
	slices.Sort(out)
	return strings.Join(slices.Compact(out), ", ")
}

func (c callee) is(other callee) bool {
	return c.Name == other.Name && text(c.Place) == text(other.Place)
}

// runs reads how control goes through the function.
func (f *fun) runs(a *flow, known flags, sites map[string]*site, values map[string]bool) []*run {
	if a == nil || a.Entry == nil || !a.Blocks.whole() || !a.Edges.whole() {
		f.unknown = "how control goes through the function is not known"
		return []*run{{reads: map[int]bool{}}}
	}
	if !a.Complete || !a.Blocks.Complete || !a.Edges.Complete {
		f.unknown = "how control goes through the function is not all known"
		if len(a.Gaps) > 0 {
			f.unknown += ": " + a.Gaps[0].Reason
		}
	}
	index := map[string]int{a.Entry.ID: 0}
	out := []*run{{}}
	at := func(id string) int {
		i, ok := index[id]
		if !ok {
			i = len(out)
			index[id] = i
			out = append(out, &run{})
		}
		return i
	}
	placed := map[*site]bool{}
	for _, b := range a.Blocks.Rows {
		r := out[at(b.ID)]
		computed := map[string]bool{}
		for _, o := range b.Ops {
			if v := value + text(o.ValueIdentity); values[v] && !computed[v] {
				computed[v] = true
				r.ops = append(r.ops, step{renews: v})
			}
			if s := sites[o.ID]; s != nil {
				r.ops = append(r.ops, step{site: s})
				placed[s] = true
			} else if n, ok := known.given[o.ID]; ok {
				r.ops = append(r.ops, step{flag: n.flag, truth: n.truth})
			} else if len(o.MayPanic) > 0 {
				r.ops = append(r.ops, step{fails: true})
			}
		}
	}
	edges := slices.Clone(a.Edges.Rows)
	slices.SortStableFunc(edges, func(x, y edge) int { return cmp.Compare(ordinal(x), ordinal(y)) })
	for _, e := range edges {
		r := out[at(e.From.ID)]
		if e.Kind == neverReturns {
			continue
		}
		if e.Kind == runsCleanup {
			if e.Call != nil && sites[e.Call.ID] != nil {
				r.cleanups = append(r.cleanups, cleanup{site: sites[e.Call.ID], always: e.Exact})
			}
			continue
		}
		w := way{to: -1, middle: e.Kind == mayRaise}
		to := e.To
		if e.Kind == recovers {
			w.middle, w.unwinds, to = true, true, e.Resumes
		}
		switch {
		case to == nil:
			w.raises, w.unwinds = true, true
		case to.ID != exitBlock:
			w.to = at(to.ID)
		}
		if e.Kind == onTrue || e.Kind == onFalse {
			for id, truth := range e.Condition.truths(e.Kind == onTrue) {
				if flag, ok := known.tested[id]; ok {
					w.needs = append(w.needs, need{flag: flag, truth: truth})
				} else if s := sites[id]; s != nil && s.tries {
					w.needs = append(w.needs, need{flag: s.outcome(), truth: truth})
				}
				if !truth {
					w.refused = append(w.refused, id)
				}
			}
		}
		r.out = append(r.out, w)
	}
	for _, s := range f.sites {
		if !placed[s] && f.unknown == "" {
			f.unknown = "where in the function a call of it runs is not known"
		}
	}
	renewals(out)
	readsOf(out)
	return out
}

func ordinal(e edge) int {
	if e.Order == nil {
		return 0
	}
	return *e.Order
}
