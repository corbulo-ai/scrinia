package query

import (
	"fmt"
	"math/big"
	"slices"
)

// An answer's trajectories (Trajectories) list, per end, every node on the answer's paths to it: an answer with E ends
// over N path nodes lists up to E×N members. A claim of 3,513 ends over 522k nodes held 16.5 GB of member edges, where
// its paths held a few hundred MB. A TrailIndex holds the answer's paths once (its nodes, its path edges forward and
// backward, what each start reaches) and lists one end's members only when it is asked (Members); a trail group
// (Trail) is a trajectory group whose member edges an answer does not hold until a consumer reads them
// (TrailMembers, Materialize). The answer a materialised trail makes is the one listing its members made.

// Trail is a trajectory group (GroupEnd, GroupStartEnd) whose member edges answer Section does not hold (its count it
// does: TrailIndex.Counts):
// its members are the nodes on the answer's own paths from Start (every start of the answer when "") to End.
type Trail struct {
	Group      string // the group node's id
	By         string // GroupEnd or GroupStartEnd
	Start, End string // its start (by start-end) and its end, node ids of the answer
}

// TrailEnd is one trajectory of an answer, unlisted: its start (by start-end only) and end.
type TrailEnd struct {
	Start, End string
	src        int // the position of its start set in TrailIndex.reached
}

// TrailIndex is an answer's paths held once (see above): its trajectories' ends, and per end its members on request.
type TrailIndex struct {
	s       *Section
	by      string
	ix      map[string]int
	fwd     [][]int
	rev     [][]int
	reached [][]bool // per start set (every start, or each start by start-end): the nodes it reaches
	eout    [][]int  // per node, the positions in the answer's edges of its path edges: built by the first Path
	// Ends are the trajectories: per start set, each end it reaches, in node order
	Ends []TrailEnd
}

// NewTrailIndex reads answer s's paths for its trajectories by key by (GroupEnd or GroupStartEnd): an end is a result
// of the answer or a node no path edge leaves (group nodes and their edges play no part), and a trajectory each end a
// start set reaches. Time and memory are proportional to the answer's nodes and edges, times its starts by start-end.
func NewTrailIndex(s *Section, by string) (*TrailIndex, error) {
	if !trajectoryKey(by) {
		return nil, Refuse(InvalidArguments, fmt.Errorf("trajectories: %q is not %s or %s", by, GroupEnd, GroupStartEnd))
	}
	x := &TrailIndex{s: s, by: by, ix: make(map[string]int, len(s.Nodes)), fwd: make([][]int, len(s.Nodes)), rev: make([][]int, len(s.Nodes))}
	local := map[string]bool{}
	for i, nd := range s.Nodes {
		x.ix[nd.ID] = i
		if nd.Kind == NodeGroup {
			local[nd.ID] = true
		}
	}
	for _, e := range s.Edges {
		if local[e.From] || local[e.To] {
			continue
		}
		a, okA := x.ix[e.From]
		b, okB := x.ix[e.To]
		if !okA || !okB {
			return nil, Refuse(InvalidArguments, fmt.Errorf("trajectories: edge %s → %s names a node the answer does not hold", e.From, e.To))
		}
		x.fwd[a], x.rev[b] = append(x.fwd[a], b), append(x.rev[b], a)
	}
	var starts []int
	for _, id := range s.Query.Starts {
		i, ok := x.ix[id]
		if !ok {
			return nil, Refuse(InvalidArguments, fmt.Errorf("trajectories: start %s is no node of the answer", id))
		}
		starts = append(starts, i)
	}
	ends := map[int]bool{}
	for _, id := range s.Result {
		if i, ok := x.ix[id]; ok && !local[id] {
			ends[i] = true
		}
	}
	for i, nd := range s.Nodes {
		if len(x.fwd[i]) == 0 && !local[nd.ID] {
			ends[i] = true
		}
	}
	order := make([]int, 0, len(ends))
	for i := range ends {
		order = append(order, i)
	}
	slices.Sort(order)
	from := [][]int{starts} // by end: one forward set from every start
	if by == GroupStartEnd {
		from = from[:0]
		for _, st := range starts {
			from = append(from, []int{st})
		}
	}
	for k, src := range from {
		reached := closure(src, x.fwd)
		x.reached = append(x.reached, reached)
		for _, e := range order {
			if !reached[e] {
				continue
			}
			t := TrailEnd{End: s.Nodes[e].ID, src: k}
			if by == GroupStartEnd {
				t.Start = s.Nodes[src[0]].ID
			}
			x.Ends = append(x.Ends, t)
		}
	}
	return x, nil
}

