package memgraph

import (
	"math"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// recording is what a run keeps beside its answer.
type recording uint8

const (
	recordFacts  recording = 1 << iota // its facts and what each reached (factGraph)
	recordRoutes                       // the state each state was first reached from (routeLog)
)

// routeLog is a run's record of how each fact was first reached (query.Routes): one predecessor per fact. A return is
// recorded as the caller's fact, the edge into the callee and the callee's fact it left from, so a route that enters a
// function by one call never leaves it by another.
type routeLog struct {
	ids   map[factKey]uint32
	steps []query.RouteStep
	node  []uint32          // each state's node
	ends  map[uint32]uint32 // per end node, the state that first named it
	// stops is, per break of the result by its position, the state it was first met in (NoRoute, or none: in no state, as
	// what is missing of the generation, stated before the first step); kept only where the answer keeps its routes
	stops     []uint32
	keepStops bool
	// entered is, per state a callee was entered at and the site and entry it was entered from, the caller's fact and
	// the edge taken: what a return through that site goes back to
	entered map[enteredBy]enteredFrom
	// first is, per state a callee was entered at, who entered it first; byFirst, per state, whether an edge on its way
	// from there was decided by what that one passes (an indirect call resolved by its arguments): the state is then
	// that caller's alone, and no route through another goes by it
	first   map[uint32]enteredBy
	byFirst []bool

	cur   uint32 // the fact being expanded
	entry entryKey
	edge  uint32     // the edge being taken, a position in the result's edges
	at    uint32     // the state an end is named at
	last  uint32     // the state the last step reached
	push  bool       // the step being taken enters a callee
	ret   *returning // the step being taken leaves one
}

type enteredBy struct {
	root  uint32
	entry entryKey
	site  uint32
}

type enteredFrom struct{ caller, edge uint32 }

type returning struct {
	exit  uint32
	entry entryKey
	site  uint32
}

func newRouteLog() *routeLog {
	return &routeLog{ids: map[factKey]uint32{}, ends: map[uint32]uint32{}, entered: map[enteredBy]enteredFrom{}, first: map[uint32]enteredBy{},
		cur: query.NoRoute, edge: query.NoRoute, at: query.NoRoute, last: query.NoRoute}
}

// reached records that fact k was reached, once: by the first step that did.
func (l *routeLog) reached(r *run, k factKey) {
	id, ok := l.ids[k]
	if !ok {
		id = l.add(r, k.entry, k.node)
		l.ids[k] = id
	}
	l.last = id
}

// add is a new state at node n under entry e, reached by the step being taken.
func (l *routeLog) add(r *run, e entryKey, n uint32) uint32 {
	id := uint32(len(l.steps))
	s := query.RouteStep{Prev: l.cur, Edge: l.edge, Root: id, Exit: query.NoRoute, Push: query.NoRoute}
	byArgs, byFirst := l.byArguments(r), false
	switch {
	case l.cur == query.NoRoute: // a start
	case l.edge == query.NoRoute:
		s.Untold = query.UntoldDefect
	case l.steps[l.cur].Untold != 0:
		s.Untold = l.steps[l.cur].Untold
	case byArgs && len(r.inc[l.entry]) > 1: // of every caller's, together
		s.Untold = query.UntoldSeveralCallers
	case l.ret != nil:
		by := enteredBy{root: l.steps[l.ret.exit].Root, entry: l.ret.entry, site: l.ret.site}
		from, ok := l.entered[by]
		s.Untold = l.steps[l.ret.exit].Untold
		if s.Untold == 0 && (!ok || l.byFirst[l.ret.exit] && l.first[l.steps[l.ret.exit].Root] != by) {
			s.Untold = query.UntoldSeveralCallers // the state it left was reached from another caller's entry
		}
		if s.Untold == 0 {
			s.Untold = l.steps[from.caller].Untold
		}
		if s.Untold != 0 {
			break
		}
		caller, exit := &l.steps[from.caller], &l.steps[l.ret.exit]
		s.Prev, s.Root, s.Push, s.Exit = from.caller, caller.Root, from.edge, l.ret.exit
		if byFirst = l.byFirst[from.caller]; caller.Steps > math.MaxInt64-2-exit.Steps { // calls nested in calls some sixty deep, each made twice
			s.Untold = query.UntoldLength
			break
		}
		s.Steps = caller.Steps + exit.Steps + 2
	case !l.push && e == l.entry:
		s.Root, byFirst = l.steps[l.cur].Root, byArgs || l.byFirst[l.cur]
		if l.steps[l.cur].Steps == math.MaxInt64 {
			s.Untold = query.UntoldLength
			break
		}
		s.Steps = l.steps[l.cur].Steps + 1
	}
	l.steps, l.node, l.byFirst = append(l.steps, s), append(l.node, n), append(l.byFirst, byFirst)
	return id
}

// byArguments reports whether the edge being taken was made from what the callers of the function being followed pass
// it (an indirect call resolved by the arguments of the sites that entered it).
func (l *routeLog) byArguments(r *run) bool {
	if l.ret != nil || r.ind == nil || l.cur == query.NoRoute || l.edge == query.NoRoute || !r.res.Edges[l.edge].Made {
		return false
	}
	f := r.factNow
	return r.ind.isPending[factKey{f.entry, f.node, f.lane, f.read, f.obj}]
}

// enter records that the last step entered a callee from entry e through site.
func (l *routeLog) enter(e entryKey, site uint32) {
	if l.last == query.NoRoute {
		return // the step was not taken
	}
	k := enteredBy{root: l.last, entry: e, site: site}
	if _, ok := l.first[l.last]; !ok {
		l.first[l.last] = k
	}
	if _, ok := l.entered[k]; !ok {
		l.entered[k] = enteredFrom{caller: l.cur, edge: l.edge}
	}
}

// end records that n was named an end at the state standing: that state's, or the state on its way that stood at n (an
// end named at the read whose value it is).
func (l *routeLog) end(n uint32) {
	if _, ok := l.ends[n]; ok || l.at == query.NoRoute {
		return
	}
	at := l.at
	for l.node[at] != n {
		if at = l.steps[at].Prev; at == query.NoRoute {
			break
		}
	}
	l.ends[n] = at
}

// stop records that break i of the result was met, first, at node n in the state standing: that state's, or the state on
// its way that stood at n.
func (l *routeLog) stop(i int, n uint32) {
	if !l.keepStops {
		return
	}
	for len(l.stops) < i { // met before the log was there
		l.stops = append(l.stops, query.NoRoute)
	}
	at := l.at
	for at != query.NoRoute && l.node[at] != n {
		at = l.steps[at].Prev
	}
	l.stops = append(l.stops, at)
}

// placeStops gives each break at a node of nodes that was met in no state there (it was read of what lies behind the
// state standing) the first state at that node, if the question passed it.
func (l *routeLog) placeStops(breaks []ResBreak) {
	for len(l.stops) < len(breaks) {
		l.stops = append(l.stops, query.NoRoute)
	}
	first := map[uint32]uint32{}
	for i, at := range l.stops {
		if at == query.NoRoute {
			first[breaks[i].At] = query.NoRoute
		}
	}
	if len(first) == 0 {
		return
	}
	for id, n := range l.node {
		if at, ok := first[n]; ok && at == query.NoRoute {
			first[n] = uint32(id)
		}
	}
	for i, at := range l.stops {
		if at == query.NoRoute {
			l.stops[i] = first[breaks[i].At]
		}
	}
}

// way is the route to n as the nodes on it, each once, in the order it first passes them; false where the route is
// not told. A stretch passed again (a function called twice on the way) is read once.
func (l *routeLog) way(n uint32) ([]uint32, bool) {
	at, ok := l.ends[n]
	if !ok { // a place the question stops at without naming an end: the first state there
		at = uint32(slices.Index(l.node, n)) // none: NoRoute
	}
	if at == query.NoRoute || l.steps[at].Untold != 0 {
		return nil, false
	}
	// what is left to read, the next on top: a node to list, or a state whose frame is read from its root to it
	type item struct {
		at    uint32
		frame bool
	}
	left := []item{{at: at, frame: true}}
	for root := &l.steps[l.steps[at].Root]; root.Prev != query.NoRoute; root = &l.steps[l.steps[root.Prev].Root] {
		left = append(left, item{at: root.Prev, frame: true})
	}
	var out []uint32
	read, listed := map[uint32]bool{}, map[uint32]bool{}
	for len(left) > 0 {
		it := left[len(left)-1]
		left = left[:len(left)-1]
		if !it.frame {
			if m := l.node[it.at]; !listed[m] {
				listed[m] = true
				out = append(out, m)
			}
			continue
		}
		for f := it.at; !read[f]; f = l.steps[f].Prev {
			read[f] = true
			left = append(left, item{at: f})
			s := &l.steps[f]
			if s.Root == f {
				break
			}
			if s.Exit != query.NoRoute {
				left = append(left, item{at: s.Exit, frame: true})
			}
		}
	}
	return out, true
}

// routesOf are result res's routes over answer s, whose edges made and breaks met are res's in the order they were taken
// and are now in the answer's order.
func (gr *Graph) routesOf(res *Result, s *query.Section, made []query.Edge, met []query.Break) *query.Routes {
	l := res.routes
	pos := make([]uint32, len(made))
	for i, e := range made {
		k, _ := slices.BinarySearchFunc(s.Edges, e, query.CompareEdge)
		for s.Edges[k] != e { // edges the order holds equal differ in what it does not compare
			k++
		}
		pos[i] = uint32(k)
	}
	place := func(e *uint32) {
		if *e != query.NoRoute {
			*e = pos[*e]
		}
	}
	for i := range l.steps {
		place(&l.steps[i].Edge)
		place(&l.steps[i].Push)
	}
	out := &query.Routes{States: slices.Clip(l.steps), Ends: make(map[string]uint32, len(l.ends))}
	for n, at := range l.ends {
		out.Ends[gr.NodeID(n)] = at
	}
	out.Stops = make([]uint32, len(s.Breaks)) // those another answer brought with it were met in no state of this run
	for i := range out.Stops {
		out.Stops[i] = query.NoRoute
	}
	l.placeStops(res.Breaks)
	at := map[string]int{} // per node, its first break in the answer's order
	for i := range s.Breaks {
		if _, ok := at[s.Breaks[i].At]; !ok {
			at[s.Breaks[i].At] = i
		}
	}
	for i, b := range met {
		k := at[b.At]
		for !query.SameBreak(s.Breaks[k], b) {
			k++
		}
		if out.Stops[k] == query.NoRoute { // of breaks the answer states alike, the first
			out.Stops[k] = l.stops[i]
		}
	}
	return out
}
