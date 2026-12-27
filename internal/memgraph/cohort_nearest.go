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

// nearestAnswer is follow res's answer (Section s) with one trajectory group per start (query.GroupNearestOf): the
// trajectory its own walk takes to the nearest end named end, its members the nodes of that walk reaching that end.
func (gr *Graph) nearestAnswer(ctx context.Context, res *Result, s *query.Section, end string, code Code) (*query.Section, error) {
	fg := res.facts
	if fg == nil {
		return nil, fmt.Errorf("memgraph: the nearest trajectories of %s: the run recorded no facts", res.Desc.Name)
	}
	q := s.Query
	q.Group = &query.GroupSpec{By: res.Desc.Trajectories}
	out := &query.Section{Query: q, TestCodeLeftOut: s.TestCodeLeftOut, Nodes: slices.Clone(s.Nodes), Edges: slices.Clone(s.Edges),
		Result: []string{}, Breaks: slices.Clone(s.Breaks), Frontier: slices.Clone(s.Frontier), Complete: s.Complete}
	byID := make(map[string]*query.Node, len(s.Nodes))
	for i := range s.Nodes {
		byID[s.Nodes[i].ID] = &s.Nodes[i]
	}
	gate := gr.composite(res.Starts)
	seen := make([]uint32, len(fg.node))
	done := map[uint32]bool{}
	var ordered []*grouping
	for i, st := range res.Starts {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if done[st] {
			continue
		}
		done[st] = true
		at, members, ok, err := fg.nearest(ctx, gr, res.Desc, fg.starts[i], uint32(i+1), seen, end)
		if err != nil {
			return nil, err
		}
		if !ok || gr.composite([]uint32{st}) != gate {
			one, err := gr.runAlone(ctx, res, st, code)
			if err != nil {
				return nil, err
			}
			if at, members, _, err = one.facts.nearest(ctx, gr, res.Desc, one.facts.starts[0], 1, make([]uint32, len(one.facts.node)), end); err != nil {
				return nil, err
			}
		}
		if at == noFact {
			continue
		}
		sid, eid := gr.NodeID(st), gr.NodeID(at)
		sn, en := byID[sid], byID[eid]
		if sn == nil || en == nil {
			return nil, fmt.Errorf("memgraph: the nearest trajectory %s → %s names a node the answer does not hold", sid, eid)
		}
		gp := &grouping{key: groupKey{id: sid + ">" + eid, text: sn.Name + " → " + en.Name, node: at, hasNode: true},
			attrs: []query.Attr{{Name: query.TrajAttrEndNode, Value: eid}, {Name: query.TrajAttrStartNode, Value: sid}}}
		for _, m := range members {
			id := gr.NodeID(m)
			if byID[id] == nil {
				return nil, fmt.Errorf("memgraph: the nearest trajectory from %s holds %s, which the answer does not", sid, id)
			}
			gp.members = append(gp.members, id)
		}
		if st != at {
			gp.also = []uint32{st}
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

// nearest is the nearest end named end that the facts reachable from fact start reach (stamp marks them in seen):
// over the answer edges they record, the fewest from the start's node, on a tie the first by place then by id; and
// the nodes reaching it that the start reaches. at is noFact when they reach none; ok is false as sig's is.
func (fg *factGraph) nearest(ctx context.Context, gr *Graph, d *Desc, start, stamp uint32, seen []uint32, end string) (at uint32, members []uint32, ok bool, err error) {
	facts := []uint32{start}
	seen[start] = stamp
	pending := false
	for k := 0; k < len(facts); k++ {
		f := facts[k]
		pending = pending || fg.pend[f]
		for _, g := range fg.out[f] {
			if seen[g] != stamp {
				seen[g] = stamp
				facts = append(facts, g)
			}
		}
	}
	if pending && len(fg.starts) > 1 {
		return noFact, nil, false, nil
	}
	fwd, rev := map[uint32][]uint32{}, map[uint32][]uint32{}
	names := map[uint32][]string{}
	for _, f := range facts {
		for _, e := range fg.edges[f] {
			fwd[e[0]], rev[e[1]] = append(fwd[e[0]], e[1]), append(rev[e[1]], e[0])
		}
		for _, en := range fg.ends[f] {
			names[en.node] = appendOnce(names[en.node], en.name)
		}
	}
	kept := func(ns []string) bool {
		return len(d.KeepEnds) == 0 || slices.ContainsFunc(ns, func(e string) bool { return slices.Contains(d.KeepEnds, e) })
	}
	src := fg.node[start]
	dist := map[uint32]int{src: 0}
	order := []uint32{src}
	for k := 0; k < len(order); k++ {
		for _, m := range fwd[order[k]] {
			if _, ok := dist[m]; !ok {
				dist[m] = dist[order[k]] + 1
				order = append(order, m)
			}
		}
	}
	at = noFact
	var atPlace string
	for _, n := range order {
		if !slices.Contains(names[n], end) || !kept(names[n]) {
			continue
		}
		if at != noFact && dist[n] > dist[at] {
			continue
		}
		pn, err := gr.place(ctx, n)
		if err != nil {
			return noFact, nil, false, err
		}
		p := nodePlace(&pn)
		if at == noFact || dist[n] < dist[at] || placeLess(p, atPlace) || p == atPlace && gr.NodeID(n) < gr.NodeID(at) {
			at, atPlace = n, p
		}
	}
	if at == noFact {
		return noFact, nil, true, nil
	}
	back := map[uint32]bool{at: true}
	members = []uint32{at}
	for k := 0; k < len(members); k++ {
		for _, m := range rev[members[k]] {
			if _, reached := dist[m]; reached && !back[m] {
				back[m] = true
				members = append(members, m)
			}
		}
	}
	return at, members, true, nil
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
