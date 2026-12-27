package gql

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// gapPath is the way from what was asked to the place of gap g: the first the question took there. An answer keeps no
// ways, so its question is asked once more, for all its gaps together, and g's is the way to the break of that run that
// is g by what it states (query.Section.StopOf). Null where the question is no follow from a start, or the way is not told.
func (e *Engine) gapPath(ctx context.Context, g *gapOf) (any, error) {
	if g == nil {
		return (*obj)(nil), nil
	}
	of := g.of
	if !of.asked {
		if r, ok := of.r.withRoutes(); ok {
			s, err := e.rn.run(ctx, r)
			if err != nil {
				return nil, fmt.Errorf("the ways to the gaps: %w", err)
			}
			of.ways = e.rn.wrap(s)
		}
		of.asked = true
	}
	if of.ways == nil {
		return (*obj)(nil), nil
	}
	at, routes := of.ways.StopOf(*g.b), of.ways.Routes
	total, ok := routes.LenTo(at)
	if !ok {
		return (*obj)(nil), nil
	}
	return e.path(of.ways, total, func(skip, n int) []uint32 { return routes.EdgesTo(at, skip, n) }), nil
}

// withRoutes is the question whose gaps the answer of r shows, asked for its routes; false where it is no follow from a
// start. A difference shows the gaps of what it takes from. A question that reads another answer start by start (then's
// same) keeps its routes from one start only.
func (r recipe) withRoutes() (recipe, bool) {
	i := len(r) - 1
	for i >= 0 && r[i].Do == string(query.AskMinus) && len(r[i].Args) > 0 && r[i].Args[0] < i {
		i = r[i].Args[0]
	}
	if i < 0 || r[i].Do != doQuery || r[i].MembersOnly || len(r[i].Starts) == 0 || len(r[i].In) > 0 && len(r[i].Starts) > 1 {
		return nil, false
	}
	var q struct{ Trajectories, Claim string }
	if err := json.Unmarshal(r[i].Text, &q); err != nil || q.Trajectories != "" && q.Claim == "" {
		return nil, false // its answer is groups, not a follow
	}
	out := slices.Clone(r[:i+1])
	out[i].Routes = true
	return out, true
}
