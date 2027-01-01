package across

import (
	"slices"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// keywordMethods are the request methods of a route call op i with keyword arguments registers, and the reason its
// items are Open (ReasonInvalid: not): the methods its keyword kw (catalog.Wiring.MethodsKeyword) names — a list or
// tuple literal of string constants, each a request method's name in any case — or def when the call passes no such
// keyword. A methods keyword of any other form claims no method (MethodAny, DynamicName); a keyword the rule states the
// registration does not depend on (catalog.Wiring.Unread) is skipped; any other keyword the rule does not name binds a
// parameter the index does not read (NotBuilt).
func (a *fn) keywordMethods(i int, w catalog.Wiring, def model.RequestMethod) ([]model.RequestMethod, model.Reason) {
	kw := w.MethodsKeyword
	methods, open := []model.RequestMethod{def}, model.ReasonInvalid
	args := a.extra(i)
	ca := &a.b.CallArgs
	for r, op := range ca.Op {
		a.w.Add(1)
		if int(op) != i || ca.Form[r] != model.ArgKeyword || slices.Contains(w.Unread, a.b.Keyword(r)) {
			continue
		}
		if kw == "" || a.b.Keyword(r) != kw || int(ca.Index[r]) >= len(args) {
			open = firstReason(open, model.ReasonNotBuilt)
			continue
		}
		names, ok := a.constStrings(args[ca.Index[r]])
		methods = methods[:0]
		for _, n := range names {
			a.w.Add(1)
			m, known := a.requestMethod(strings.ToUpper(n))
			if !known {
				ok = false
				break
			}
			methods = append(methods, m)
		}
		if !ok || len(methods) == 0 {
			methods, open = []model.RequestMethod{model.MethodAny}, model.ReasonDynamicName
		}
	}
	return methods, open
}

// constStrings are the elements of the list, tuple or array literal operand x is when every element is a string
// constant written at its index (0…n−1, each once); ok false for any other value.
func (a *fn) constStrings(x model.Operand) ([]string, bool) {
	o := &a.b.Ops
	if !a.valid(x) || o.Kind[x] != model.OpConstructCollection {
		return nil, false
	}
	if f := model.CollectionForm(o.Sub[x]); f != model.CollectionSliceLiteral && f != model.CollectionArrayLiteral {
		return nil, false
	}
	writes := a.literalWrites()[uint32(x)]
	if a.literalInit(writes, -1) != model.InitWritten {
		return nil, false
	}
	out := make([]string, len(writes))
	for _, w := range writes {
		a.w.Add(1)
		at, _ := a.intLiteral(o.B[w])
		s, ok := a.constString(o.C[w])
		if !ok {
			return nil, false
		}
		out[at] = s
	}
	return out, true
}

// decoratedItem is the item of a decorator's registration at call op i (catalog.Wiring.Target): the call returns
// the decorator, and the call applying it — the one call whose callee is op i's value — registers its argument 0,
// the declaration decorated (or what an inner decorator made of it). With no such one call the item is Open,
// NotBuilt.
func (a *fn) decoratedItem(i int, it wiringItem, open model.Reason) wiringItem {
	o := &a.b.Ops
	apply := -1
	for _, c := range a.appliedAt(i) {
		a.w.Add(1)
		if apply >= 0 {
			apply = -2 // applied twice: no one declaration
			break
		}
		apply = c
	}
	if apply < 0 || o.Extra[apply].N == 0 {
		if open == model.ReasonInvalid {
			open = model.ReasonNotBuilt
		}
		it.compl, it.reason, _ = a.itemCompleteness(i, it.routerSlot, i, 0, open)
		return it
	}
	it.decorated, it.apply, it.handler = true, apply, 3 // the applying call's argument 0
	it.compl, it.reason, it.callable = a.itemCompleteness(i, it.routerSlot, apply, it.handler, open)
	return it
}

// decoratedMethod is the method value v, what a decorator is applied to, is: the method, or what the decorators nearer to it made of
// it, which is the method where they return nothing.
func (a *fn) decoratedMethod(v model.Operand) (model.Operand, bool) {
	found := model.NoOperand
	seen := map[model.Operand]bool{}
	for todo := []model.Operand{v}; len(todo) > 0; {
		x := todo[0]
		todo = todo[1:]
		a.w.Add(1)
		if !a.valid(x) || seen[x] {
			continue
		}
		seen[x] = true
		switch k := a.b.Ops.Kind[x]; {
		case k == model.OpFuncRef && found != model.NoOperand && found != x:
			return model.NoOperand, false
		case k == model.OpFuncRef:
			found = x
		case k == model.OpMerge:
			ex := a.extra(int(x))
			for j := 1; j < len(ex); j += 2 { // pairs: the block, the value
				a.w.Add(1)
				todo = append(todo, ex[j])
			}
		}
	}
	return found, found != model.NoOperand
}

// decoratedUses adds the items of a decorator's middleware at call op i (catalog.UseDecorated: NestJS's @UseGuards):
// one per handler operand of the call, attached to the declaration the decorator is applied to (Type) — a method
// (its callable key: the descriptor's value under experimentalDecorators, the applied value under TC39) or a class
// (its declaration key) — whose routes it is in front of (memgraph's wrap rows). Applied to no one declaration
// of those forms, each item is Open (NotBuilt). Where the rule names the method the framework calls on each value
// (a guard's canActivate: link's Registered rows of the call), the item's callable is that method.
func (a *fn) decoratedUses(i int, it wiringItem, wr catalog.Wiring, open model.Reason, reg []Registered, out []wiringItem) []wiringItem {
	o := &a.b.Ops
	if apply := a.applyingCall(i); apply >= 0 {
		args := a.extra(apply)
		switch {
		case a.valid(a.tc39Metadata(apply, "method")):
			if f, ok := a.decoratedMethod(args[0]); ok {
				it.typ = a.callableOf(uint32(f))
			}
		case a.valid(a.tc39Metadata(apply, "class")) || len(args) == 1:
			if s, ok := a.classSym(args[0]); ok {
				it.typ = a.symKey(s)
			}
		case len(args) == 3:
			if d, ok := a.descriptorOf(args[2]); ok {
				if w, found, decided := a.literalMember(d, "value"); found && decided && o.Kind[o.C[w]] == model.OpFuncRef {
					it.typ = a.callableOf(uint32(o.C[w]))
				}
			}
		}
	}
	if it.typ == (model.KeyHash{}) {
		open = firstReason(open, model.ReasonNotBuilt)
	}
	for _, slot := range a.operandSlots(i, *wr.Handler, &catalog.Summary{Params: wr.Handler.Index + 1, Variadic: wr.Rest}) {
		a.w.Add(1)
		x := it
		x.handler = slot
		x.compl, x.reason, x.callable = a.itemCompleteness(i, 0, i, slot, open)
		for _, r := range reg {
			a.w.Add(1)
			if r.Slot == slot && r.Reflected {
				// the method the framework calls on the value: the item names it, no operand holds it (as a named
				// method's registration, namedMethodItems)
				x.handler, x.callable = 0, r.Key
				if r.Name&model.CallbackChainOpen != 0 {
					x.compl, x.reason = model.CompletenessOpen, firstReason(x.reason, model.ReasonLibraryBodyNotImported)
				}
				break
			}
		}
		out = append(out, x)
	}
	return out
}

// descriptorOf is the property descriptor an experimentalDecorators member decorator is applied with, operand x: the
// object literal written for the member, as is or through the chain of the decorators applied before it (each
// result kept unless falsy: a merge of the earlier decorator's result and the descriptor before it, the result an
// object no literal of this function is). ok false unless exactly one object literal is reached.
func (a *fn) descriptorOf(x model.Operand) (model.Operand, bool) {
	o := &a.b.Ops
	found := model.NoOperand
	seen := map[model.Operand]bool{}
	var walk func(v model.Operand) bool
	walk = func(v model.Operand) bool {
		a.w.Add(1)
		if !a.valid(v) || seen[v] {
			return a.valid(v)
		}
		seen[v] = true
		switch o.Kind[v] {
		case model.OpConstructObject:
			if found != model.NoOperand && found != v {
				return false
			}
			found = v
			return true
		case model.OpMerge:
			ex := a.extra(int(v))
			for j := 1; j < len(ex); j += 2 {
				a.w.Add(1)
				if !walk(ex[j]) {
					return false
				}
			}
			return true
		case model.OpCall:
			return true // an earlier decorator's result: a descriptor it returns replaces the member (not modelled)
		case model.OpInvalid, model.OpAddrElem, model.OpAddrField, model.OpAddrGlobal, model.OpAddrLocal, model.OpAppend, model.OpAssign,
			model.OpAwait, model.OpCaptureIn, model.OpCatch, model.OpChanClose, model.OpChanMake, model.OpChanRecv, model.OpChanSend,
			model.OpCleanup, model.OpClosure, model.OpConstructCollection, model.OpConvert, model.OpCopyElems, model.OpCopyMembers,
			model.OpDefine, model.OpElemRead, model.OpElemWrite, model.OpExtract, model.OpFieldRead, model.OpFieldWrite, model.OpFuncRef,
			model.OpGlobalRead, model.OpGlobalWrite, model.OpInvalidate, model.OpIterDerived, model.OpIterElem, model.OpIterKey,
			model.OpIterNext, model.OpLiteral, model.OpLoad, model.OpOpaqueCall, model.OpOpaqueStmt, model.OpOpaqueValue,
			model.OpOperator, model.OpParam, model.OpRecover, model.OpSlice, model.OpStore, model.OpTypeAssert, model.OpUse,
			model.OpYield, model.OpZero:
		}
		return false // any other value: no descriptor literal this function writes
	}
	if !walk(x) || found == model.NoOperand {
		return model.NoOperand, false
	}
	return found, true
}

// itemCompleteness is an item's completeness from its router and handler sets (wiringItems), and the declaration its
// handler is when that is one known callable.
func (a *fn) itemCompleteness(i int, router uint32, hop int, handler uint32, open model.Reason) (model.Completeness, model.Reason, model.KeyHash) {
	ss, os := a.org.ss, a.org.os
	exact := true
	var callable model.KeyHash
	for n, slot := range []uint32{router, handler} {
		a.w.Add(1)
		if slot == 0 {
			continue
		}
		at := i
		if n == 1 {
			at = hop // the handler is an operand of the call holding it (a decorator's: the call applying it)
		}
		set := a.of(a.operand(at, slot))
		r, isOpen := ss.isOpen(set)
		if isOpen && open == model.ReasonInvalid {
			open = r
		}
		objs := ss.at(set)
		if n == 1 && a.outside && open == model.ReasonInvalid {
			for _, m := range objs {
				a.w.Add(1)
				if ob := os.rows[m]; ob.kind == model.ObjParam && a.b.Ops.Flags[ob.op]&model.OpInstance == 0 {
					// a handler callers outside the repository choose: no stored hop lists them. A receiver that refers
					// to its type's one storage instance (a Solidity contract's this) is that instance whoever calls
					open = model.ReasonOutsideCode
				}
			}
		}
		if len(objs) != 1 || isOpen {
			exact = false
			continue
		}
		if n == 0 {
			continue
		}
		ob := os.rows[objs[0]]
		if !callableKinds[ob.kind] {
			exact = false // a handler a caller, a callee or state gives: continued by hops
			continue
		}
		callable = a.callableOf(ob.op)
	}
	switch {
	case open != model.ReasonInvalid:
		return model.CompletenessOpen, open, callable
	case exact:
		return model.CompletenessExact, model.ReasonInvalid, callable
	}
	return model.CompletenessClosedSet, model.ReasonInvalid, callable
}
