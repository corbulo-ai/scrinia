package query

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"slices"
	"strings"
)

// The members of one group of a group answer g (MembersIndex.Of), whose AnswerHash is gHash, or of one stored row of an
// aggregate (whose rows are group nodes; AggregateSpec): an answer like any other,
// so one group of a cohort or a group can be paged, narrowed, grouped again or intersected. Its result are the nodes
// the group's member edges reach, in edge order; its nodes those members and its edges the group answer's edges
// between them; it carries the group answer's breaks and frontier and is complete when the group answer is (a group
// of a complete group answer holds exactly its members). Query.Of names the group answer by gHash, which the caller
// computes once for the answer (the hash encodes the whole answer; a relations answer of 402 file pairs spent 58 of its
// 66 s re-encoding it per group). With own, the members carry only the breaks and frontier placed at their own nodes
// and are complete when none is: the answer of one group's members is then proportional to the group, and a break at a
// node of no group (a call whose callees are open joins none) stays the group answer's own (FileList.relations: a file
// pair's calls).
//
// A caller builds the answer's MembersIndex once (NewMembersIndex) and asks each group of it: building it reads the
// whole group answer, its Of only the group's own rows.

// MembersIndex is group answer g read once for the members of its groups: each group's key, each group's member
// list, and the positions of g's nodes, edges, breaks and frontier by the node they are at. Of answers one group
// from these in time proportional to the group (a relations answer of 22,056 file pairs re-read the whole answer
// once per pair: 500 pairs a page, about 80 s a page). The index only reads g; g must not change while it is used.
type MembersIndex struct {
	g      *Section
	gHash  string
	keys   []string            // the groups' keys in result order, as a missing key's refusal names them
	groups map[string]string   // key → the first result group of that key
	member map[string][]string // group → the nodes its member edges reach, in edge order, each once
	trails map[string]Trail    // a trail group (Trail) → its trail: its members are listed when Of reads it
	paths  map[string]*TrailIndex
	nodes  map[string][]int // node id → its positions in g.Nodes
	from   map[string][]int // node id → the positions in g.Edges of the edges from it
	breaks map[string][]int // node id → the positions in g.Breaks of the breaks at it
	front  map[string][]int // node id → the positions in g.Frontier of the frontier at it
}

// NewMembersIndex reads group answer g, whose AnswerHash is gHash, for MembersIndex.Of.
func NewMembersIndex(g *Section, gHash string) (*MembersIndex, error) {
	if g.Query.Ask != AskGroup && g.Query.Ask != AskAggregate && g.Query.Group == nil {
		return nil, Refuse(InvalidArguments, fmt.Errorf("members takes a group or aggregate answer, not a %s answer", g.Query.Ask))
	}
	x := &MembersIndex{g: g, gHash: gHash, groups: map[string]string{}, member: map[string][]string{},
		trails: map[string]Trail{}, paths: map[string]*TrailIndex{},
		nodes: make(map[string][]int, len(g.Nodes)), from: map[string][]int{}, breaks: map[string][]int{},
		front: map[string][]int{}}
	first := make(map[string]int, len(g.Nodes))
	for i := range g.Nodes {
		id := g.Nodes[i].ID
		if _, ok := first[id]; !ok {
			first[id] = i
		}
		x.nodes[id] = append(x.nodes[id], i)
	}
	for _, id := range g.Result {
		i, ok := first[id]
		if !ok || g.Nodes[i].Kind != NodeGroup {
			continue
		}
		for _, a := range g.Nodes[i].Attrs {
			if a.Name != GroupAttrKey {
				continue
			}
			x.keys = append(x.keys, a.Value)
			if _, ok := x.groups[a.Value]; !ok {
				x.groups[a.Value] = id
			}
		}
	}
	seen := map[[2]string]bool{}
	for i, e := range g.Edges {
		x.from[e.From] = append(x.from[e.From], i)
		if e.Family == FamilyMember && !seen[[2]string{e.From, e.To}] {
			seen[[2]string{e.From, e.To}] = true
			x.member[e.From] = append(x.member[e.From], e.To)
		}
	}
	for _, t := range g.Trails {
		x.trails[t.Group] = t
	}
	for i, b := range g.Breaks {
		x.breaks[b.At] = append(x.breaks[b.At], i)
	}
	for i, f := range g.Frontier {
		x.front[f.At] = append(x.front[f.At], i)
	}
	return x, nil
}

