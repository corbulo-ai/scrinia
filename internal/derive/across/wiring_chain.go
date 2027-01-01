package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// prefixForm is how the argument at a use's optional path (catalog.Wiring.OptionalPath) reads at one call.
type prefixForm uint8

const (
	prefixNone      prefixForm = iota // no argument at all: the call registers nothing
	prefixConstant                    // a string constant: the mount prefix
	prefixDynamic                     // a string that is no constant: a prefix the call does not state
	prefixHandler                     // a value of no string type: the first handler, with no prefix
	prefixUndecided                   // a value that may be a string or a handler (a union, a type not stated, a spread)
)

// elementItems are the items of a registration whose rule lists its elements one by one: a route's
// chain (catalog.Wiring.Chain) or a use with an optional prefix (catalog.Wiring.OptionalPath), at call op i. base is
// the item the caller set up (router slot, kind, method, rule). Every operand from the first element on is one item,
// in operand order: for a chain the last is the route (its handler) and each earlier one an ItemUse of scope Call;
// for a use each is an ItemUse of the rule's scope under the prefix. An element whose declared parameter count is the
// rule's ErrorParams is an ItemCatch; an element whose count is not stated is Open (MissingType); a spread, or a value
// that is no function and has no methods (an array of handlers), stands for elements not stated one by one: Open
// (DynamicName). The items are never dropped: an unknown element is an Open item. unchecked is the reason every item
// of the call is Open for (wiringRule's UncheckedType), else ReasonInvalid: an item Open for a reason of its own (its
// path, its element, its sets) keeps that one (openFor).
func (a *fn) elementItems(i int, wr WiringRule, base wiringItem, calls Calls, unchecked model.Reason, out []wiringItem) []wiringItem {
	w := wr.Wiring
	args := a.extra(i)
	first := int(w.Handler.Index)
	open := model.ReasonInvalid
	base.scope = w.Scope
	// a route whose rule names its method by an argument (gin Handle): one route per method the call names
	methods := []model.RequestMethod{base.method}
	if w.Chain {
		methods = a.itemMethods(i, w, base.kind, base.method, calls, &open)
	}
	switch {
	case w.Chain && w.Path == nil && w.Join != catalog.JoinNone:
		// a route of a router that is its path (Express IRoute's verbs): the route is at the router's prefix itself
		base.hasPath = true
	case w.Chain && w.Path != nil:
		if raw, ok := a.pathConstant(i, *w.Path); ok {
			base.hasPath, base.raw, base.path = true, raw, raw
		} else {
			open = model.ReasonDynamicName
			if at := a.operandSlots(i, *w.Path, &catalog.Summary{Params: w.Path.Index + 1}); len(at) == 1 {
				base.pathOperand, base.pathDynamic = a.operand(i, at[0]), true
			}
		}
	case w.OptionalPath && a.packedPrefix(i, int(w.Path.Index), args, &base, &open):
		first = int(w.Path.Index) // the elements the call packs, the prefix among them (packedElements)
	case w.OptionalPath:
		switch form := a.prefixAt(i, int(w.Path.Index)); form {
		case prefixNone:
			return out // use() with no argument registers nothing
		case prefixConstant:
			raw, _ := a.constString(args[w.Path.Index])
			base.hasPath, base.raw, base.path = true, raw, raw
		case prefixDynamic:
			open = model.ReasonDynamicName
			base.pathOperand, base.pathDynamic = args[w.Path.Index], true
		case prefixHandler:
			first, base.noJoin = int(w.Path.Index), true
		case prefixUndecided:
			first, open = int(w.Path.Index), model.ReasonDynamicName
		}
	}
	if k := a.b.FirstKeyword(model.OpIx(i)); w.Chain && k >= first && k < len(args) {
		args = args[:k] // what a keyword names is no element of the chain
	}
	if first >= len(args) {
		return out // no element: nothing is registered
	}
	slots, spreadSlot, packed := a.packedElements(i, first, args)
	if !packed {
		spread := a.b.FirstSpread(model.OpIx(i))
		if spread >= 0 && spread < first {
			// the first element's position is not stated: one Open item stands for the elements from the spread on
			x := base
			x.handler = 3 + uint32(spread)
			x.compl, x.reason, x.callable = a.itemCompleteness(i, x.routerSlot, i, x.handler, model.ReasonDynamicName)
			return append(out, x)
		}
		for k := first; k < len(args); k++ {
			a.w.Add(1)
			slots = append(slots, 3+uint32(k))
		}
	}
	if packed && w.OptionalPath && !base.noJoin && len(slots) > 0 {
		slots = slots[1:] // the prefix
	}
	for idx, slot := range slots {
		a.w.Add(1)
		x := base
		x.handler = slot
		why := open
		if w.Chain && idx < len(slots)-1 {
			// a middleware of this route only: no path of its own, the route's method is not its
			x.kind, x.method, x.scope, x.hasPath, x.raw, x.path, x.noJoin = model.ItemUse, model.MethodNone, catalog.UseCall, false, "", "", true
			x.pathDynamic = false
		}
		isSpread := spreadSlot
		if !packed {
			isSpread = a.spreadAt(i, int(slot-3))
		}
		switch n, form := a.elementArity(a.operand(i, slot), isSpread); {
		case form == elementUnlisted:
			why = firstReason(why, model.ReasonDynamicName)
		case form == elementUntyped:
			why = firstReason(why, model.ReasonMissingType)
		case w.ErrorParams > 0 && n == int(w.ErrorParams):
			x.kind, x.method = model.ItemCatch, model.MethodNone
			if w.Chain {
				x.scope, x.hasPath, x.raw, x.path, x.noJoin = catalog.UseCall, false, "", "", true
				x.pathDynamic = false
			}
		}
		x.compl, x.reason, x.callable = a.itemCompleteness(i, x.routerSlot, i, x.handler, why)
		x.compl, x.reason = openFor(x.compl, x.reason, unchecked)
		if w.Chain && x.kind == model.ItemRoute {
			for _, m := range methods {
				a.w.Add(1)
				x.method = m
				out = append(out, x)
			}
			continue
		}
		out = append(out, x)
	}
	return out
}

