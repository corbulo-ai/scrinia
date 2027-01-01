package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// List routers. A held registration (catalog Wiring.Held: a route made on no receiver, whose call returns the object
// holding it) is registered on whatever holds that object. A list display one of whose elements is such a call's
// value is a router of its elements (Django's urlpatterns = [path(...), ...]): the display's op makes it (an
// ItemRouter, the list its result), and each element written into it is a mount on it (an ItemMount at the display
// op whose handler is the element, the value its element write stores: HandlerOp that write, HandlerSlot 2). The
// wiring run decides what each element mounts by where its value comes from — a held route's maker, a router — as it
// does for every mount. Which list is a router is decided by its own elements, never by a variable's name.

// moduleMember is the declaration key of member name of the module object call op i passes at handler endpoint h
// (catalog.Wiring.Member): the module's global of that name, which the module's own code writes. ok false when the
// operand there is no module object (the address of a model.SymModule global), or the endpoint names no one operand.
func (a *fn) moduleMember(i int, h catalog.Endpoint, name string) (model.KeyHash, bool) {
	slots := a.operandSlots(i, h, &catalog.Summary{Params: h.Index + 1})
	if len(slots) != 1 {
		return model.KeyHash{}, false
	}
	x := a.operand(i, slots[0])
	if !a.valid(x) || a.b.Ops.Kind[x] != model.OpAddrGlobal {
		return model.KeyHash{}, false
	}
	s, sy := model.SymIx(a.b.Ops.A[x]), &a.b.Syms
	if s == model.NoSym || int(s) >= len(sy.Kind) || sy.Flags[s]&model.SymModule == 0 {
		return model.KeyHash{}, false
	}
	return model.StableKey{Package: a.str(sy.Pkg[s]), Name: a.str(sy.Name[s]) + "." + name}.Hash(), true
}

// moduleNotFound is the operand slot of handler endpoint h at call op i when the value there is a string constant: a
// module path the language's front end did not resolve to a module (it makes every path it resolves a module object,
// catalog Entry.ModulePaths). ok false for any other value.
func (a *fn) moduleNotFound(i int, h catalog.Endpoint) (uint32, bool) {
	slots := a.operandSlots(i, h, &catalog.Summary{Params: h.Index + 1})
	if len(slots) != 1 {
		return 0, false
	}
	if _, isConst := a.constString(a.operand(i, slots[0])); !isConst {
		return 0, false
	}
	return slots[0], true
}

// routerMakerKinds are the wiring kinds whose call's result is a router: a constructor, a sub-router, a router with
// middleware.
var routerMakerKinds = map[catalog.WiringKind]bool{catalog.WireRouter: true, catalog.WireSub: true, catalog.WireWith: true}

// routerArg reports whether the handler operand rule wr names at call op i is a router: the value of a call whose
// rule makes one (routerMakerKinds), written as the argument itself.
func (a *fn) routerArg(i int, wr catalog.Wiring, calls Calls, lib *Library) bool {
	if wr.Handler == nil {
		return false
	}
	slots := a.operandSlots(i, *wr.Handler, &catalog.Summary{Params: wr.Handler.Index + 1})
	if len(slots) != 1 {
		return false
	}
	x := a.operand(i, slots[0])
	if !a.valid(x) {
		return false
	}
	made := a.makerOf(int(x))
	if a.b.Ops.Kind[made] != model.OpCall || !a.live[made] {
		return false
	}
	rule, _ := a.wiringRule(made, calls, lib)
	if rule == nil {
		return false
	}
	for _, r := range rule.Wiring {
		a.w.Add(1)
		if routerMakerKinds[r.Wiring.Kind] || r.Wiring.Kind == catalog.WireRoute && r.Wiring.Held && r.Wiring.Methods != nil {
			// a router's value, or the object holding routes by method (a class view's as_view)
			return true
		}
	}
	return false
}

