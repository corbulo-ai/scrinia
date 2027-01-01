package component

import (
	"cmp"
	"maps"
	"slices"
)

// under is a place where a lock may be held.
type under struct {
	at       *site
	instance string // of the lock, by the names of the function the place is in
}

// order puts together which locks are taken, and what else runs, while each is held.
func (g *group) order() *Order {
	index := map[int]int{}
	o := &Order{index: index}
	for i, l := range g.locks {
		root := g.root(i)
		if _, ok := index[root]; !ok {
			index[root] = len(o.Locks)
			o.Locks = append(o.Locks, &Lock{One: g.variable[root] != nil, AllTaken: true, AllWrites: true})
		}
		lock := o.Locks[index[root]]
		lock.Objects = append(lock.Objects, Object{ID: l.ID, Name: l.Name, Place: text(l.Place)})
		lock.AllTaken = lock.AllTaken && l.Taken.Complete
		lock.Here = append(lock.Here, g.here...)
	}
	held := map[*site]map[int][]under{}
	hold := func(t taken, at *site) {
		if held[t.at] == nil {
			held[t.at] = map[int][]under{}
		}
		held[t.at][t.lock] = append(held[t.at][t.lock], under{at: at, instance: t.instance})
	}
	var takes []*site
	for _, f := range g.all() {
		for _, s := range f.sites {
			if len(s.takes) > 0 && f.blocks != nil {
				takes = append(takes, s)
			}
			seen := map[taken]bool{}
			for t := range f.before[s] {
				if t.deferred = ""; t.at != nil && !seen[t] {
					seen[t] = true
					hold(t, s)
				}
			}
		}
	}
	for _, a := range takes {
		for _, t := range a.takes {
			lock := o.Locks[index[t.lock]]
			lock.Taken = append(lock.Taken, a.acquisition())
			lock.One = lock.One && t.instance == one
			g.whileHeld(lock, a, t, held[a][t.lock], index)
		}
	}
	for _, l := range o.Locks {
		l.tidy()
	}
	return o
}

// visit is a function that runs while a lock is held, by the call before it.
type visit struct {
	of       *fun
	receiver string // of the function, by the names of the function that holds the lock
	instance string // of the lock, by the same names
	way      *Way
	rests    []declaration // that the name of the receiver rests on
}

// whileHeld adds to the lock what may run from its acquisition a until it is given back, the nearest calls first.
func (g *group) whileHeld(lock *Lock, a *site, t taken, places []under, index map[int]int) {
	held := a.acquisition()
	unknown := func(place, reason string, way *Way) {
		lock.Unknown = append(lock.Unknown, Unknown{Held: held, Place: place, Reason: reason, Way: way})
	}
	slices.SortFunc(places, func(x, y under) int {
		return cmp.Or(cmp.Compare(x.at.in.name, y.at.in.name), cmp.Compare(x.at.place, y.at.place), cmp.Compare(x.at.id, y.at.id), cmp.Compare(x.instance, y.instance))
	})
	var work []*visit
	visited := map[*fun]map[string]bool{}
	calls := func(s *site, receiver, instance string, way *Way, rests []declaration) {
		for _, c := range s.runs {
			for _, f := range g.find(c) {
				if f == nil {
					unknown(s.place, "the graph does not give the function "+c.Name, way)
					continue
				}
				in := s.called(receiver)
				was := visited[f]
				if was == nil {
					was = map[string]bool{}
					visited[f] = was
				}
				if was[unclear] || was[in+" "+instance] {
					continue
				}
				if len(was) > 0 { // on another receiver: of all others nothing is said of which
					in = unclear
					was[unclear] = true
				}
				was[in+" "+instance] = true
				work = append(work, &visit{of: f, receiver: in, instance: instance, way: &Way{Hop: Hop{Place: s.place, Function: f.name}, To: way}, rests: rests})
			}
		}
	}
	pass := func(s *site, receiver, instance string, way *Way, rests []declaration) {
		rests = slices.Concat(rests, s.rests)
		same, other := g.givesBackAt(s, a, t.lock, receiver, instance)
		if other {
			lock.MaybeFreed = append(lock.MaybeFreed, s.place)
		}
		for _, next := range s.takes {
			if s.tries {
				continue
			}
			p := Pair{Lock: index[next.lock], Held: held, Taken: s.acquisition(),
				Same: next.lock == t.lock && sameInstance(onReceiver(next.instance, receiver), instance), Way: way}
			lock.Next = append(lock.Next, p)
			same = same || p.Same
		}
		if same {
			g.rest(lock, rests)
		}
		lock.Others = append(lock.Others, s.others...)
		if s.unknown != "" {
			unknown(s.place, s.unknown, way)
		}
		calls(s, receiver, instance, way, rests)
	}
	functions := map[*fun]bool{a.in: true}
	g.rest(lock, a.rests)
	if a.within() {
		calls(a, here, t.instance, nil, a.rests)
	}
	for _, p := range places {
		functions[p.at.in] = true
		pass(p.at, here, p.instance, nil, nil)
	}
	for f := range functions {
		if f.unknown != "" {
			unknown(f.place, f.unknown, nil)
		}
		for left := range f.sum.leaves {
			if left.at == a {
				lock.Here = append(lock.Here, f.here...)
			}
			if left.at == a && f.callable {
				unknown(f.place, "it returns with the lock taken, and its callers are not all known", nil)
			}
		}
	}
	for len(work) > 0 {
		v := work[0]
		work = work[1:]
		if v.of.unknown != "" {
			unknown(v.of.place, v.of.unknown, v.way)
		}
		back, gives := v.givesBack(t.lock)
		for _, s := range v.of.sites {
			if gives && !v.of.before[s][back] {
				continue // the function has given the lock back before
			}
			pass(s, v.receiver, v.instance, v.way, v.rests)
		}
	}
}

