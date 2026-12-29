package gql

import (
	"cmp"
	"context"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The stored expression and condition trees: an op's operands are the values it uses
// at each slot (the operand family, read backward), so an expression is rebuilt from its root op; a condition's
// operands are the values its row tests (pred-operand), its children the rows a Not, And or Or joins (pred).

// opExprFields adds Op's expression fields to o, value node n's.
func (e *Engine) opExprFields(o *obj, n *query.Node) {
	o.vals["id"] = n.ID
	o.vals["type"] = nilIfEmpty(cmp.Or(attr(n, "opType"), attr(n, "opBasic")))
	o.vals["width"] = nilIfEmpty(attr(n, "opWidth"))
	o.vals["arrayLength"] = nil
	if l, err := strconv.Atoi(attr(n, "arrayLength")); err == nil {
		o.vals["arrayLength"] = l
	}
	o.vals["typeForm"], o.vals["iterSource"] = nilIfEmpty(attr(n, "typeForm")), nilIfEmpty(attr(n, "iterSource"))
	// Of a call without it the arguments tell: only an Append has no other place for it.
	o.vals["spread"] = nil
	if spread := attr(n, "spread") != ""; spread || attr(n, "op") == "Append" {
		o.vals["spread"] = spread
	}
	o.vals["sub"] = nilIfEmpty(attr(n, "opSub"))
	o.vals["local"] = nilIfEmpty(attr(n, "local"))
	o.lazy["definitions"] = func(ctx context.Context, _ call) (any, error) { return e.opDefinitions(ctx, o.hops, n) }
	o.lazy["inputs"] = func(ctx context.Context, _ call) (any, error) { return e.opInputs(ctx, o.hops, n) }
	h := n.Handle
	o.lazy["operands"] = func(ctx context.Context, _ call) (any, error) {
		s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: "operand", Dir: query.Backward}})
		if err != nil {
			return nil, err
		}
		w := wrap(s)
		eds := slices.Clone(s.Edges)
		slices.SortStableFunc(eds, func(a, b query.Edge) int { return cmp.Compare(a.Slot, b.Slot) })
		out := []*obj{}
		for _, ed := range eds {
			v, ok := w.byID[ed.To]
			if !ok || v.Kind != query.NodeValue || v.Handle == h {
				continue
			}
			od := newObj("Operand")
			od.vals["slot"] = int(ed.Slot)
			od.vals["role"] = nilIfEmpty(ed.Form)
			od.vals["exposure"] = nilIfEmpty(ed.Exposure)
			od.vals["op"] = e.opRow(v, w)
			out = append(out, od)
		}
		return out, nil
	}
}

// conditionFields adds Condition's tree fields to o, predicate node n's.
func (e *Engine) conditionFields(o *obj, n *query.Node) {
	o.vals["id"] = n.ID
	o.vals["operator"] = nilIfEmpty(attr(n, "predOp"))
	h := n.Handle
	o.lazy["operands"] = func(ctx context.Context, _ call) (any, error) {
		return e.slotted(ctx, h, "pred-operand", query.Forward, query.NodeValue, e.opRow)
	}
	o.lazy["children"] = func(ctx context.Context, _ call) (any, error) {
		return e.slotted(ctx, h, "pred", query.Forward, query.NodePred, e.predicateRow)
	}
	o.lazy["branch"] = func(ctx context.Context, _ call) (any, error) {
		bs, err := e.slotted(ctx, h, "pred", query.Backward, query.NodeBlock, e.blockRow)
		if err != nil || len(bs) == 0 {
			return (*obj)(nil), err
		}
		return bs[0], nil
	}
	o.vals["covers"] = nilIfEmpty(attr(n, "predCovers"))
	o.lazy["checks"] = func(ctx context.Context, _ call) (any, error) { return e.conditionChecks(ctx, o.hops, h) }
}

// slotted are the nodes of kind k one hop of family fam from h reaches in direction dir, in slot order.
func (e *Engine) slotted(ctx context.Context, h, fam string, dir query.Direction, k query.NodeKind, row rowFunc) ([]*obj, error) {
	return e.slottedAs(ctx, h, fam, "", dir, k, row)
}

// slottedAs is slotted over the hops of form alone; of every form where it is "".
func (e *Engine) slottedAs(ctx context.Context, h, fam, form string, dir query.Direction, k query.NodeKind, row rowFunc) ([]*obj, error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: []string{h}, Family: fam, Dir: dir}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	eds := slices.Clone(s.Edges)
	slices.SortStableFunc(eds, func(a, b query.Edge) int { return cmp.Compare(a.Slot, b.Slot) })
	out := []*obj{}
	for _, ed := range eds {
		if v, ok := w.byID[ed.To]; ok && v.Kind == k && v.Handle != h && (form == "" || ed.Form == form) {
			out = append(out, row(v, w))
		}
	}
	return out, nil
}