// packedPrefix reads the optional prefix of a use in a language that packs all of the call's arguments into one slice (Go,
// fiber's Use(args ...any)): the first element, when it is a string. ok is false for a call that packs none.
func (a *fn) packedPrefix(i, at int, args []model.Operand, base *wiringItem, open *model.Reason) bool {
	slots, spread, packed := a.packedElements(i, at, args)
	if !packed || spread || len(slots) == 0 {
		return false
	}
	x := a.throughConversions(a.operand(i, slots[0]))
	if raw, ok := a.constString(x); ok {
		base.hasPath, base.raw, base.path = true, raw, raw
		return true
	}
	if t := a.typeOf(x); a.kind(t) == model.TypeBasic && a.b.Types.Basic[t] == model.BasicString {
		*open = model.ReasonDynamicName
		base.pathOperand, base.pathDynamic = x, true
		return true
	}
	base.noJoin = true
	return true
}

// packedElements are the operand slots of a registration's elements in a language that packs the trailing arguments
// of a variadic parameter into one slice (Go): each element of the slice the call packs, in order, or the one slot of
// the slice a spread call passes (spread: it stands for elements not stated one by one). packed is false for a
// language that passes them one by one, and for a call whose variadic parameter is not at argument first.
func (a *fn) packedElements(i, first int, args []model.Operand) (slots []uint32, spread, packed bool) {
	op := model.OpIx(i)
	n := uint32(len(args))
	if a.b.Ops.Kind[i] != model.OpCall || first+1 != len(args) {
		return nil, false, false
	}
	if a.b.Ops.Flags[i]&model.OpSpread != 0 {
		return []uint32{3 + n - 1}, true, true
	}
	if _, ok := a.b.Packed(op); !ok && !a.b.PacksNothing(op) {
		return nil, false, false
	}
	for e := range a.b.PackedElems(op) {
		a.w.Add(1)
		slots = append(slots, model.PackedSlot(n, uint32(e)))
	}
	return slots, false, true
}

// firstReason is r when it is set, else why: the more particular reason an item is Open for comes first.
func firstReason(r, why model.Reason) model.Reason {
	if r != model.ReasonInvalid {
		return r
	}
	return why
}

// openFor is an item's completeness and reason once the call it is made at is Open for why (ReasonInvalid: it is
// not): an item Open for a reason of its own keeps it; any other is Open for why.
func openFor(c model.Completeness, r, why model.Reason) (model.Completeness, model.Reason) {
	if why == model.ReasonInvalid || c == model.CompletenessOpen {
		return c, r
	}
	return model.CompletenessOpen, why
}

// pathConstant is the string constant the call op i passes at path endpoint p; ok false when it passes none.
func (a *fn) pathConstant(i int, p catalog.Endpoint) (string, bool) {
	if slots := a.operandSlots(i, p, &catalog.Summary{Params: p.Index + 1}); len(slots) == 1 {
		return a.constString(a.operand(i, slots[0]))
	}
	return "", false
}

