package memgraph

import (
	"context"
	"reflect"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// answerCharge charges the answer section a question writes to the unit meter its context carries
// (capacity.WithMeter), as it writes it: its nodes and edges as they are added, the rest when it is written. The
// charge ends when the section is collected (a cleanup on it), so a unit is charged what it holds. A context without
// a meter charges nothing.
type answerCharge struct {
	m       *capacity.Meter
	s       *query.Section // the section, until its first charge ties it to the meter (nil after)
	charged *atomic.Int64  // bytes charged for the section, ended when it is collected (capacity.Tie)
	pending int64          // bytes written and not yet charged
}

// chargeStep is how many bytes an answer writes before they are charged: a charge per node would cost more than the
// answer, one at the end would let a large answer stand over its unit's share while it is written.
const chargeStep = 1 << 20

// chargeAnswer opens the charge of section s under ctx.
func chargeAnswer(ctx context.Context, s *query.Section) *answerCharge {
	m := capacity.MeterOf(ctx)
	if m == nil {
		return nil
	}
	return &answerCharge{m: m, s: s, charged: new(atomic.Int64)}
}

// Sizes of the section's records, without what their strings point to.
var (
	nodeSize = int64(reflect.TypeFor[query.Node]().Size())
	attrSize = int64(reflect.TypeFor[query.Attr]().Size())
	edgeSize = int64(reflect.TypeFor[query.Edge]().Size())
)

// routes charges the answer's routes: a record per state and an entry per result.
func (c *answerCharge) routes(ctx context.Context, r *query.Routes) error {
	if c == nil {
		return nil
	}
	return c.add(ctx, r.Bytes())
}

// node charges node nd: its record, its strings and its attributes'.
func (c *answerCharge) node(ctx context.Context, nd *query.Node) error {
	if c == nil {
		return nil
	}
	n := nodeSize + int64(len(nd.ID)+len(nd.Handle)+len(nd.Name)+len(nd.File)+len(nd.Basis)+len(nd.Kind))
	for _, a := range nd.Attrs {
		n += attrSize + int64(len(a.Name)+len(a.Value))
	}
	// the node's entry in the answer's map while it is written, and its slot in the answer's nodes
	return c.add(ctx, 2*n)
}

// edge charges edge e: its record (its endpoints are the nodes' ids, charged with the nodes).
func (c *answerCharge) edge(ctx context.Context, e *query.Edge) error {
	if c == nil {
		return nil
	}
	return c.add(ctx, edgeSize+int64(len(e.Kind)+len(e.Family)+len(e.EdgeKind)))
}

func (c *answerCharge) add(ctx context.Context, n int64) error {
	c.pending += n
	if c.pending < chargeStep {
		return nil
	}
	return c.flush(ctx)
}

// flush charges what the answer wrote and has not charged.
func (c *answerCharge) flush(ctx context.Context) error {
	if c == nil || c.pending == 0 {
		return nil
	}
	if err := c.m.Charge(ctx, c.pending); err != nil {
		return err
	}
	if c.s != nil { // its first charge: a section that charges nothing is tied to nothing
		capacity.Tie(c.m, c.s, c.charged)
		c.s = nil
	}
	c.charged.Add(c.pending)
	c.pending = 0
	return nil
}
