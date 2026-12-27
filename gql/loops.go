package gql

import (
	"context"
	"regexp"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The loops of a body (memgraph held_n4.go: a block's loop rows to the headers of the loops it is in; induction.go:
// a header's rows to its counter's join, start, step, bound and test). A loop is its header block, and every field
// reads a stored row or attribute of it.

// counterDirections are the schema's CounterDirection values: the induction attribute's, without the zero name a
// header with no recognised counter shows.
var counterDirections = []string{"Up", "Down"}

// loops answers Query.loops and Function.loops (owner: the function's node; nil for Query.loops): one hop of owns
// from the functions to their blocks, ended at the loop headers (the blocks a loop row reaches), with a break at
// each function whose derived facts are absent, where no loop row is stored.
func (e *Engine) loops(ctx context.Context, a map[string]any, owner *query.Node) (any, error) {
	header := map[string]any{"kinds": []string{"block"},
		"has": []any{map[string]any{"family": "loop", "adj": "in", "to": map[string]any{"kinds": []string{"block"}}}}}
	if b, ok := a["counter"].(bool); ok {
		if b {
			header["induction"] = counterDirections
		} else {
			header["not"] = map[string]any{"induction": counterDirections}
		}
	}
	q := map[string]any{"ask": "follow", "direction": "forward",
		"rules": []any{map[string]any{"via": "owns", "family": "owns", "adj": "out", "from": map[string]any{"kinds": []string{"callable"}},
			"to": map[string]any{"kinds": []string{"block"}}, "stop": true}},
		"ends": []any{map[string]any{"name": "target", "when": header}},
		"breaks": []any{map[string]any{"kind": "absent", "fromAttr": "deriveReason",
			"detail": "its derived facts are absent: its loops are not stored",
			"when":   map[string]any{"kinds": []string{"callable"}, "deriveStatus": []string{"Absent"}}, "farKey": "self", "far": "none_stored"}}}
	var r recipe
	if owner != nil {
		s, err := queryStep(q, []string{owner.Handle}, true)
		if err != nil {
			return nil, err
		}
		r = recipe{s}
	} else {
		w := production(boolArg(a, "tests"))
		var preds []map[string]any
		if s := strArg(a, "in"); s != "" {
			preds = append(preds, nameOf("path", "^"+regexp.QuoteMeta(s)))
		}
		if s := strArg(a, "owner"); s != "" {
			preds = append(preds, nameOf("callable", nameRegex(s)))
		}
		names(w, preds...)
		fns, err := findStep([]string{"callable"}, w)
		if err != nil {
			return nil, err
		}
		hop, err := queryStep(q, nil, true)
		if err != nil {
			return nil, err
		}
		hop.Do, hop.Args = doFrom, []int{0}
		r = recipe{fns, hop}
	}
	o, err := e.list(ctx, r, "Loop", e.loopRow)
	if err != nil || e.rn.rd.LoopsRecorded() {
		return o, err
	}
	o.vals["complete"] = false
	o.lazy["gaps"] = func(context.Context, call) (any, error) {
		return append(e.gaps(o.page.sec), notRecorded("the generation does not record which blocks its loops hold")), nil
	}
	return o, nil
}

// loopRow is the loop whose header is block node n: the one row of a Loop, with every field of it, wherever a loop
// is given (Query.loops, Function.loops, Block.loops, Op.loops). s is the section n was read in, nil for a header
// read alone.
func (e *Engine) loopRow(n *query.Node, s *section) *obj {
	o := newObj("Loop")
	h := n.Handle
	o.vals["header"] = e.blockRow(n, s)
	o.vals["region"] = nilIfEmpty(isLoop(attrs(n, "region")))
	o.lazy["blocks"] = func(ctx context.Context, _ call) (any, error) { return e.loopBlocks(ctx, h) }
	o.vals["counter"] = (*obj)(nil)
	if d := attr(n, "induction"); slices.Contains(counterDirections, d) {
		o.vals["counter"] = e.loopCounter(o, h, d)
	}
	o.lazy["test"] = func(ctx context.Context, _ call) (any, error) { return e.blockCondition(ctx, h) }
	o.lazy["over"] = func(ctx context.Context, _ call) (any, error) {
		over, _, _, err := e.turns(ctx, n)
		return over, err
	}
	o.lazy["rounds"] = func(ctx context.Context, _ call) (any, error) {
		_, rounds, _, err := e.turns(ctx, n)
		return rounds, err
	}
	o.lazy["counted"] = func(ctx context.Context, _ call) (any, error) {
		_, _, counted, err := e.turns(ctx, n)
		return counted, err
	}
	return o
}

// loopBlocks answers Loop.blocks for the loop of header handle h: the blocks with a loop row to it, itself among them.
func (e *Engine) loopBlocks(ctx context.Context, h string) (any, error) {
	s, err := queryStep(map[string]any{"ask": "follow", "direction": "forward",
		"rules": []any{map[string]any{"via": "holds", "family": "loop", "adj": "in", "from": map[string]any{"kinds": []string{"block"}},
			"to": map[string]any{"kinds": []string{"block"}}, "stop": true}},
		"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"block"}}}}}, []string{h}, true)
	if err != nil {
		return nil, err
	}
	return e.list(ctx, recipe{s}, "Block", e.blockRow)
}

// blockLoops answers Block.loops for the block of handle h: one hop of its loop rows, each reaching the header of a
// loop it is in (a header's own row reaches itself). Null where its loop rows are not stored (a generation made
// before they were, a function whose derived facts are absent): no row there does not say the block is in no loop.
func (e *Engine) blockLoops(ctx context.Context, b *hopBatch, h string) (any, error) {
	if !e.rn.rd.LoopsRecorded() {
		return (*obj)(nil), nil
	}
	fn, err := e.ownerNode(ctx, b, h)
	if err != nil {
		return nil, err
	}
	if fn == nil || attr(fn, "deriveStatus") == "Absent" {
		return (*obj)(nil), nil
	}
	s, err := queryStep(map[string]any{"ask": "follow", "direction": "forward",
		"rules": []any{map[string]any{"via": "in the loop of", "family": "loop", "adj": "out", "from": map[string]any{"kinds": []string{"block"}},
			"to": map[string]any{"kinds": []string{"block"}}, "stop": true}},
		// an end is a header, a block a loop row reaches: the block asked is one only where it heads a loop itself
		"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"block"},
			"has": []any{map[string]any{"family": "loop", "adj": "in", "to": map[string]any{"kinds": []string{"block"}}}}}}}}, []string{h}, true)
	if err != nil {
		return nil, err
	}
	return e.list(ctx, recipe{s}, "Loop", e.loopRow)
}

// loopCounter is the counter of loop row l, of header handle h, whose stored direction is dir. Its rows are read with
// the page's other loops (l's batch).
func (e *Engine) loopCounter(l *obj, h, dir string) *obj {
	c := newObj("LoopCounter")
	c.vals["direction"] = dir
	c.lazy["value"] = func(ctx context.Context, _ call) (any, error) {
		n, err := e.counterRow(ctx, l.hops, h, "induction")
		if err != nil {
			return nil, err
		}
		if n == nil {
			return nil, defect("loop header %s holds a counter direction and no induction row", h)
		}
		return e.opRow(n, nil), nil
	}
	c.lazy["local"] = func(ctx context.Context, _ call) (any, error) {
		n, err := e.counterRow(ctx, l.hops, h, "induction")
		if err != nil || n == nil {
			return nil, err
		}
		return nilIfEmpty(attr(n, "mergeLocal")), nil
	}
	c.lazy["start"] = func(ctx context.Context, _ call) (any, error) { return e.counterOp(ctx, l.hops, h, "induction-start") }
	c.lazy["step"] = func(ctx context.Context, _ call) (any, error) { return e.counterOp(ctx, l.hops, h, "induction-step") }
	c.lazy["bound"] = func(ctx context.Context, _ call) (any, error) { return e.counterOp(ctx, l.hops, h, "induction-bound") }
	c.lazy["test"] = func(ctx context.Context, _ call) (any, error) {
		n, err := e.counterRow(ctx, l.hops, h, "induction-test")
		if err != nil || n == nil {
			return (*obj)(nil), err
		}
		return e.predicateRow(n, nil), nil
	}
	return c
}

// counterRow is the node the one row of family from loop header h reaches (each induction family holds at most one
// row per header), nil where it holds none.
func (e *Engine) counterRow(ctx context.Context, b *hopBatch, h, family string) (*query.Node, error) {
	ns, err := e.hop(ctx, b, h, family, query.Forward)
	if err != nil || len(ns) == 0 {
		return nil, err
	}
	return ns[0], nil
}

// counterOp is counterRow's node as an operation, null where the header holds no row of family.
func (e *Engine) counterOp(ctx context.Context, b *hopBatch, h, family string) (any, error) {
	n, err := e.counterRow(ctx, b, h, family)
	if err != nil || n == nil {
		return (*obj)(nil), err
	}
	return e.opRow(n, nil), nil
}