// members are trajectory t's members: the nodes its start set reaches from which its end is reached, in the answer's
// node order.
func (x *TrailIndex) members(t TrailEnd) []string {
	back := closure([]int{x.ix[t.End]}, x.rev)
	reached := x.reached[t.src]
	var out []string
	for i := range x.s.Nodes {
		if reached[i] && back[i] {
			out = append(out, x.s.Nodes[i].ID)
		}
	}
	return out
}

// Crosses reports, per trajectory of Ends (by position), whether one of its members is a node of broken: whether an
// end is reached from a broken node its start set reaches. One forward pass per start set.
func (x *TrailIndex) Crosses(broken map[string]bool) []bool {
	out := make([]bool, len(x.Ends))
	from := make([]map[int]bool, len(x.reached))
	for k, reached := range x.reached {
		var bs []int
		for id := range broken {
			if i, ok := x.ix[id]; ok && reached[i] {
				bs = append(bs, i)
			}
		}
		slices.Sort(bs)
		after := closure(bs, x.fwd)
		from[k] = map[int]bool{}
		for i, ok := range after {
			if ok {
				from[k][i] = true
			}
		}
	}
	for j, t := range x.Ends {
		out[j] = from[t.src][x.ix[t.End]]
	}
	return out
}

// Counts are, per trajectory of Ends (by position), how many members it has, without listing them: per start set,
// the reached nodes' strongly connected components in reverse topological order each carry the set of ends they
// reach, as bits, a pass of countLanes ends at a time; an end's count is the size of the components whose set holds
// it. Time is the passes times the answer's nodes and edges, memory a pass's bits per component: proportional to the
// answer, never to its ends times its nodes.
func (x *TrailIndex) Counts() []int {
	out := make([]int, len(x.Ends))
	for k, reached := range x.reached {
		var ends []int // positions in Ends of this start set's trajectories
		for j, t := range x.Ends {
			if t.src == k {
				ends = append(ends, j)
			}
		}
		if len(ends) == 0 {
			continue
		}
		comp, order := sccs(x.fwd, reached)
		nodesOf := make([][]int, len(order))
		for i, c := range comp {
			if c >= 0 {
				nodesOf[c] = append(nodesOf[c], i)
			}
		}
		for lo := 0; lo < len(ends); lo += countLanes {
			hi := min(lo+countLanes, len(ends))
			words := (hi - lo + 63) / 64
			bits := make([]uint64, len(order)*words)
			for b, j := range ends[lo:hi] {
				c := comp[x.ix[x.Ends[j].End]]
				bits[c*words+b/64] |= 1 << (b % 64)
			}
			// order is reverse topological: a component's successors come before it
			for _, c := range order {
				for _, i := range nodesOf[c] {
					for _, m := range x.fwd[i] {
						d := comp[m]
						if d < 0 || d == c {
							continue
						}
						for w := 0; w < words; w++ {
							bits[c*words+w] |= bits[d*words+w]
						}
					}
				}
			}
			for c := range order {
				for b := 0; b < hi-lo; b++ {
					if bits[c*words+b/64]&(1<<(b%64)) != 0 {
						out[ends[lo+b]] += len(nodesOf[c])
					}
				}
			}
		}
	}
	return out
}

// countLanes is how many ends a pass of Counts carries per component: one cache line of bits.
const countLanes = 512

// Members are trail t's members (see Trail), from x, which must index the answer t's group belongs to (or an answer
// holding its paths: its group answer).
func (x *TrailIndex) Members(t Trail) ([]string, error) {
	end, err := x.trailEnd(t)
	if err != nil {
		return nil, err
	}
	return x.members(end), nil
}

