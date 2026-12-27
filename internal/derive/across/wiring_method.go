package across

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// routerMethods gives each route item whose rule takes its router's method (catalog.Wiring.RouterMethod) that
// method, among the function's items: the method the call that made its router states (a WireRouter's Method),
// narrowed by every matcher item on that router (whatever their order: a guard narrows the whole route). The
// matchers of a router the route's router is mounted on (a resource's or scope's guards) are not composed here. The router is followed
// back from the route's router operand through builder calls (a rule whose result is its receiver, Copy) to the
// item that made it. Without a stated method or a matcher the route keeps its rule's Method. It is Open:
//   - DynamicName when a matcher names no known method (a guard of another kind, a value no rule names), or two
//     matchers or the makers of several routers name different methods (the item keeps the stated one);
//   - NotBuilt when the router is not made by an item of this function (a parameter, a value another code gives):
//     its maker and matchers are not here.
func (a *fn) routerMethods(items []wiringItem, calls Calls, lib *Library) {
	byOp := map[int][]int{}
	for k, it := range items {
		a.w.Add(1)
		byOp[it.op] = append(byOp[it.op], k)
	}
	roots := map[int][]int{} // per matcher item's router: the maker items it is on
	for k, it := range items {
		a.w.Add(1)
		if it.kind == model.ItemMatch && it.routerSlot != 0 {
			if ms, ok := a.makersOf(it.op, it.routerSlot, items, byOp, calls, lib, routerMaker); ok {
				for _, m := range ms {
					a.w.Add(1)
					roots[m] = append(roots[m], k)
				}
			}
		}
	}
	for k := range items {
		a.w.Add(1)
		it := &items[k]
		if it.kind != model.ItemRoute || !it.rule.Wiring.RouterMethod || it.routerSlot == 0 {
			continue
		}
		makers, ok := a.makersOf(it.op, it.routerSlot, items, byOp, calls, lib, routerMaker)
		if !ok {
			a.openMethod(it, model.ReasonNotBuilt)
			continue
		}
		method, why := model.MethodInvalid, model.ReasonInvalid
		for _, m := range makers {
			a.w.Add(1)
			mm, mwhy := a.makerMethod(items, m, roots[m])
			switch {
			case method == model.MethodInvalid:
				method, why = mm, mwhy
			case mm != method:
				why = model.ReasonDynamicName
			}
			if mwhy != model.ReasonInvalid {
				why = mwhy
			}
		}
		if method != model.MethodInvalid && method != model.MethodAny {
			it.method = method
		}
		if why != model.ReasonInvalid {
			a.openMethod(it, why)
		}
	}
	a.routeMatchers(items, byOp, calls, lib)
}

// routeMatchers narrows each route item of the function by the matcher items on the route its call returns
// (gorilla/mux: r.HandleFunc(p, h).Methods(http.MethodGet)), followed back through builder calls. A route its rule
// gives Any takes the matchers' method; the matchers of one call are alternatives (Methods("GET", "POST")), so two
// different methods, a matcher naming no known method, or a method other than a stated one make the route Open
// (DynamicName): its method set is not one method.
func (a *fn) routeMatchers(items []wiringItem, byOp map[int][]int, calls Calls, lib *Library) {
	on := map[int][]int{} // route item → the matcher items on its route
	for k, it := range items {
		a.w.Add(1)
		if it.kind != model.ItemMatch || it.routerSlot == 0 {
			continue
		}
		if rs, ok := a.makersOf(it.op, it.routerSlot, items, byOp, calls, lib, routeMaker); ok {
			for _, r := range rs {
				a.w.Add(1)
				on[r] = append(on[r], k)
			}
		}
	}
	for r, ms := range on {
		a.w.Add(1)
		it := &items[r]
		if it.rule.Wiring.RouterMethod {
			continue // its method is its router's (routerMethods)
		}
		method, several := it.method, false
		for _, x := range ms {
			a.w.Add(1)
			mt := items[x]
			switch {
			case mt.compl == model.CompletenessOpen || mt.method == model.MethodAny || mt.method == model.MethodNone:
				several = true
			case method == model.MethodAny || method == model.MethodInvalid:
				method = mt.method
			case mt.method != method:
				several = true
			}
		}
		if several {
			a.openMethod(it, model.ReasonDynamicName)
			continue
		}
		it.method = method
	}
}

// makerMethod is the method the router maker item m and the matcher items on its router give a route on it: the
// maker's stated method (Open, DynamicName, when its argument names none known), else Any; each matcher's known
// method narrows Any to it, and a matcher naming no known method or another method than the one already given makes
// it Open (DynamicName).
func (a *fn) makerMethod(items []wiringItem, m int, matchers []int) (model.RequestMethod, model.Reason) {
	method, why := items[m].stated, model.ReasonInvalid
	if method == model.MethodInvalid || method == model.MethodNone {
		method = model.MethodAny // a maker of another kind (a resource, a scope): every method until a matcher narrows it
	}
	if items[m].statedOpen {
		why = model.ReasonDynamicName
	}
	for _, x := range matchers {
		a.w.Add(1)
		mt := items[x]
		switch {
		case mt.compl == model.CompletenessOpen || mt.method == model.MethodAny || mt.method == model.MethodNone:
			why = model.ReasonDynamicName // a guard that names no known method: it may narrow the route any way
		case method == model.MethodAny:
			method = mt.method
		case mt.method != method:
			why = model.ReasonDynamicName // two method guards: no request has both methods
		}
	}
	return method, why
}

