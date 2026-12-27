package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// labelAccess is a call's direction of one of its directional labels (an AcrossFacts.Access row).
type labelAccess struct {
	label  model.LabelKind
	access model.EffectAccess
	by     model.AccessBasis
}

// The held attributes of a write stored apart from a read (AcrossFacts.Access, derive across from the catalogue's
// access forms), on a call's value:
//   - writes: the directional labels (Store, File) whose effect the call writes (creates, updates, deletes);
//   - reads: those whose effect it only reads.
//
// A labelled call whose direction is not known holds neither value for that label, and a predicate asking it is
// undecided there (Open): no rule states the direction (no_rule, NotBuilt), the statement text or open mode the rule
// reads is not a literal at the call (not_modelled, DynamicCode), or the generation was written before directions
// were stored (absent, NotBuilt). "Not a write" is never read from a missing row.
func init() {
	vocab := func() map[string]uint32 {
		return map[string]uint32{model.LabelStore.String(): uint32(model.LabelStore), model.LabelFile.String(): uint32(model.LabelFile)}
	}
	for _, d := range []struct {
		name   string
		access model.EffectAccess
	}{{"writes", model.AccessWrite}, {"reads", model.AccessRead}} {
		registerAttrs(&heldAttr{Name: d.name, Carriers: kinds(KindValue), Vocab: vocab,
			Valid: func(v uint32) bool { return model.DirectionalLabel(model.LabelKind(v)) },
			Each: func(gr *Graph, n uint32, visit func(uint32)) {
				for _, a := range gr.access[n] {
					if a.access == d.access {
						visit(uint32(a.label))
					}
				}
			},
			Open: func(gr *Graph, n uint32, vals []uint32) *undecided { return gr.accessOpen(n, vals) }})
	}
}

// accessOpen is why the direction of a directional label of value n that vals ask (nil: any) is not known: n is a
// call labelled with it whose direction no row decides.
func (gr *Graph) accessOpen(n uint32, vals []uint32) *undecided {
	if gr.Kinds[n] != KindValue {
		return nil
	}
	for _, k := range gr.labels[n] {
		if !model.DirectionalLabel(k) || vals != nil && !containsU32(vals, uint32(k)) {
			continue
		}
		row, found := labelAccess{}, false
		for _, a := range gr.access[n] {
			if a.label == k {
				row, found = a, true
			}
		}
		switch {
		case !gr.accessStoredAt(n):
			return &undecided{kind: "absent", reason: model.ReasonNotBuilt, detail: "the generation stores no direction of a " + k.String() + " effect"}
		case !found:
			return &undecided{kind: "no_rule", reason: model.ReasonNotBuilt, detail: "no rule states which way the call's " + k.String() + " effect moves data"}
		case row.access == model.AccessUnknown:
			what := "the statement text"
			if row.by == model.AccessByOpenMode {
				what = "the open flags or mode"
			}
			return &undecided{kind: "not_modelled", reason: model.ReasonDynamicCode,
				detail: what + " the call's " + k.String() + " effect is decided by is not a literal at the call"}
		}
	}
	return nil
}

// accessStoredAt is whether the part of value n's callable stores the direction rows (fnInfo.accessStored).
func (gr *Graph) accessStoredAt(n uint32) bool {
	if o := gr.Owner[n]; o != model.NoIndex && int(o) < len(gr.fns) && gr.fns[o] != nil {
		return gr.fns[o].accessStored
	}
	return false
}

func containsU32(xs []uint32, x uint32) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

// holdAccess holds callable f's direction rows on its call values.
func (gr *Graph) holdAccess(f *fnInfo) {
	t := &f.x.Access
	nops := uint32(len(f.b.Ops.Kind))
	for r, call := range t.Call {
		if uint32(call) >= nops {
			continue
		}
		v := f.value(uint32(call))
		gr.access[v] = append(gr.access[v], labelAccess{label: t.Label[r], access: t.Access[r], by: t.By[r]})
	}
}
