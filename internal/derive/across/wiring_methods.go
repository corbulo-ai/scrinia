package across

import (
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// methodItems adds, for a registration whose rule names methods of its handler (Wiring.Methods, a catalog
// MethodFilter), one item per repository method link found the library calls on that handler (reg: by reflection
// for a filter by prefix or shape, through the library's interface for named methods): the item's callable is that
// method, its handler set the operand's. Completeness is the handler set's: Exact when it is one object, ClosedSet
// for several, Open with the set's reason. The object itself is no entry: the framework invokes its methods. A
// handler with no method rows (a type link cannot fix: an interface, an unstated type) keeps the object's item,
// continued by hops — never every method of every type. With KeyType the item's path is the service the methods are
// served under: the constant at Path, else the handler type's declared name; a registration by an unexported type
// name registers nothing (net/rpc refuses it).
func (a *fn) methodItems(i int, it wiringItem, handlers []uint32, reg []Registered, open model.Reason, out []wiringItem) []wiringItem {
	mf := it.rule.Wiring.Methods
	for _, h := range handlers {
		a.w.Add(1)
		var methods []model.KeyHash
		for _, r := range reg {
			a.w.Add(1)
			if r.Slot == h && r.Reflected == mf.Reflective() {
				methods = append(methods, r.Key)
			}
		}
		x := it
		x.handler = h
		if len(methods) == 0 {
			x.compl, x.reason, x.callable = a.itemCompleteness(i, x.routerSlot, i, h, open)
			if x.kind == model.ItemRoute {
				// a held route of methods by name of no method link found (a class it cannot fix, or none of the
				// names declared in the part of its chain read): which request methods it serves is not known
				x.method, x.compl, x.reason = model.MethodAny, model.CompletenessOpen, firstReason(x.reason, model.ReasonNotBuilt)
			}
			out = append(out, x)
			continue
		}
		if mf.Form == catalog.MethodsNames {
			out = a.namedMethodItems(x, h, reg, open, out)
			continue
		}
		if mf.Key == catalog.KeyType && !it.hasPath {
			name, ok := a.typeName(a.operand(i, h))
			if !ok {
				continue // no service name: the registration is refused
			}
			x.path, x.raw, x.hasPath = name, name, true
		}
		compl, reason := model.CompletenessExact, open
		set := a.of(a.operand(i, h))
		r, isOpen := a.org.ss.isOpen(set)
		switch {
		case isOpen && reason == model.ReasonInvalid:
			reason = r
		case len(a.org.ss.at(set)) != 1:
			compl = model.CompletenessClosedSet
		}
		if reason != model.ReasonInvalid {
			compl = model.CompletenessOpen
		}
		for _, k := range methods {
			a.w.Add(1)
			y := x
			y.compl, y.reason, y.callable = compl, reason, k
			out = append(out, y)
		}
	}
	return out
}

// namedMethodItems are the items of the methods a names filter selected on handler slot h (reg's rows of it): one per
// method, a route's method the request method its name names in upper case (Django dispatches a request to the
// method named by its method in lower case). The methods are the class's that the operand's static type names, the
// receiver of a class method the call names by its class (Django's View.as_view: link looks them up there), whatever
// object the operand's value is: an item's handler is its method alone (no operand), Exact unless the call is Open
// (open) — or Open (LibraryBodyNotImported) where the class's chain of bases was not read to its end, where a base the
// run does not read may serve other request methods.
func (a *fn) namedMethodItems(x wiringItem, h uint32, reg []Registered, open model.Reason, out []wiringItem) []wiringItem {
	names := x.rule.Wiring.Methods.Names
	compl := model.CompletenessExact
	if open != model.ReasonInvalid {
		compl = model.CompletenessOpen
	}
	for _, r := range reg {
		a.w.Add(1)
		k := int(r.Name&^model.CallbackChainOpen) - 1
		if r.Slot != h || !r.Reflected || k < 0 || k >= len(names) {
			continue
		}
		y := x
		y.handler, y.compl, y.reason, y.callable = 0, compl, open, r.Key
		if x.kind == model.ItemRoute {
			m, known := a.requestMethod(strings.ToUpper(names[k]))
			if !known {
				m, y.compl, y.reason = model.MethodAny, model.CompletenessOpen, firstReason(y.reason, model.ReasonDynamicName)
			}
			y.method = m
		}
		if r.Name&model.CallbackChainOpen != 0 {
			// the class's own reason first: which request methods it serves is not known past the base not read
			y.compl, y.reason = model.CompletenessOpen, model.ReasonLibraryBodyNotImported
		}
		out = append(out, y)
	}
	return out
}

// typeName is the declared name of operand x's static type, seen through a conversion to an interface and one
// pointer, when that name is exported (a service name net/rpc accepts); ok false otherwise.
func (a *fn) typeName(x model.Operand) (string, bool) {
	t := a.seenThrough(x)
	if a.kind(t) == model.TypePointer {
		t = a.b.Types.Elem[t]
	}
	if k := a.kind(t); k != model.TypeNamed && k != model.TypeInstance {
		return "", false
	}
	s := a.b.Types.Sym[t]
	if s == model.NoSym || int(s) >= len(a.b.Syms.Kind) {
		return "", false
	}
	name := a.str(a.b.Syms.Name[s])
	r, _ := utf8.DecodeRuneInString(name)
	return name, unicode.IsUpper(r)
}

// nilConstant reports whether operand x is the nil literal, seen through conversions (a nil converted to the
// parameter's function type).
func (a *fn) nilConstant(x model.Operand) bool {
	o := &a.b.Ops
	for steps := 0; a.valid(x) && o.Kind[x] == model.OpConvert && steps < len(o.Kind); steps++ {
		a.w.Add(1)
		x = o.A[x]
	}
	if !a.valid(x) || o.Kind[x] != model.OpLiteral {
		return false
	}
	l := model.LitIx(o.A[x])
	return int(l) < len(a.b.Lits.Kind) && a.b.Lits.Kind[l] == model.LitNil
}
