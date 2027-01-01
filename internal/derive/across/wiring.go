package across

import (
	"sort"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// WiringRule is one wiring rule of a callee with the rule that states it.
type WiringRule struct {
	Wiring catalog.Wiring
	Ref    model.RuleRef
}

// itemKinds are the catalogue's wiring kinds as stored items. A kind in neither itemKinds nor unmadeKinds is refused
// when the library is read (validRule), so wiringItems never meets one.
var itemKinds = map[catalog.WiringKind]model.WiringItemKind{catalog.WireRouter: model.ItemRouter, catalog.WireRoute: model.ItemRoute,
	catalog.WireGroup: model.ItemGroup, catalog.WireWith: model.ItemWith, catalog.WireMount: model.ItemMount,
	catalog.WireUse: model.ItemUse, catalog.WireServe: model.ItemServe, catalog.WireRegister: model.ItemRegister,
	catalog.WireSub: model.ItemGroup, catalog.WireMatch: model.ItemMatch, catalog.WireDelegate: model.ItemDelegate,
	catalog.WireConfigEnv: model.ItemConfigBind, catalog.WireConfigFlag: model.ItemConfigBind, catalog.WireConfigStruct: model.ItemConfigBind,
	catalog.WireProvide: model.ItemProvide, catalog.WireInject: model.ItemInject, catalog.WireNamedCode: model.ItemNamedCode}

// unmadeKinds are the wiring kinds that make no wiring item here, each with why: request values and configuration
// file loads are not registrations on a router, and no stored row holds them yet.
var unmadeKinds = map[catalog.WiringKind]string{
	catalog.WireRequestParam: "a request value read by a call: no row holds it (a parameter decorator's is paramItem's model.ItemRequestParam)",
	catalog.WireConfigFile:   "a configuration file load: no stored row holds the files it names",
	catalog.WirePrefix: "a controller's prefix (a class decorator, Target): read by the routes its members' decorators register " +
		"(memberRouteItems), no item of its own; a router's own prefix (a Handler) is prefixItem's model.ItemPrefix",
}

// prefixItem adds the item of prefix rule wr (a WirePrefix naming its router as Handler) at call op i: an ItemPrefix on
// that router, its path the constant the rule's Path names written as the framework writes a prefix (one leading
// slash, none at the end: controllerPath), Open (DynamicName) when no constant.
func (a *fn) prefixItem(i int, wr WiringRule, unchecked bool, out []wiringItem) []wiringItem {
	it := wiringItem{op: i, kind: model.ItemPrefix, method: model.MethodNone, rule: wr, sub: model.WiringSubNone, noJoin: true}
	open := model.ReasonInvalid
	if unchecked {
		open = model.ReasonUncheckedType
	}
	if h := wr.Wiring.Handler; h != nil {
		if slots := a.operandSlots(i, *h, &catalog.Summary{Params: h.Index + 1}); len(slots) == 1 {
			it.routerSlot = slots[0]
		}
	}
	if it.routerSlot == 0 {
		open = firstReason(open, model.ReasonNotBuilt) // no one router operand: the router it prefixes is not read
	}
	if p, ok := a.decoratorPath(i, wr.Wiring.Path, wr.Wiring.Default); ok {
		it.hasPath, it.raw, it.path = true, p, controllerPath("", p)
	} else {
		open = firstReason(open, model.ReasonDynamicName)
	}
	it.compl, it.reason, _ = a.itemCompleteness(i, it.routerSlot, i, 0, open)
	return append(out, it)
}

// pathJoins are the catalogue's path joins as stored.
var pathJoins = map[catalog.PathJoin]model.PathJoin{catalog.JoinAbsolute: model.JoinAbsolute, catalog.JoinConcat: model.JoinConcat,
	catalog.JoinConcatTrimmed: model.JoinConcatTrimmed, catalog.JoinSlashTrimmed: model.JoinSlashTrimmed, catalog.JoinClean: model.JoinClean,
	catalog.JoinNest: model.JoinNest}

// requestMethod is the method a method-prefixed path's token names: the upper-cased name of a model.RequestMethod
// (catalog.PathMethodPrefixed); ok false for any other token.
func (a *fn) requestMethod(token string) (model.RequestMethod, bool) {
	a.w.Add(len(model.RequestMethodValues()))
	return catalog.RequestMethodOfToken(token)
}

// wiringItem is one wiring item before its sets are stored: the call, the operand slots of its router and handler
// (0: none), and the row's other columns.
type wiringItem struct {
	op                  int
	routerSlot, handler uint32
	kind                model.WiringItemKind
	method              model.RequestMethod
	path, raw           string
	hasPath             bool
	rule                WiringRule
	compl               model.Completeness
	reason              model.Reason
	sub                 model.WiringSub
	subSlot             uint32
	tagKey              string
	typ                 model.KeyHash
	callable            model.KeyHash
	tableSlot           uint32 // a registration handing a table over: the table operand's slot (0: none)
	// scope is a middleware item's scope: the rule's, or Call for an element in front of a route of the same call
	// (elementItems)
	scope catalog.UseScope
	// pathOperand is the path argument when it is no constant (pathDynamic); prefixed: the rule's paths
	// carry a method token (catalog.PathMethodPrefixed)
	pathOperand model.Operand
	pathDynamic bool // pathOperand is set
	prefixed    bool
	// noJoin: the item's path joins with no prefix although its rule states a join (a use with no prefix argument, a
	// middleware of a route's chain): it names no path of its own
	noJoin bool
	// decorated: a decorator's registration (catalog.Wiring.Target): the handler is operand handler of the call
	// applying the decorator to the declaration (apply), not of op
	decorated bool
	apply     int
	// elem: an element of a list router (listItems): the handler is operand handler of the element write apply
	elem bool
	// handlerGlobal: the handler is this global of a module, the member the rule names of a module object operand
	// (catalog.Wiring.Member, moduleMember); handler is then 0
	handlerGlobal model.KeyHash
	// stated, for a router maker: the method its rule states for the routes on its router (its Method, or the one
	// its MethodArg names; MethodAny when it names none it knows, statedOpen then), read by routerMethods; never stored
	stated     model.RequestMethod
	statedOpen bool
	// keyedItem: a provision or an injection (wiring_keyed.go): its value or function is operand handler of op apply,
	// its key operand keySlot of op keyOp (NoIndex: none; typ: a class's declaration), its form keyed, and an
	// injection into a parameter of callable its position subParam
	keyedItem bool
	keyOp     int
	keySlot   uint32
	keyed     model.KeyedForm
	subParam  uint32
	// source: a request value read's input source (paramItem)
	source model.InputSource
	// owner, listed: the class an item belongs to beside its handler and a list item's own class (model.AcrossWiring
	// Owner, Listed)
	owner, listed model.KeyHash
}

// wiringItems are the function's wiring items, per live call in op order: a library callee link's rows give the
// call (the first with a wiring rule) states what the call registers, and each handler
// operand the rule names (every later argument too for a rule of variadic middleware; one item with no handler for
// a rule that names none) is one item. Completeness (the order's): Open with the reason when the router's or the
// handler's set is Open, or when the rule names a path and it is no constant at the call (DynamicName: never
// guessed); Exact when the router is one object (or the framework's default router, or the item makes its router)
// and the handler is one function or closure (or the item has none); ClosedSet otherwise — several objects, or one a
// caller, a callee or state gives, which a reader continues by hops — except a handler that is a parameter of a
// function callers outside the repository can call (Function.Outside): Open, OutsideCode.
func (a *fn) wiringItems(calls Calls, lib *Library) []wiringItem {
	a.rules.calls, a.rules.lib = calls, lib
	o := &a.b.Ops
	var out []wiringItem
	tables := a.tableSyms(lib)
	lists := a.listElems()
	for i, k := range o.Kind {
		a.w.Add(1)
		if es, ok := lists[i]; ok && k == model.OpConstructCollection && a.live[i] {
			out = a.listItems(i, es, calls, lib, out)
			continue
		}
		if k == model.OpFieldWrite && a.live[i] {
			if s := model.SymIx(o.B[i]); s != model.NoSym && int(s) < len(tables) && tables[s] {
				out = a.tableItems(i, lib, out)
			}
			continue
		}
		if k == model.OpOpaqueCall && a.live[i] {
			out = a.delegateItems(i, lib, out)
			continue
		}
		if k == model.OpFieldRead && a.live[i] {
			out = a.providerObject(i, lib, out)
			continue
		}
		if k != model.OpCall || !a.live[i] {
			continue
		}
		out = a.invokedItems(i, calls, lib, out)
		rule, unchecked := a.wiringRule(i, calls, lib)
		if rule == nil {
			out = a.namedItems(i, calls, lib, a.passItems(i, lib, out))
			continue
		}
		for _, wr := range rule.Wiring {
			a.w.Add(1)
			if wr.Wiring.Kind == catalog.WireRequestParam && (wr.Wiring.Target || wr.Wiring.Handler != nil) {
				out = append(out, a.paramItem(i, wr, unchecked))
				continue
			}
			if wr.Wiring.Kind == catalog.WirePrefix && !wr.Wiring.Target {
				out = a.prefixItem(i, wr, unchecked, out)
				continue
			}
			kind, ok := itemKinds[wr.Wiring.Kind]
			if !ok {
				continue // one of unmadeKinds (validRule refused every other kind)
			}
			if kind == model.ItemRoute && wr.Wiring.Held && a.routerArg(i, wr.Wiring, calls, lib) {
				// a held registration of a router, not of a handler (Django's path("api/", include(...))): a
				// sub-router under its path, which mounts that router
				kind = model.ItemGroup
			}
			if conds := wr.Wiring.Conditions(); len(conds) > 0 {
				if holds, _ := catalog.Decide(conds, callPositions{a: a, i: i}); !holds {
					continue // the call's form makes no such registration, or the call site does not say (a gap: gaps)
				}
			}
			if kind == model.ItemProvide || kind == model.ItemInject {
				why := model.ReasonInvalid
				if unchecked {
					why = model.ReasonUncheckedType
				}
				out = a.keyedItems(i, wr, kind, why, out)
				continue
			}
			it := wiringItem{op: i, kind: kind, method: model.MethodNone, rule: wr, sub: model.WiringSubNone, scope: wr.Wiring.Scope}
			switch kind {
			case model.ItemRoute:
				it.method = wr.Wiring.Method
			case model.ItemRouter:
				it.stated, it.statedOpen = a.statedMethod(i, wr.Wiring, calls)
			case model.ItemInvalid, model.ItemGroup, model.ItemWith, model.ItemMount, model.ItemUse, model.ItemServe,
				model.ItemRegister, model.ItemConfigBind, model.ItemRequestParam, model.ItemMatch, model.ItemPass,
				model.ItemTableRow, model.ItemDelegate, model.ItemCatch, model.ItemProvide, model.ItemInject, model.ItemPrefix, model.ItemNamedCode:
			}
			// a constructor registers on no router; a Serve serves its handler as a root, its receiver (a server)
			// is no router it registers on; a held route registers on no receiver (the object the call returns holds it)
			if a.valid(o.B[i]) && !wr.Wiring.DefaultRouter && kind != model.ItemRouter && kind != model.ItemServe && !wr.Wiring.Held {
				it.routerSlot = 1
			}
			if wr.Wiring.Scope == catalog.UseParams {
				it.noJoin, it.compl = true, model.CompletenessExact
				out = append(out, it)
				continue
			}
			if wr.Wiring.Scope == catalog.UseUnread {
				// something in front of routes the call does not name: the rule's note says what
				it.hasPath, it.raw, it.path, it.noJoin = true, wr.Wiring.Note, "", true
				it.compl, it.reason = model.CompletenessOpen, model.ReasonNotBuilt
				out = append(out, it)
				continue
			}
			switch kind {
			case model.ItemRouter, model.ItemWith:
				it.sub = model.WiringSubResult
			case model.ItemRoute:
				if wr.Wiring.Held {
					it.sub = model.WiringSubResult // the route's router is the object the call returns, which holds it
				}
			case model.ItemGroup:
				it.sub = model.WiringSubCallbackParam
				switch {
				case wr.Wiring.Kind == catalog.WireSub || wr.Wiring.Held:
					it.sub = model.WiringSubResult
				case wr.Wiring.Returns:
					it.sub = model.WiringSubBoth
				}
			case model.ItemUse, model.ItemMount:
				if wr.Wiring.Alias {
					it.sub = model.WiringSubResult // the call's result is the router it is on (a Use or a Mount returns its router)
				}
			case model.ItemInvalid, model.ItemServe, model.ItemRegister,
				model.ItemConfigBind, model.ItemRequestParam, model.ItemMatch, model.ItemPass, model.ItemTableRow, model.ItemDelegate,
				model.ItemCatch, model.ItemProvide, model.ItemInject, model.ItemPrefix, model.ItemNamedCode:
			}
			uncheckedWhy := model.ReasonInvalid
			if unchecked {
				uncheckedWhy = model.ReasonUncheckedType
			}
			if wr.Wiring.Chain || wr.Wiring.OptionalPath {
				out = a.elementItems(i, wr, it, calls, uncheckedWhy, out)
				continue
			}
			if h := wr.Wiring.Handler; !wr.Wiring.Target && h != nil && kind == model.ItemUse && wr.Wiring.Scope == catalog.UseDecorated {
				// what the call puts in front of the function its handler operand is
				if slots := a.operandSlots(i, *h, &catalog.Summary{Params: h.Index + 1}); len(slots) == 1 {
					if x := a.operand(i, slots[0]); a.valid(x) && o.Kind[x] == model.OpFuncRef {
						it.typ, it.compl = a.callableOf(uint32(x)), model.CompletenessExact
					}
				}
				if it.typ == (model.KeyHash{}) {
					it.compl, it.reason = model.CompletenessOpen, model.ReasonNotBuilt
				}
				it.noJoin = true
				out = append(out, it)
				continue
			}
			if wr.Wiring.Target && kind == model.ItemUse && wr.Wiring.Scope == catalog.UseDecorated {
				out = a.decoratedUses(i, it, wr.Wiring, uncheckedWhy, calls.Registered[model.OpIx(i)], out)
				continue
			}
			open := model.ReasonInvalid
			kwMethods := []model.RequestMethod{it.method}
			if a.b.FirstKeyword(model.OpIx(i)) >= 0 {
				// a rule reads arguments by position, and by name only the methods keyword it names; any other
				// keyword argument binds a parameter by its name, which the index does not read: it may state what
				// the rule assumes (a prefix)
				kwMethods, open = a.keywordMethods(i, wr.Wiring, it.method)
			}
			if p := wr.Wiring.Path; p != nil {
				it.hasPath = true
				raw, isConst := "", false
				it.prefixed = wr.Wiring.PathForm == catalog.PathMethodPrefixed
				if memberEndpoint(*p) {
					raw, isConst = a.memberString(i, *p) // a member of an options object written at the call
					if kind == model.ItemGroup && !isConst {
						// options without it, or none: the group has no prefix
						_, found, decided := a.memberWrite(i, *p)
						isConst = decided && !found || int(p.Index) >= len(a.extra(i))
					}
				} else if slots := a.operandSlots(i, *p, &catalog.Summary{Params: p.Index + 1}); len(slots) == 1 {
					raw, isConst = a.constString(a.operand(i, slots[0]))
					if !isConst {
						it.pathOperand, it.pathDynamic = a.operand(i, slots[0]), true
					}
				} else if len(slots) == 0 && p.Keyword != "" && a.b.FirstSpread(model.OpIx(i)) < 0 && (kind == model.ItemRouter || kind == model.ItemMount) {
					isConst, it.noJoin = true, true // a prefix that is given by name or not at all: it has none
				}
				if !isConst {
					it.hasPath, open = false, model.ReasonDynamicName
				} else {
					it.raw, it.path = raw, raw
					if token, rest, cut := strings.Cut(raw, " "); cut && wr.Wiring.PathForm == catalog.PathMethodPrefixed {
						if m, known := a.requestMethod(token); known {
							it.method, it.path = m, strings.TrimSpace(rest)
						}
					}
				}
			}
			if f := wr.Wiring.From; f != nil && kind == model.ItemRouter {
				// the class the router is made from (an application from its root module): no class, no owner
				if slots := a.operandSlots(i, *f, &catalog.Summary{Params: f.Index + 1}); len(slots) == 1 {
					if s, ok := a.classSym(a.operand(i, slots[0])); ok {
						it.owner = a.symKey(s)
					}
				}
			}
			if kind == model.ItemConfigBind || kind == model.ItemNamedCode {
				out = append(out, a.bindItem(i, wr, it, firstReason(open, uncheckedWhy)))
				continue
			}
			if wr.Wiring.Target && kind == model.ItemRoute && !a.valid(o.B[i]) {
				// a member decorator of no router (a controller's method): its class's prefix decorator is its router
				var done bool
				if out, done = a.memberRouteItems(i, it, wr.Wiring, kwMethods, firstReason(open, uncheckedWhy), calls, lib, out); done {
					continue
				}
				// applied in no form naming its class (no one application; a context with no metadata object, a
				// descriptor with no one method): the class's prefix is not read, so the route's path is not known
				it.hasPath, it.path, it.raw = false, "", ""
				open = firstReason(open, model.ReasonNotBuilt)
			}
			if wr.Wiring.Target {
				d := a.decoratedItem(i, it, firstReason(open, uncheckedWhy))
				for _, m := range kwMethods {
					a.w.Add(1)
					x := d
					x.method = m
					out = append(out, x)
				}
				continue
			}
			if m := wr.Wiring.Member; m != "" {
				if g, ok := a.moduleMember(i, *wr.Wiring.Handler, m); ok {
					// the handler is the module's global the rule names: the item's handler is no operand of the call
					x := it
					x.handlerGlobal = g
					x.compl, x.reason, _ = a.itemCompleteness(i, x.routerSlot, i, 0, open)
					x.compl, x.reason = openFor(x.compl, x.reason, uncheckedWhy)
					out = append(out, x)
					continue
				}
				if slot, ok := a.moduleNotFound(i, *wr.Wiring.Handler); ok {
					// a module named by a string the front end's import resolver did not resolve: what the library
					// imports there is no module of the program (MissingDependency), never guessed
					x := it
					x.handler, x.compl, x.reason = slot, model.CompletenessOpen, model.ReasonMissingDependency
					out = append(out, x)
					continue
				}
			}
			if h := wr.Wiring.Handler; h != nil && memberEndpoint(*h) && !wr.Wiring.Rest {
				methods := a.itemMethods(i, wr.Wiring, kind, it.method, calls, &open)
				var done bool
				if out, done = a.memberHandlerItems(i, it, wr.Wiring, methods, open, uncheckedWhy, out); done {
					continue
				}
			}
			handlers, methods, skip := a.itemOperands(i, wr.Wiring, kind, it.method, calls, &open)
			if skip {
				continue
			}
			if wr.Wiring.MethodsKeyword != "" {
				methods = kwMethods // Route("/a", a, methods=["POST"])
			}
			if tb := wr.Wiring.Table; tb != nil {
				if slots := a.operandSlots(i, *tb, &catalog.Summary{Params: tb.Index + 1}); len(slots) == 1 {
					it.tableSlot = slots[0]
				}
			}
			if (kind == model.ItemRegister || kind == model.ItemRoute) && wr.Wiring.Methods != nil {
				out = a.methodItems(i, it, handlers, calls.Registered[model.OpIx(i)], firstReason(open, uncheckedWhy), out)
				continue
			}
			for _, h := range handlers {
				a.w.Add(1)
				for _, m := range methods {
					a.w.Add(1)
					x := it
					x.handler, x.method = h, m
					x.compl, x.reason, x.callable = a.itemCompleteness(i, x.routerSlot, i, h, open)
					x.compl, x.reason = openFor(x.compl, x.reason, uncheckedWhy)
					out = append(out, x)
				}
			}
		}
	}
	a.routerMethods(out, calls, lib)
	return a.wrappedHandlers(out)
}

// itemOperands are the handler operand slots (0: none) and the methods of the items rule wr makes at call op i: one
// item per handler and method. A rule that names its method by an argument (MethodArg) takes it from the constant
// there — the upper-cased token is a request method's name — and is Open (DynamicName) otherwise; a matcher rule
// makes one item per method argument. An argument of a variadic handler list that can be no handler (a prefix
// string in a mixed list) is no item, and neither is a nil a registration hands over; skip reports a variadic list with
// no handler at all, or a registration whose handler is nil: nothing is registered.
func (a *fn) itemOperands(i int, wr catalog.Wiring, kind model.WiringItemKind, method model.RequestMethod, calls Calls,
	open *model.Reason) (handlers []uint32, methods []model.RequestMethod, skip bool) {
	methods = a.itemMethods(i, wr, kind, method, calls, open)
	if h := wr.Handler; h != nil && (h.Field != "" || h.Below || h.Part != catalog.PartWhole) {
		// a handler below an operand (http.Server's Handler field): no operand slot holds it, so the item has none
		// and is Open
		*open = model.ReasonNotBuilt
	} else if h != nil {
		for _, slot := range a.operandSlots(i, *h, &catalog.Summary{Params: h.Index + 1, Variadic: wr.Rest}) {
			a.w.Add(1)
			x := a.operand(i, slot)
			if kind == model.ItemRegister && a.nilConstant(x) {
				continue // registers nothing: the framework has no callable to invoke
			}
			if !wr.Rest || a.functionTyped(x) || a.mayHaveMethods(x) {
				handlers = append(handlers, slot)
			}
		}
		if len(handlers) == 0 && (wr.Rest && kind == model.ItemUse || kind == model.ItemRegister) {
			return nil, nil, true // a variadic list with no handler, or a registration of nil only
		}
	}
	if len(handlers) == 0 {
		handlers = []uint32{0}
	}
	return handlers, methods, false
}

// itemMethods are the methods of the items rule wr makes at call op i: the rule's method, or the one its MethodArg
// names (a matcher makes one per method argument); a method that is no known constant is Any and the item is Open
// (DynamicName).
func (a *fn) itemMethods(i int, wr catalog.Wiring, kind model.WiringItemKind, method model.RequestMethod, calls Calls,
	open *model.Reason) []model.RequestMethod {
	var methods []model.RequestMethod
	if m := wr.MethodArg; m != nil && kind != model.ItemRouter && memberEndpoint(*m) {
		// a member of an options object written at the call: the constant there names the method
		named := model.MethodAny
		token, isConst := a.memberString(i, *m)
		if known, ok := a.requestMethod(strings.ToUpper(token)); isConst && ok {
			named = known
		} else {
			*open = model.ReasonDynamicName
		}
		methods = append(methods, named)
	} else if m != nil && kind != model.ItemRouter { // a maker's method is the routes' (statedMethod)
		for _, slot := range a.operandSlots(i, *m, &catalog.Summary{Params: m.Index + 1, Variadic: kind == model.ItemMatch}) {
			a.w.Add(1)
			named := model.MethodAny
			token, isConst := a.constString(a.operand(i, slot))
			if known, ok := a.requestMethod(strings.ToUpper(token)); isConst && ok {
				named = known
			} else if known, ok := a.methodValue(a.operand(i, slot), wr.MethodValues, calls); ok {
				named = known
			} else {
				*open = model.ReasonDynamicName
			}
			methods = append(methods, named)
		}
	}
	if len(methods) == 0 {
		methods = []model.RequestMethod{method}
	}
	return methods
}

// recordWiring writes the items after the origin rows are stored: an item's router and handler sets are the stored
// sets of the call's origin rows for those operands (the receiver and every tracked argument of a call have one).
func (a *fn) recordWiring(x *model.AcrossFacts, items []wiringItem, lib *Library) {
	og := &x.Origins
	rowOf := func(op int, slot uint32) model.SetID {
		n := sort.Search(len(og.Op), func(r int) bool {
			return int(og.Op[r]) > op || int(og.Op[r]) == op && og.Operand[r] >= slot
		})
		if n < len(og.Op) && int(og.Op[n]) == op && og.Operand[n] == slot {
			return og.Set[n]
		}
		return model.SetID(model.NoIndex)
	}
	setOf := func(op int, slot uint32) model.SetID { // slot 0 of a call's item: none
		if slot == 0 {
			return model.SetID(model.NoIndex)
		}
		return rowOf(op, slot)
	}
	t := &x.Wiring
	for _, it := range items {
		a.w.Add(1)
		path, raw := model.NoStr, model.NoStr
		if it.hasPath {
			path, raw = a.strs.Intern(it.path), a.strs.Intern(it.raw)
		}
		def := uint8(0)
		switch {
		case it.rule.Wiring.DefaultRouter:
			def = 1
		case it.kind == model.ItemServe && it.rule.Wiring.NilServesDefault && a.nilConstant(a.operandOrNone(it.op, it.handler)):
			def = 1 // a nil handler: the Serve serves the framework's process-wide router
		case it.routerSlot != 0 && a.rootRouter(a.operand(it.op, it.routerSlot), lib):
			def = 2
		}
		t.Op, t.Kind = append(t.Op, model.OpIx(it.op)), append(t.Kind, it.kind)
		router := setOf(it.op, it.routerSlot)
		if it.kind == model.ItemTableRow {
			router = rowOf(it.op, 0) // the row object: the member write's base (operand 0)
		}
		hop := it.op
		if it.decorated || it.elem || it.keyedItem {
			hop = it.apply
		}
		handler := setOf(hop, it.handler)
		if it.kind == model.ItemServe && def == 1 {
			handler = model.SetID(model.NoIndex) // a nil handler: the process-wide router is served, no value to follow
		}
		t.Router, t.Handler, t.HandlerOp = append(t.Router, router), append(t.Handler, handler), append(t.HandlerOp, model.OpIx(hop))
		t.Table = append(t.Table, setOf(it.op, it.tableSlot))
		t.RouterOperand = append(t.RouterOperand, it.routerSlot)
		t.Method, t.Path, t.RawPath = append(t.Method, it.method), append(t.Path, path), append(t.RawPath, raw)
		t.Framework, t.Rule = append(t.Framework, it.rule.Ref.Framework), append(t.Rule, it.rule.Ref.Rule)
		t.Compl, t.Reason, t.Callable = append(t.Compl, it.compl), append(t.Reason, it.reason), append(t.Callable, it.callable)
		entry, runs := itemEntry(it.kind, it.rule.Wiring) // a table row is none: the registration of its table is
		t.Entry, t.Runs = append(t.Entry, entry), append(t.Runs, runs)
		join := pathJoins[it.rule.Wiring.Join]
		if it.noJoin {
			join = model.PathJoinInvalid
		}
		t.Join, t.Default = append(t.Join, join), append(t.Default, def)
		t.SubKind, t.SubSlot, t.SubParam = append(t.SubKind, it.sub), append(t.SubSlot, it.subSlot), append(t.SubParam, it.subParam)
		pathParam := model.NoIndex
		if it.pathDynamic {
			pathParam = a.paramOf(it.pathOperand)
		}
		t.PathParam = append(t.PathParam, pathParam)
		t.HandlerParam = append(t.HandlerParam, a.paramOf(a.operandOrNone(hop, it.handler)))
		t.HandlerSlot = append(t.HandlerSlot, it.handler)
		t.MethodPrefixed = append(t.MethodPrefixed, boolByte(it.prefixed))
		tag := model.NoStr
		if it.tagKey != "" {
			tag = a.strs.Intern(it.tagKey)
		}
		t.TagKey, t.Type = append(t.TagKey, tag), append(t.Type, it.typ)
		t.Scope = append(t.Scope, middlewareScopes[it.scope])
		t.HandlerGlobal = append(t.HandlerGlobal, it.handlerGlobal)
		keyOp, keySlot := model.OpIx(it.op), model.NoIndex
		if it.keyedItem {
			keyOp, keySlot = model.OpIx(it.keyOp), it.keySlot
		}
		t.KeyOp, t.KeySlot, t.Keyed = append(t.KeyOp, keyOp), append(t.KeySlot, keySlot), append(t.Keyed, it.keyed)
		t.Source = append(t.Source, it.source)
		t.Owner, t.Listed = append(t.Owner, it.owner), append(t.Listed, it.listed)
	}
	a.recordWiringOrder(x)
}

// rootRouter reports whether router operand v is a value whose static type — its own, or that of the object an
// embedded field of it is taken from (a promoted method's receiver: gin's engine.GET calls GET on
// &engine.RouterGroup) — the catalogue states is always a root router (Library.RootRouterType): no prefix applies to
// a route registered on it, whatever object it is, so a router read from state the reader does not follow (a struct
// field set in another function) still has its prefix.
func (a *fn) rootRouter(v model.Operand, lib *Library) bool {
	o, ty, sy := &a.b.Ops, &a.b.Types, &a.b.Syms
	str := func(x model.StrIx) string {
		if x == model.NoStr {
			return ""
		}
		return a.b.Strings.At(x)
	}
	for steps := 0; v != model.NoOperand && int(v) < len(o.Kind) && steps < len(o.Kind); steps++ {
		a.w.Add(1)
		t := o.Type[v]
		for k := 0; t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypePointer && k < len(ty.Kind); k++ {
			a.w.Add(1)
			t = ty.Elem[t]
		}
		if t != model.NoType && int(t) < len(ty.Kind) && ty.Kind[t] == model.TypeNamed && ty.Sym[t] != model.NoSym &&
			lib.RootRouterType(str(sy.Pkg[ty.Sym[t]]), str(sy.Name[ty.Sym[t]])) {
			return true
		}
		if o.Kind[v] != model.OpAddrField && o.Kind[v] != model.OpFieldRead {
			return false
		}
		v = o.A[v]
	}
	return false
}
