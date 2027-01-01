package catalog

import (
	"errors"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// PathJoin is how a route's path combines with the prefix of the router it is registered on.
type PathJoin uint8

// Path joins.
const (
	JoinNone          PathJoin = iota // the rule names no path
	JoinAbsolute                      // the path is the whole route: no prefix applies
	JoinConcat                        // the router's prefix, then the path, as written
	JoinConcatTrimmed                 // the router's prefix without its trailing slashes, then the path
	JoinSlashTrimmed                  // the prefix without its trailing slashes, a slash when the path starts with none, then the path; an empty path adds nothing
	JoinClean                         // the prefix and the path joined as one cleaned slash-separated path (doubled slashes and dot elements removed), keeping the path's trailing slash; an empty path adds nothing
	JoinNest                          // the prefix, then the path; a path "/" adds nothing: a nested router's root route is the prefix itself
)

// UseScope is which registrations of a router a middleware registration is in front of.
type UseScope uint8

// Use scopes.
const (
	UseNone    UseScope = iota // the rule registers no middleware
	UseLater                   // the registrations made on the router after it (and on routers made from it after it)
	UseAll                     // every registration on the router, whatever the order
	UseMade                    // the registrations on the router the call returns (chi With)
	UseCall                    // the registration this same call makes (a route's own middleware)
	UseEarlier                 // the registrations made on the router before it (a layer wrapping the routes already added)
	// UseDecorated, with Target (a decorator's middleware: NestJS's guards, interceptors, pipes, filters): the routes
	// whose handler is the decorated method, or a method of the decorated class
	UseDecorated
	// UseUnread: the call puts something in front of routes in a way no rule reads (Wiring.Note says what): the routes of its
	// router, or with none those of the package, are never told as having nothing in front of them
	UseUnread
	// UseHere: the call's Handler runs in front of what the call is written in: the route, router or mount whose arguments hold
	// it, or the route whose handler's declaration does (FastAPI's Depends(f), in a list or a parameter's default)
	UseHere
	// UseParams: the code of the types of the handler's parameters, which make their values from the request and may refuse it, in
	// front of the route this same call registers (the FromRequest of axum and actix-web)
	UseParams
)

// OperandRole is the role of one input of an effect callee: At is the argument or the receiver.
type OperandRole struct {
	Role model.EffectRole
	At   Endpoint // the operand; At.Field names its member the role is (fetch's init.method); Kind PositionInvalid: no operand
	// Method, for EffectMethod: with no operand, the request's method (http.Get's GET); with one, the method when the
	// operand or its member is not given (fetch's GET)
	Method model.RequestMethod `json:",omitempty"`
	// Text, with no operand, is the constant the role is, which the callee states itself (an element's click()
	// dispatches the event type "click": its topic)
	Text string `json:",omitempty"`
	// Member, with no operand, in a rule for every member of a type (Callee.Name ""): the role is the name of the
	// member the call calls (a proxy whose every member invokes, by the member's name, what is registered under it:
	// Temporal's proxyActivities)
	Member bool `json:",omitempty"`
	// Of names a package variable of the library ("net/http.DefaultClient"): the role is stated only of a call whose
	// receiver is read from it, and there in place of the rule's roles below the receiver, whose members the library
	// sets itself.
	Of string `json:",omitempty"`
	// Pointed: the role is of what the operand points at (a C string, given by its address), which the callee reads
	// (model.EndRead). Where such an argument comes from is asked of the text too, not of its address alone.
	Pointed bool `json:",omitempty"`
	// If are conditions on the call's form (Condition.Form) under which the operand is what the role says, all of them: where
	// an optional parameter before it may be left out. Where the call does not establish one, a role of the operand itself is
	// still stated, and one of a cell below it is not: it is not known that the callee reads it there.
	If []Condition `json:",omitempty"`
}

// WiringKind is what a registration call contributes to wiring.
type WiringKind uint8

// Wiring kinds.
const (
	WireInvalid      WiringKind = iota
	WireRouter                  // the call constructs a router (its Result 0 is a fresh router object)
	WireRoute                   // registers Handler for Method and the path in Path on the receiver router
	WireGroup                   // runs Handler with a sub-router under the path prefix in Path (chi Route); no Path: a group
	WireWith                    // returns a sub-router (Result 0) with the middleware in Handler and later arguments
	WireMount                   // serves the router or handler in Handler under the prefix in Path
	WireUse                     // appends the middleware in Handler and later arguments to the receiver router
	WireServe                   // serves the handler in Handler (http.ListenAndServe): a root
	WireRegister                // registers the callable in Handler under the constant in Path (a keyed registry: workflows, subscribers)
	WireConfigEnv               // reads the environment variable named by the constant in Path (os.Getenv)
	WireConfigStruct            // fills the struct Handler points to from its fields' tags under TagKey (caarlos0/env)
	WireConfigFile              // loads configuration files named by Path, or the default named in Default (godotenv.Load)
	WireConfigFlag              // binds a command-line flag named by the constant in Path
	WireRequestParam            // reads a request value of Source named by the constant in Path (chi.URLParam)
	WireSub                     // returns a sub-router, or a route that carries one, under the prefix in Path (Result 0); no Path: none added
	WireMatch                   // adds a matcher to the route or sub-router the receiver is: the methods in MethodArg and later arguments
	WireDelegate                // runs the code at the address in Handler on the caller's own storage (a delegatecall): a proxy's forwarding when the caller is its fallback
	// WirePrefix: the routes of the router in Handler, or with Target of the decorated class (a controller), are under
	// the prefix in Path. Held with Target (heldTarget); a router's own prefix (a Handler and a Path, no Target) is
	// derive across's model.ItemPrefix on that router.
	WirePrefix
	// WireProvide (W6) provides a value under a key: the value in Handler under the key in Path (a context's
	// provider); with Target and no Path the decorated class, under itself (an injectable class); with Target and a
	// Handler each element there, under itself (a module's providers list), or, for an element that is an object
	// written in place, under its member KeyMember (its value is not followed). Keys are matched by identity: the
	// same object, the same declaration, or the same constant text (derive across's keyed items, memgraph's keyed
	// payloads).
	WireProvide
	// WireInject (W7) is a value provided under the key in Path: Result 0; with Handler, argument 0 the function there
	// is passed (a context's consumer); with Target, the decorated parameter; with Target and ByType, every parameter
	// of the decorated class's constructor, each under its declared type (a container building the class).
	WireInject
	// WireNamedCode takes the code of a compiled contract named by the constant in Path (Foundry's vm.getCode): no import
	// takes in the source it was compiled from. Held (derive across's model.ItemNamedCode).
	WireNamedCode
	// The kinds below have no stored form yet: derive across refuses a rule stating one (Deferred), by name.
	WireModel // maps the class the call decorates to the store table named by the constant in Path (W12)
)

// MethodValue is a library value that names a request method: a constant (Callee is its identity) or the result of
// a call of Callee.
type MethodValue struct {
	Callee Callee
	Method model.RequestMethod
}

// Wiring is a registration call's shape: which arguments hold the path or key, the handler, the method.
type Wiring struct {
	Kind     WiringKind
	Method   model.RequestMethod
	PathForm PathForm  // how a route's path argument is written
	Path     *Endpoint // the argument holding the path, prefix, key or name (a constant to be known)
	Handler  *Endpoint // the argument holding the handler, router, middleware, struct or callable
	// Member, with a Handler that is an operand: the handler is this member of the value there when that value is a
	// module object (model.SymModule: the module's global of the name), and the value itself otherwise — Django's
	// include reads getattr(module, "urlpatterns", module).
	Member string `json:",omitempty"`
	Rest   bool   // Handler and every later argument (variadic middleware)
	// Chain, for WireRoute: Handler and every later argument, in operand order, are the registration's chain (Express's verbs, where every function is a "handle" and the last is the handler only by position): the
	// last element is the route's handler, each earlier one middleware in front of it on this route only (an ItemUse
	// of scope Call). A spread, or a value that is no function (an array of handlers), stands for elements the call
	// does not state one by one: its item is Open (DynamicName), and a route whose last element is one has an Open
	// handler.
	Chain   bool     `json:",omitempty"`
	Join    PathJoin // how the path combines with the prefix of the router registered on
	Returns bool     // WireGroup: the router passed to the function in Handler is also the call's result 0
	// Alias, for WireUse and WireMount: the call returns the router it is registered on (gin's Use returns the same
	// group or engine as IRoutes; axum's Router::route and merge return self), so a registration made through the
	// returned value is on that router, after this one.
	Alias bool `json:",omitempty"`
	// Held, for WireRoute: the call registers the route on no receiver; the fresh object it returns (result 0: a
	// method router) holds it, and a later registration that mounts that object gives the route its path.
	Held bool `json:",omitempty"`
	// Root, for a held route: the prefix a list of such registrations (a list router, derive across's listItems) is
	// served under when nothing mounts the list — Django's root URL resolver matches "^/" before the patterns of the
	// URL configuration it serves. "": none.
	Root  string          `json:",omitempty"`
	Note  string          `json:",omitempty"` // of scope UseUnread: what the call puts in front of routes, for a reader
	Scope UseScope        // WireUse, WireWith: which registrations the middleware is in front of
	Runs  model.EntryRuns // WireRoute, WireServe, WireRegister: whether the handler's activations may run at once
	// MethodArg is the argument naming the request method (gin Handle, echo Add): a constant that is the upper-case
	// name of a model.RequestMethod, or a value MethodValues names, else the item is Open. For WireMatch: it and
	// every later argument.
	MethodArg *Endpoint
	// MethodValues, with MethodArg: the library values that name a request method there by their identity — a
	// constant read (actix-web's http::Method::POST) or the result of a call (its guard::Post()).
	MethodValues []MethodValue `json:",omitempty"`
	// MethodsKeyword, for WireRoute: the keyword argument naming the route's request methods (Flask's
	// route(rule, methods=[...])): a list or tuple literal of string constants, each the name of a model.RequestMethod
	// in any case, makes one item per method; any other value is Open (DynamicName) with no method claimed. A call
	// without it registers Method. A keyword the rule does not name still opens the item (NotBuilt).
	MethodsKeyword string `json:",omitempty"`
	// Unread are the keyword arguments a call may pass that the registration does not depend on (Django path's name=,
	// the name reverse() looks the route up by): passing one leaves the item as the rule reads it. A keyword no rule
	// names still opens the item (NotBuilt).
	Unread []string `json:",omitempty"`
	// RouterMethod, for WireRoute: the route's method is its router's, not Method: what the call that made the
	// router states (a WireRouter's Method: actix-web's web::post), narrowed by the matchers (WireMatch) on that
	// router in the same function; Method (Any) when it states none and no matcher narrows it, and Open
	// (DynamicName) when a matcher names no known method (a guard of another kind) or the router is made elsewhere.
	RouterMethod bool `json:",omitempty"`
	// DefaultRouter: the registration is on the framework's process-wide router, not on a receiver.
	DefaultRouter bool
	// NilServesDefault, for WireServe: a nil handler serves the framework's process-wide router (net/http's
	// ListenAndServe(addr, nil) serves DefaultServeMux).
	NilServesDefault bool `json:",omitempty"`
	Source           model.InputSource
	Entry            model.EntryKind // for WireRegister: the kind of entry the registered callable becomes
	// Methods, for WireRegister: the Handler is an object whose type's methods the filter selects are the
	// registered callables, each an entry of Entry (testify's suite.Run registers the suite's Test methods)
	Methods *MethodFilter `json:",omitempty"`
	// Table, for WireRegister: the argument holding a table (catalogue TableRule rows) the framework serves; the
	// registration is the entry of the rows its table reaches (gRPC RegisterService's service descriptor)
	Table  *Endpoint `json:",omitempty"`
	TagKey string
	// From, for WireRouter: the argument holding the class the router is made from (an application made from its root
	// module). The routes a class's member decorators register on no router are on the routers made from the classes
	// whose decoration lists that class (a Target injection by type over a Handler list: a module's controllers).
	From *Endpoint `json:",omitempty"`
	// Default is the value meant when the argument at Path is absent: the default file a loader reads, the path a
	// route decorator called without arguments registers ("").
	Default string
	// OptionalPath: the argument at Path may be left out (a use with or without a mount prefix). When the
	// call passes a string constant there, it is the prefix and the handlers are Handler and every later argument;
	// a string that is no constant is a prefix the call does not state (DynamicName); a value of no string type is
	// the first handler, and every argument from it on is one, with no prefix (no path join); a value that may be
	// either (a union, a type not stated) leaves the form undecided: the items are Open (DynamicName).
	OptionalPath bool `json:",omitempty"`
	// ErrorParams: a handler or middleware declaring exactly this many parameters is an error handler, run only
	// when an earlier one fails (the declared parameter count of its function type, never a name): it is an
	// ItemCatch, not a route or a middleware; an element whose type states no parameter list is Open (DynamicName).
	ErrorParams uint8 `json:",omitempty"`
	// Target: the call is a decorator and the registration applies to the declaration it decorates (a class, a
	// method, a property or a parameter): with no Handler that declaration is the handler, provider or model; with
	// Handler (guards, interceptors) the values there are attached to it. Wiring rows hold two forms of it: a route
	// a method of a router makes (Flask's @app.route(path)), whose router is the call's receiver, and a registration
	// of no Handler a decorator factory makes (Huey's @huey.task(), Celery's @app.task(name=...)): its handler is
	// what the call applying the decorator is given (heldTarget); every other is Deferred.
	Target bool `json:",omitempty"`
	// KeyIsMember, only in a member rule: the key is the name of the member read (an environment map's property).
	KeyIsMember bool `json:",omitempty"`
	// Fallback, for WireInject: with no provider of its key, the value injected is the one the rule's summary gives
	// (a context's default value). Without it a key no stated provider provides is provided by code the program
	// does not state, and the injected value is open.
	Fallback bool `json:",omitempty"`
	// ByType, for WireInject with Target and no Path: the decorated class's constructor parameters are injected, each
	// under its declared type (a parameter another injection rule decorates is under that rule's key); with a
	// Handler, those of each class listed there (a module's controllers, which the container builds).
	ByType bool `json:",omitempty"`
	// KeyMember, for WireProvide with a Handler: an element there that is an object written in place provides under
	// its member of this name, not under itself; what it provides is not followed (open).
	KeyMember string `json:",omitempty"`
	// If, when set, is the argument form under which the call makes this registration (an overload: app.get with a
	// handler registers a route, app.get(name) reads a setting).
	If *Condition `json:",omitempty"`
}

// Deferred reports whether the wiring has no stored form yet: a kind after WireDelegate, or a shape the wiring rows do
// not read (a decorator target other than heldTarget's, a member key, an argument counted from the end, a condition on
// the call's form). Derive across refuses a rule stating one, by name, rather than make a row that misreads it.
// method says the rule's callee is a method (a router's, for a route: its receiver is the router).
func (w Wiring) Deferred(method bool) bool {
	last := func(e *Endpoint) bool { return e != nil && e.Kind == model.PositionArg && trailing(e.Index) }
	return w.deferredAtCall(method) || last(w.Path) || last(w.Handler) || last(w.MethodArg) || w.If != nil
}

// deferredAtCall is Deferred at a call site, which decides the last function-valued argument and a condition on
// an argument's form (Entry.AtCall).
func (w Wiring) deferredAtCall(method bool) bool {
	held := w.heldTarget(method) || w.heldKeyed() || w.heldParam() || w.Kind == WirePrefix && !w.Target && w.Handler != nil && w.Path != nil ||
		w.Kind == WireNamedCode && !w.Target && w.Path != nil
	return w.Kind > WireDelegate && !held || w.Target && !held || w.KeyIsMember
}

// heldParam reports whether a request value read is a form the wiring rows hold: a parameter decorator's (Target, no
// Handler), the decorated parameter receiving the value of Source named by the constant in Path (derive across's
// paramItem).
func (w Wiring) heldParam() bool { return w.Kind == WireRequestParam && w.Target && w.Handler == nil }

// heldKeyed reports whether a provision or an injection is a form the keyed items hold (derive across's
// keyedItems): a value provided under a key (Path and Handler), a decorated class provided under itself (Target, no
// Path), a list of providers (Target with a Handler, no Path); an injection under a key into the call's result or
// into a function's argument 0 (Path, and a Handler or none), into a decorated parameter (Target with Path), or into
// the constructor parameters of a decorated class or of the classes a list holds, by their declared types (Target,
// ByType, no Path).
func (w Wiring) heldKeyed() bool {
	switch w.Kind {
	case WireProvide:
		return !w.Target && w.Path != nil && w.Handler != nil && !w.Rest || w.Target && w.Path == nil && !w.Rest
	case WireInject:
		return !w.Target && w.Path != nil || w.Target && w.ByType && w.Path == nil || w.Target && !w.ByType && w.Path != nil && w.Handler == nil
	case WireInvalid, WireRouter, WireRoute, WireGroup, WireWith, WireMount, WireUse, WireServe, WireRegister, WireConfigEnv,
		WireConfigStruct, WireConfigFile, WireConfigFlag, WireRequestParam, WireSub, WireMatch, WireDelegate, WirePrefix, WireNamedCode, WireModel:
	}
	return false
}

// heldTarget reports whether a decorator's registration (Target) is a form wiring rows hold: a route with no Handler,
// made by a method (the router is its receiver) or by a free function (a class member's decorator: the route's prefix
// is the class's own prefix decorator's, derive across's memberRouteItems); a registration with no Handler, by a
// method or a free function (a registry needs no router: the declaration decorated is registered); a class's prefix
// with no Handler (a controller's, which its members' routes read: no item of its own); a middleware with a Handler
// of scope UseDecorated (a guard on a method or a class: derive across's decoratedUses).
func (w Wiring) heldTarget(method bool) bool {
	return w.Target && w.Handler == nil && (w.Kind == WireRoute || w.Kind == WireRegister || w.Kind == WirePrefix && !method) ||
		w.Target && w.Kind == WireUse && w.Scope == UseDecorated && w.Handler != nil ||
		w.Target && w.Kind == WireUse && w.Scope == UseAll && w.Handler == nil && method // the decorated function runs before the router's routes
}

// Conditions are what the call site must establish for the wiring to be made: its condition on an argument's form
// (If) and, for every argument it names counted from the end (LastFunc), that the call passes one.
func (w Wiring) Conditions() []Condition {
	var out []Condition
	if w.If != nil {
		out = append(out, *w.If)
	}
	for _, e := range []*Endpoint{w.Path, w.Handler, w.MethodArg} {
		if e != nil && e.Kind == model.PositionArg && trailing(e.Index) {
			out = append(out, *Arity(*e, FormPassed))
		}
	}
	return out
}

// Decide is whether every condition holds at the call pos maps (Positions.Holds): known is false when one is not
// established there and none is known to fail.
func Decide(conds []Condition, pos Positions) (holds, known bool) {
	holds, known = true, true
	for i := range conds {
		h, k := pos.Holds(&conds[i])
		switch {
		case k && !h:
			return false, true
		case !k:
			known = false
		}
	}
	return holds && known, known
}

// Undecided reports whether a condition is not established at the call pos maps.
func Undecided(conds []Condition, pos Positions) bool {
	for i := range conds {
		if _, known := pos.Holds(&conds[i]); !known {
			return true
		}
	}
	return false
}

// SummaryConditions are the conditions on the call's form summary s states: each callback's If and, when an
// endpoint names the last function-valued argument, that the call passes one. A call where one is not established
// (Decide) is a gap: which relations hold there is not known.
func SummaryConditions(s *Summary) []Condition {
	var out []Condition
	last := false
	mark := func(x Endpoint) { last = last || x.Kind == model.PositionArg && trailing(x.Index) }
	for _, f := range s.Flows {
		mark(f.From)
		mark(f.To)
	}
	for _, x := range s.Invokes {
		mark(x)
	}
	for _, x := range s.Writes {
		mark(x)
	}
	for i := range s.SiteStates {
		// the state a call keeps is the one whose condition holds there (siteHops, siteCallbacks)
		if c := s.SiteStates[i].condition(); c != nil {
			out = append(out, *c)
		}
	}
	for _, cb := range s.Callbacks {
		mark(cb.Function)
		if cb.If != nil {
			out = append(out, *cb.If)
		}
		for _, p := range cb.Params {
			if p.From != nil {
				mark(*p.From)
			}
		}
	}
	if last {
		out = append(out, *Arity(LastFunc(), FormPassed))
	}
	return out
}

// validWiring checks a wiring by itself: a defined kind, a condition that is an argument form inside the signature
// (params, when the rule has a summary), a member key only in a member rule (member), and an entry kind that is
// defined and only on a registration. A registration naming no entry kind makes a keyed registration and no entry
// (a listener on the program's own emitter); one naming a kind makes an entry of that kind, never of an undefined one.
func validWiring(w Wiring, params uint8, haveParams, member bool) error {
	switch {
	case w.Kind == WireInvalid || w.Kind > WireModel:
		return fmt.Errorf("undefined wiring kind %d", w.Kind)
	case w.Alias && w.Kind != WireUse && w.Kind != WireMount:
		return errors.New("only a use or a mount returns the router it is registered on")
	case w.Held && w.Kind != WireRoute:
		return errors.New("only a route is held by the object its call returns")
	case w.Root != "" && (!w.Held || w.Join == JoinNone):
		return errors.New("a root prefix is a held route's, joined as its path is")
	case w.KeyIsMember && !member:
		return errors.New("a call's wiring names its key by an argument, not by the member read")
	case w.If != nil && w.If.Form == FormInvalid:
		return errors.New("a wiring's condition is an argument form")
	case w.Entry != model.EntryInvalid && !w.Entry.Valid():
		return fmt.Errorf("undefined entry kind %d", w.Entry)
	case w.Entry != model.EntryInvalid && w.Kind != WireRegister:
		return errors.New("only a registration names an entry kind: no other wiring makes an entry of the rule's kind")
	case w.Table != nil && (w.Kind != WireRegister || w.Methods != nil):
		return errors.New("a table is handed over by a registration that names no methods")
	case w.RouterMethod && w.Kind != WireRoute:
		return errors.New("only a route takes its router's method")
	case len(w.MethodValues) > 0 && w.MethodArg == nil:
		return errors.New("method values name the method at a method argument")
	case w.MethodsKeyword != "" && (w.Kind != WireRoute || !w.Target && !w.Held && w.Handler == nil || w.MethodArg != nil):
		return errors.New("a methods keyword names the methods of a decorator's route, which no method argument names")
	case w.Method != model.MethodInvalid && w.Kind != WireRoute && w.Kind != WireRouter:
		return errors.New("only a route or a router maker states a method")
	case w.Chain && (w.Kind != WireRoute || w.Rest || w.Handler == nil || w.Handler.Kind != model.PositionArg || trailing(w.Handler.Index)):
		return errors.New("a chain is a route's: its first element an argument by index, every later one in it (never Rest)")
	case w.OptionalPath && (w.Kind != WireUse || w.Path == nil || w.Handler == nil || w.Path.Kind != model.PositionArg ||
		w.Handler.Kind != model.PositionArg || w.Handler.Index != w.Path.Index+1 || !w.Rest):
		return errors.New("an optional path is a use's: the path an argument, the handlers from the next one on (Rest)")
	case w.ErrorParams > 0 && !w.Chain && !w.OptionalPath:
		return errors.New("an error-handler arity reads the elements of a chain or of a use with an optional path")
	case w.Member != "" && (w.Handler == nil || w.Rest || w.Chain || w.Handler.Below || w.Handler.Field != "" || w.Handler.Part != PartWhole):
		return errors.New("a member names a part of one handler operand, which is a whole argument or the receiver")
	case (w.Scope == UseUnread) != (w.Note != "") || w.Scope == UseUnread && (w.Kind != WireUse || w.Handler != nil || w.Path != nil) || w.Scope == UseHere && (w.Kind != WireUse || w.Handler == nil) || w.Scope == UseParams && (w.Kind != WireUse || w.Handler != nil):
		return errors.New("a use no rule reads says what it puts in front of routes, and names no handler or path")
	case w.Scope == UseDecorated && (w.Kind != WireUse || w.Handler == nil):
		return errors.New("a decorated scope is a decorator's middleware: a use with a handler, which without Target is the function it is in front of")
	case w.From != nil && (w.Kind != WireRouter || w.From.Kind != model.PositionArg || w.From.Below || w.From.Field != "" || w.From.Part != PartWhole):
		return errors.New("a router is made from a class: a whole argument of a router maker")
	case w.Fallback && w.Kind != WireInject:
		return errors.New("only an injection takes its rule's own value when nothing provides its key")
	case w.ByType && (w.Kind != WireInject || !w.Target || w.Path != nil):
		return errors.New("an injection by declared type is a decorated class's, or a listed class's, under no key argument")
	case w.KeyMember != "" && (w.Kind != WireProvide || w.Handler == nil):
		return errors.New("a key member names the key of a provider's handler elements")
	}
	for _, v := range w.MethodValues {
		if v.Callee.Pkg == "" || v.Callee.Name == "" || !v.Method.Valid() || v.Method == model.MethodAny || v.Method == model.MethodNone {
			return fmt.Errorf("method value %s: an identity and one request method", v.Callee)
		}
	}
	if err := validMethods(w); err != nil {
		return err
	}
	if !haveParams {
		return nil
	}
	return validCondition(w.If, params)
}

// TypeName is a named type of a library: its package (module path) and name.
type TypeName struct {
	Pkg, Name string
}

// RootRouterType reports whether every value of named type (pkg, name) is a root router: no prefix applies to a
// route registered on one, whatever object it is (Package.RootRouters, of every package).
func (c *Catalog) RootRouterType(pkg, name string) bool { return c.roots[[2]string{pkg, name}] }

// Labels are the effect labels the rules of language lang's packages state (entries, their text labels and member
// reads), sorted: what its catalogue can label at all. A label not among them is never seen in that language's code:
// "not seen", not "absent".
func (c *Catalog) Labels(lang model.LanguageID) []model.LabelKind {
	seen := map[model.LabelKind]bool{}
	for _, p := range c.pkgs {
		for i := range p.Entries {
			e := &p.Entries[i]
			l := e.Language
			if l == unstatedLanguage {
				l = p.Language
			}
			if l != lang {
				continue
			}
			for _, k := range e.Labels {
				seen[k] = true
			}
			for _, t := range e.TextLabels { // a label the operand's literal decides at the call
				seen[t.Label] = true
			}
		}
		if p.Language != lang {
			continue
		}
		for _, m := range p.Members {
			for _, k := range m.Labels {
				seen[k] = true
			}
		}
	}
	out := make([]model.LabelKind, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}

// Events are the concurrency event kinds the rules of language lang state at all (a rule's language, or its
// package's), sorted: the language's synchronisation coverage, beside the events its own constructs make
// (lang.OwnEvents).
func (c *Catalog) Events(lang model.LanguageID) []model.EventKind {
	seen := map[model.EventKind]bool{}
	for _, p := range c.pkgs {
		for i := range p.Entries {
			e := &p.Entries[i]
			l := e.Language
			if l == unstatedLanguage {
				l = p.Language
			}
			if l != lang {
				continue
			}
			for _, ev := range e.Events {
				if k, ok := ev.Kind.Stored(); ok {
					seen[k] = true
				}
			}
		}
	}
	out := make([]model.EventKind, 0, len(seen))
	for k := range seen {
		out = append(out, k)
	}
	slices.Sort(out)
	return out
}