// statedMethod is the method router maker call op i's rule states for the routes on its router: its Method, or the
// method its MethodArg names (a constant name or a MethodValues identity); open when MethodArg names none known.
func (a *fn) statedMethod(i int, wr catalog.Wiring, calls Calls) (model.RequestMethod, bool) {
	m := wr.MethodArg
	if m == nil {
		if wr.Method == model.MethodInvalid {
			return model.MethodAny, false
		}
		return wr.Method, false
	}
	slots := a.operandSlots(i, *m, &catalog.Summary{Params: m.Index + 1})
	if len(slots) != 1 {
		return model.MethodAny, true
	}
	x := a.operand(i, slots[0])
	if token, isConst := a.constString(x); isConst {
		if known, ok := a.requestMethod(strings.ToUpper(token)); ok {
			return known, false
		}
	}
	if known, ok := a.methodValue(x, wr.MethodValues, calls); ok {
		return known, false
	}
	return model.MethodAny, true
}

// openMethod makes route item it Open for reason why, keeping a reason it is Open for already.
func (a *fn) openMethod(it *wiringItem, why model.Reason) {
	if it.compl != model.CompletenessOpen {
		it.compl, it.reason = model.CompletenessOpen, why
	}
}

// routerMaker: an item that makes a router (an ItemRouter, or a group that makes its result).
func routerMaker(it wiringItem) bool {
	return it.kind == model.ItemRouter || it.kind == model.ItemGroup && it.sub == model.WiringSubResult
}

// routeMaker: a route registration, whose result is the route (gorilla/mux's HandleFunc).
func routeMaker(it wiringItem) bool { return it.kind == model.ItemRoute }

// makersOf are the items maker picks (router makers: routerMaker) the router operand slot of call op i comes from, followed back through builder calls; ok is false when the operand's set is Open or one of its objects
// is not the result of such a call of this function.
func (a *fn) makersOf(i int, slot uint32, items []wiringItem, byOp map[int][]int, calls Calls, lib *Library, maker func(wiringItem) bool) ([]int, bool) {
	ss, os := a.org.ss, a.org.os
	seen := map[uint32]bool{}
	var out []int
	var walk func(i int, slot uint32) bool
	walk = func(i int, slot uint32) bool {
		set := a.of(a.operand(i, slot))
		if _, open := ss.isOpen(set); open {
			return false
		}
		objs := ss.at(set)
		if len(objs) == 0 {
			return false
		}
		for _, obj := range objs {
			a.w.Add(1)
			if seen[obj] {
				continue
			}
			seen[obj] = true
			ob := os.rows[obj]
			if ob.kind != model.ObjResult || int(ob.op) >= len(a.b.Ops.Kind) || a.b.Ops.Kind[ob.op] != model.OpCall {
				return false
			}
			j := int(ob.op)
			mk := -1
			for _, k := range byOp[j] {
				a.w.Add(1)
				if maker(items[k]) {
					mk = k
				}
			}
			switch {
			case mk >= 0:
				out = append(out, mk)
			case a.builderCall(j, calls, lib) && a.valid(a.b.Ops.B[j]):
				if !walk(j, 1) {
					return false
				}
			default:
				return false
			}
		}
		return true
	}
	if !walk(i, slot) {
		return nil, false
	}
	return out, true
}

// builderCall reports whether call op j's rule returns its receiver unchanged (a Copy flow from the receiver to
// result 0): a registration chained on its result is on the same router.
func (a *fn) builderCall(j int, calls Calls, lib *Library) bool {
	for _, key := range calls.ruledCallees(model.OpIx(j)) {
		a.w.Add(1)
		r, _ := lib.Rule(calls.Callees[key].Name)
		if r == nil || r.Summary == nil {
			continue
		}
		for _, f := range r.Summary.Flows {
			a.w.Add(1)
			if f.From.Kind == model.PositionReceiver && f.To.Kind == model.PositionResult && f.To.Index == 0 && f.How == catalog.HowCopy {
				return true
			}
		}
	}
	return false
}

// methodValue is the request method operand x names by its identity (catalog.MethodValue): a
// constant read (its own op, or a reference to the constant's symbol where its crate is not read) or the result of a call of a rule's callee.
func (a *fn) methodValue(x model.Operand, values []catalog.MethodValue, calls Calls) (model.RequestMethod, bool) {
	if !a.valid(x) || len(values) == 0 {
		return model.MethodInvalid, false
	}
	o := &a.b.Ops
	var names []catalog.Callee
	if k := o.Kind[x]; k == model.OpFuncRef || k == model.OpGlobalRead {
		if s := model.SymIx(o.A[x]); int(s) < len(a.b.Syms.Kind) {
			names = append(names, catalog.Callee{Pkg: a.str(a.b.Syms.Pkg[s]), Recv: a.str(a.b.Syms.Recv[s]), Name: a.str(a.b.Syms.Name[s])})
		}
	} else if k == model.OpCall {
		for _, key := range calls.ruledCallees(model.OpIx(x)) {
			a.w.Add(1)
			names = append(names, calls.Callees[key].Name)
		}
	}
	for _, n := range names {
		a.w.Add(1)
		for _, v := range values {
			a.w.Add(1)
			if v.Callee == n {
				return v.Method, true
			}
		}
	}
	return model.MethodInvalid, false
}