// givesBackAt says whether the site gives back the very instance of the lock, itself or by a function it runs, and whether it
// gives back one itself that is not known to be it, nor to be one that the function took besides the acquisition a. The
// receiver is that of the function the site is in.
func (g *group) givesBackAt(s, a *site, lock int, receiver, instance string) (same, other bool) {
	itsOwn := func(back taken) bool {
		for t := range s.in.before[s] {
			if t.at != nil && (t.at != a || receiver != here) && t.lock == lock && sameInstance(t.instance, back.instance) {
				return true
			}
		}
		return false
	}
	other = slices.Contains(s.mayFree, lock) || slices.Contains(s.mayFree, noLock)
	for _, t := range s.frees {
		if t.lock == lock {
			is := sameInstance(onReceiver(t.instance, receiver), instance)
			same, other = same || is, other || !is && !itsOwn(t)
		}
	}
	for _, f := range g.calledBy(s) {
		if f != nil {
			for t := range f.gives {
				same = same || t.lock == lock && sameInstance(onReceiver(s.outside(t.instance), receiver), instance)
			}
		}
	}
	return same, other
}

// rest adds to the lock what is written to the declarations that the names of its instances rest on.
func (g *group) rest(lock *Lock, on []declaration) {
	for _, d := range on {
		of := g.settling.of[d]
		lock.AllWrites = lock.AllWrites && of.known
		lock.Early = append(lock.Early, of.writes...)
	}
}

// givesBack says whether the function may give back the very lock that is held, and what that is by its names.
func (v *visit) givesBack(lock int) (taken, bool) {
	var found []taken
	for back := range v.of.gives {
		if back.lock == lock {
			found = append(found, back)
		}
	}
	if len(found) != 1 || !sameInstance(onReceiver(found[0].instance, v.receiver), v.instance) {
		return taken{}, false
	}
	return found[0], true
}

// tidy keeps of what is said twice the first, and sorts.
func (l *Lock) tidy() {
	type pair struct {
		lock        int
		held, taken Acquisition
	}
	pairs := map[pair]Pair{}
	for _, p := range l.Next {
		key := pair{p.Lock, p.Held, p.Taken}
		if first, ok := pairs[key]; !ok || p.Same && !first.Same {
			pairs[key] = p
		}
	}
	l.Next = slices.SortedFunc(maps.Values(pairs), func(a, b Pair) int {
		return cmp.Or(cmp.Compare(a.Lock, b.Lock), compareAcquisitions(a.Held, b.Held), compareAcquisitions(a.Taken, b.Taken))
	})
	type call struct{ place, reason string }
	unknown := map[call]Unknown{}
	for _, u := range l.Unknown {
		if first, ok := unknown[call{u.Place, u.Reason}]; !ok || u.Way.length() < first.Way.length() {
			unknown[call{u.Place, u.Reason}] = u
		}
	}
	l.Unknown = slices.SortedFunc(maps.Values(unknown), func(a, b Unknown) int {
		return cmp.Or(cmp.Compare(a.Way.length(), b.Way.length()), cmp.Compare(a.Place, b.Place), cmp.Compare(a.Reason, b.Reason))
	})
	slices.SortFunc(l.Taken, compareAcquisitions)
	l.Taken = slices.Compact(l.Taken)
	slices.SortFunc(l.Early, func(a, b Write) int { return cmp.Or(cmp.Compare(a.Place, b.Place), cmp.Compare(a.Because, b.Because)) })
	l.Early = slices.Compact(l.Early)
	slices.Sort(l.Others)
	l.Others = slices.Compact(l.Others)
	slices.Sort(l.Here)
	l.Here = slices.Compact(l.Here)
	slices.Sort(l.MaybeFreed)
	l.MaybeFreed = slices.Compact(l.MaybeFreed)
}

func compareAcquisitions(a, b Acquisition) int {
	return cmp.Or(cmp.Compare(a.Function, b.Function), cmp.Compare(a.Place, b.Place))
}
