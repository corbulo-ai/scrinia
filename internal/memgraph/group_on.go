package memgraph

import (
	"fmt"
	"reflect"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// A group answer is queried as any answer (answer-local nodes are valid in on,
// page, minus and group over that answer; get, neighbours and a start handle refuse them):
//   - a find of kind group run on it selects groups by their attributes (count ≥ n, a key, a rank) and answers the
//     groups it matched with every member and key node, the member and keyed-by edges and the earlier answer's edges
//     between the nodes it keeps — itself a group answer, so it is queried and followed again;
//   - any other question run on it runs over the held graph restricted to the answer's held nodes and edges (its
//     members and keys), the groups and their edges playing no part.

// groupKinds reports whether question d is asked of group nodes: it is then a find of that kind alone.
func groupKinds(d *Desc) (bool, error) {
	if !slices.Contains(d.StartKinds, KindGroup) {
		return false, nil
	}
	if d.Ask != query.AskFind || len(d.StartKinds) != 1 || len(d.Rules) > 0 {
		return false, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: a question of group nodes is a find of kind group alone", d.Name))
	}
	return true, nil
}

// answerLocal reports whether a node of an answer exists only in that answer (a group).
func answerLocal(nd query.Node) bool { return nd.Kind == query.NodeGroup }

// onGroups runs find d of kind group on group answer s.
func (gr *Graph) onGroups(s *query.Section, d *Desc) (*query.Section, error) {
	if s.Query.Generation != gr.g.Pointer.Manifest {
		return nil, fmt.Errorf("%w: an answer of generation %s, the one read is %s", query.ErrStale, s.Query.Generation,
			gr.g.Pointer.Manifest)
	}
	hash, err := query.AnswerHash(s)
	if err != nil {
		return nil, err
	}
	out := &query.Section{Query: query.Query{Ask: d.Ask, Name: d.Name, Hash: d.Hash, Starts: []string{}, Generation: s.Query.Generation,
		Filters: filtersOf(d, false), Of: []string{hash}}, TestCodeLeftOut: s.TestCodeLeftOut, UndecidedLeftOut: s.UndecidedLeftOut,
		Nodes: []query.Node{}, Edges: []query.Edge{}, Result: []string{}, Breaks: slices.Clone(s.Breaks),
		Frontier: slices.Clone(s.Frontier), Complete: s.Complete}
	keep := map[string]bool{}
	for _, nd := range s.Nodes {
		if !answerLocal(nd) {
			continue
		}
		ok, err := groupHolds(&d.StartWhen, nd)
		if err != nil {
			return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("query %s: %w", d.Name, err))
		}
		if ok {
			keep[nd.ID] = true
			out.Result = append(out.Result, nd.ID)
		}
	}
	for _, e := range s.Edges {
		if keep[e.From] && (e.Family == query.FamilyMember || e.Family == query.FamilyKeyedBy) {
			keep[e.To] = true
		}
	}
	// a break or frontier the answer carries stands at a node it holds
	for _, b := range s.Breaks {
		keep[b.At] = true
	}
	for _, f := range s.Frontier {
		keep[f.At] = true
	}
	for _, nd := range s.Nodes {
		if keep[nd.ID] {
			out.Nodes = append(out.Nodes, nd)
		}
	}
	for _, e := range s.Edges {
		if keep[e.From] && keep[e.To] {
			out.Edges = append(out.Edges, e)
		}
	}
	query.Order(out)
	return out, nil
}

// groupHolds is whether group node nd satisfies p: only a group's own attributes (count, rank, key, by,
// countExact) and their negation are tested on a group; any other field is refused, never read as false.
func groupHolds(p *NodePred, nd query.Node) (bool, error) {
	rest := *p
	rest.Kinds, rest.Attrs, rest.Not, rest.NotKinds = nil, nil, nil, 0
	if !reflect.ValueOf(rest).IsZero() {
		return false, fmt.Errorf("a group's predicate tests only %s, %s, %s, %s, %s and not", query.GroupAttrCount,
			query.GroupAttrRank, query.GroupAttrKey, query.GroupAttrBy, query.GroupAttrCountExact)
	}
	if len(p.Kinds) > 0 && !slices.Contains(p.Kinds, KindGroup) {
		return false, nil
	}
	for i := range p.Attrs {
		a := &p.Attrs[i]
		if a.Attr.Carriers&kinds(KindGroup) == 0 {
			return false, fmt.Errorf("%s is no attribute of a group", a.Attr.Name)
		}
		ok, err := groupAttrHolds(a, nd)
		if err != nil || !ok {
			return false, err
		}
	}
	if p.Not != nil {
		ok, err := groupHolds(p.Not, nd)
		return !ok, err
	}
	return true, nil
}

// groupAttrHolds is whether group node nd's attribute a.Attr holds a's value: a number in range, a listed key, a
// listed enum value.
func groupAttrHolds(a *AttrPred, nd query.Node) (bool, error) {
	h := a.Attr
	vocab := map[string]uint32{}
	if h.Vocab != nil {
		vocab = h.Vocab()
	}
	for _, at := range nd.Attrs {
		if at.Name != h.Name {
			continue
		}
		switch {
		case h.Num != nil:
			v, err := strconv.ParseUint(at.Value, 10, 32)
			if err != nil {
				return false, fmt.Errorf("group %s: %s %q is no number", nd.ID, h.Name, at.Value)
			}
			if a.Num.holds(uint32(v)) {
				return true, nil
			}
		case h.Keys != nil:
			if a.hasKey(at.Value) {
				return true, nil
			}
		default:
			v, ok := vocab[at.Value]
			if !ok {
				return false, fmt.Errorf("group %s: %s %q is no value of it", nd.ID, h.Name, at.Value)
			}
			if slices.Contains(a.Vals, v) {
				return true, nil
			}
		}
	}
	return false, nil
}
