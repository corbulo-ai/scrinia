package memgraph

import (
	"context"
	"fmt"
	"slices"
	"strconv"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// A follow's nearest trajectories (query.GroupNearestOf): per start, the one its own walk takes to the nearest end of
// a name, read off the run's record of its facts (cohort_alone.go) — what a cohort's reached row shows.

// nearestWay is the trajectory from a start to the nearest end named: at, and the nodes of the start's walk that reach it.
type nearestWay struct {
	start, at uint32
	members   []uint32
}

// nearestWays are the nearest trajectories of follow res, one for each start that reaches an end named end, in the order of
// the starts; without their members where only the ends are read.
func (gr *Graph) nearestWays(ctx context.Context, res *Result, end string, code Code, endsOnly bool) ([]nearestWay, error) {
	fg := res.facts
	if fg == nil {
		return nil, fmt.Errorf("memgraph: the nearest trajectories of %s: the run recorded no facts", res.Desc.Name)
	}
	gate := gr.composite(res.Starts)
	near := fg.nearestOf(res.Desc, end, endsOnly)
	done := map[uint32]bool{}
	var out []nearestWay
	for i, st := range res.Starts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if done[st] {
			continue
		}
		done[st] = true
		at, members, ok, err := near.from(ctx, gr, fg.starts[i])
		if err != nil {
			return nil, err
		}
		if !ok || gr.composite([]uint32{st}) != gate {
			one, err := gr.runAlone(ctx, res, st, code)
			if err != nil {
				return nil, err
			}
			if at, members, _, err = one.facts.nearestOf(res.Desc, end, endsOnly).from(ctx, gr, one.facts.starts[0]); err != nil {
				return nil, err
			}
		}
		if at != noFact {
			out = append(out, nearestWay{start: st, at: at, members: members})
		}
	}
	return out, nil
}

// nearestAnswer is follow res's answer (Section s) with one trajectory group per start (query.GroupNearestOf): the
// trajectory its own walk takes to the nearest end named end, its members the nodes of that walk reaching that end.
func (gr *Graph) nearestAnswer(ctx context.Context, res *Result, s *query.Section, end string, code Code) (*query.Section, error) {
	ways, err := gr.nearestWays(ctx, res, end, code, false)
	if err != nil {
		return nil, err
	}
	return gr.withNearest(ctx, res, s, ways)
}

// nearestGroups is nearestAnswer for its groups alone (query.Written GroupsOnly).
func (gr *Graph) nearestGroups(ctx context.Context, res *Result, end string, code Code, endsOnly bool) (*query.Section, error) {
	ways, err := gr.nearestWays(ctx, res, end, code, endsOnly)
	if err != nil {
		return nil, err
	}
	members := map[uint32]bool{}
	for _, w := range ways {
		members[w.at] = true
		for _, m := range w.members {
			members[m] = true
		}
	}
	s, err := gr.groupsSection(ctx, res, members)
	if err != nil {
		return nil, err
	}
	return gr.withNearest(ctx, res, s, ways)
}

// withNearest is answer s of follow res with a group for each of ways, whose nodes s holds.
func (gr *Graph) withNearest(ctx context.Context, res *Result, s *query.Section, ways []nearestWay) (*query.Section, error) {
	q := s.Query
	q.Group = &query.GroupSpec{By: res.Desc.Trajectories}
	out := &query.Section{Query: q, TestCodeLeftOut: s.TestCodeLeftOut, Nodes: slices.Clone(s.Nodes), Edges: slices.Clone(s.Edges),
		Result: []string{}, Breaks: slices.Clone(s.Breaks), Frontier: slices.Clone(s.Frontier), Complete: s.Complete}
	byID := make(map[string]*query.Node, len(s.Nodes))
	for i := range s.Nodes {
		byID[s.Nodes[i].ID] = &s.Nodes[i]
	}
	var ordered []*grouping
	for _, w := range ways {
		sid, eid := gr.NodeID(w.start), gr.NodeID(w.at)
		sn, en := byID[sid], byID[eid]
		if sn == nil || en == nil {
			return nil, fmt.Errorf("memgraph: the nearest trajectory %s → %s names a node the answer does not hold", sid, eid)
		}
		gp := &grouping{key: groupKey{id: sid + ">" + eid, text: sn.Name + " → " + en.Name, node: w.at, hasNode: true},
			attrs: []query.Attr{{Name: query.TrajAttrEndNode, Value: eid}, {Name: query.TrajAttrStartNode, Value: sid}}}
		for _, m := range w.members {
			id := gr.NodeID(m)
			if byID[id] == nil {
				return nil, fmt.Errorf("memgraph: the nearest trajectory from %s holds %s, which the answer does not", sid, id)
			}
			gp.members = append(gp.members, id)
		}
		if w.start != w.at {
			gp.also = []uint32{w.start}
		}
		ordered = append(ordered, gp)
	}
	slices.SortFunc(ordered, func(a, b *grouping) int { return strings.Compare(a.key.id, b.key.id) })
	if err := gr.addGroups(ctx, out, res.Desc.Trajectories, 1, ordered); err != nil {
		return nil, err
	}
	query.Order(out)
	return out, nil
}