// Of is the members of the group of key (the group answer's members, described above).
func (x *MembersIndex) Of(key string, own bool) (*Section, error) {
	g := x.g
	group, ok := x.groups[key]
	if !ok {
		// the refusal names the keys read before the first group of the key; there is none, so every key
		return nil, Refuse(InvalidArguments, fmt.Errorf("members: no group %q; the groups are %s", key, strings.Join(x.keys, ", ")))
	}
	sum := sha256.Sum256([]byte(string(AskMembers) + "\x00" + x.gHash + "\x00" + key))
	out := &Section{Query: Query{Ask: AskMembers, Name: string(AskMembers), Hash: hex.EncodeToString(sum[:]), Starts: []string{},
		Generation: g.Query.Generation, Of: []string{x.gHash}}, Nodes: []Node{}, Edges: []Edge{}, Result: []string{},
		Complete: g.Complete, TestCodeLeftOut: g.TestCodeLeftOut, UndecidedLeftOut: g.UndecidedLeftOut}
	members := x.member[group]
	if t, ok := x.trails[group]; ok {
		// a trail's members, listed now (in the answer's node order, the order its member edges are in once listed)
		p := x.paths[t.By]
		if p == nil {
			var err error
			if p, err = NewTrailIndex(g, t.By); err != nil {
				return nil, err
			}
			x.paths[t.By] = p
		}
		ms, err := p.Members(t)
		if err != nil {
			return nil, err
		}
		members = ms
	}
	out.Result = append(out.Result, members...)
	kept := make(map[string]bool, len(members))
	for _, m := range members {
		kept[m] = true
	}
	if own {
		out.Breaks = pick(g.Breaks, x.breaks, members)
		out.Frontier = pick(g.Frontier, x.front, members)
		out.Complete = len(out.Breaks) == 0 && len(out.Frontier) == 0
	} else {
		out.Breaks, out.Frontier = slices.Clone(g.Breaks), slices.Clone(g.Frontier)
	}
	// the nodes: the members, and every node (no group) a carried break or frontier is at, in g's node order
	var at []int
	for _, m := range members {
		at = append(at, x.nodes[m]...)
	}
	for _, b := range out.Breaks {
		at = append(at, x.nodes[b.At]...)
	}
	for _, f := range out.Frontier {
		at = append(at, x.nodes[f.At]...)
	}
	slices.Sort(at)
	at = slices.Compact(at)
	held := make(map[string]bool, len(at))
	for _, i := range at {
		n := g.Nodes[i]
		if !kept[n.ID] && n.Kind == NodeGroup {
			continue
		}
		n.Attrs = slices.Clone(n.Attrs)
		out.Nodes = append(out.Nodes, n)
		held[n.ID] = true
	}
	// the edges between them, in g's edge order
	var es []int
	for id := range held {
		for _, i := range x.from[id] {
			if held[g.Edges[i].To] {
				es = append(es, i)
			}
		}
	}
	slices.Sort(es)
	for _, i := range es {
		out.Edges = append(out.Edges, g.Edges[i])
	}
	return out, nil
}

// pick is the items of all at the nodes ids, in all's order; nil when all is (as a filtered clone of all is).
func pick[T any](all []T, by map[string][]int, ids []string) []T {
	if all == nil {
		return nil
	}
	var at []int
	for _, id := range ids {
		at = append(at, by[id]...)
	}
	slices.Sort(at)
	at = slices.Compact(at)
	out := make([]T, 0, len(at))
	for _, i := range at {
		out = append(out, all[i])
	}
	return out
}
