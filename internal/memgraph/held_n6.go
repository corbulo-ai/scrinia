package memgraph

import (
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// The N6 held attributes, on wiring items (AcrossWiring, the stored form of an entry's route):
// entryMethod, a route's RequestMethod; entryPath, its path without a method token, exactly as stored (a constant
// path only: a path that is no constant is stored NoStr and has none); pathParts, the path of a registration that is no
// constant, model.DynamicPart in the place of its parts that are none.
func init() {
	registerAttrs(
		&heldAttr{Name: "entryMethod", Carriers: kinds(KindWiring), Vocab: enumVocab(model.RequestMethodValues()),
			Valid: func(v uint32) bool { return model.RequestMethod(v).Valid() },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				if w, i, ok := gr.wiringOf(n); ok && w.Method[i] != model.MethodNone {
					visit(uint32(w.Method[i]))
				}
			}},
		&heldAttr{Name: "entryPath", Carriers: kinds(KindWiring), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if w, i, ok := gr.wiringOf(n); ok && w.Path[i] != model.NoStr {
				visit(gr.fns[gr.Owner[n]].x.Strings.At(w.Path[i]))
			}
		}},
		&heldAttr{Name: "pathParts", Carriers: kinds(KindWiring), Keys: func(gr *Graph, n uint32, visit func(string)) {
			if w, i, ok := gr.wiringOf(n); ok && int(i) < len(w.PathParts) && w.PathParts[i] != model.NoStr {
				text, _ := model.ResolveDynamic(gr.fns[gr.Owner[n]].x.Strings.At(w.PathParts[i]), nil)
				visit(text)
			}
		}},
	)
}

// wiringOf is wiring node n's stored row.
func (gr *Graph) wiringOf(n uint32) (*model.AcrossWiring, uint32, bool) {
	if gr.Kinds[n] != KindWiring {
		return nil, 0, false
	}
	c := gr.Owner[n]
	if c == model.NoIndex || !gr.Fn(c) || gr.fns[c].x == nil {
		return nil, 0, false
	}
	w := &gr.fns[c].x.Wiring
	i := gr.Local(n)
	return w, i, i < uint32(len(w.Method))
}

// itemOpen are the reasons of an Open wiring item no walk or rule of the routes question reads, with the break each
// makes. DynamicName is not one: the question breaks at an item flagged FlagDynamicName itself (queries/routes.json).
var itemOpen = map[model.Reason]struct{ kind, detail string }{
	model.ReasonNotBuilt: {"not_modelled", "the %s is stored open: a part of its registration is not built (an argument " +
		"its rule does not read, such as a keyword argument; a handler held in a field; a router whose maker is not found)"},
	model.ReasonLibraryBodyNotImported: {"no_rule", "the %s is stored open: its handler is a method a framework looks up by name on " +
		"a class whose bases reach a library class the run does not read, which may serve other request methods (a class view)"},
}

// itemBreaks are the breaks of the wiring items a routes answer holds (its routes, the routers and mounts they are
// under) that derive across stored Open for what no walk of the question reads (itemOpen). An item Open for its
// router's or handler's set, or for a path or method that is no constant, is the question's own walk or rule.
func (gr *Graph) itemBreaks(r *run, res *Result) {
	held := map[uint32]bool{}
	var items []uint32
	add := func(n uint32) {
		if !held[n] && gr.Kinds[n] == KindWiring {
			held[n] = true
			items = append(items, n)
		}
	}
	for _, s := range res.Starts {
		add(s)
	}
	for _, e := range res.Edges {
		add(e.From)
		add(e.To)
	}
	for _, s := range items {
		w, i, ok := gr.wiringOf(s)
		if !ok || w.Compl[i] != model.CompletenessOpen {
			continue
		}
		if b, ok := itemOpen[w.Reason[i]]; ok {
			r.brkKey("item", ResBreak{At: s, Kind: b.kind, Reason: w.Reason[i], Detail: fmt.Sprintf(b.detail, w.Kind[i])})
		}
	}
}
