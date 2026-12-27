package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// unstatedRoutes reports whether call value n mounts routes the index does not hold (unstatedMount).
func (gr *Graph) unstatedRoutes(n uint32) bool { return gr.unstatedMount(n) != nil }

// unstatedMount is why value n registers routes the index does not hold, nil when it does not: n writes a list
// router's contents other than its elements (listWriteNodes), or n is a call and its function holds a mount item at
// the call
//   - whose served router or handler is no operand (Handler none, the item Open: a rule naming what it serves below an
//     operand): no item lists the routes it serves (no_rule, NotBuilt);
//   - or whose handler operand holds no value its sets name, stored Open (a module path no module answers: the
//     item's reason);
//   - or, a mount or sub-router of the held wiring run whose handler's answer is Open (Django's include of a module
//     whose patterns are extended at run time): the routes it serves are not all known — those of the routers it
//     does reach are listed — with that answer's break.
//
// Whatever routes such a mount serves, no item lists them.
func (gr *Graph) unstatedMount(n uint32) *undecided {
	if gr.Kinds[n] == KindValue && gr.listWriteNodes()[n] {
		return &undecided{kind: wiringNotModelled, reason: model.ReasonNotBuilt,
			detail: "a write of a list router's contents other than its elements: the routes it adds are not listed"}
	}
	if gr.Op[n] != model.OpCall && gr.Op[n] != model.OpOpaqueCall {
		return nil
	}
	f, i, ok := gr.opOf(n)
	if !ok || f.x == nil {
		return nil
	}
	callee := ""
	if k, ok := gr.calleeKeyAt(n); ok {
		callee = " (" + k + ")"
	}
	w := &f.x.Wiring
	for r, op := range w.Op {
		if uint32(op) != i || w.Kind[r] != model.ItemMount && w.Kind[r] != model.ItemGroup {
			continue
		}
		if w.Kind[r] == model.ItemMount && w.Handler[r] == model.SetID(model.NoIndex) && handlerGlobal(w, uint32(r)) == (model.KeyHash{}) &&
			w.Compl[r] == model.CompletenessOpen {
			return &undecided{kind: "no_rule", reason: model.ReasonNotBuilt,
				detail: "a mount of routes" + callee + " the index does not hold: the routes it serves are not listed"}
		}
		if w.HandlerSlot[r] != 0 && w.Handler[r] == model.SetID(model.NoIndex) && handlerGlobal(w, uint32(r)) == (model.KeyHash{}) &&
			w.Compl[r] == model.CompletenessOpen {
			// the handler operand holds no value the item's sets name (a module path no module answers): stored Open
			return &undecided{kind: wiringNotModelled, reason: w.Reason[r],
				detail: "a mount of routes" + callee + " whose mounted router is not known: the routes it serves are not listed"}
		}
		x, held := gr.wiringItem(f.off[5] + uint32(r))
		if !held {
			continue
		}
		rec := gr.wiring.rec
		if rec.HandlerCompl[x] != model.CompletenessOpen {
			continue
		}
		kind := "not_modelled"
		if k := rec.HandlerKind[x]; k != model.NoStr {
			kind = rec.Strings.At(k)
		}
		return &undecided{kind: kind, reason: rec.HandlerReason[x],
			detail: "a mount of routes" + callee + " whose mounted routers are not all known: the routes they serve are not all listed"}
	}
	return nil
}

// calleeKeyAt is the key of the first callee call value n links to, as the callee attribute names it.
func (gr *Graph) calleeKeyAt(n uint32) (key string, ok bool) {
	gr.Fwd.Edges(n, graphaccess.FamLink, func(e uint32) {
		if x := gr.Fwd.To[e]; !ok && callKinds[gr.Fwd.Kind[e]] && gr.callTarget(x) {
			key, ok = gr.keys[x]
		}
	})
	return key, ok
}

func init() {
	// routesStated, on a call mounting routes the index does not hold (unstatedMount): never decided. The routes
	// question takes the calls where it is no from its routes (they are no routes): it removes none, and each such
	// call's gap makes the answer incomplete there, never "0 routes, complete" where the source registers routes the
	// index cannot list.
	registerAttrs(&heldAttr{Name: "routesStated", Carriers: kinds(KindValue), Vocab: yesNo, Valid: yesNoValid, OpenHides: true,
		Has:  func(gr *Graph, n uint32) bool { return gr.unstatedRoutes(n) },
		Each: func(*Graph, uint32, func(uint32)) {},
		Open: func(gr *Graph, n uint32, _ []uint32) *undecided { return gr.unstatedMount(n) }})
}
