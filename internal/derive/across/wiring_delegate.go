package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// delegatedCallee is the catalogue identity of opaque call op i when it is a delegating call (flagged OpDelegated:
// code at an address run on the caller's storage, which a language translates as an opaque call of outside code
// naming the builtin it is): its record's symbol; ok false for any other op.
func delegatedCallee(b *model.Body, i int) (catalog.Callee, bool) {
	o := &b.Ops
	if o.Kind[i] != model.OpOpaqueCall || o.Flags[i]&model.OpDelegated == 0 {
		return catalog.Callee{}, false
	}
	r := o.A[i]
	if r == model.NoOperand || int(r) >= len(b.Opaques.Sym) {
		return catalog.Callee{}, false
	}
	s := b.Opaques.Sym[r]
	if s == model.NoSym || int(s) >= len(b.Syms.Kind) || b.Syms.Pkg[s] == model.NoStr || b.Syms.Name[s] == model.NoStr {
		return catalog.Callee{}, false
	}
	recv := ""
	if b.Syms.Recv[s] != model.NoStr {
		recv = b.Strings.At(b.Syms.Recv[s])
	}
	return catalog.Callee{Pkg: b.Strings.At(b.Syms.Pkg[s]), Recv: recv, Name: b.Strings.At(b.Syms.Name[s])}, true
}

// delegateItems adds the items of opaque call op i when it is a delegating call whose builtin a rule states a
// WireDelegate wiring of (catalog/solidity/proxy): one ItemDelegate, its Handler the operand holding the address
// whose code runs (the rule's Handler endpoint), no router (the instance is the function's own). Its completeness is
// the address's origins': Exact when it is one known object, ClosedSet when a caller, a callee or state gives it (a
// reader continues by hops to where the address is written), Open with the reason the set is open; Open NotBuilt when
// the address is a value of a type origins do not track (a word in inline assembly): its empty set is no answer.
func (a *fn) delegateItems(i int, lib *Library, out []wiringItem) []wiringItem {
	callee, ok := delegatedCallee(a.b, i)
	if !ok {
		return out
	}
	rule, _ := lib.Rule(callee)
	if rule == nil {
		return out
	}
	for _, wr := range rule.Wiring {
		a.w.Add(1)
		if wr.Wiring.Kind != catalog.WireDelegate || wr.Wiring.Handler == nil {
			continue
		}
		it := wiringItem{op: i, kind: model.ItemDelegate, method: model.MethodNone, rule: wr, sub: model.WiringSubNone}
		for _, slot := range a.operandSlots(i, *wr.Wiring.Handler, &catalog.Summary{Params: wr.Wiring.Handler.Index + 1}) {
			a.w.Add(1)
			x := it
			x.handler = slot
			x.compl, x.reason, x.callable = a.itemCompleteness(i, 0, i, slot, model.ReasonInvalid)
			if !a.tracked(a.typeOf(a.operand(i, slot))) {
				// an address held as a plain word (inline assembly): origins track no plain values, so the handler set
				// is empty without being the answer; where the word comes from is its def-use chain
				x.compl, x.reason, x.callable = model.CompletenessOpen, model.ReasonNotBuilt, model.KeyHash{}
			}
			out = append(out, x)
		}
	}
	return out
}
