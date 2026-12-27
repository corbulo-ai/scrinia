package query

import (
	"math"
	"reflect"
	"slices"
)

// The route of a row: how the question itself came to it. An answer's edges are the union of what every value it
// followed took, so a path searched over them can leave a call by a caller the value did not enter from, or read one
// field and go on with another's writer. A run asked for its routes (Written.Routes) keeps, per state it reached first,
// the state it came from; a row's path is read back along them.

// NoRoute marks an absent position of a RouteStep.
const NoRoute = math.MaxUint32

// RouteStep is how one state of a run was first reached. The states of one entry of a function (or of the start's own
// context) are a frame: its root is the state it was entered at, and Steps counts the edges from the root to the state.
type RouteStep struct {
	Prev uint32 // the state it came from; NoRoute: a start
	Edge uint32 // the edge taken to it, a position in the answer's edges
	Root uint32 // the first state of its frame; the state itself: a start, or the entry of a function
	// Exit and Push are set on a return only: Prev is then the caller's state, Push the edge into the callee and Exit
	// the callee's state the return left from
	Exit, Push uint32
	Steps      int64
	Untold     Untold
}

// Untold is why the route to a state is not told (0: it is).
type Untold uint8

const (
	// UntoldSeveralCallers states that which of a function's callers the value came through is not known: what it calls is given
	// by several of them, or they enter it in states the question follows as one
	UntoldSeveralCallers Untold = iota + 1
	// UntoldLength states that calls nested in calls make the route longer than a number counts
	UntoldLength
	// UntoldDefect states that the question reached the state by a step it recorded no edge of, or named an end off the route
	UntoldDefect
)

// Routes are the routes of an answer's rows (Section.Routes).
type Routes struct {
	States []RouteStep
	Ends   map[string]uint32 // per result node, the state that first named it
	Stops  []uint32          // per break of the answer, the state the question first stopped at it in; NoRoute: at none
}

// StopOf is the state answer s, asked for its routes, first stopped at break b in: b as an answer of the same question
// states it, whatever number of paths that one counts. NoRoute: s has no such break, or no route to it is told.
func (s *Section) StopOf(b Break) uint32 {
	if s.Routes == nil {
		return NoRoute
	}
	b.Paths = math.MinInt // the first of those that differ in it alone
	i, _ := slices.BinarySearchFunc(s.Breaks, b, compareBreak)
	for ; i < len(s.Breaks); i++ {
		b.Paths = s.Breaks[i].Paths
		switch c := compareBreak(s.Breaks[i], b); {
		case c == 0:
			return s.Routes.toldTo(s.Routes.Stops[i])
		case s.Breaks[i].At != b.At || s.Breaks[i].Kind != b.Kind || s.Breaks[i].Reason != b.Reason || s.Breaks[i].Detail != b.Detail:
			return NoRoute
		}
	}
	return NoRoute
}

// toldTo is state at, NoRoute where the route to it is not told.
func (r *Routes) toldTo(at uint32) uint32 {
	if at == NoRoute || r.States[at].Untold != 0 {
		return NoRoute
	}
	if _, ok := r.length(at); !ok {
		return NoRoute
	}
	return at
}

// Len is the number of edges on the route to result id; false where the route is not told.
func (r *Routes) Len(id string) (int, bool) { return r.LenTo(r.to(id)) }

// LenTo is the number of edges on the route to state at; false for NoRoute.
func (r *Routes) LenTo(at uint32) (int, bool) {
	if at == NoRoute {
		return 0, false
	}
	return r.length(at)
}

// Why is why the route to result id is not told (0: it is).
func (r *Routes) Why(id string) Untold {
	if r == nil {
		return UntoldDefect
	}
	at, ok := r.Ends[id]
	if !ok || at == NoRoute {
		return UntoldDefect
	}
	if why := r.States[at].Untold; why != 0 {
		return why
	}
	if _, ok := r.length(at); !ok {
		return UntoldLength
	}
	return 0
}

// to is the state that first named result id; NoRoute where the route is not told.
func (r *Routes) to(id string) uint32 {
	if r.Why(id) != 0 {
		return NoRoute
	}
	return r.Ends[id]
}

// length is the number of edges from the start to state at, over the frames on the way: each frame's own count fits a
// number, their sum may not (false).
func (r *Routes) length(at uint32) (int, bool) {
	n := 0
	for {
		s := &r.States[at]
		if s.Steps < 0 || int64(math.MaxInt-n) < s.Steps {
			return 0, false
		}
		n += int(s.Steps)
		root := &r.States[s.Root]
		if root.Prev == NoRoute {
			return n, true
		}
		if n == math.MaxInt {
			return 0, false
		}
		n++
		at = root.Prev
	}
}

// Edges are the edges of the route to result id, from the start on, as positions in the answer's edges: at most n of
// them after the first skip. A call's inside that the skip passes is not read.
func (r *Routes) Edges(id string, skip, n int) []uint32 { return r.EdgesTo(r.to(id), skip, n) }

// EdgesTo are the edges of the route to state at, as Edges gives them; none for NoRoute.
func (r *Routes) EdgesTo(at uint32, skip, n int) []uint32 {
	if at == NoRoute || n <= 0 {
		return nil
	}
	// what is left to write, the next on top: an edge, or a state whose frame is written from its root to it
	type item struct {
		at    uint32
		frame bool
	}
	var left []item
	for {
		left = append(left, item{at: at, frame: true})
		root := &r.States[r.States[at].Root]
		if root.Prev == NoRoute {
			break
		}
		left = append(left, item{at: root.Edge})
		at = root.Prev
	}
	var out []uint32
	for len(left) > 0 && len(out) < n {
		it := left[len(left)-1]
		left = left[:len(left)-1]
		if !it.frame {
			if skip > 0 {
				skip--
			} else {
				out = append(out, it.at)
			}
			continue
		}
		if s := int(r.States[it.at].Steps); s <= skip {
			skip -= s
			continue
		}
		for f := it.at; f != r.States[f].Root; f = r.States[f].Prev {
			s := &r.States[f]
			left = append(left, item{at: s.Edge})
			if s.Exit != NoRoute {
				left = append(left, item{at: s.Exit, frame: true}, item{at: s.Push})
			}
		}
	}
	return out
}

// Bytes is what the routes hold: a record per state, a number per break, and per result an entry of a map at its lowest
// load (its id is the answer's own string).
func (r *Routes) Bytes() int64 {
	if r == nil {
		return 0
	}
	const entry = 2 * (16 + 4 + 4)
	return int64(len(r.States))*int64(reflect.TypeFor[RouteStep]().Size()) + int64(len(r.Ends))*entry + 4*int64(len(r.Stops))
}
