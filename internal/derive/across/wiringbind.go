package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// bindItem is the configuration bind rule wr makes at call op i (spec 5 row 49): Path is the key constant of an
// environment or flag bind (it, open: the item is Open when it is no constant); Handler is the origins of the struct
// or cell bound when the rule names an argument; a rule that names a result says the bound value is that result
// (WiringSubResult, SubSlot). A struct bind also states the tag key its fields name their keys under and the named
// type bound: the pointee of the argument (seen through a conversion to an interface) or the type of the result;
// when that is no named type the item is Open (DynamicName). The item is on no router. Exact when it is not Open and
// the bound argument, if any, is one object.
func (a *fn) bindItem(i int, wr WiringRule, it wiringItem, open model.Reason) wiringItem {
	it.routerSlot, it.sub = 0, model.WiringSubNone
	t := model.NoType
	if h := wr.Wiring.Handler; h != nil {
		switch h.Kind {
		case model.PositionResult:
			it.sub, it.subSlot = model.WiringSubResult, uint32(h.Index)
			t = a.resultType(i, int(h.Index))
		case model.PositionArg, model.PositionReceiver:
			if slots := a.operandSlots(i, *h, &catalog.Summary{Params: h.Index + 1}); len(slots) == 1 {
				it.handler = slots[0]
				t = a.seenThrough(a.operand(i, slots[0]))
			}
		case model.PositionInvalid, model.PositionWhole:
		}
	}
	if wr.Wiring.Kind == catalog.WireConfigStruct {
		it.tagKey = wr.Wiring.TagKey
		for steps := 0; a.kind(t) == model.TypePointer && steps < len(a.b.Types.Kind); steps++ {
			a.w.Add(1)
			t = a.b.Types.Elem[t]
		}
		if k := a.kind(t); k == model.TypeNamed || k == model.TypeInstance {
			it.typ = a.symKey(a.b.Types.Sym[t])
		}
		if it.typ == (model.KeyHash{}) && open == model.ReasonInvalid {
			open = model.ReasonDynamicName
		}
	}
	ss := a.org.ss
	closed := false
	if it.handler != 0 {
		set := a.of(a.operand(i, it.handler))
		if r, isOpen := ss.isOpen(set); isOpen {
			if open == model.ReasonInvalid {
				open = r
			}
		} else if len(ss.at(set)) != 1 {
			closed = true
		}
	}
	switch {
	case open != model.ReasonInvalid:
		it.compl, it.reason = model.CompletenessOpen, open
	case closed:
		it.compl = model.CompletenessClosedSet
	default:
		it.compl = model.CompletenessExact
	}
	return it
}

// resultType is the static type of result slot of call op i: the call's type, or that member of its tuple type.
func (a *fn) resultType(i, slot int) model.TypeIx {
	t := a.b.Ops.Type[i]
	if a.kind(t) != model.TypeTuple {
		return t
	}
	sp := a.b.Types.Members[t]
	if uint32(slot) >= sp.N || int(sp.Off)+slot >= len(a.b.TypeMembers.Type) {
		return model.NoType
	}
	return a.b.TypeMembers.Type[int(sp.Off)+slot]
}
