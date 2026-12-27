package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// wiringRule is the rule of call op i's library callee that states a wiring (nil: none), from the call's first
// closed link row whose callee has one; else from the one Open row resting on a declared type the run time does not
// check (link's UncheckedType: a TypeScript method of a library type, express Router#get), unchecked then true: the
// call registers what the declared callee's rule states, and every item it makes is Open (UncheckedType), never
// closed on a type no run time checks — unless its receiver is a value the library made (libraryMade): the declared
// type is then the library's own of its own value, the one the run time has.
func (a *fn) wiringRule(i int, calls Calls, lib *Library) (rule *Rule, unchecked bool) {
	op := model.OpIx(i)
	for _, key := range calls.ruledCallees(op) {
		a.w.Add(1)
		if r, _ := lib.Rule(calls.Callees[key].Name); r != nil && len(r.Wiring) > 0 {
			return r, false
		}
	}
	if r := a.uncheckedRule(i, calls, lib); r != nil && len(r.Wiring) > 0 {
		return r, !a.libraryMade(a.b.Ops.B[i], calls, lib, nil)
	}
	return nil, false
}

// namedItems adds what call op i names by a text where no closed row gives the callee's rule: compiled code (ItemNamedCode), and
// a variable of the environment (ItemConfigBind) where the rule is the contract of the method. The call goes to an interface's
// method, an overridable one, or a library of another version. No other rule applies there, as other code may run; that the call
// gives this text to the method it names is written at the call, whatever leaves its row open. The item is Open for the row's
// reason (InstanceNotDecided for a dispatched call), or DynamicName for a text that is no constant.
func (a *fn) namedItems(i int, calls Calls, lib *Library, out []wiringItem) []wiringItem {
	rows, why := calls.Open[model.OpIx(i)], model.ReasonInstanceNotDecided
	if len(rows) > 0 {
		why = rows[0].Reason
	} else if !calls.Dispatch[model.OpIx(i)] {
		return out
	}
	callee, ok := methodCallee(a.b, i)
	if !ok {
		return out
	}
	rule := lib.Method(callee)
	if rule == nil {
		return out
	}
	for _, wr := range rule.Wiring {
		a.w.Add(1)
		variable := wr.Wiring.Kind == catalog.WireConfigEnv && wr.Wiring.Path != nil && rule.Contract
		if !variable && wr.Wiring.Kind != catalog.WireNamedCode {
			continue
		}
		it := wiringItem{op: i, kind: itemKinds[wr.Wiring.Kind], method: model.MethodNone, rule: wr, sub: model.WiringSubNone}
		open := model.ReasonDynamicName
		if slots := a.operandSlots(i, *wr.Wiring.Path, &catalog.Summary{Params: wr.Wiring.Path.Index + 1}); len(slots) == 1 {
			if text, isConst := a.constString(a.operand(i, slots[0])); isConst {
				it.hasPath, it.path, it.raw, open = true, text, text, why
			}
		}
		out = append(out, a.bindItem(i, wr, it, open))
	}
	return out
}

// passItems adds, for call op i that is no wiring call, one ItemPass per operand (the receiver, an argument) whose
// static type, through pointers and a conversion to an interface, is a router type of the catalogue: the router is
// handed to other code, and what that code registers on it continues at this place of the registration order.
func (a *fn) passItems(i int, lib *Library, out []wiringItem) []wiringItem {
	slots := []uint32{}
	if a.valid(a.b.Ops.B[i]) {
		slots = append(slots, 1)
	}
	for k := range a.extra(i) {
		a.w.Add(1)
		slots = append(slots, uint32(3+k))
	}
	for _, slot := range slots {
		a.w.Add(1)
		if !a.routerTyped(a.operand(i, slot), lib) {
			continue
		}
		it := wiringItem{op: i, kind: model.ItemPass, method: model.MethodNone, sub: model.WiringSubNone, routerSlot: slot}
		it.compl, it.reason, _ = a.itemCompleteness(i, slot, i, 0, model.ReasonInvalid)
		out = append(out, it)
	}
	if a.b.Ops.Kind[i] == model.OpCall && a.routerTyped(model.Operand(i), lib) {
		// the call returns a router: what the callee registers on it is registered at this call, before anything the
		// caller registers on the result (a router factory), so the call stands in the registration order too
		it := wiringItem{op: i, kind: model.ItemPass, method: model.MethodNone, sub: model.WiringSubNone}
		it.compl, it.reason, _ = a.itemCompleteness(i, 0, i, 0, model.ReasonInvalid)
		out = append(out, it)
	}
	return out
}

// routerTyped reports whether operand x's static type is a router type of the catalogue.
func (a *fn) routerTyped(x model.Operand, lib *Library) bool {
	t := a.seenThrough(x)
	for steps := 0; a.kind(t) == model.TypePointer && steps < len(a.b.Types.Kind); steps++ {
		a.w.Add(1)
		t = a.b.Types.Elem[t]
	}
	if k := a.kind(t); k != model.TypeNamed && k != model.TypeInstance {
		return false
	}
	s := a.b.Types.Sym[t]
	if s == model.NoSym || int(s) >= len(a.b.Syms.Kind) {
		return false
	}
	return lib.routers[[2]string{a.str(a.b.Syms.Pkg[s]), a.str(a.b.Syms.Name[s])}]
}
