package gql

import (
	"context"
	"regexp"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// The control blocks of a body (memgraph held_n4.go: region, regionFlags, induction, returnOrigin; the exits
// predicate): each list is one find over block nodes.

// switchRegions are the regions with arms, which have or lack a default one.
var switchRegions = []string{"Switch", "TypeSwitch", "Select"}

// regions answers Query.regions and Function.regions (owner: the function's node; nil for Query.regions).
func (e *Engine) regions(ctx context.Context, a map[string]any, owner *query.Node) (any, error) {
	find := func(sc scope) (recipe, error) { return regionsFind(a, owner, sc) }
	sc, err := e.bodyScope(ctx, a, owner)
	if err != nil {
		return nil, err
	}
	r, err := find(sc)
	if err != nil {
		return nil, err
	}
	o, err := e.list(ctx, r, "Block", e.blockRow)
	if err != nil || owner != nil {
		return o, err
	}
	if err := e.leftOutGaps(ctx, o, a, sc, []string{"owner"}, find); err != nil {
		return nil, err
	}
	return o, e.unseenOwner(ctx, o, a, sc)
}

// regionsFind is the recipe of regions over the code of sc.
func regionsFind(a map[string]any, owner *query.Node, sc scope) (recipe, error) {
	w := sc.find()
	var preds []map[string]any
	if s := strArg(a, "in"); s != "" {
		preds = append(preds, nameOf("path", "^"+regexp.QuoteMeta(s)))
	}
	if s := strArg(a, "owner"); s != "" {
		preds = append(preds, nameOf("callable", nameRegex(s)))
		sc.own(w)
	}
	names(w, preds...)
	kinds := listArg(a, "kind")
	if b, ok := a["hasDefault"].(bool); ok {
		if len(kinds) == 0 {
			kinds = switchRegions
		}
		if b {
			w["regionFlags"] = []string{"HasDefault"}
		} else {
			w["not"] = map[string]any{"regionFlags": []string{"HasDefault"}}
		}
	}
	if len(kinds) == 0 {
		w["region"] = regionKinds
	} else {
		w["region"] = kinds
	}
	return blocksFind(w, owner)
}

// blocks lists the blocks w holds of: those owner owns (one hop of owns from its node), or with no owner every block
// of the generation.
func (e *Engine) blocks(ctx context.Context, w when, owner *query.Node) (any, error) {
	r, err := blocksFind(w, owner)
	if err != nil {
		return nil, err
	}
	return e.list(ctx, r, "Block", e.blockRow)
}

func blocksFind(w when, owner *query.Node) (recipe, error) {
	s, err := findStep([]string{"block"}, w)
	if err != nil {
		return nil, err
	}
	r := recipe{s}
	if owner != nil {
		own, err := ownedStep(owner.Handle, []string{"block"}, w)
		if err != nil {
			return nil, err
		}
		r = asked(own, r)
	}
	return r, nil
}

// regionKinds are the schema's RegionKind values.
var regionKinds = []string{"ForLoop", "InfiniteLoop", "RangeLoop", "Switch", "TypeSwitch", "Select", "Labeled", "Try", "Assembly"}

// exitKinds are the schema's ExitKind values: how a block leaves its function.
var exitKinds = []string{"Return", "Panic", "NoReturn"}

// branchingExits are the exits of a branching block (Block.exit): its successors are the sides of a decision, a
// branch's two or a select's arms.
var branchingExits = []string{"Branch", "Select"}

// exits answers Function.exits: the blocks of the function leaving it by a return, a panic or a call that does not
// return.
func (e *Engine) exits(ctx context.Context, a map[string]any, owner *query.Node) (any, error) {
	w := when{}
	if ks := listArg(a, "kind"); len(ks) > 0 {
		w["exits"] = ks
	} else {
		w["exits"] = exitKinds
	}
	return e.blocks(ctx, w, owner)
}

func (e *Engine) blockRow(n *query.Node, _ *section) *obj {
	o := newObj("Block")
	h := n.Handle
	o.lazy["owner"] = func(ctx context.Context, _ call) (any, error) { return e.owner(ctx, o.hops, h) }
	region := orEmpty(attrs(n, "region"))
	o.vals["region"] = region
	flags := attrs(n, "regionFlags")
	o.vals["hasDefault"] = nil
	if slices.ContainsFunc(region, func(r string) bool { return slices.Contains(switchRegions, r) }) {
		o.vals["hasDefault"] = slices.Contains(flags, "HasDefault")
	}
	o.vals["fallthrough"] = slices.Contains(flags, "Fallthrough")
	// a block with no recognised induction variable shows the direction enum's zero name: no direction, null
	o.vals["induction"] = nil
	if d := attr(n, "induction"); d != "" && d != "Invalid" {
		o.vals["induction"] = d
	}
	o.vals["exit"] = nil // the exit join, which no exit row names, shows the exit enum's zero name: none
	if x := attr(n, "exit"); x != "" && x != "Invalid" {
		o.vals["exit"] = x
	}
	o.vals["returnOrigin"] = orEmpty(attrs(n, "returnOrigin"))
	e.blockFields(o, n)
	return o
}
