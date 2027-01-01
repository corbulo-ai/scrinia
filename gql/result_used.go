package gql

import (
	"context"
	"maps"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// resultUsed answers whether the value of the operation of handle h is read: the stored result-used question, reach
// asked as one of existence (memgraph desc.go StopPastStarts), which stops at the first node the value reaches past
// the operation. true when a step left it, whatever the rest of the reach would hold; false when none did and the
// answer is complete (the operation is named discarded: no result, a result assigned to _, nothing reading it);
// null when none did and the answer is open (a break where the value goes, such as an argument of an open dispatch).
func (e *Engine) resultUsed(ctx context.Context, h string) (any, error) {
	starts, err := e.valuesOf(ctx, h)
	if err != nil {
		return nil, err
	}
	var all any = false
	for _, v := range starts { // a call of several results is used where one of them is
		st, err := storedStep("result-used", []string{v}, false)
		if err != nil {
			return nil, err
		}
		s, err := e.rn.run(ctx, recipe{st})
		if err != nil {
			return nil, err
		}
		switch usedIn(s, v) {
		case true:
			return true, nil
		case nil:
			all = nil
		}
	}
	return all, nil
}

// valuesOf are the operations that hold the value of the operation of handle h: of a call that gives several results the
// ones taking each of them (n, err := f()), since the call itself goes nowhere; of any other the operation.
func (e *Engine) valuesOf(ctx context.Context, h string) ([]string, error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: "operand", Dir: query.Forward}})
	if err != nil {
		return nil, err
	}
	from := map[string]bool{} // the call's results, by node
	call := false
	for i := range s.Nodes {
		n := &s.Nodes[i]
		if n.Handle == h {
			call = slices.Contains(callOps, attr(n, "op")) // one into code that is not held too
		} else if attr(n, "op") == "Extract" {
			from[n.Handle] = true
		}
	}
	if !call || len(from) == 0 {
		return []string{h}, nil
	}
	return slices.Sorted(maps.Keys(from)), nil
}

// usedIn is answer s of the result-used question from the operation of handle h read as true, false or null
// (resultUsed).
func usedIn(s *query.Section, h string) any {
	id := ""
	for i := range s.Nodes {
		if s.Nodes[i].Handle == h {
			id = s.Nodes[i].ID
		}
	}
	for _, ed := range s.Edges {
		if ed.From == id && ed.To != id {
			return true
		}
	}
	if s.Complete {
		return false
	}
	return nil
}