// trailEnd is trail t's trajectory in x, or why x holds none: what Members checks before it lists anything.
func (x *TrailIndex) trailEnd(t Trail) (TrailEnd, error) {
	if t.By != x.by {
		return TrailEnd{}, fmt.Errorf("query: trail %s groups by %s, the index by %s", t.Group, t.By, x.by)
	}
	if _, ok := x.ix[t.End]; !ok {
		return TrailEnd{}, fmt.Errorf("query: trail %s ends at %s, no node of its answer", t.Group, t.End)
	}
	src := 0
	if x.by == GroupStartEnd {
		src = -1
		for k, st := range x.s.Query.Starts {
			if st == t.Start {
				src = k
			}
		}
		if src < 0 {
			return TrailEnd{}, fmt.Errorf("query: trail %s starts at %s, no start of its answer", t.Group, t.Start)
		}
	}
	if src >= len(x.reached) {
		return TrailEnd{}, fmt.Errorf("query: trail %s: its answer has no start", t.Group)
	}
	return TrailEnd{Start: t.Start, End: t.End, src: src}, nil
}

// Path is one path of trail t from x's answer: the answer's own edges in walk order, from a start of t's start set
// to t's end, the fewest edges of any such path (on a tie, the edges first in the answer's order); none when the end
// is a start. Proportional to the trail's members and their edges (the first path read indexes the answer's edges).
func (x *TrailIndex) Path(t Trail) ([]Edge, error) {
	members, err := x.Members(t)
	if err != nil {
		return nil, err
	}
	on := make(map[int]bool, len(members))
	for _, m := range members {
		on[x.ix[m]] = true
	}
	if x.eout == nil {
		x.eout = make([][]int, len(x.s.Nodes)) // per node, the answer's path edges from it, in answer order
		for k, e := range x.s.Edges {
			a, okA := x.ix[e.From]
			_, okB := x.ix[e.To]
			if okA && okB && e.Family != FamilyMember {
				x.eout[a] = append(x.eout[a], k)
			}
		}
	}
	var queue []int
	via := map[int]int{} // per node reached, the edge it was reached by (-1: a start)
	starts := x.s.Query.Starts
	if x.by == GroupStartEnd {
		starts = []string{t.Start}
	}
	for _, id := range starts {
		if i := x.ix[id]; on[i] {
			if _, ok := via[i]; !ok {
				via[i] = -1
				queue = append(queue, i)
			}
		}
	}
	end := x.ix[t.End]
	for len(queue) > 0 {
		n := queue[0]
		queue = queue[1:]
		if n == end {
			break
		}
		for _, k := range x.eout[n] {
			if m := x.ix[x.s.Edges[k].To]; on[m] && !hasKey(via, m) {
				via[m] = k
				queue = append(queue, m)
			}
		}
	}
	if !hasKey(via, end) {
		return nil, fmt.Errorf("query: trail %s: no path of its members reaches its end %s", t.Group, t.End)
	}
	var path []Edge
	for n := end; via[n] >= 0; n = x.ix[x.s.Edges[via[n]].From] {
		path = append(path, x.s.Edges[via[n]])
	}
	slices.Reverse(path)
	return path, nil
}

func hasKey(m map[int]int, k int) bool {
	_, ok := m[k]
	return ok
}

// TrailOf is the trail of group node id in answer s; false when the group is no trail (its members are its edges).
func TrailOf(s *Section, id string) (Trail, bool) {
	for _, t := range s.Trails {
		if t.Group == id {
			return t, true
		}
	}
	return Trail{}, false
}

// TrailMembers are the members of trail group id of answer s, read from its paths: one pass over the answer.
func TrailMembers(s *Section, id string) ([]string, error) {
	t, ok := TrailOf(s, id)
	if !ok {
		return nil, fmt.Errorf("query: group %s is no trail of the answer", id)
	}
	x, err := NewTrailIndex(s, t.By)
	if err != nil {
		return nil, err
	}
	return x.Members(t)
}

// Materialize lists answer s's trails in it, as an answer whose trajectory groups list their members holds them: each
// trail group's member edges, the answer in its order; s holds no trail after it. Its
// memory is the members of every trail at once: a consumer reading one trail reads TrailMembers.
func Materialize(s *Section) error {
	if len(s.Trails) == 0 {
		return nil
	}
	idx := map[string]*TrailIndex{}
	group := make(map[string]int, len(s.Nodes))
	for i := range s.Nodes {
		group[s.Nodes[i].ID] = i
	}
	for _, t := range s.Trails {
		x := idx[t.By]
		if x == nil {
			var err error
			if x, err = NewTrailIndex(s, t.By); err != nil {
				return err
			}
			idx[t.By] = x
		}
		members, err := x.Members(t)
		if err != nil {
			return err
		}
		if _, ok := group[t.Group]; !ok {
			return fmt.Errorf("query: trail %s names no group node of the answer", t.Group)
		}
		for _, m := range members {
			s.Edges = append(s.Edges, Edge{From: t.Group, To: m, Kind: FamilyMember, Family: FamilyMember, Evidence: Exact})
		}
	}
	s.Trails = nil
	Order(s)
	return nil
}

