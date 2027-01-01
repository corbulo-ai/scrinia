package gql

import (
	"context"
	"path"
	"regexp"
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// types answers the type declarations root: the declaration nodes the load joined from the stored declaration rows
// (memgraph typedecls.go), by name, declaring file and kind.
func (e *Engine) types(ctx context.Context, a map[string]any) (any, error) {
	w := when{}
	preds := []map[string]any{nameOf("type", ".")}
	if s := strArg(a, "named"); s != "" {
		preds = []map[string]any{nameOf("type", nameRegex(s))}
	}
	if s := strArg(a, "in"); s != "" {
		preds = append(preds, nameOf("path", "^"+regexp.QuoteMeta(s)))
	}
	names(w, preds...)
	if ks := listArg(a, "kind"); len(ks) > 0 {
		w["typeKind"] = ks
	}
	s, err := findStep([]string{"decl"}, w)
	if err != nil {
		return nil, err
	}
	return e.list(ctx, recipe{s}, "Type", e.typeRow)
}

// typeRow is a type declaration's row; one outside the repository is its name alone.
func (e *Engine) typeRow(n *query.Node, _ *section) *obj {
	o := newObj("Type")
	o.vals["name"] = e.short(n.Name)
	o.vals["place"] = nilIfEmpty(place(n))
	o.vals["kind"] = nilIfEmpty(attr(n, "typeKind"))
	o.vals["aliasOf"] = nilIfEmpty(attr(n, "aliasOf"))
	o.vals["underlying"] = nilIfEmpty(attr(n, "underlying"))
	o.vals["source"] = nilIfEmpty(e.source(n.File, n.Line))
	visibilityFields(o, n)
	o.lazy["abstract"] = func(context.Context, call) (any, error) { return yesNoAttr(n, "abstract") }
	o.lazy["storage"] = func(ctx context.Context, _ call) (any, error) { return e.layoutOf(ctx, n) }
	o.vals["distance"] = nil // an ancestors row's own (ancestors)
	h := n.Handle
	rel := func(name string, rs []typeRule, kind string, row rowFunc) {
		o.lazy[name] = func(ctx context.Context, _ call) (any, error) {
			return e.typeRelation(ctx, h, rs, kind, row)
		}
	}
	toTypes := []string{"decl"}
	rel("fields", []typeRule{{family: "type-field", adj: "out", to: toTypes}}, "Field", e.fieldRow)
	rel("inherits", []typeRule{{family: "link", adj: "out", edges: []string{"TInherits"}, to: toTypes}}, "Type", e.typeRow)
	rel("embeds", []typeRule{{family: "link", adj: "out", edges: []string{"TEmbeds"}, to: toTypes}}, "Type", e.typeRow)
	rel("implements", []typeRule{{family: "link", adj: "out", edges: []string{"TImplements"}, to: toTypes},
		{family: "implements", adj: "out", to: toTypes}}, "Type", e.typeRow)
	o.lazy["ancestors"] = func(ctx context.Context, _ call) (any, error) { return e.ancestors(ctx, h) }
	rel("subtypes", []typeRule{{family: "link", adj: "in", edges: []string{"TInherits", "TEmbeds", "TImplements"}, to: toTypes},
		{family: "implements", adj: "in", to: toTypes}}, "Type", e.typeRow)
	rel("usedByFields", []typeRule{{family: "type-use", adj: "in", to: []string{"decl"}}}, "Field", e.fieldRow)
	rel("usedByFunctions", []typeRule{{family: "type-use", adj: "in", to: []string{"callable"}}}, "Function", e.functionRow)
	if attr(n, "typeKind") == "Interface" && !strings.HasPrefix(n.File, libraryPlaces) && fitsByShape(n.File) {
		own := o.lazy["subtypes"]
		o.lazy["subtypes"] = func(ctx context.Context, c call) (any, error) {
			v, err := own(ctx, c)
			if l, ok := v.(*obj); ok && err == nil {
				addGaps(l, []*obj{libraryGap(e.short(n.Name), "the types of the repository that fit are listed. A library's type that has the methods fits too, "+
					"and is not looked for: read what the interface is given")})
			}
			return v, err
		}
	}
	if strings.HasPrefix(n.File, libraryPlaces) {
		// what else the library has of the type is not in the graph
		for _, name := range []string{"subtypes", "usedByFields", "usedByFunctions"} {
			own := o.lazy[name]
			o.lazy[name] = func(ctx context.Context, c call) (any, error) {
				v, err := own(ctx, c)
				if l, ok := v.(*obj); ok && err == nil {
					addGaps(l, []*obj{libraryGap(e.short(n.Name), "a library's type: which types, fields and functions of the library itself use it is known "+
						"only as far as the repository can name them. "+howToRead)})
				}
				return v, err
			}
		}
	}
	o.lazy["presets"] = func(ctx context.Context, _ call) (any, error) { return e.presets(ctx, n) }
	return o
}

// ancestors are the bases the inherits of the type of handle h reach, transitively; each row's distance is the number
// of inherits steps of the answer's path to it (the fewest: pathEdges), read off the answer, never walked again.
func (e *Engine) ancestors(ctx context.Context, h string) (any, error) {
	r, err := relationRecipe(h, []typeRule{{family: "link", adj: "out", edges: []string{"TInherits"}, to: []string{"decl"}}}, true)
	if err != nil {
		return nil, err
	}
	return e.list(ctx, r, "Type", func(n *query.Node, sec *section) *obj {
		o := e.typeRow(n, sec)
		id := n.ID
		delete(o.vals, "distance")
		o.lazy["distance"] = func(ctx context.Context, _ call) (any, error) {
			_, edges, err := e.pathEdges(ctx, r, id)
			if err != nil {
				return nil, err
			}
			return len(edges), nil
		}
		return o
	})
}

// declaredTypes are the repository types the declaration of handle h (a field, or a function's parameters and
// results) is declared with.
func (e *Engine) declaredTypes(ctx context.Context, h string) (any, error) {
	return e.typeRelation(ctx, h, []typeRule{{family: "type-use", adj: "out", to: []string{"decl"}}}, "Type", e.typeRow)
}

// typeRule is one hop of a type relation: a stored family in one direction, of the edge kinds listed (none: any),
// to nodes of the kinds listed.
type typeRule struct {
	family, adj string
	edges, to   []string
}

// typeRelation is the written follow of rules from h, one hop (ancestors is the transitive one).
func (e *Engine) typeRelation(ctx context.Context, h string, rs []typeRule, kind string, row rowFunc) (any, error) {
	r, err := relationRecipe(h, rs, false)
	if err != nil {
		return nil, err
	}
	return e.list(ctx, r, kind, row)
}

// relationRecipe is the written follow of rules from h (typeRelation).
func relationRecipe(h string, rs []typeRule, transitive bool) (recipe, error) {
	in := []string{"value"}
	if transitive {
		in = []string{"value", "to"}
	}
	var rules []any
	ends := []string{"decl", "callable"}
	for _, r := range rs {
		for _, k := range r.to {
			if !slices.Contains(ends, k) {
				ends = append(ends, k) // a rule's own kinds end it (a body-local parameter's Param op)
			}
		}
		ru := map[string]any{"via": r.family, "family": r.family, "adj": r.adj, "to": map[string]any{"kinds": r.to},
			"inLanes": in, "lane": "to", "stop": !transitive}
		if len(r.edges) > 0 {
			ru["edge"] = map[string]any{"kinds": r.edges}
		}
		rules = append(rules, ru)
	}
	q := map[string]any{"ask": "follow", "direction": "forward", "lanes": []string{"value", "to"}, "rules": rules,
		"ends": []any{map[string]any{"name": "target", "inLanes": []string{"to"}, "when": map[string]any{"kinds": ends}}}}
	s, err := queryStep(q, []string{h}, true)
	if err != nil {
		return nil, err
	}
	return recipe{s}, nil
}

// dispatchKinds are the DispatchKind values of the held dispatch attribute's (memgraph held_dispatch.go); a node with
// none is no call (null).
var dispatchKinds = map[string]any{"exact": "Exact", "candidate_set": "CandidateSet", "function_value": "FunctionValue",
	"unresolved": "Unresolved"}

// typesNamed are the type declarations of the full names given, exactly (a dispatch's types); an empty list for
// none.
func (e *Engine) typesNamed(ctx context.Context, full []string) (any, error) {
	qs := make([]string, len(full))
	for i, n := range full {
		qs[i] = regexp.QuoteMeta(n)
	}
	re := "^$a" // matches nothing: no names
	if len(qs) > 0 {
		re = "^(" + strings.Join(qs, "|") + ")$"
	}
	w := when{}
	names(w, nameOf("type", re))
	s, err := findStep([]string{"decl"}, w)
	if err != nil {
		return nil, err
	}
	return e.list(ctx, recipe{s}, "Type", e.typeRow)
}

// fitsByShape reports whether in the language of file a type is an interface's by its methods, without naming it (Go, TypeScript): a type of
// a library may then fit an interface of the repository, of which it knows nothing.
func fitsByShape(file string) bool {
	return slices.Contains([]string{".go", ".ts", ".tsx", ".mts", ".cts"}, path.Ext(file))
}
