package memgraph

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
)

// The network run's reading of an answer of a parameter-bounded question (endpoint-parts, endpoint-origins): the
// question never leaves the callable it starts in for a caller (its Pop rules hold only under a site a Push entered),
// so a path's only context is the stack of sites it entered callees through, outermost first, and a Pop leaves a
// callee only through the site on top of it. What a parameter of the start's callable holds is a hole
// (network_template.go): each call site fills it with what it passes, one site at a time — no answer is read per
// chain of callers.

// ansEnd is a node an answer's paths reach from its start, with the stack of sites the path entered callees through
// (outermost first).
type ansEnd struct {
	node  uint32
	stack []uint32
}

// ctxSteps are the stacks after taking edge e of answer res from stack: a Plain edge keeps it; a Push edge enters its
// callee through each of its sites; a Pop edge leaves through the site on top of the stack when it was taken through
// it, else not at all (the question takes no Pop from the start's own callable).
func ctxSteps(res *Result, e *ResEdge, stack []uint32) [][]uint32 {
	c := res.Crossings[*e]
	if c == nil {
		return [][]uint32{stack}
	}
	if !c.Pop {
		out := make([][]uint32, 0, len(c.Sites))
		for _, s := range c.Sites {
			out = append(out, append(slices.Clip(stack), s))
		}
		return out
	}
	if len(stack) > 0 {
		if _, ok := slices.BinarySearch(c.Sites, stack[len(stack)-1]); ok {
			return [][]uint32{stack[:len(stack)-1]}
		}
	}
	return nil
}

// ansEnds are the nodes of answer res the paths from start reach, each once per stack it is reached under, not going
// on past a node stop names (nil: none). A node already on the path is not entered again (a value made from itself,
// a recursion).
func ansEnds(res *Result, start uint32, stop func(n uint32) bool) []ansEnd {
	out := map[uint32][]*ResEdge{}
	for i := range res.Edges {
		e := &res.Edges[i]
		out[e.From] = append(out[e.From], e)
	}
	var ends []ansEnd
	seen := map[string]bool{}
	onPath := map[uint32]bool{}
	var reach func(n uint32, stack []uint32)
	reach = func(n uint32, stack []uint32) {
		k := stackKey(n, stack)
		if onPath[n] || seen[k] {
			return
		}
		seen[k] = true
		onPath[n] = true
		defer delete(onPath, n)
		ends = append(ends, ansEnd{node: n, stack: stack})
		if stop != nil && stop(n) {
			return
		}
		for _, e := range out[n] {
			for _, st := range ctxSteps(res, e, stack) {
				reach(e.To, st)
			}
		}
	}
	reach(start, nil)
	return ends
}

// stackKey is node n under stack as a map key.
func stackKey(n uint32, stack []uint32) string {
	b := make([]byte, 0, 4*(len(stack)+1))
	for _, x := range append([]uint32{n}, stack...) {
		b = append(b, byte(x), byte(x>>8), byte(x>>16), byte(x>>24))
	}
	return string(b)
}

// startPaths are one start's answer read back from a relation asked for its paths (RelationConfig.Paths): its end
// texts by node (as Result.Ends, each end's texts sorted) and its paths in the order ansEnds reads them.
type startPaths struct {
	ends  map[uint32][]string
	paths []ansEnd
}

// relationPaths reads a relation asked for its paths into its starts' answers, by start. A start whose answer reaches
// nothing has no entry.
func relationPaths(rr *RelationRows) (map[uint32]*startPaths, error) {
	out := map[uint32]*startPaths{}
	at := func(s uint32) *startPaths {
		sp := out[s]
		if sp == nil {
			sp = &startPaths{ends: map[uint32][]string{}}
			out[s] = sp
		}
		return sp
	}
	err := rr.Each(func(r RelationRow) error {
		switch {
		case r.Path:
			sp := at(r.Start)
			sp.paths = append(sp.paths, ansEnd{node: r.Node, stack: r.Sites})
		case !r.Break && !r.Frontier:
			var texts []string // an end with no text has an empty list, as in Result.Ends
			if r.Text != "" {
				texts = strings.Split(r.Text, "; ")
			}
			at(r.Start).ends[r.Node] = texts
		}
		return nil
	})
	return out, err
}

// pathRelation asks question d from starts as one relation for its paths, not followed past a node stop names, over
// share, under the run's relation limits and scratch (UseRelations), and reads it back by start: every start has an
// entry, empty when its answer reaches nothing.
func (gr *Graph) pathRelation(ctx context.Context, d *Desc, starts []uint32, stop func(uint32) bool, share *SubShare) (_ map[uint32]*startPaths, err error) {
	if gr.relations.lim == nil || gr.relations.scratch == "" {
		return nil, fmt.Errorf("memgraph: the %s paths of %d values need the run's relation limits and scratch (UseRelations)", d.Name, len(starts))
	}
	rr, err := gr.Relation(ctx, d, starts, gr.relations.lim, RelationConfig{Scratch: gr.relations.scratch, Share: share,
		Paths: &RelationPaths{Stop: stop}})
	if err != nil {
		return nil, err
	}
	defer func() { err = errors.Join(err, rr.Close()) }()
	out, err := relationPaths(rr)
	if err != nil {
		return nil, err
	}
	for _, s := range starts {
		if out[s] == nil {
			out[s] = &startPaths{ends: map[uint32][]string{}}
		}
	}
	return out, nil
}
