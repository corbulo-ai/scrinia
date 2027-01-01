package memgraph

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// mask is an earlier answer's node and edge sets: a question run on that answer runs the one
// traversal over the held graph restricted to them. It starts only at the answer's nodes and steps only over the
// answer's own edges: the held graph's edges it took, each by its identity (stored source → stored target, family,
// edge kind), whichever way either question walks it; the rule names (vias) play no part. No
// copy and no second graph: the traversal tests the mask at every step, so it returns only nodes and edges of the
// answer.
type mask struct {
	nodes map[uint32]bool
	edges map[maskEdge]bool // by stored direction
}

type maskEdge struct {
	from, to uint32
	fam      graphaccess.Family
	kind     model.EdgeKind
}

func (mk *mask) node(n uint32) bool { return mk == nil || mk.nodes[n] }

// edge reports whether the held edge k, walked from → to in adjacency a, is one of the answer's.
func (mk *mask) edge(from, to uint32, a *Adj, k uint32, against bool) bool {
	if mk == nil {
		return true
	}
	if against {
		from, to = to, from // stored as to → from
	}
	return mk.edges[maskEdge{from: from, to: to, fam: a.Fam[k], kind: a.Kind[k]}]
}

// onAnswer is the earlier answer a question ran on: its mask, and the answer itself, whose breaks and frontier the
// new answer carries (an answer is complete only when the answer it was asked of is) and whose hash its frontier
// handles name (a continuation runs on the same answer).
type onAnswer struct {
	earlier *query.Section
	mask    *mask
	hash    string // read by name; "" until then
}

// name names the earlier answer (nameAnswer), when a handle is first given out or read: that encodes the whole answer, and most questions
// run to their end.
func (on *onAnswer) name() (string, error) {
	if on.hash == "" {
		hash, err := nameAnswer(on.earlier)
		if err != nil {
			return "", err
		}
		on.hash = hash
	}
	return on.hash, nil
}

// on runs question d on earlier answer s (§8.9 `on`): its starts (or, with none, every node of s its
// start predicate holds on) and every step stay inside s. An answer of another generation is stale (never
// re-resolved); a start outside s is refused.
func (gr *Graph) on(ctx context.Context, s *query.Section, d *Desc, starts []uint32, code Code) (*Result, error) {
	oa, byName, err := gr.onAnswerOf(s)
	if err != nil {
		return nil, err
	}
	for _, n := range starts {
		if !oa.mask.node(n) {
			return nil, query.Refuse(query.InvalidArguments, fmt.Errorf("start %s is not in the answer the question runs on",
				gr.NodeID(n)))
		}
	}
	res, err := gr.runOn(ctx, d, starts, code, oa.mask)
	if err != nil {
		return nil, err
	}
	res.on = oa
	for _, n := range byName {
		res.ByName[n] = true // Section marks only the nodes the new answer holds
	}
	return res, nil
}

// onAnswerOf is earlier answer s as a mask, with the nodes of s a name decided (the new answer rests on that name
// too). The new answer's frontier handles name the answer they continue on (onAnswer.name).
func (gr *Graph) onAnswerOf(s *query.Section) (*onAnswer, []uint32, error) {
	mk, byName, err := gr.maskOf(s)
	if err != nil {
		return nil, nil, err
	}
	return &onAnswer{earlier: s, mask: mk}, byName, nil
}

// nameAnswer names an answer a question runs on (query.AnswerHash, which encodes the whole answer).
var nameAnswer = query.AnswerHash

