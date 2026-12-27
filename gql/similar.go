package gql

import (
	"context"
	"slices"
	"strconv"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// similarityBases are the similarity layer's class bases as the held basis attribute names them, by their
// SimilarityBasis enum value (model.ClassBasis): what joins a class's members.
var similarityBases = map[string]string{"receiver-signature": "ReceiverSignature", "dir-signature": "DirSignature",
	"implementation": "Implementation", "factory": "Factory", "shape-argument": "ShapeArgument",
	"shape-condition": "ShapeCondition", "shape-switch": "ShapeSwitch", "shape-return": "ShapeReturn",
	"receiver-arity": "ReceiverArity", "dir-arity": "DirArity"}

// similarities answers the root similarities field: the generation's similarity layer classes (a value class, the
// ops of one callable computing one value, is no similarity class), narrowed by basis.
func (e *Engine) similarities(ctx context.Context, a map[string]any) (any, error) {
	held := map[string]string{}
	for h, v := range similarityBases {
		held[v] = h
	}
	var bases []string
	for _, b := range listArg(a, "basis") {
		bases = append(bases, held[b])
	}
	if len(bases) == 0 {
		for h := range similarityBases {
			bases = append(bases, h)
		}
	}
	slices.Sort(bases)
	s, err := findStep([]string{"class"}, when{"basis": bases})
	if err != nil {
		return nil, err
	}
	return e.unGroupedList(ctx, recipe{s}, "SimilarClass", e.similarClassRow)
}

// similar answers Function.similar: the similarity classes callable h is a member of (one hop of member, in).
func (e *Engine) similar(ctx context.Context, h string) (any, error) {
	r, err := relationRecipe(h, []typeRule{{family: "member", adj: "in", to: []string{"class"}}}, false)
	if err != nil {
		return nil, err
	}
	return e.unGroupedList(ctx, r, "SimilarClass", e.similarClassRow)
}

// unGroupedList is list without the group form: its rows are no answer group <answer> <key> serves.
func (e *Engine) unGroupedList(ctx context.Context, r recipe, kind string, row rowFunc) (*obj, error) {
	s, id, err := e.answer(ctx, r, kind)
	if err != nil {
		return nil, err
	}
	return e.pageOf(&page{id: id, kind: kind, recipe: r, sec: s, rows: s.results(), row: row}), nil
}

// similarClassRow is a similarity class: its basis, its key, its member count (null where it is not whole) and whether
// the class is whole; its member functions and member operations (one hop of member, out).
func (e *Engine) similarClassRow(n *query.Node, _ *section) *obj {
	o := newObj("SimilarClass")
	o.vals["basis"] = nilIfEmpty(similarityBases[attr(n, "basis")])
	o.vals["key"] = attr(n, "key")
	o.vals["complete"] = attr(n, "complete") == "yes"
	// a class that is not whole (a per-scope load does not hold every member, or a run unit or a callable's shape of
	// its scope is not known: memgraph similarity.go complete) has no count: its stored number may miss members
	o.vals["count"] = nil
	if c, err := strconv.Atoi(attr(n, "count")); err == nil && o.vals["complete"] == true {
		o.vals["count"] = c
	}
	h := n.Handle
	o.lazy["functions"] = func(ctx context.Context, _ call) (any, error) {
		r, err := relationRecipe(h, []typeRule{{family: "member", adj: "out", to: []string{"callable"}}}, false)
		if err != nil {
			return nil, err
		}
		return e.list(ctx, r, "Function", e.functionRow)
	}
	o.lazy["ops"] = func(ctx context.Context, _ call) (any, error) {
		r, err := relationRecipe(h, []typeRule{{family: "member", adj: "out", to: []string{"value"}}}, false)
		if err != nil {
			return nil, err
		}
		return e.list(ctx, r, "Op", e.opRow)
	}
	return o
}
