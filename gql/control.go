package gql

import (
	"context"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// What always runs before and after a block, and the decisions it depends on (memgraph held_n4.go: a block's dom and
// postdom rows to its immediate dominator and post-dominator; control_blocks.go: a CControlDep row from the deciding
// block; no_dominator.go: why a block has no row of a tree). Every field reads a stored row or attribute of the block.

// noDominators and noPostDominators are the schema's NoDominator and NoPostDominator values: the attributes' keys.
var (
	noDominators     = []string{"Entry", "Unreachable", "ExitJoin", "NotStored"}
	noPostDominators = []string{"Ends", "NeverLeaves", "Unreachable", "ExitJoin", "NotStored"}
)

// treeUnstated are the values of the two attributes under which the index states nothing of the block's place in
// the tree: what is above it there is not known, where under Entry and Ends it is known to be nothing.
var treeUnstated = []string{"NeverLeaves", "Unreachable", "ExitJoin", "NotStored"}

// controlFields adds to o, block node n's row, its dominators, its post-dominators and the decisions it depends on.
func (e *Engine) controlFields(o *obj, n *query.Node) {
	h := n.Handle
	for _, t := range []struct {
		family, one, all, none string
		why                    string // the block's reason for having no row of the tree
		values                 []string
	}{
		{"dom", "dominator", "dominators", "noDominator", attr(n, "noDominator"), noDominators},
		{"postdom", "postDominator", "postDominators", "noPostDominator", attr(n, "noPostDominator"), noPostDominators},
	} {
		o.vals[t.none] = nil
		if slices.Contains(t.values, t.why) {
			o.vals[t.none] = t.why
		}
		o.lazy[t.one] = func(ctx context.Context, _ call) (any, error) {
			ns, err := e.hop(ctx, o.hops, h, t.family, query.Forward)
			if err != nil {
				return nil, err
			}
			switch {
			case len(ns) > 1:
				return nil, defect("block %s holds %d %s rows: a block has one %s", h, len(ns), t.family, t.one)
			case len(ns) == 1 && t.why != "":
				return nil, defect("block %s holds a %s row and the reason %s for having none", h, t.family, t.why)
			case len(ns) == 0 && t.why == "":
				return nil, defect("block %s holds no %s row and no reason for having none", h, t.family)
			case len(ns) == 0:
				return (*obj)(nil), nil
			}
			return e.blockRow(ns[0], nil), nil
		}
		o.lazy[t.all] = func(ctx context.Context, _ call) (any, error) {
			if slices.Contains(treeUnstated, t.why) {
				return (*obj)(nil), nil
			}
			// the rows repeated from the block: its immediate one, that one's, up to the tree's root; the block the
			// follow starts at is an end of it and no block above itself, so it is taken out
			up, err := queryStep(map[string]any{"ask": "follow", "direction": "forward",
				"rules": []any{map[string]any{"via": t.one, "family": t.family, "adj": "out", "from": map[string]any{"kinds": []string{"block"}},
					"to": map[string]any{"kinds": []string{"block"}}}},
				"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"block"}}}}}, []string{h}, true)
			if err != nil {
				return nil, err
			}
			self, err := selfStep([]string{h}, "block")
			if err != nil {
				return nil, err
			}
			return e.list(ctx, combined(query.AskMinus, recipe{up}, recipe{self}), "Block", e.blockRow)
		}
	}
	// a block outside the post-dominator tree has no stated dependence: the rows are made along that tree
	stated := !slices.Contains(treeUnstated, attr(n, "noPostDominator"))
	o.lazy["decidedBy"] = func(ctx context.Context, _ call) (any, error) {
		if !stated {
			return nil, nil
		}
		rows, err := e.hopRows(ctx, o.hops, h, "control", query.Backward)
		if err != nil {
			return nil, err
		}
		out := []*obj{}
		for _, r := range rows {
			if r.kind != "CControlDep" {
				continue
			}
			c := newObj("CrossedCondition")
			c.vals["side"] = r.form
			c.vals["block"] = e.blockRow(r.node, nil)
			bh := r.node.Handle
			c.lazy["condition"] = func(ctx context.Context, _ call) (any, error) { return e.blockCondition(ctx, bh) }
			out = append(out, c)
		}
		return out, nil
	}
}

// conditionChecks answers Condition.checks for the test of predicate node h: the field reads the branch it decides
// tests, its block's checks rows, by one follow from the test to its block and on to the reads. Null on a test below
// its branch's root, which holds no row of its own (read with the rows of batch b), and in a generation made before
// the reads were stored: no row there does not say the test reads no field.
func (e *Engine) conditionChecks(ctx context.Context, b *hopBatch, h string) (any, error) {
	if !e.rn.rd.ChecksRecorded() {
		return (*obj)(nil), nil
	}
	above, err := e.hop(ctx, b, h, "pred", query.Backward)
	if err != nil {
		return nil, err
	}
	if !slices.ContainsFunc(above, func(n *query.Node) bool { return n.Kind == query.NodeBlock }) {
		return (*obj)(nil), nil
	}
	s, err := queryStep(map[string]any{"ask": "follow", "direction": "forward",
		"rules": []any{
			map[string]any{"via": "decides", "family": "pred", "adj": "in", "from": map[string]any{"kinds": []string{"pred"}},
				"to": map[string]any{"kinds": []string{"block"}}},
			map[string]any{"via": "checks", "family": "checks", "adj": "out", "from": map[string]any{"kinds": []string{"block"}},
				"to": map[string]any{"kinds": []string{"value"}}, "stop": true}},
		"ends": []any{map[string]any{"name": "target", "when": map[string]any{"kinds": []string{"value"}}}}}, []string{h}, true)
	if err != nil {
		return nil, err
	}
	return e.list(ctx, recipe{s}, "Op", e.opRow)
}
