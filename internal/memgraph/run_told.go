package memgraph

import (
	"cmp"
	"maps"
	"slices"
)

// Which callee a call on a parameter runs is told, under an entry of its callable, by what the sites that entered it pass
// (flowAnswer). A question may come to one of these sites long after it followed the call for the others. So each fact
// that was told so is kept with its entry, and when nothing is left to follow the call is told again for every entry a
// site has entered since: where more sites give another answer its facts are followed again (retold). Without that the
// question missed what the later site's callee gives, and called itself complete.
//
// A tabulation is not told again: its facts are any question's, and what depends on the entering sites is marked there
// (pendOn).

// toldCalls are the calls told by the sites that entered an entry, by the entry.
type toldCalls struct {
	at map[entryKey]map[uint32]*toldCall
	// late are the entries a site entered after a call was told there
	late map[entryKey]bool
}

// toldCall is one call: how many sites had entered when it was last told, and the facts that go on by it.
type toldCall struct {
	entered int
	facts   []fact
	has     map[factKey]bool
}

// tell keeps the fact being expanded with call at, which its entry's sites tell.
func (r *run) tell(at uint32) {
	f := r.factNow
	if r.tabulating() || f.entry == rootEntry || !r.entered(at, f.entry) {
		return
	}
	if r.told.at == nil {
		r.told = toldCalls{at: map[entryKey]map[uint32]*toldCall{}, late: map[entryKey]bool{}}
	}
	calls := r.told.at[f.entry]
	if calls == nil {
		calls = map[uint32]*toldCall{}
		r.told.at[f.entry] = calls
	}
	c := calls[at]
	if c == nil {
		c = &toldCall{entered: len(r.inc[f.entry]), has: map[factKey]bool{}}
		calls[at] = c
	}
	if k := (factKey{f.entry, f.node, f.lane, f.read, f.obj}); !c.has[k] {
		c.has[k] = true
		c.facts = append(c.facts, f)
	}
	// a fact told by more sites than an earlier one: the call is told again from the fewest
	c.entered = min(c.entered, len(r.inc[f.entry]))
}

// enteredAgain states that a site entered entry e.
func (r *run) enteredAgain(e entryKey) {
	if r.told.at[e] != nil {
		r.told.late[e] = true
	}
}

// retold queues the facts of each call that the sites entered since it was told make run something else, and reports whether
// it queued any.
func (r *run) retold() bool {
	if r.stopped || len(r.told.late) == 0 {
		return false
	}
	late := slices.SortedFunc(maps.Keys(r.told.late), func(a, b entryKey) int {
		return cmp.Or(cmp.Compare(a.node, b.node), cmp.Compare(a.lane, b.lane), cmp.Compare(a.cell, b.cell), cmp.Compare(a.obj, b.obj))
	})
	clear(r.told.late)
	for _, e := range late {
		all := r.inc[e]
		for _, at := range slices.Sorted(maps.Keys(r.told.at[e])) {
			c := r.told.at[e][at]
			if c.entered < len(all) && !r.toldAlike(e, at, all[:c.entered], all) {
				r.queue = append(r.queue, c.facts...)
				r.gr.prof.Count("facts followed again for a later caller", int64(len(c.facts)))
			}
			c.entered = len(all)
		}
	}
	return len(r.queue) > 0
}

// toldAlike reports whether the callees of call at under entry e are the same told by some of its sites and by others.
func (r *run) toldAlike(e entryKey, at uint32, some, others []incoming) bool {
	all := r.inc[e]
	r.inc[e] = some
	a, _ := r.flowAnswer(at, e)
	r.inc[e] = others
	b, _ := r.flowAnswer(at, e)
	r.inc[e] = all
	return a.Closed == b.Closed && a.Why == b.Why && a.BreakKind == b.BreakKind && maps.Equal(a.Named, b.Named) && maps.Equal(a.Made, b.Made) && maps.Equal(a.Ends, b.Ends)
}