// makerOf is the call that makes value v: v itself, or, for an object of a class whose code is held, the first call run on it, its
// constructor.
func (a *fn) makerOf(v int) int {
	if a.b.Ops.Kind[v] != model.OpConstructObject {
		return v
	}
	if a.constructors == nil {
		a.constructors = map[int]int{}
		for i, k := range a.b.Ops.Kind {
			a.w.Add(1)
			if b := a.b.Ops.B[i]; k == model.OpCall && a.valid(b) && a.b.Ops.Kind[b] == model.OpConstructObject {
				if _, has := a.constructors[int(b)]; !has {
					a.constructors[int(b)] = i
				}
			}
		}
	}
	if i, ok := a.constructors[v]; ok {
		return i
	}
	return v
}

// listElems are, per list display op of the function (an OpConstructCollection of an array literal), its element
// writes in op order: the OpElemWrite ops storing an element into it by index.
func (a *fn) listElems() map[int][]int {
	o := &a.b.Ops
	out := map[int][]int{}
	for i, k := range o.Kind {
		a.w.Add(1)
		if k != model.OpElemWrite || model.ElemStore(o.Sub[i]) != model.StoreIndex || !a.live[i] || !a.valid(o.A[i]) {
			continue
		}
		c := int(o.A[i])
		if o.Kind[c] == model.OpConstructCollection && model.CollectionForm(o.Sub[c]) == model.CollectionArrayLiteral {
			out[c] = append(out[c], i)
		}
	}
	return out
}

// heldRule is the held route rule of call op i's callee (catalog Wiring.Held), with whether it has one.
func (a *fn) heldRule(i int, calls Calls, lib *Library) (WiringRule, bool) {
	if a.b.Ops.Kind[i] != model.OpCall || !a.live[i] {
		return WiringRule{}, false
	}
	rule, _ := a.wiringRule(i, calls, lib)
	if rule == nil {
		return WiringRule{}, false
	}
	for _, wr := range rule.Wiring {
		a.w.Add(1)
		if wr.Wiring.Kind == catalog.WireRoute && wr.Wiring.Held || wr.Wiring.Kind == catalog.WireSub && wr.Wiring.Path != nil && (!a.valid(a.b.Ops.B[i]) || a.b.Ops.Kind[a.b.Ops.B[i]] == model.OpConstructObject) {
			return wr, true // or a sub-router of no receiver: a list of mounts
		}
	}
	return WiringRule{}, false
}

// listItems appends the items of list display op c with element writes elems when it is a router: some element is
// the value of a call making a held registration (heldRule). Its items cite that rule: the list's ItemRouter, then
// one ItemMount per element, of the completeness its handler's origins give (itemCompleteness).
func (a *fn) listItems(c int, elems []int, calls Calls, lib *Library, out []wiringItem) []wiringItem {
	o := &a.b.Ops
	var held WiringRule
	found := false
	for _, e := range elems {
		a.w.Add(1)
		if v := o.C[e]; a.valid(v) {
			if wr, ok := a.heldRule(a.makerOf(int(v)), calls, lib); ok {
				held, found = wr, true
				break
			}
		}
	}
	if !found {
		return out
	}
	router := wiringItem{op: c, kind: model.ItemRouter, method: model.MethodNone, sub: model.WiringSubResult, compl: model.CompletenessExact,
		rule: WiringRule{Wiring: catalog.Wiring{Kind: catalog.WireRouter}, Ref: held.Ref}}
	if r := held.Wiring.Root; r != "" {
		// the prefix the list is served under when nothing mounts it (memgraph's maker prefixes)
		router.path, router.raw, router.hasPath = r, r, true
	}
	out = append(out, router)
	for _, e := range elems {
		a.w.Add(1)
		x := wiringItem{op: c, kind: model.ItemMount, method: model.MethodNone, sub: model.WiringSubNone, handler: 2, elem: true, apply: e,
			rule: WiringRule{Wiring: catalog.Wiring{Kind: catalog.WireMount}, Ref: held.Ref}}
		x.compl, x.reason, x.callable = a.itemCompleteness(c, 0, e, 2, model.ReasonInvalid)
		out = append(out, x)
	}
	return out
}
