package gql

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// layoutOf answers where contract n keeps its state variables.
func (e *Engine) layoutOf(ctx context.Context, n *query.Node) (any, error) {
	l, err := e.rn.rd.StorageLayout(ctx, n.Handle)
	if err != nil {
		return nil, fmt.Errorf("gql: the storage of %s: %w", n.Name, err)
	}
	if l == nil {
		return nil, nil
	}
	o := newObj("StorageLayout")
	o.vals["base"], o.vals["total"], o.vals["complete"], o.vals["gaps"] = nilIfEmpty(l.Base), len(l.Rows), l.Why == "", []*obj{}
	if l.Why != "" {
		o.vals["gaps"] = e.startGaps([]query.StartGap{{Reason: l.Why, Place: place(n), Read: "the slots of " + e.short(n.Name) + "'s variables: a base, a size or the first slot is not told"}})
	}
	o.lazy["rows"] = func(_ context.Context, x call) (any, error) {
		return pageRows(x.args, l.Rows, func(s query.StoragePlace) *obj {
			r := newObj("StoragePlace")
			r.vals["variable"], r.vals["slot"], r.vals["offset"], r.vals["transient"] = e.short(s.Variable), s.Slot, s.Offset, s.Transient
			return r
		})
	}
	return o, nil
}
