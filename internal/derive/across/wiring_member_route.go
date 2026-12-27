package across

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// A route a decorator of a class member registers (a decorator-based controller: NestJS's @Get(':id') on a method of a
// class decorated @Controller('users')): the decorator is a free function's call (catalog.Wiring.Target, a route with
// no router operand), applied as experimentalDecorators apply a member's decorator — with the class's prototype (the
// class for a static member), the member's name and its descriptor, whose value is the method. The method is the
// route's handler; the class's own prefix decorator (a WirePrefix with Target applied to the same class) gives the
// prefix its path joins under, as the framework joins it: "/" + prefix + "/" + path, slashes not doubled, none at the
// end. The prefix is read where the class is decorated, in the same function (a class's decorators are evaluated where
// the class is defined). TC39 decorators apply a member's decorator with the method and a context, never the class:
// the context's metadata object, which the class's own decorators' context holds too (one per class), names the class
// whose prefix applies, and the method is the applying call's argument 0.

// memberRouteItems adds the items of route rule wr at call op i, a member decorator of no receiver: one per method,
// the handler the descriptor's method, the path the class's prefix joined with the route's own. ok false when the
// call is applied in no such form (no one application, no descriptor naming one method): the caller makes the
// decorator's item (decoratedItem).
func (a *fn) memberRouteItems(i int, it wiringItem, wr catalog.Wiring, methods []model.RequestMethod, open model.Reason,
	calls Calls, lib *Library, out []wiringItem) ([]wiringItem, bool) {
	o := &a.b.Ops
	apply := a.applyingCall(i)
	if apply < 0 {
		return out, false
	}
	args := a.extra(apply)
	// hop and slot are where the handler is: the descriptor's value written (experimentalDecorators), or the
	// applying call's argument 0 (TC39)
	var class, meta model.Operand
	hop, slot := 0, uint32(0)
	switch meta = a.tc39Metadata(apply, "method"); {
	case a.valid(meta):
		class, hop, slot = model.NoOperand, apply, 3
	case len(args) == 3:
		d, ok := a.descriptorOf(args[2]) // under the decorators applied before it, the same descriptor
		if !ok {
			return out, false
		}
		value, found, decided := a.literalMember(d, "value")
		if !found || !decided {
			return out, false
		}
		class, hop, slot = args[0], value, 2
		if a.valid(class) && o.Kind[class] == model.OpFieldRead && a.fieldName(o.B[class]) == "prototype" {
			class = o.A[class]
		}
	default:
		return out, false
	}
	path, pathOK := a.decoratorPath(i, wr.Path, wr.Default)
	if !pathOK {
		open = firstReason(open, model.ReasonDynamicName)
	}
	prefix, found, prefixOK := a.classPrefix(class, meta, calls, lib)
	switch {
	case !found:
		open = firstReason(open, model.ReasonNotBuilt) // no prefix decorator of the class: a member of no controller here
	case !prefixOK:
		open = firstReason(open, model.ReasonDynamicName)
	}
	it.decorated, it.apply, it.handler = true, apply, 0
	if hop == apply {
		it.handler = slot
	}
	if s, ok := a.memberClass(class, meta); ok {
		it.typ = a.symKey(s) // the class the method is a member of: its decorators' middleware read it (decoratedUses)
	}
	if pathOK && prefixOK {
		it.hasPath = true
		it.path = controllerPath(prefix, path)
		it.raw = it.path
	} else {
		it.hasPath = false
	}
	for _, m := range methods {
		a.w.Add(1)
		x := it
		x.method = m
		x.compl, x.reason, x.callable = a.itemCompleteness(i, 0, hop, slot, open)
		out = append(out, x)
	}
	return out, true
}

// memberClass is the declaration of the class a member decorator's element belongs to: the class operand
// (experimentalDecorators: what the prototype is read from), or, with a valid TC39 metadata object meta, the class
// the class decorator sharing it is applied to; ok false when neither names a class.
func (a *fn) memberClass(class, meta model.Operand) (model.SymIx, bool) {
	if !a.valid(meta) {
		return a.classSym(class)
	}
	for k, kind := range a.b.Ops.Kind {
		a.w.Add(1)
		if kind == model.OpCall && a.live[k] && a.tc39Metadata(k, "class") == meta && len(a.extra(k)) > 0 {
			return a.classSym(a.extra(k)[0])
		}
	}
	return model.NoSym, false
}

