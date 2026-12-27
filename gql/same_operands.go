package gql

import (
	"cmp"
	"context"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// Op.sameOperands: whether an operation's two value operands are one value by the stored facts. A value's identity is
// its value class (the member row to a class of basis value: the ops of one callable computing one value), else the
// value its identity row names (a use of one definition), else itself; two operands are one value when their
// identities are one. Two reads of one field with a write between are in no one class, two calls of one callee are
// two values (whether the callee is pure is not stored): neither is the same value. A conversion of each operand of
// one kind (int(x) and int(x)) is compared through to what it converts. Three one-hop answers, no fact
// computed.

// valueClassBasis is the basis attribute of a value class (memgraph similarity.go's classBasisVocab).
const valueClassBasis = "value"

// sameOperands answers Op.sameOperands for the operation of handle h: null when it has other than two value
// operands.
func (e *Engine) sameOperands(ctx context.Context, h string) (any, error) {
	ops, err := e.valueOperands(ctx, []string{h})
	if err != nil {
		return nil, err
	}
	pair := ops[h]
	if len(pair) != 2 {
		return nil, nil
	}
	a, b := pair[0], pair[1]
	if ca, cb := conversionOf(a), conversionOf(b); ca != "" && ca == cb {
		inner, err := e.valueOperands(ctx, []string{a.Handle, b.Handle})
		if err != nil {
			return nil, err
		}
		if ia, ib := inner[a.Handle], inner[b.Handle]; len(ia) == 1 && len(ib) == 1 {
			a, b = ia[0], ib[0]
		}
	}
	ids, err := e.valueIdentities(ctx, []string{a.Handle, b.Handle})
	if err != nil {
		return nil, err
	}
	return ids[a.Handle] == ids[b.Handle], nil
}

// conversionOf is a Convert op's kind ("" for any other op).
func conversionOf(n *query.Node) string {
	if attr(n, "op") != "Convert" {
		return ""
	}
	return "Convert " + attr(n, "opSub")
}

// valueOperands are the value operands of each operation of hs, in slot order (one hop of operand, backward): the
// values it uses, the operation itself left out.
func (e *Engine) valueOperands(ctx context.Context, hs []string) (map[string][]*query.Node, error) {
	s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: hs, Family: "operand", Dir: query.Backward}})
	if err != nil {
		return nil, err
	}
	w := wrap(s)
	eds := slices.Clone(s.Edges)
	slices.SortStableFunc(eds, func(a, b query.Edge) int { return cmp.Compare(a.Slot, b.Slot) })
	out := make(map[string][]*query.Node, len(hs))
	for _, ed := range eds {
		from, ok := w.byID[ed.From]
		if !ok {
			continue
		}
		v, ok := w.byID[ed.To]
		if !ok || v.Kind != query.NodeValue || v.Handle == from.Handle {
			continue
		}
		out[from.Handle] = append(out[from.Handle], v)
	}
	return out, nil
}

// valueIdentities is each value of hs's identity: its value class, else the value its identity row names, else
// itself.
func (e *Engine) valueIdentities(ctx context.Context, hs []string) (map[string]string, error) {
	ids := make(map[string]string, len(hs))
	for _, h := range hs {
		ids[h] = h
	}
	for _, fam := range []string{"identity", "member"} { // a value class decides over an identity row: read it last
		s, err := e.rn.run(ctx, recipe{{Do: doNeighbours, Starts: hs, Family: fam, Dir: query.Backward}})
		if err != nil {
			return nil, err
		}
		w := wrap(s)
		for _, ed := range s.Edges {
			from, ok := w.byID[ed.From]
			to, ok2 := w.byID[ed.To]
			if !ok || !ok2 || to.Handle == from.Handle {
				continue
			}
			switch {
			case fam == "member" && to.Kind == "class" && attr(to, "basis") == valueClassBasis:
				ids[from.Handle] = to.Handle
			case fam == "identity" && to.Kind == query.NodeValue:
				ids[from.Handle] = to.Handle
			}
		}
	}
	return ids, nil
}
