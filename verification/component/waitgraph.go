package component

import (
	"maps"
	"slices"
)

// waitGraph is what is taken, and what is not known, while a lock is held: by the lock, and there by the lock taken, one step for each.
// It holds more than there is, never less: which of two objects a lock is of is known only within one function.
type waitGraph struct {
	next    map[int]map[int]bool
	unknown map[int][]Position // the calls of which it is not known which locks they take
	waits   map[int][]Position // the steps that wait for something else than a lock
	holds   []map[int]bool     // of each function, the locks that may be held somewhere in it
}

// orderOf goes through all functions with what may be held where each begins, until nothing is new.
func (w *written) orderOf() *waitGraph {
	q := &w.question
	out := &waitGraph{next: map[int]map[int]bool{}, unknown: map[int][]Position{}, waits: map[int][]Position{}, holds: make([]map[int]bool, len(q.Functions))}
	type set = map[Position]bool // of steps that take what is held
	begins, ends, raises := make([]set, len(q.Functions)), make([]set, len(q.Functions)), make([]set, len(q.Functions))
	for i := range q.Functions {
		begins[i], ends[i], raises[i], out.holds[i] = set{}, set{}, set{}, map[int]bool{}
	}
	within := q.within()
	renewed := make([]map[string]bool, len(q.Functions))
	for i, f := range q.Functions {
		renewed[i] = map[string]bool{}
		for _, s := range f.Steps {
			if s.Do == Compute {
				renewed[i][s.Name] = true
			}
		}
	}
	add := func(to, of set) bool {
		n := len(to)
		maps.Copy(to, of)
		return len(to) > n
	}
	// same says that the lock of the one step is that of the other: both are steps of one function.
	same := func(a, b Position) bool {
		x, y := q.step(a), q.step(b)
		if x.Lock != y.Lock || a.Function != b.Function && !slices.Equal(x.Of, Name{one}) {
			return false
		}
		return len(x.Of) > 0 && slices.Equal(x.Of, y.Of) && !renewed[a.Function][x.Of[0]]
	}
	for changed := true; changed; {
		changed = false
		for i, f := range q.Functions {
			at := make([]set, len(f.Steps))
			for j := range at {
				at[j] = set{}
			}
			at[0] = maps.Clone(begins[i])
			work := []int{0}
			seen := make([]bool, len(f.Steps))
			for len(work) > 0 {
				n := work[len(work)-1]
				work = work[:len(work)-1]
				seen[n] = true
				s, here := f.Steps[n], Position{i, n}
				after := maps.Clone(at[n])
				raised := after
				for h := range at[n] {
					out.holds[i][q.step(h).Lock] = true
					if held := q.step(h).Lock; s.Hidden && !slices.Contains(out.unknown[held], here) {
						out.unknown[held] = append(out.unknown[held], here)
					} else if s.Waits && !slices.Contains(out.waits[held], here) {
						out.waits[held] = append(out.waits[held], here)
					} else if s.Do == Take && !s.Tries && (!same(h, here) || !w.again(here)) {
						if out.next[held] == nil {
							out.next[held] = map[int]bool{}
						}
						out.next[held][s.Lock] = true
					}
				}
				switch s.Do {
				case Take:
					after[here], out.holds[i][s.Lock] = true, true
				case Give:
					maps.DeleteFunc(after, func(h Position, _ bool) bool { return s.Sure && same(h, here) })
				case Call:
					after, raised = set{}, set{}
					for _, r := range s.Runs {
						if r.Function < 0 {
							after, raised = unite(after, at[n]), unite(raised, at[n])
							continue
						}
						changed = add(begins[r.Function], at[n]) || changed
						come := func(of set) set {
							of = maps.Clone(of)
							maps.DeleteFunc(of, func(h Position, _ bool) bool { return !at[n][h] && !within[r.Function][h.Function] })
							return of
						}
						after, raised = unite(after, come(ends[r.Function])), unite(raised, come(raises[r.Function]))
					}
				case End:
					to := ends[i]
					if s.Raises {
						to = raises[i]
					}
					changed = add(to, after) || changed
				}
				follow := func(to []int, of set) {
					for _, t := range to {
						if add(at[t], of) || !seen[t] {
							work = append(work, t)
						}
					}
				}
				follow(s.To, after)
				follow(s.Raise, raised)
				follow(s.Fails, unite(at[n], after))
				follow(s.Else, at[n])
			}
		}
	}
	return out
}

func unite[K comparable](a, b map[K]bool) map[K]bool {
	out := maps.Clone(b)
	if out == nil {
		out = map[K]bool{}
	}
	maps.Copy(out, a)
	return out
}

// within are, of each function, those that it runs, and those that these run, with itself.
func (q *Question) within() []map[int]bool {
	out := make([]map[int]bool, len(q.Functions))
	for i := range q.Functions {
		out[i] = map[int]bool{i: true}
		for work := []int{i}; len(work) > 0; {
			f := work[0]
			work = work[1:]
			for _, s := range q.Functions[f].Steps {
				for _, r := range s.Runs {
					if s.Do == Call && r.Function >= 0 && !out[i][r.Function] {
						out[i][r.Function] = true
						work = append(work, r.Function)
					}
				}
			}
		}
	}
	return out
}

// after are the locks that may be waited for by who holds the lock, by who holds one of these, and so on.
func (u *waitGraph) after(lock int) map[int]bool {
	out := map[int]bool{}
	for work := []int{lock}; len(work) > 0; work = work[1:] {
		for l := range u.next[work[0]] {
			if !out[l] {
				out[l] = true
				work = append(work, l)
			}
		}
	}
	return out
}

// circles are the locks in circles that who waits for the lock may wait for, itself one of them or not.
func (u *waitGraph) circles(lock int) []int {
	var out []int
	for l := range unite(map[int]bool{lock: true}, u.after(lock)) {
		if u.after(l)[l] {
			out = append(out, l)
		}
	}
	slices.Sort(out)
	return out
}

// longest is the number of locks in the longest of the shortest circles through two of these, one taken while the other is held.
func (u *waitGraph) longest(of []int) int {
	out := 1
	for _, from := range of {
		for to := range u.next[from] {
			far := map[int]int{to: 1}
			for work := []int{to}; len(work) > 0; work = work[1:] {
				for l := range u.next[work[0]] {
					if _, ok := far[l]; !ok {
						far[l] = far[work[0]] + 1
						work = append(work, l)
					}
				}
			}
			if to != from {
				out = max(out, far[from])
			}
		}
	}
	return out
}