// prefixAt is how argument k of call op i reads where a use's prefix may be (catalog.Wiring.OptionalPath).
func (a *fn) prefixAt(i, k int) prefixForm {
	args := a.extra(i)
	switch {
	case k >= len(args):
		return prefixNone
	case a.spreadAt(i, k):
		return prefixUndecided
	}
	x := args[k]
	if _, ok := a.constString(x); ok {
		return prefixConstant
	}
	if isFn, known := a.functionArg(x); known && isFn {
		return prefixHandler
	}
	t := a.seenThrough(x)
	switch a.kind(t) {
	case model.TypeBasic:
		if b := a.b.Types.Basic[t]; b == model.BasicString || b == model.BasicUntypedString {
			return prefixDynamic
		}
		return prefixHandler // a number or a boolean is no prefix: Express treats it as a handler (and rejects it)
	case model.TypeLiteral:
		if l := a.b.Types.Lit[t]; l != model.NoLit && int(l) < len(a.b.Lits.Kind) && a.b.Lits.Kind[l] == model.LitString {
			return prefixDynamic
		}
		return prefixHandler
	case model.TypeNamed, model.TypeInstance, model.TypeInterface, model.TypeFunc, model.TypeStruct, model.TypeSlice,
		model.TypeArray, model.TypeTuple, model.TypeMap, model.TypePointer, model.TypeChan, model.TypeIntersection:
		return prefixHandler // an object, a function or a collection: never a string
	case model.TypeInvalid, model.TypeUnresolved, model.TypeUnion, model.TypeParam, model.TypeMeta, model.TypeMemberType,
		model.TypeVariant:
	}
	return prefixUndecided
}

// spreadAt reports whether argument k of call op i is a spread.
func (a *fn) spreadAt(i, k int) bool {
	for r, op := range a.b.CallArgs.Op {
		a.w.Add(1)
		if int(op) == i && int(a.b.CallArgs.Index[r]) == k && a.b.CallArgs.Form[r] == model.ArgSpread {
			return true
		}
	}
	return false
}

// elementForm is what the declared type of a registration's element states.
type elementForm uint8

const (
	elementArity    elementForm = iota // a function type, or a type whose call signatures all declare one parameter count
	elementUntyped                     // a value that may be called, whose parameter count the types do not state
	elementUnlisted                    // a spread or a value with no call signature (an array of handlers): elements not stated one by one
)

// elementArity is the declared parameter count of element x (spread: it is a spread argument): its function
// type's parameters, or those of every call signature its type (an interface, through the types it extends)
// declares, when they agree.
func (a *fn) elementArity(x model.Operand, spread bool) (int, elementForm) {
	if spread {
		return 0, elementUnlisted
	}
	t := a.seenThrough(x)
	if a.kind(t) == model.TypeNamed && a.kind(a.b.Types.Elem[t]) == model.TypeFunc {
		t = a.b.Types.Elem[t]
	}
	if a.kind(t) == model.TypeFunc {
		return a.params(t), elementArity
	}
	if isFn, known := a.functionArg(x); known && !isFn || !a.mayHaveMethods(x) {
		return 0, elementUnlisted
	}
	n, sigs := -1, 0
	seen := map[model.TypeIx]bool{}
	var walk func(t model.TypeIx) bool
	walk = func(t model.TypeIx) bool {
		if t == model.NoType || int(t) >= len(a.b.Types.Kind) || seen[t] {
			return true
		}
		seen[t] = true
		if k := a.kind(t); k == model.TypeNamed || k == model.TypeInstance {
			if !walk(a.b.Types.Elem[t]) {
				return false
			}
		}
		sp := a.b.Types.Members[t]
		for m := sp.Off; m < sp.Off+sp.N; m++ {
			a.w.Add(1)
			switch a.b.TypeMembers.Kind[m] {
			case model.MemberCallSignature:
				c := a.params(a.b.TypeMembers.Type[m])
				if n >= 0 && c != n {
					return false
				}
				n, sigs = c, sigs+1
			case model.MemberEmbedded:
				if !walk(a.b.TypeMembers.Type[m]) {
					return false
				}
			case model.MemberInvalid, model.MemberField, model.MemberParam, model.MemberResult, model.MemberMethod,
				model.MemberTypeArg, model.MemberSlot, model.MemberTerm, model.MemberIndexSignature, model.MemberConstructSignature:
			}
		}
		return true
	}
	if !walk(t) || sigs == 0 {
		return 0, elementUntyped
	}
	return n, elementArity
}

// params is the number of parameters function type t declares.
func (a *fn) params(t model.TypeIx) int {
	n := 0
	sp := a.b.Types.Members[t]
	for m := sp.Off; m < sp.Off+sp.N; m++ {
		a.w.Add(1)
		if a.b.TypeMembers.Kind[m] == model.MemberParam {
			n++
		}
	}
	return n
}
