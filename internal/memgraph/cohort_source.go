package memgraph

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// A follow's per-source answer (query.GroupPerSourceOf): per start (a source), the sinks (the nodes carrying one end
// name) its own walk reaches, and whether that walk reaches a break, read off the one walk from every source the run
// recorded (cohort_alone.go). Every fact is expanded once for all sources; what a source reaches is the facts
// reachable from its own start fact, as the follow from it alone expands them. So the sources of one question share
// the walk of what they have in common (a lock's callees, a sink's upstream) instead of each walking it again.

// perSourceAnswer is follow res's answer (Section s) with one group per source (query.GroupPerSourceOf): its members
// the sinks named end its own walk reaches, keyed by the source, crossesBreak yes when that walk reaches a break.
// A source whose facts depend on the sources beside it (a pending indirect call, the basic-type gate: aloneSigs) is
// walked alone.
func (gr *Graph) perSourceAnswer(ctx context.Context, res *Result, s *query.Section, end string, code Code) (*query.Section, error) {
	fg := res.facts
	if fg == nil {
		return nil, fmt.Errorf("memgraph: the per-source answer of %s: the run recorded no facts", res.Desc.Name)
	}
	q := s.Query
	q.Group = &query.GroupSpec{By: res.Desc.Trajectories}
	out := &query.Section{Query: q, TestCodeLeftOut: s.TestCodeLeftOut, Nodes: slices.Clone(s.Nodes), Edges: slices.Clone(s.Edges),
		Result: []string{}, Breaks: slices.Clone(s.Breaks), BreaksLeftOut: s.BreaksLeftOut, Frontier: slices.Clone(s.Frontier), Complete: s.Complete}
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
		sinks, broken, ok := res.sourceEnds(i, seen, end)
		if !ok || gr.composite([]uint32{st}) != gate {
			one, err := gr.runAlone(ctx, res, st, code)
			if err != nil {
				return nil, err
			}
			sinks, broken, _ = one.sourceEnds(0, make([]uint32, len(one.facts.node)), end)
		}
		sid := gr.NodeID(st)
		sn := byID[sid]
		if sn == nil {
			return nil, fmt.Errorf("memgraph: the per-source answer's source %s is no node of the answer", sid)
		}
		gp := &grouping{key: groupKey{id: sid, text: sn.Name, node: st, hasNode: true},
			attrs: []query.Attr{{Name: query.TrajAttrStartNode, Value: sid}, {Name: query.TrajAttrCrossesBreak, Value: yesNoName(broken)}}}
		for _, n := range sinks {
			id := gr.NodeID(n)
			if byID[id] == nil {
				return nil, fmt.Errorf("memgraph: the per-source answer's sink %s of %s is no node of the answer", id, sid)
			}
			gp.members = append(gp.members, id)
		}
		slices.Sort(gp.members)
		gp.members = slices.Compact(gp.members)
		ordered = append(ordered, gp)
	}
	slices.SortFunc(ordered, func(a, b *grouping) int { return strings.Compare(a.key.id, b.key.id) })
	if err := gr.addGroups(ctx, out, res.Desc.Trajectories, 1, ordered); err != nil {
		return nil, err
	}
	query.Order(out)
	return out, nil
}

// sourceEnds are the sinks of the result's start i and whether it reaches a break, as sinks states them.
func (res *Result) sourceEnds(i int, seen []uint32, end string) (sinks []uint32, broken, ok bool) {
	if res.sources == nil {
		return res.facts.sinks(res.facts.starts[i], uint32(i+1), seen, end)
	}
	if s := res.sources[i]; s != nil {
		return s.sinks, s.broken, true
	}
	return nil, false, false
}

// sinks are the nodes named end that the facts reachable from fact start reach (stamp marks them in seen), and
// whether those facts reach a break; ok is false as sig's is (a pending fact, with other starts beside). An end
// named at a start's own fact by an end stated past (endAt.start) holds only where a fact of the walk reaches that
// start fact in a step: never for the start fact the walk begins at, unless a step leads back to it.
func (fg *factGraph) sinks(start, stamp uint32, seen []uint32, end string) (sinks []uint32, broken, ok bool) {
	facts := []uint32{start}
	seen[start] = stamp
	stepped := map[uint32]bool{} // the start facts (only those carry endAt.start) a step of the walk reaches
	for k := 0; k < len(facts); k++ {
		f := facts[k]
		if fg.pend[f] && len(fg.starts) > 1 {
			return nil, false, false
		}
		for _, g := range fg.out[f] {
			stepped[g] = true
			if seen[g] != stamp {
				seen[g] = stamp
				facts = append(facts, g)
			}
		}
	}
	broken = len(fg.runBrk) > 0
	for _, f := range facts {
		for _, en := range fg.ends[f] {
			if en.name == end && (!en.start || stepped[f]) {
				sinks = append(sinks, en.node)
			}
		}
		broken = broken || len(fg.brk[f]) > 0 || len(fg.nodeBrk[fg.node[f]]) > 0
	}
	return sinks, broken, true
}