// Materialized is a copy of answer s with its trails listed (Materialize), sharing nothing s changes; s itself when
// it holds none.
func Materialized(s *Section) (*Section, error) {
	if len(s.Trails) == 0 {
		return s, nil
	}
	c := *s
	c.Nodes, c.Edges, c.Trails = slices.Clone(s.Nodes), slices.Clone(s.Edges), slices.Clone(s.Trails)
	if err := Materialize(&c); err != nil {
		return nil, err
	}
	return &c, nil
}

// StartsOver are, per node of answer s, the starts (bits: positions in Query.Starts) whose trajectories lead to it over
// the edges take holds on; a node none leads to is absent. Each strongly connected component is visited once, after
// every one that leads to it, so the time is the answer's edges times a start set's bits.
func StartsOver(s *Section, take func(Edge) bool) map[string]*big.Int {
	ix := make(map[string]int, len(s.Nodes))
	for i, n := range s.Nodes {
		ix[n.ID] = i
	}
	fwd := make([][]int, len(s.Nodes))
	for _, e := range s.Edges {
		from, ok := ix[e.From]
		to, ok2 := ix[e.To]
		if ok && ok2 && take(e) {
			fwd[from] = append(fwd[from], to)
		}
	}
	var starts []int
	for _, id := range s.Query.Starts {
		if i, ok := ix[id]; ok {
			starts = append(starts, i)
		}
	}
	reached := closure(starts, fwd)
	comp, order := sccs(fwd, reached)
	sets := make([]*big.Int, len(order)) // per component; its nodes share it
	nodesOf := make([][]int, len(order))
	for i, c := range comp {
		if c >= 0 {
			nodesOf[c] = append(nodesOf[c], i)
		}
	}
	for c := range sets {
		sets[c] = new(big.Int)
	}
	for k, id := range s.Query.Starts {
		if i, ok := ix[id]; ok {
			sets[comp[i]].SetBit(sets[comp[i]], k, 1)
		}
	}
	out := map[string]*big.Int{}
	for _, c := range slices.Backward(order) { // order is reverse topological
		for _, i := range nodesOf[c] {
			out[s.Nodes[i].ID] = sets[c]
			for _, m := range fwd[i] {
				if d := comp[m]; d != c {
					sets[d].Or(sets[d], sets[c])
				}
			}
		}
	}
	return out
}

// sccs are the strongly connected components of the reached nodes over adj: per node its component (-1 when not
// reached), and the components in reverse topological order (a component after every component it reaches), by
// Tarjan's algorithm without recursion; components are numbered in that order.
func sccs(adj [][]int, reached []bool) (comp, order []int) {
	n := len(adj)
	comp = make([]int, n)
	index, low := make([]int, n), make([]int, n)
	on := make([]bool, n)
	for i := range comp {
		comp[i], index[i] = -1, -1
	}
	var stack []int
	next, nc := 0, 0
	type frame struct{ v, e int }
	for root := 0; root < n; root++ {
		if !reached[root] || index[root] >= 0 {
			continue
		}
		call := []frame{{root, 0}}
		index[root], low[root] = next, next
		next++
		stack = append(stack, root)
		on[root] = true
		for len(call) > 0 {
			f := &call[len(call)-1]
			if f.e < len(adj[f.v]) {
				w := adj[f.v][f.e]
				f.e++
				if !reached[w] {
					continue
				}
				if index[w] < 0 {
					index[w], low[w] = next, next
					next++
					stack = append(stack, w)
					on[w] = true
					call = append(call, frame{w, 0})
				} else if on[w] {
					low[f.v] = min(low[f.v], index[w])
				}
				continue
			}
			v := f.v
			call = call[:len(call)-1]
			if len(call) > 0 {
				p := call[len(call)-1].v
				low[p] = min(low[p], low[v])
			}
			if low[v] == index[v] {
				for {
					w := stack[len(stack)-1]
					stack = stack[:len(stack)-1]
					on[w] = false
					comp[w] = nc
					if w == v {
						break
					}
				}
				order = append(order, nc) // Tarjan closes a component after every component it reaches
				nc++
			}
		}
	}
	return comp, order
}
