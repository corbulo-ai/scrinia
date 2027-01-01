package gql

import (
	"context"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// standsBehind answers Op.standsBehind for the operation of handle h: the program's types that may stand behind the library interface it calls.
func (e *Engine) standsBehind(ctx context.Context, h string) (any, error) {
	ts, err := e.rn.rd.StandsBehind(ctx, h)
	if err != nil {
		return nil, err
	}
	out := make([]*obj, 0, len(ts))
	if len(ts) == 0 {
		return out, nil
	}
	hs := make([]string, 0, 2*len(ts))
	for _, t := range ts {
		hs = append(hs, t.Method, t.Turned)
	}
	ns, err := fromEngine(e.rn.rd.Get(ctx, hs))
	if err != nil {
		return nil, err
	}
	if len(ns) != len(hs) {
		return nil, defect("%d methods and turns asked of the reader, %d answered", len(hs), len(ns))
	}
	for i, t := range ts {
		out = append(out, e.standsBehindRow(t, &ns[2*i], &ns[2*i+1]))
	}
	return out, nil
}

func (e *Engine) standsBehindRow(t query.StandsBehind, method, turned *query.Node) *obj {
	o := newObj("StandsBehind")
	o.vals["type"], o.vals["interface"] = t.Type, t.Interface
	o.vals["method"], o.vals["turnedAt"] = e.functionRow(method, nil), e.opRow(turned, nil)
	return o
}
