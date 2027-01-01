// Package component makes the model of what the locks of an application have to do with each other, from the graph's
// answers alone: which lock is taken while which is held, on which way of calls, and which calls
// of unknown code are made under one. It knows no engine.
//
// The functions of the model are found from the locks: the functions that take one, those that call a function which
// returns with a lock taken or given back, and everything these call while a lock may be held, call by call. Each is
// asked for once for the whole application, so the number of its functions bounds the reading.
package component

import "slices"

// Order is what the locks of an application have to do with each other.
type Order struct {
	Locks []*Lock
	// Components are the circles that the locks are in.
	Components []*Component

	index map[int]int // the places in Locks, by the lock of the group that stands for it
}

// Lock is one lock, or several of which one acquisition may take any: they are one here.
type Lock struct {
	Objects []Object
	// One says that the program has one of it: a variable of the program. Else each object that has it has its own.
	One bool
	// AllWrites is false where the names of its instances rest on no other code giving a field another value than the graph
	// knows.
	AllWrites bool
	// Early are the writes to such fields. The names rest on each coming before the object, or the variable, is given to others.
	Early []Write
	// AllTaken is false where the lock may be taken at places the graph does not know.
	AllTaken bool
	// Taken are the acquisitions that some entry besides the tests may reach.
	Taken []Acquisition
	// Next are the acquisitions of locks while it is held that may wait.
	Next []Pair
	// MaybeFreed are the places where one of its instances is given back while it is held, and nothing says whether it is that
	// one: what is after them in Next and Unknown is so only if it is not.
	MaybeFreed []string
	// Others are the interfaces through which something is called while it is held, and for which only another module may have a type
	// that the graph does not name.
	Others []string
	// Here are the exported functions that are taken to be called by no other module.
	Here []string
	// Unknown is what runs or may run while it is held and may take any lock.
	Unknown []Unknown
}

// Object is a lock as the graph names it.
type Object struct {
	ID    string
	Name  string
	Place string // "" where the graph gives none
}

// Write is a place where a field or a variable is given a value before others can read it, and what says so.
type Write struct{ Place, Because string }

// Acquisition is a place where a lock is taken.
type Acquisition struct {
	Function string
	Place    string
	Read     bool // it is shared with other readers
	Tries    bool // it never waits
}

// Pair is a lock taken while another is held.
type Pair struct {
	Lock  int // the one taken, in Order.Locks
	Held  Acquisition
	Taken Acquisition
	// Same says that it is the very lock that is held; false: that is not known.
	Same bool
	Way  *Way // the calls from where the first is held to where the second is taken
}

// Unknown is a call under a lock of code that the graph does not know, or a place where the graph does not know what is held.
type Unknown struct {
	Held   Acquisition
	Place  string
	Reason string
	Way    *Way
}

// Hop is a call on a way, and the function it calls.
type Hop struct {
	Place    string
	Function string
}

// Way is a way of calls: its last one, and the way to that. nil is the way of no call.
type Way struct {
	Hop
	To *Way
}

// Hops are the calls of the way, the first one first.
func (w *Way) Hops() []Hop {
	var out []Hop
	for ; w != nil; w = w.To {
		out = append(out, w.Hop)
	}
	slices.Reverse(out)
	return out
}

func (w *Way) length() int {
	n := 0
	for ; w != nil; w = w.To {
		n++
	}
	return n
}

// Standing is what the order alone says of a lock.
type Standing string

// The standings.
const (
	// InOrder: no circle of locks goes through it, whatever the number of those that take locks.
	InOrder Standing = "InOrder"
	// InCircle: a circle goes through it, or it is taken while it, or another of its kind, is held.
	InCircle Standing = "InCircle"
	// Open: no circle is seen, and a call of unknown code may close one.
	Open Standing = "Open"
)

// Of gives the standing of a lock, and the locks that decide it: those it is in circles with, itself among them, or those
// under which unknown code runs and which are taken, one after the other, while it is held.
func (o *Order) Of(lock int) (standing Standing, by []int) {
	after := o.after(lock)
	var circle, open []int
	for _, l := range after {
		if slices.Contains(o.after(l), lock) {
			circle = append(circle, l)
		}
	}
	if slices.Contains(after, lock) {
		return InCircle, circle
	}
	for _, l := range append([]int{lock}, after...) {
		if len(o.Locks[l].Unknown) > 0 {
			open = append(open, l)
		}
	}
	if len(open) > 0 {
		slices.Sort(open)
		return Open, open
	}
	return InOrder, nil
}

// after are the locks taken while the lock is held, or while one of these is; the lock itself only if so.
func (o *Order) after(lock int) []int {
	seen := make([]bool, len(o.Locks))
	for work := []int{lock}; len(work) > 0; {
		l := work[len(work)-1]
		work = work[:len(work)-1]
		for _, p := range o.Locks[l].Next {
			if !seen[p.Lock] {
				seen[p.Lock] = true
				work = append(work, p.Lock)
			}
		}
	}
	var out []int
	for l, s := range seen {
		if s {
			out = append(out, l)
		}
	}
	return out
}
