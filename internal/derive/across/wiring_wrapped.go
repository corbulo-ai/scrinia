package across

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// wrappedHandlers adds, before each route whose handler is what a function made of another function (key(h), a decorator below
// the route's own, login_required(view)), an ItemUse of scope Call per such function, the outermost first: the function made
// around the handler runs before it, so what it checks stands in front of the route. The item's callable is the function called;
// one that is no one declaration is Open (DynamicName).
func (a *fn) wrappedHandlers(items []wiringItem) []wiringItem {
	var out []wiringItem
	for n, it := range items {
		a.w.Add(1)
		if it.kind == model.ItemRoute && it.handler != 0 && !a.sameHandlerBefore(items, n) {
			out = a.wrappers(it, out)
		}
		out = append(out, it)
	}
	return out
}

// sameHandlerBefore reports whether an earlier route of item n's call has its handler: a route of several methods is one item each.
func (a *fn) sameHandlerBefore(items []wiringItem, n int) bool {
	for k := n - 1; k >= 0 && items[k].op == items[n].op; k-- {
		a.w.Add(1)
		if items[k].kind == model.ItemRoute && items[k].handler == items[n].handler {
			return true
		}
	}
	return false
}

func (a *fn) wrappers(route wiringItem, out []wiringItem) []wiringItem {
	hop := route.op
	if route.decorated || route.elem || route.keyedItem {
		hop = route.apply
	}
	seen := map[model.Operand]bool{}
	for v := a.wrapperCall(a.operand(hop, route.handler)); a.valid(v) && !seen[v]; {
		a.w.Add(1)
		seen[v] = true
		x := wiringItem{op: route.op, kind: model.ItemUse, method: model.MethodNone, rule: route.rule, sub: model.WiringSubNone,
			scope: catalog.UseCall, noJoin: true, decorated: true, apply: int(v), compl: model.CompletenessOpen, reason: model.ReasonDynamicName}
		for _, callee := range a.valuesOf(a.b.Ops.A[v]) {
			a.w.Add(1)
			if a.b.Ops.Kind[callee] == model.OpFuncRef {
				if k := a.callableOf(uint32(callee)); k != (model.KeyHash{}) {
					x.callable, x.compl, x.reason = k, model.CompletenessExact, model.ReasonInvalid
				}
			}
		}
		out = append(out, x)
		next := model.NoOperand
		for _, arg := range a.extra(int(v)) {
			a.w.Add(1)
			if c := a.wrapperCall(arg); a.valid(c) {
				next = c
				break
			}
		}
		v = next
	}
	return out
}

// wrapperCall is the call value v comes from that is given a function, or what another such call made of one; NoOperand for none.
func (a *fn) wrapperCall(v model.Operand) model.Operand {
	for _, x := range a.valuesOf(v) {
		a.w.Add(1)
		if a.b.Ops.Kind[x] == model.OpCall && a.givenFunction(x) {
			if through := a.registering(x); a.valid(through) {
				return a.wrapperCall(through)
			}
			return x
		}
	}
	return model.NoOperand
}

// registering is the function given to call v where v applies a decorator whose rule registers it and nothing else (@app.get above
// @app.post): what it gives back is that function. NoOperand for any other call.
func (a *fn) registering(v model.Operand) model.Operand {
	args := a.extra(int(v))
	if len(args) != 1 {
		return model.NoOperand
	}
	for _, d := range a.valuesOf(a.b.Ops.A[v]) {
		a.w.Add(1)
		if a.b.Ops.Kind[d] != model.OpCall {
			return model.NoOperand
		}
		rule, _ := a.wiringRule(int(d), a.rules.calls, a.rules.lib)
		if rule == nil || !slices.ContainsFunc(rule.Wiring, func(w WiringRule) bool {
			return w.Wiring.Target && w.Wiring.Kind == catalog.WireRoute && w.Wiring.Handler == nil
		}) {
			return model.NoOperand
		}
		return args[0]
	}
	return model.NoOperand
}

func (a *fn) givenFunction(call model.Operand) bool {
	seen := map[model.Operand]bool{call: true}
	for todo := []model.Operand{call}; len(todo) > 0; {
		a.w.Add(1)
		at := todo[0]
		todo = todo[1:]
		for _, arg := range a.extra(int(at)) {
			a.w.Add(1)
			if isFn, _ := a.functionArg(arg); isFn {
				return true
			}
			for _, x := range a.valuesOf(arg) {
				a.w.Add(1)
				if k := a.b.Ops.Kind[x]; k == model.OpFuncRef || k == model.OpClosure {
					return true
				} else if k == model.OpCall && !seen[x] {
					seen[x] = true
					todo = append(todo, x)
				}
			}
		}
	}
	return false
}

// valuesOf are the ops value v can be: v seen through conversions, locals and merges (a decorator's result is kept in a local
// before the next is applied).
func (a *fn) valuesOf(v model.Operand) []model.Operand {
	var out []model.Operand
	seen := map[model.Operand]bool{}
	o := &a.b.Ops
	for todo := []model.Operand{v}; len(todo) > 0; {
		x := todo[0]
		todo = todo[1:]
		a.w.Add(1)
		if !a.valid(x) || seen[x] {
			continue
		}
		seen[x] = true
		k := o.Kind[x]
		if k == model.OpConvert {
			todo = append(todo, o.A[x])
			continue
		}
		if k == model.OpMerge {
			for n, v := range a.extra(int(x)) { // pairs: the block it comes from, the value
				a.w.Add(1)
				if n%2 == 1 {
					todo = append(todo, v)
				}
			}
			continue
		}
		if k == model.OpUse {
			todo = append(todo, a.storesOf(model.LocalIx(o.A[x]))...)
			continue
		}
		out = append(out, x)
	}
	return out
}

// storesOf are the values local l is given in the function.
func (a *fn) storesOf(l model.LocalIx) []model.Operand {
	if a.localStores == nil {
		a.localStores = map[model.LocalIx][]model.Operand{}
		for i, k := range a.b.Ops.Kind {
			a.w.Add(1)
			if k == model.OpDefine || k == model.OpAssign {
				a.localStores[model.LocalIx(a.b.Ops.A[i])] = append(a.localStores[model.LocalIx(a.b.Ops.A[i])], a.b.Ops.B[i])
			}
		}
	}
	return a.localStores[l]
}

// appliedAt are the live calls whose callee is op i's value, held in a local or not (a decorator waits in one while the
// defaults of the parameters below it are read), in op order.
func (a *fn) appliedAt(i int) []int {
	if a.applied == nil {
		a.applied = map[int][]int{}
		for c, k := range a.b.Ops.Kind {
			a.w.Add(1)
			if k != model.OpCall || !a.live[c] {
				continue
			}
			for _, x := range a.valuesOf(a.b.Ops.A[c]) {
				a.w.Add(1)
				a.applied[int(x)] = append(a.applied[int(x)], c)
			}
		}
	}
	return a.applied[i]
}

// throughConversions is the value x converts, or x.
func (a *fn) throughConversions(x model.Operand) model.Operand {
	for steps := 0; a.valid(x) && a.b.Ops.Kind[x] == model.OpConvert && steps < len(a.b.Ops.Kind); steps++ {
		a.w.Add(1)
		x = a.b.Ops.A[x]
	}
	return x
}
