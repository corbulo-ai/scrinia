package memgraph

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// StandsBehind answers query.Reader.StandsBehind from what noteBehind settled when the graph was held.
func (r *reader) StandsBehind(_ context.Context, call string) ([]query.StandsBehind, error) {
	ns, err := r.nodes([]string{call})
	if err != nil {
		return nil, err
	}
	gr := r.gr
	var out []query.StandsBehind
	gr.Fwd.Edges(ns[0], graphaccess.FamLink, func(e uint32) {
		b := gr.behind[gr.Fwd.To[e]]
		if b == nil || !callKinds[gr.Fwd.Kind[e]] {
			return
		}
		for _, t := range b.own {
			out = append(out, query.StandsBehind{Type: t.typ, Interface: b.name(), Method: gr.handle(t.method).String(), Turned: gr.handle(t.turned).String()})
		}
	})
	return out, nil
}