// nearest finds the nearest end of one name from each start of a run. The nodes that the run's facts touch are numbered
// once, so what is kept of a start is an array entry, marked by the start it is of: a start then costs what it reaches, and
// allocates nothing.
type nearest struct {
	fg       *factGraph
	endsOnly bool         // what reaches the end is not asked
	nodes    []uint32     // by number
	node     []int32      // of each fact, the number of its node
	edges    [][][2]int32 // the facts' edges, by number
	ends     [][]nearEnd  // the facts' ends that count
	stamp    uint32       // of the start that is asked

	seen         []uint32 // by fact, the start that last reached it
	at           []uint32 // by node, the start whose links these are
	fwd, rev     []links
	link         []chained
	dist         []int32
	reached      []uint32 // by node, the start whose dist this is
	back         []uint32
	named, kept  []uint32 // by node, the start that reaches a fact that names the end here, or one of the ends to keep
	facts, order []int32
}

type nearEnd struct {
	node        int32
	named, kept bool
}

// links are the first and the last of a node's chain in nearest.link; chained is one of them, and where the next is.
type links struct{ first, last int32 }
type chained struct{ to, next int32 }

func (fg *factGraph) nearestOf(d *Desc, end string, endsOnly bool) *nearest {
	x := &nearest{fg: fg, endsOnly: endsOnly, node: make([]int32, len(fg.node)), edges: make([][][2]int32, len(fg.node)), ends: make([][]nearEnd, len(fg.node)), seen: make([]uint32, len(fg.node))}
	numbers := make(map[uint32]int32, len(fg.node))
	number := func(n uint32) int32 {
		i, ok := numbers[n]
		if !ok {
			i = int32(len(x.nodes))
			numbers[n] = i
			x.nodes = append(x.nodes, n)
		}
		return i
	}
	for f, n := range fg.node {
		x.node[f] = number(n)
		if es := fg.edges[f]; len(es) > 0 {
			x.edges[f] = make([][2]int32, len(es))
			for i, e := range es {
				x.edges[f][i] = [2]int32{number(e[0]), number(e[1])}
			}
		}
		for _, en := range fg.ends[f] {
			e := nearEnd{named: en.name == end, kept: len(d.KeepEnds) == 0 || slices.Contains(d.KeepEnds, en.name)}
			if e.named || e.kept && len(d.KeepEnds) > 0 {
				e.node = number(en.node)
				x.ends[f] = append(x.ends[f], e)
			}
		}
	}
	n := len(x.nodes)
	x.at, x.reached, x.back, x.named, x.kept = make([]uint32, n), make([]uint32, n), make([]uint32, n), make([]uint32, n), make([]uint32, n)
	x.fwd, x.rev, x.dist = make([]links, n), make([]links, n), make([]int32, n)
	return x
}

// chain appends to at the end of the chain of node n in of.
func (x *nearest) chain(of []links, n, to int32) {
	i := int32(len(x.link))
	x.link = append(x.link, chained{to: to, next: -1})
	if of[n].first < 0 {
		of[n].first = i
	} else {
		x.link[of[n].last].next = i
	}
	of[n].last = i
}

