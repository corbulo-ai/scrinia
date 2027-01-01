package across

import (
	"math"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The keyed items (catalogue W6 provide, W7 inject: model.ItemProvide, model.ItemInject): a value provided under a
// key and a value read under one, which memgraph matches at publication (keyed payloads), the key by identity. Each
// item names its key where the call states it:
//   - a declaration: an operand whose static type is a class object (TypeMeta of a named type: a class referred to by
//     its name, under every decorator it carries), the class's declaration key (Type);
//   - else an operand (KeyOp, KeySlot), whose value's origins memgraph reads: a constant text, a declaration, or the
//     object itself (a context object createContext made);
//   - none: the item is Open (NotBuilt) — it states no key the rows can match.
//
// What is provided is an operand (HandlerOp, HandlerSlot); where an injected value lands is the call's result, or a
// parameter (SubParam) of a callable (Callable): a decorated parameter, a consumer's function. A class the container
// builds (ByType) injects every parameter of its constructor under the parameter's declared type (memgraph reads
// the constructor's parameters).
//
// A library object whose own rule provides when invoked (a context's Provider, a member read) is an item of its own
// (KeyedObject, at the read): a library call that invokes it is the provision, the invoked object's rule applied at
// that call through the invocation's parameters (invokedItems: the JSX runtime rendering <Ctx.Provider value>); one
// invoked where no call states it is a provider the rows do not follow (memgraph opens the keys it may provide).

// keyedItems adds the items of keyed rule wr (kind ItemProvide or ItemInject) at call op i.
func (a *fn) keyedItems(i int, wr WiringRule, kind model.WiringItemKind, unchecked model.Reason, out []wiringItem) []wiringItem {
	w := wr.Wiring
	it := a.keyedItem(i, wr, kind)
	if w.Fallback {
		it.keyed |= model.KeyedFallback
	}
	open := unchecked
	if !w.Target {
		if !a.keyAt(&it, i, *w.Path) {
			open = firstReason(open, model.ReasonNotBuilt)
		}
		var h *catalog.Endpoint
		if w.Handler != nil {
			h = w.Handler
		}
		return append(out, a.keyedValue(it, i, h, open))
	}
	apply := a.applyingCall(i)
	if apply < 0 || len(a.extra(apply)) == 0 {
		it.compl, it.reason = model.CompletenessOpen, firstReason(open, model.ReasonNotBuilt) // applied to no one declaration
		return append(out, it)
	}
	target := a.extra(apply)[0]
	switch {
	case kind == model.ItemProvide && w.Handler == nil:
		// the decorated class, provided under itself
		if !a.classKey(&it, target) {
			open = firstReason(open, model.ReasonNotBuilt)
		}
		it.apply, it.handler = apply, 3
		it.compl, it.reason, _ = a.itemCompleteness(i, 0, apply, 3, open)
		return append(out, it)
	case kind == model.ItemProvide:
		return a.listProviders(i, it, *w.Handler, w.KeyMember, open, out)
	case w.ByType && w.Handler != nil:
		// the classes a list holds, each built by the container
		list := *w.Handler
		list.Part = catalog.PartWhole
		op, slot, found, ok := a.siteAt(i, list)
		if ok && !found {
			return out // no such list: no class is built
		}
		x := model.NoOperand
		if ok {
			x = a.operand(op, slot)
		}
		elems, listed := a.listElements(x)
		if w.Handler.Part != catalog.PartElem || !listed {
			it.compl, it.reason = model.CompletenessOpen, firstReason(open, model.ReasonNotBuilt)
			return append(out, it)
		}
		var owner model.KeyHash
		if s, ok := a.classSym(target); ok {
			owner = a.symKey(s) // the decorated class listing them (a module)
		}
		for _, e := range elems {
			a.w.Add(1)
			b := a.builtClass(it, a.b.Ops.C[e], open)
			if s, ok := a.classSym(a.b.Ops.C[e]); ok {
				b.owner, b.listed = owner, a.symKey(s)
			}
			out = append(out, b)
		}
		return out
	case w.ByType:
		// the decorated class, built by the container
		return append(out, a.builtClass(it, target, open))
	}
	// a decorated parameter: the decorator is applied with (the class or its prototype, the member's name or undefined
	// for the constructor, the parameter's position); a call naming no key injects under the parameter's declared type
	switch _, _, found, ok := a.siteAt(i, *w.Path); {
	case ok && !found:
		it.keyed |= model.KeyedByType
	case !ok || !a.keyAt(&it, i, *w.Path):
		open = firstReason(open, model.ReasonNotBuilt)
	}
	callable, param, ok := a.decoratedParam(apply)
	if !ok {
		it.compl, it.reason = model.CompletenessOpen, firstReason(open, model.ReasonNotBuilt)
		return append(out, it)
	}
	it.callable, it.subParam = callable, param
	it.compl, it.reason = model.CompletenessExact, open
	if open != model.ReasonInvalid {
		it.compl = model.CompletenessOpen
	}
	return append(out, it)
}

// builtClass is injection it into the constructor parameters of the class operand x is, each under its declared
// type: Open (NotBuilt) when x is no class.
func (a *fn) builtClass(it wiringItem, x model.Operand, open model.Reason) wiringItem {
	it.keyed |= model.KeyedByType
	cls, ok := a.classSym(x)
	if !ok {
		it.compl, it.reason = model.CompletenessOpen, firstReason(open, model.ReasonNotBuilt)
		return it
	}
	it.callable = a.memberOf(cls, "constructor")
	it.compl, it.reason = model.CompletenessExact, open
	if open != model.ReasonInvalid {
		it.compl = model.CompletenessOpen
	}
	return it
}

// keyedItem is a keyed item of rule wr at call op i, with no key, value or receiver yet.
func (a *fn) keyedItem(i int, wr WiringRule, kind model.WiringItemKind) wiringItem {
	return wiringItem{op: i, kind: kind, method: model.MethodNone, rule: wr, sub: model.WiringSubNone, keyOp: i, keySlot: model.NoIndex,
		subParam: model.NoIndex, keyedItem: true, apply: i}
}

// keyedValue completes keyed item it of call op i: a provision's value, or an injection's receiver, at endpoint h of
// the call (nil: an injection into the call's result).
func (a *fn) keyedValue(it wiringItem, i int, h *catalog.Endpoint, open model.Reason) wiringItem {
	if h == nil {
		it.compl, it.reason = model.CompletenessExact, open
		if open != model.ReasonInvalid {
			it.compl = model.CompletenessOpen
		}
		return it
	}
	hop, slot, found, ok := a.siteAt(i, *h)
	switch {
	case !ok:
		it.compl, it.reason = model.CompletenessOpen, firstReason(open, model.ReasonNotBuilt)
		return it
	case !found:
		// the call gives no value there (a provider rendered with no value): nothing provided, nothing invoked
		it.compl, it.reason = model.CompletenessExact, open
		if open != model.ReasonInvalid {
			it.compl = model.CompletenessOpen
		}
		return it
	}
	it.apply, it.handler = hop, slot
	var callable model.KeyHash
	it.compl, it.reason, callable = a.itemCompleteness(i, 0, hop, slot, open)
	if it.kind == model.ItemInject {
		// the value is passed as argument 0 to the function there: its one callable
		if callable == (model.KeyHash{}) && it.compl != model.CompletenessOpen {
			it.compl, it.reason = model.CompletenessOpen, model.ReasonOpenDispatch
		}
		it.callable, it.subParam = callable, 0
	}
	return it
}

// siteAt is where endpoint e of call op i is: an argument or the receiver itself (the call, its operand slot), or a
// member of an object literal written at the call (the member's write, its value slot 2). found is false when the
// call passes no such argument or the literal writes no such member; ok false for a form it is not (an object made
// elsewhere, a part, below).
func (a *fn) siteAt(i int, e catalog.Endpoint) (op int, slot uint32, found, ok bool) {
	if e.Field == "" && !e.Below && e.Part == catalog.PartWhole && (e.Kind == model.PositionArg || e.Kind == model.PositionReceiver) {
		slots := a.operandSlots(i, e, &catalog.Summary{Params: e.Index + 1})
		if len(slots) == 0 {
			return 0, 0, false, true
		}
		if len(slots) != 1 || !a.valid(a.operand(i, slots[0])) {
			return 0, 0, false, false
		}
		return i, slots[0], true, true
	}
	if !memberEndpoint(e) {
		return 0, 0, false, false
	}
	w, found, decided := a.memberWrite(i, e)
	if !decided {
		return 0, 0, false, false
	}
	return w, 2, found, true
}

// keyAt names it's key from endpoint e of call op i (siteAt, keyOperand). false when e is no such site, or the call
// passes nothing there.
func (a *fn) keyAt(it *wiringItem, i int, e catalog.Endpoint) bool {
	op, slot, found, ok := a.siteAt(i, e)
	if !ok || !found {
		return false
	}
	a.keyOperand(it, op, slot)
	return true
}

// keyOperand names it's key as operand slot of op is: a class's declaration (classKey), a constant text (a string
// constant, or a value whose static type is one string: a const binding of one), else the operand, whose value's
// origins memgraph reads.
func (a *fn) keyOperand(it *wiringItem, op int, slot uint32) {
	x := a.operand(op, slot)
	if a.classKey(it, x) {
		return
	}
	if s, ok := a.keyText(x); ok {
		it.hasPath, it.path, it.raw = true, s, s
		return
	}
	it.keyOp, it.keySlot = op, slot
}

// keyText is the one string value x is: a string constant, or a value whose static type is a string literal type.
func (a *fn) keyText(x model.Operand) (string, bool) {
	if s, ok := a.constString(x); ok {
		return s, true
	}
	if !a.valid(x) {
		return "", false
	}
	t := a.seenThrough(x)
	if a.kind(t) != model.TypeLiteral {
		return "", false
	}
	ty, l := &a.b.Types, &a.b.Lits
	r := ty.Lit[t]
	if r == model.NoLit || int(r) >= len(l.Kind) || l.Kind[r] != model.LitString || l.Text[r] == model.NoStr {
		return "", false
	}
	return a.str(l.Text[r]), true
}

// classKey names it's key as the class operand x is (its static type a class object, TypeMeta of a named type): the
// class's declaration key. false when x is no class.
func (a *fn) classKey(it *wiringItem, x model.Operand) bool {
	s, ok := a.classSym(x)
	if !ok {
		return false
	}
	it.typ = a.symKey(s)
	return true
}

// classSym is the declaration of the class operand x is: its static type, seen through a conversion, a class object
// (TypeMeta) of a named type — a class referred to by its name, under every decorator it carries — or a member read
// of its prototype; ok false for any other value.
func (a *fn) classSym(x model.Operand) (model.SymIx, bool) {
	return a.classSymSeen(x, map[model.Operand]bool{})
}

// classSymSeen is classSym, the merges on the way in seen (a merge reached again names no class).
func (a *fn) classSymSeen(x model.Operand, seen map[model.Operand]bool) (model.SymIx, bool) {
	o, ty := &a.b.Ops, &a.b.Types
	if a.valid(x) && o.Kind[x] == model.OpFieldRead && a.fieldName(o.B[x]) == "prototype" {
		x = o.A[x]
	}
	if !a.valid(x) || seen[x] {
		return model.NoSym, false
	}
	if o.Kind[x] == model.OpMerge {
		seen[x] = true
		// a class under the decorators applied before this one (each result kept unless falsy or undefined): the
		// one class the chain starts at
		s, found := model.NoSym, false
		ex := a.extra(int(x))
		for j := 1; j < len(ex); j += 2 {
			a.w.Add(1)
			v := ex[j]
			if a.valid(v) && o.Kind[v] == model.OpCall {
				continue // an earlier decorator's result: a class it returns replaces this one (not modelled)
			}
			c, ok := a.classSymSeen(v, seen)
			if !ok || found && c != s {
				return model.NoSym, false
			}
			s, found = c, true
		}
		return s, found
	}
	t := a.seenThrough(x)
	if a.kind(t) != model.TypeMeta {
		return model.NoSym, false
	}
	t = ty.Elem[t]
	if a.kind(t) != model.TypeNamed || ty.Sym[t] == model.NoSym || int(ty.Sym[t]) >= len(a.b.Syms.Kind) {
		return model.NoSym, false
	}
	return ty.Sym[t], true
}

// memberOf is the callable key of member name of the class declared by s: a method's receiver is its class's name.
// Zero for a class nested in another declaration (its members' receiver names that one too).
func (a *fn) memberOf(s model.SymIx, name string) model.KeyHash {
	sy := &a.b.Syms
	if sy.Recv[s] != model.NoStr {
		return model.KeyHash{}
	}
	return model.StableKey{Package: a.str(sy.Pkg[s]), Receiver: a.str(sy.Name[s]), Name: name}.Hash()
}

// decoratedParam is the parameter a parameter decorator is applied to at call op apply, with (the class, or the
// prototype for a method, the method's name or undefined for the constructor, the parameter's position): the
// callable and the position; ok false for any other application.
func (a *fn) decoratedParam(apply int) (model.KeyHash, uint32, bool) {
	args := a.extra(apply)
	if len(args) != 3 {
		return model.KeyHash{}, 0, false
	}
	cls, ok := a.classSym(args[0])
	if !ok {
		return model.KeyHash{}, 0, false
	}
	pos, ok := a.position(args[2])
	if !ok {
		return model.KeyHash{}, 0, false
	}
	name := "constructor"
	if !a.undefinedLiteral(args[1]) {
		if name, ok = a.constString(args[1]); !ok {
			return model.KeyHash{}, 0, false
		}
	}
	k := a.memberOf(cls, name)
	return k, pos, k != (model.KeyHash{})
}

// paramItem is the item of a parameter decorator's request value read at call op i (catalog.Wiring.Target of
// WireRequestParam: NestJS's @Body(), @Param('id')): the decorated parameter (decoratedParam: the callable and the
// position the decorator is applied to) receives the request's value of the rule's Source named by the constant at
// Path (none: the whole value). Open (NotBuilt) when the decorator is applied to no one parameter; Open
// (DynamicName) when the name is no constant.
func (a *fn) paramItem(i int, wr WiringRule, unchecked bool) wiringItem {
	it := wiringItem{op: i, kind: model.ItemRequestParam, method: model.MethodNone, rule: wr, sub: model.WiringSubNone,
		subParam: model.NoIndex, source: wr.Wiring.Source, compl: model.CompletenessExact}
	open := model.ReasonInvalid
	if unchecked {
		open = model.ReasonUncheckedType
	}
	if name, ok := a.decoratorPath(i, wr.Wiring.Path, ""); !ok {
		open = firstReason(open, model.ReasonDynamicName)
	} else if name != "" {
		it.hasPath, it.path, it.raw = true, name, name
	}
	if h := wr.Wiring.Handler; h != nil && !wr.Wiring.Target {
		// the call itself names the function and, in the argument after it, the position
		slots, at := a.operandSlots(i, *h, &catalog.Summary{Params: h.Index + 1}), a.extra(i)
		if len(slots) == 1 && int(h.Index)+1 < len(at) {
			x := a.operand(i, slots[0])
			if pos, ok := a.position(at[h.Index+1]); ok && a.valid(x) && a.b.Ops.Kind[x] == model.OpFuncRef {
				it.callable, it.subParam = a.callableOf(uint32(x)), pos
			}
		}
		if it.callable == (model.KeyHash{}) {
			open = firstReason(open, model.ReasonNotBuilt)
		}
		if open != model.ReasonInvalid {
			it.compl, it.reason = model.CompletenessOpen, open
		}
		return it
	}
	apply := a.applyingCall(i)
	if apply < 0 {
		open = firstReason(open, model.ReasonNotBuilt)
	} else if callable, pos, ok := a.decoratedParam(apply); ok {
		it.callable, it.subParam = callable, pos
	} else {
		open = firstReason(open, model.ReasonNotBuilt)
	}
	if open != model.ReasonInvalid {
		it.compl, it.reason = model.CompletenessOpen, open
	}
	return it
}

// position is the non-negative whole number literal x is (an integer, or a number whose value is one).
func (a *fn) position(x model.Operand) (uint32, bool) {
	if v, ok := a.intLiteral(x); ok && v >= 0 && v < math.MaxUint32 {
		return uint32(v), true
	}
	if !a.valid(x) || a.b.Ops.Kind[x] != model.OpLiteral {
		return 0, false
	}
	l := &a.b.Lits
	r := uint32(a.b.Ops.A[x])
	if r >= uint32(len(l.Kind)) || l.Kind[r] != model.LitFloat {
		return 0, false
	}
	v := math.Float64frombits(l.Bits[r])
	if v < 0 || v != math.Trunc(v) || v >= math.MaxUint32 {
		return 0, false
	}
	return uint32(v), true
}

// undefinedLiteral reports whether x is the literal undefined.
func (a *fn) undefinedLiteral(x model.Operand) bool {
	if !a.valid(x) || a.b.Ops.Kind[x] != model.OpLiteral {
		return false
	}
	r := uint32(a.b.Ops.A[x])
	return r < uint32(len(a.b.Lits.Kind)) && a.b.Lits.Kind[r] == model.LitUndefined
}

// listProviders adds one provision per element of the list at endpoint h of call op i (a module's providers): an
// element a class provides itself under it; an element that is an object written in place provides under its
// member keyMember, a value the rows do not follow. A list the call does not write in place (or with a spread, an
// element written at no constant index) is one Open item: providers the rows do not know.
func (a *fn) listProviders(i int, it wiringItem, h catalog.Endpoint, keyMember string, open model.Reason, out []wiringItem) []wiringItem {
	list := h
	list.Part = catalog.PartWhole
	op, slot, found, ok := a.siteAt(i, list)
	if ok && !found {
		return out // no such list: nothing provided
	}
	x := model.NoOperand
	if ok {
		x = a.operand(op, slot)
	}
	elems, listed := a.listElements(x)
	if h.Part != catalog.PartElem || !listed {
		it.compl, it.reason = model.CompletenessOpen, firstReason(open, model.ReasonNotBuilt)
		return append(out, it)
	}
	for _, e := range elems {
		a.w.Add(1)
		x := it
		v := a.b.Ops.C[e]
		x.apply, x.handler = int(e), 2
		if keyMember != "" && a.valid(v) && a.b.Ops.Kind[v] == model.OpConstructObject {
			// what the object provides is not followed: Open; its key is its member's value
			x.handler = 0
			x.compl, x.reason = model.CompletenessOpen, firstReason(open, model.ReasonNotBuilt)
			if k, found, decided := a.literalMember(v, keyMember); found && decided {
				a.keyOperand(&x, k, 2)
			} // else no one key: a provider of any key
		} else {
			// the element provides itself, under itself (a class: its declaration)
			a.keyOperand(&x, int(e), 2)
			x.compl, x.reason, _ = a.itemCompleteness(i, 0, int(e), 2, open)
		}
		out = append(out, x)
	}
	return out
}

// listElements are the element writes of the array literal x when it is written in place, every element at a
// constant index; listed false otherwise.
func (a *fn) listElements(x model.Operand) ([]uint32, bool) {
	o := &a.b.Ops
	if !a.valid(x) || o.Kind[x] != model.OpConstructCollection {
		return nil, false
	}
	if f := model.CollectionForm(o.Sub[x]); f != model.CollectionSliceLiteral && f != model.CollectionArrayLiteral {
		return nil, false
	}
	writes := a.literalWrites()[uint32(x)]
	seen := make([]bool, len(writes))
	for _, w := range writes {
		a.w.Add(1)
		// each index a whole number literal (an integer, or a number: TypeScript's), 0…n−1 each once
		at, ok := a.position(o.B[w])
		if !ok || int(at) >= len(writes) || seen[at] {
			return nil, false
		}
		seen[at] = true
	}
	return writes, true
}

// memberRule is the rule of the library member operand x reads (a member read whose member a catalogue rule of its
// type names: a context's Provider), when it states wiring; nil otherwise.
func (a *fn) memberRule(x model.Operand, lib *Library) *Rule {
	callee, ok := memberCallee(a.b, x)
	if !ok {
		return nil
	}
	if r, _ := lib.Rule(callee); r != nil && len(r.Wiring) > 0 {
		return r
	}
	return nil
}

// memberCallee is the catalogue identity of the member member read x names: its declaring package, its type and its
// name; ok false for any other op.
func memberCallee(b *model.Body, x model.Operand) (catalog.Callee, bool) {
	o, sy := &b.Ops, &b.Syms
	if x == model.NoOperand || int(x) >= len(o.Kind) || o.Kind[x] != model.OpFieldRead {
		return catalog.Callee{}, false
	}
	s := model.SymIx(o.B[x])
	if s == model.NoSym || int(s) >= len(sy.Kind) || sy.Pkg[s] == model.NoStr || sy.Recv[s] == model.NoStr || sy.Name[s] == model.NoStr {
		return catalog.Callee{}, false
	}
	return catalog.Callee{Pkg: b.Strings.At(sy.Pkg[s]), Recv: b.Strings.At(sy.Recv[s]), Name: b.Strings.At(sy.Name[s])}, true
}

// keyedKinds are the keyed wiring kinds an invoked library object's rule may state.
var keyedKinds = map[catalog.WiringKind]model.WiringItemKind{catalog.WireProvide: model.ItemProvide, catalog.WireInject: model.ItemInject}

// providerObject adds, for member read op i of a library member whose rule provides (keyedKinds, no Target), the
// provider object item: it provides when a call invokes it.
func (a *fn) providerObject(i int, lib *Library, out []wiringItem) []wiringItem {
	r := a.memberRule(model.Operand(i), lib)
	if r == nil {
		return out
	}
	for _, wr := range r.Wiring {
		a.w.Add(1)
		if wr.Wiring.Kind != catalog.WireProvide || wr.Wiring.Target || wr.Wiring.Path == nil || wr.Wiring.Path.Kind != model.PositionReceiver {
			continue
		}
		it := a.keyedItem(i, wr, model.ItemProvide)
		it.keyed |= model.KeyedObject
		it.keySlot = 0 // the member read's object
		it.compl = model.CompletenessExact
		out = append(out, it)
	}
	return out
}

// invokedItems adds the keyed items of the library objects call op i's rules invoke (catalog.Callback with a whole
// operand as its function): an operand that is a member read of a library member whose rule states keyed wiring has
// that rule applied at this call, its receiver the member read's object and its arguments what the invocation
// passes (the JSX runtime rendering <Ctx.Provider value={v}>: the provider's value is the config's member value). An
// endpoint the invocation does not pass is no key or value of the call: the item is Open (NotBuilt).
func (a *fn) invokedItems(i int, calls Calls, lib *Library, out []wiringItem) []wiringItem {
	for _, key := range calls.LibCall[model.OpIx(i)] {
		a.w.Add(1)
		c, ok := calls.Callees[key]
		if !ok {
			continue
		}
		rule, _ := lib.Rule(c.Name)
		if rule == nil || rule.Summary == nil {
			continue
		}
		for k := range rule.Summary.Callbacks {
			a.w.Add(1)
			cb := &rule.Summary.Callbacks[k]
			fe := cb.Function
			if cb.Method != nil || fe.Field != "" || fe.Below || fe.Part != catalog.PartWhole {
				continue
			}
			for _, slot := range a.operandSlots(i, fe, rule.Summary) {
				a.w.Add(1)
				x := a.operand(i, slot)
				inner := a.memberRule(x, lib)
				if inner == nil {
					if a.mayBeObject(x) {
						// a value no rule of the call names: if it is a provider object, the call provides (memgraph)
						it := a.keyedItem(i, WiringRule{Wiring: catalog.Wiring{Kind: catalog.WireProvide}, Ref: rule.Ref}, model.ItemProvide)
						it.keyed, it.keySlot, it.compl = model.KeyedInvoked, slot, model.CompletenessExact
						out = append(out, it)
					}
					continue
				}
				for _, wr := range inner.Wiring {
					a.w.Add(1)
					kind, keyed := keyedKinds[wr.Wiring.Kind]
					if !keyed || wr.Wiring.Target {
						continue
					}
					out = append(out, a.invokedItem(i, x, cb, wr, kind))
				}
			}
		}
	}
	return out
}

// mayBeObject reports whether the value operand x is may be an object no function or constant of this function is:
// its objects are not all functions, closures and bound methods named here (or it has none: a constant), or are
// not all known.
func (a *fn) mayBeObject(x model.Operand) bool {
	if !a.valid(x) {
		return false
	}
	set := a.of(x)
	if _, open := a.org.ss.isOpen(set); open {
		return true
	}
	for _, m := range a.org.ss.at(set) {
		a.w.Add(1)
		if !callableKinds[a.org.os.rows[m].kind] {
			return true
		}
	}
	return false
}

// invokedItem is the keyed item of wiring wr of the library object member read x invoked at call op i by callback cb.
func (a *fn) invokedItem(i int, x model.Operand, cb *catalog.Callback, wr WiringRule, kind model.WiringItemKind) wiringItem {
	w := wr.Wiring
	it := a.keyedItem(i, wr, kind)
	if w.Fallback {
		it.keyed |= model.KeyedFallback
	}
	open := model.ReasonInvalid
	switch p := w.Path; {
	case p != nil && p.Kind == model.PositionReceiver && p.Field == "" && !p.Below && p.Part == catalog.PartWhole:
		// the member read's object (a class's declaration, when it is one, is the key the row names first)
		it.keyOp, it.keySlot = int(x), 0
		a.classKey(&it, a.b.Ops.A[x])
	case p != nil:
		if e, ok := passedAt(cb, *p); !ok || !a.keyAt(&it, i, e) {
			open = model.ReasonNotBuilt
		}
	default:
		open = model.ReasonNotBuilt
	}
	if w.Handler == nil {
		return a.keyedValue(it, i, nil, open)
	}
	e, ok := passedAt(cb, *w.Handler)
	if !ok {
		it.compl, it.reason = model.CompletenessOpen, model.ReasonNotBuilt
		return it
	}
	return a.keyedValue(it, i, &e, open)
}

// passedAt is the endpoint of the invoking call an endpoint e of the invoked object's rule names: its argument k is
// what callback cb passes parameter k (an input of the call, as is or computed from it: a props object built from
// the config), with e's field path below it. ok false for a receiver, a part or memory below, or a parameter the
// callback passes no input of.
func passedAt(cb *catalog.Callback, e catalog.Endpoint) (catalog.Endpoint, bool) {
	if e.Kind != model.PositionArg || e.Below || e.Part != catalog.PartWhole || int(e.Index) >= len(cb.Params) {
		return catalog.Endpoint{}, false
	}
	p := cb.Params[e.Index]
	if p.Kind != catalog.PassValue || p.From == nil || p.From.Below || p.From.Part != catalog.PartWhole {
		return catalog.Endpoint{}, false
	}
	out := *p.From
	switch {
	case out.Field == "":
		out.Field = e.Field
	case e.Field != "":
		out.Field += "." + e.Field
	}
	return out, true
}