// tc39Metadata is the metadata object of the context a TC39 decorator is applied with at call op apply, when the
// call applies it as TC39 decorators do — (value, context), the context an object written at the call's function
// whose kind member is the constant kind and whose metadata member is written once — else NoOperand. A class's
// decorators and its members' share that object (one per class: the translator's tc39Decorate), so it identifies
// the class a member decorator's element belongs to.
func (a *fn) tc39Metadata(apply int, kind string) model.Operand {
	o := &a.b.Ops
	args := a.extra(apply)
	if len(args) != 2 || !a.valid(args[1]) || o.Kind[args[1]] != model.OpConstructObject {
		return model.NoOperand
	}
	k, found, decided := a.literalMember(args[1], "kind")
	if !found || !decided {
		return model.NoOperand
	}
	if s, ok := a.constString(o.C[k]); !ok || s != kind {
		return model.NoOperand
	}
	m, found, decided := a.literalMember(args[1], "metadata")
	if !found || !decided || !a.valid(o.C[m]) {
		return model.NoOperand
	}
	return o.C[m]
}

// applyingCall is the one live call whose callee is op i's value (the call applying the decorator op i returns); -1
// when there is none, or more than one.
func (a *fn) applyingCall(i int) int {
	o := &a.b.Ops
	apply := -1
	for c, k := range o.Kind {
		a.w.Add(1)
		if k == model.OpCall && a.live[c] && o.A[c] == model.Operand(i) {
			if apply >= 0 {
				return -1
			}
			apply = c
		}
	}
	return apply
}

// decoratorPath is the path a decorator's call op i gives at endpoint p (a route's or a prefix's argument): its string
// constant, the constant member path of an options object written at the call (@Controller({ path: 'users' })), or
// def when the call passes no argument there; ok false for any other value.
func (a *fn) decoratorPath(i int, p *catalog.Endpoint, def string) (string, bool) {
	if p == nil {
		return def, true
	}
	slots := a.operandSlots(i, *p, &catalog.Summary{Params: p.Index + 1})
	if len(slots) == 0 {
		return def, true
	}
	x := a.operand(i, slots[0])
	if s, ok := a.constString(x); ok {
		return s, true
	}
	if a.valid(x) && a.b.Ops.Kind[x] == model.OpConstructObject {
		switch w, found, decided := a.literalMember(x, "path"); {
		case found && decided:
			return a.constString(a.b.Ops.C[w])
		case decided:
			return def, true // an options object naming no path: the default
		}
	}
	return "", false
}

// classPrefix is the prefix the class's prefix decorator gives (a call whose rule states a WirePrefix with Target,
// applied in this function to the class): the class is the value class (experimentalDecorators: a value holding it),
// or, when meta is valid, the class whose TC39 class decorators' context holds the metadata object meta
// (tc39Metadata). found false when no such decorator is applied to it; ok false when one gives no constant, or
// several are applied.
func (a *fn) classPrefix(class, meta model.Operand, calls Calls, lib *Library) (prefix string, found, ok bool) {
	o := &a.b.Ops
	ss := a.org.ss
	var classObjs []uint32
	if !a.valid(meta) {
		if !a.valid(class) {
			return "", false, false
		}
		if classObjs = ss.at(a.of(class)); len(classObjs) == 0 {
			return "", false, false
		}
	}
	holds := func(x model.Operand) bool {
		if x == class {
			return true
		}
		got := ss.at(a.of(x))
		for _, c := range classObjs {
			a.w.Add(len(got))
			if !slices.Contains(got, c) {
				return false
			}
		}
		return true
	}
	applied := func(apply int) bool {
		if a.valid(meta) {
			return a.tc39Metadata(apply, "class") == meta
		}
		return len(a.extra(apply)) > 0 && holds(a.extra(apply)[0])
	}
	ok = true
	for k, kind := range o.Kind {
		a.w.Add(1)
		if kind != model.OpCall || !a.live[k] {
			continue
		}
		rule, _ := a.wiringRule(k, calls, lib)
		if rule == nil {
			continue
		}
		for _, wr := range rule.Wiring {
			a.w.Add(1)
			if wr.Wiring.Kind != catalog.WirePrefix || !wr.Wiring.Target {
				continue
			}
			apply := a.applyingCall(k)
			if apply < 0 || !applied(apply) {
				continue
			}
			p, constant := a.decoratorPath(k, wr.Wiring.Path, wr.Wiring.Default)
			if found {
				return "", true, false // two prefixes: which one the framework takes is not stated
			}
			found, prefix, ok = true, p, constant
		}
	}
	return prefix, found, ok
}

// controllerPath joins a controller's prefix and a route's path as a decorator-based controller does: each without
// its surrounding slashes, joined by one slash under a leading one; "/" when both are empty.
func controllerPath(prefix, path string) string {
	prefix, path = strings.Trim(prefix, "/"), strings.Trim(path, "/")
	switch {
	case prefix == "":
		return "/" + path
	case path == "":
		return "/" + prefix
	}
	return "/" + prefix + "/" + path
}