// from is the nearest end that the facts reachable from fact start reach: over the answer edges they record, the fewest
// from the start's node, on a tie the first by place then by id; and the nodes reaching it that the start reaches. at is
// noFact when they reach none; ok is false as sig's is.
func (x *nearest) from(ctx context.Context, gr *Graph, start uint32) (at uint32, members []uint32, ok bool, err error) {
	fg := x.fg
	x.stamp++
	stamp := x.stamp
	facts, pending := append(x.facts[:0], int32(start)), false
	x.seen[start] = stamp
	for k := 0; k < len(facts); k++ {
		f := facts[k]
		pending = pending || fg.pend[uint32(f)]
		for _, g := range fg.out[f] {
			if x.seen[g] != stamp {
				x.seen[g] = stamp
				facts = append(facts, int32(g))
			}
		}
	}
	x.facts = facts
	if pending && len(fg.starts) > 1 {
		return noFact, nil, false, nil
	}
	x.link = x.link[:0]
	fresh := func(n int32) {
		if x.at[n] != stamp {
			x.at[n], x.fwd[n].first, x.rev[n].first = stamp, -1, -1
		}
	}
	fresh(x.node[start])
	for _, f := range facts {
		for _, e := range x.edges[f] {
			fresh(e[0])
			fresh(e[1])
			x.chain(x.fwd, e[0], e[1])
			if !x.endsOnly {
				x.chain(x.rev, e[1], e[0])
			}
		}
		for _, en := range x.ends[f] {
			if en.named {
				x.named[en.node] = stamp
			}
			if en.kept {
				x.kept[en.node] = stamp
			}
		}
	}
	src := x.node[start]
	x.dist[src], x.reached[src] = 0, stamp
	order := append(x.order[:0], src)
	for k := 0; k < len(order); k++ {
		n := order[k]
		for i := x.fwd[n].first; i >= 0; i = x.link[i].next {
			if m := x.link[i].to; x.reached[m] != stamp {
				x.dist[m], x.reached[m] = x.dist[n]+1, stamp
				order = append(order, m)
			}
		}
	}
	x.order = order
	near := int32(-1)
	var nearPlace string
	for _, n := range order {
		if x.named[n] != stamp || x.kept[n] != stamp {
			continue
		}
		if near >= 0 && x.dist[n] > x.dist[near] {
			break // the nodes are in the order of their distance
		}
		pn, err := gr.place(ctx, x.nodes[n])
		if err != nil {
			return noFact, nil, false, err
		}
		p := nodePlace(&pn)
		if near < 0 || placeLess(p, nearPlace) || p == nearPlace && gr.NodeID(x.nodes[n]) < gr.NodeID(x.nodes[near]) {
			near, nearPlace = n, p
		}
	}
	if near < 0 {
		return noFact, nil, true, nil
	}
	if x.endsOnly {
		return x.nodes[near], nil, true, nil
	}
	x.back[near] = stamp
	way := []int32{near}
	for k := 0; k < len(way); k++ {
		for i := x.rev[way[k]].first; i >= 0; i = x.link[i].next {
			if m := x.link[i].to; x.reached[m] == stamp && x.back[m] != stamp {
				x.back[m] = stamp
				way = append(way, m)
			}
		}
	}
	members = make([]uint32, len(way))
	for i, n := range way {
		members[i] = x.nodes[n]
	}
	return x.nodes[near], members, true, nil
}

// nodePlace is a node's place as a cohort row shows it, "file:line" ("" for a node of no file).
func nodePlace(n *query.Node) string {
	if n.File == "" {
		return ""
	}
	return n.File + ":" + strconv.FormatUint(uint64(n.Line), 10)
}

// placeLess orders two places by file, then by line (decimal numbers without leading zeros).
func placeLess(a, b string) bool {
	fa, la, _ := strings.Cut(a, ":")
	fb, lb, _ := strings.Cut(b, ":")
	if fa != fb {
		return fa < fb
	}
	if len(la) != len(lb) {
		return len(la) < len(lb)
	}
	return la < lb
}
