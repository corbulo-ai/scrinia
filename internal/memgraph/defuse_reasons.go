package memgraph

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// DefUseReasons answers the stored reason of each definition and use edge of edges (query.Reader): the held row's
// Reason (its aux), read from the row the edge is — stored From → To, or To → From when the question walked it
// against its stored direction.
func (r *reader) DefUseReasons(ctx context.Context, edges []query.Edge) ([]string, error) {
	gr := r.gr
	name := FamilyName(graphaccess.FamDefUse)
	out := make([]string, len(edges))
	for i, e := range edges {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		if e.Family != name {
			continue
		}
		from, err := gr.NodeOf(e.From)
		if err != nil {
			return nil, err
		}
		to, err := gr.NodeOf(e.To)
		if err != nil {
			return nil, err
		}
		if e.Against {
			from, to = to, from
		}
		var why model.DefUseReason
		gr.Fwd.Edges(from, graphaccess.FamDefUse, func(k uint32) {
			if gr.Fwd.To[k] == to && why == model.DefUseInvalid {
				why = model.DefUseReason(gr.Fwd.Aux[k])
			}
		})
		if !why.Valid() {
			return nil, fmt.Errorf("memgraph: the definition and use edge %s → %s is no held row", e.From, e.To)
		}
		out[i] = why.String()
	}
	return out, nil
}
