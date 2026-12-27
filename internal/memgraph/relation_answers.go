package memgraph

import (
	"context"
	"errors"
	"fmt"
	"strings"
)

// relationAnswers reads a relation asked for its answers (RelationConfig.Answers) back into its starts' answers, by
// start: per start its reached nodes and followed edges in the order its own question gives them, each edge's
// crossing, its ends (each end's texts sorted, as the relation states them), its breaks (one per node, kind and
// reason) and its frontier nodes. A start whose answer reaches nothing has no entry.
func relationAnswers(rr *RelationRows) (map[uint32]*Result, error) {
	out := map[uint32]*Result{}
	at := func(s uint32) *Result {
		res := out[s]
		if res == nil {
			res = &Result{Starts: []uint32{s}, Ends: map[uint32][]string{}}
			out[s] = res
		}
		return res
	}
	err := rr.Each(func(r RelationRow) error {
		res := at(r.Start)
		switch {
		case r.AnswerEdge:
			res.Edges = append(res.Edges, r.Edge)
			if r.Crossed {
				if res.Crossings == nil {
					res.Crossings = map[ResEdge]*Crossing{}
				}
				res.Crossings[r.Edge] = &Crossing{Pop: r.Pop, Sites: r.Sites}
			}
		case r.AnswerNode:
			res.Nodes = append(res.Nodes, r.Node)
		case r.Path:
		case r.Break:
			res.Breaks = append(res.Breaks, ResBreak{At: r.Node, Kind: r.Text, Reason: r.Reason})
		case r.Frontier:
			res.Frontier = append(res.Frontier, ResFrontier{At: r.Node})
		default:
			var texts []string // an end with no text has an empty list, as in Result.Ends
			if r.Text != "" {
				texts = strings.Split(r.Text, "; ")
			}
			res.Ends[r.Node] = texts
		}
		return nil
	})
	return out, err
}

// answerRelation asks question d from starts as one relation for its answers (RelationConfig.Answers), over share,
// under the run's relation limits and scratch (UseRelations), and reads them back by start: every start has an entry,
// empty when its answer reaches nothing.
func (gr *Graph) answerRelation(ctx context.Context, d *Desc, starts []uint32, share *SubShare) (_ map[uint32]*Result, err error) {
	if gr.relations.lim == nil || gr.relations.scratch == "" {
		return nil, fmt.Errorf("memgraph: the %s answers of %d values need the run's relation limits and scratch (UseRelations)", d.Name, len(starts))
	}
	rr, err := gr.Relation(ctx, d, starts, gr.relations.lim, RelationConfig{Scratch: gr.relations.scratch, Share: share, Answers: true})
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rr.Close()) }()
	out, err := relationAnswers(rr)
	if err != nil {
		return nil, err
	}
	for _, s := range starts {
		if out[s] == nil {
			out[s] = &Result{Starts: []uint32{s}, Ends: map[uint32][]string{}}
		}
		out[s].Desc = d
	}
	return out, nil
}