// maskOf is answer s as a mask, with the nodes of s a name decided. It does not name s: a traversal that only reads
// s's nodes and edges (cleanEnds) hands out no handle on it, and naming a path answer encodes every node and edge of
// it, which cost more than the traversal again.
func (gr *Graph) maskOf(s *query.Section) (*mask, []uint32, error) {
	if s.Query.Generation != gr.g.Pointer.Manifest {
		return nil, nil, fmt.Errorf("%w: an answer of generation %s, the one read is %s", query.ErrStale, s.Query.Generation,
			gr.g.Pointer.Manifest)
	}
	mk := &mask{nodes: map[uint32]bool{}, edges: map[maskEdge]bool{}}
	var byName []uint32
	node := func(id string) (uint32, error) {
		n, err := gr.NodeOf(id)
		if err != nil {
			return 0, query.Refuse(query.UnknownSubject, fmt.Errorf("the earlier answer: %w", err))
		}
		return n, nil
	}
	local := map[string]bool{} // a group answer's groups: no node of the held graph, so no part of the mask
	for _, nd := range s.Nodes {
		if answerLocal(nd) {
			local[nd.ID] = true
			continue
		}
		n, err := node(nd.ID)
		if err != nil {
			return nil, nil, err
		}
		mk.nodes[n] = true
		if nd.Basis == query.BasisName {
			byName = append(byName, n)
		}
	}
	fams, kinds := familyVocab(), edgeKindVocab()
	for _, e := range s.Edges {
		if local[e.From] || local[e.To] {
			continue // a group's member and keyed-by edges
		}
		fam, ok := fams[e.Family]
		if !ok {
			return nil, nil, query.Refuse(query.InvalidArguments, fmt.Errorf("the earlier answer: edge %s → %s names no family (%q)",
				e.From, e.To, e.Family))
		}
		kind := model.EdgeInvalid
		if e.EdgeKind != "" {
			if kind, ok = kinds[e.EdgeKind]; !ok {
				return nil, nil, query.Refuse(query.InvalidArguments, fmt.Errorf("the earlier answer: edge %s → %s: %q is no edge kind",
					e.From, e.To, e.EdgeKind))
			}
		}
		from, err := node(e.From)
		if err != nil {
			return nil, nil, err
		}
		to, err := node(e.To)
		if err != nil {
			return nil, nil, err
		}
		if e.Against {
			from, to = to, from
		}
		mk.edges[maskEdge{from: from, to: to, fam: fam, kind: kind}] = true
	}
	return mk, byName, nil
}

// carryEarlier adds the breaks and frontier of the earlier answer a question ran on to its Section s: what the earlier
// answer did not reach the new one cannot hold, so a question on an incomplete answer is incomplete and says where. A break the new answer states is kept once; an earlier frontier handle continues the question.
func (gr *Graph) carryEarlier(s, earlier *query.Section, add func(uint32) (string, error)) error {
	node := func(id string) error {
		n, err := gr.NodeOf(id)
		if err != nil {
			return query.Refuse(query.UnknownSubject, fmt.Errorf("the earlier answer: %w", err))
		}
		_, err = add(n)
		return err
	}
	held := map[string]bool{}
	for _, nd := range earlier.Nodes {
		held[nd.ID] = true
	}
	breaks := query.NewBreakSet(s.Breaks)
	for _, b := range earlier.Breaks {
		if err := node(b.At); err != nil {
			return err
		}
		if held[b.FarKey] {
			if err := node(b.FarKey); err != nil {
				return err
			}
		}
		if breaks.Add(b) {
			s.Breaks = append(s.Breaks, b)
		}
	}
	frontier := make(map[query.Frontier]bool, len(s.Frontier))
	for _, f := range s.Frontier {
		frontier[f] = true
	}
	for _, f := range earlier.Frontier {
		if err := node(f.At); err != nil {
			return err
		}
		if !frontier[f] {
			frontier[f] = true
			s.Frontier = append(s.Frontier, f)
		}
	}
	return nil
}

// maskEdgeOf is run edge e as a mask holds it (maskOf): in its stored direction.
func maskEdgeOf(e ResEdge) maskEdge {
	from, to := e.From, e.To
	if e.Against {
		from, to = to, from
	}
	return maskEdge{from: from, to: to, fam: e.Fam, kind: e.Kind}
}
