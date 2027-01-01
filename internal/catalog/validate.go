package catalog

import (
	"errors"
	"fmt"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// validate checks a rule by itself and reports every failure: its identity and source, its version range, and its
// summary's endpoints, callbacks and iterator results against the summary's own signature shape. What needs the
// library's declarations (the invoked function's parameter count, whether a method is an interface's) is checked
// when the rule's package carries them (Package.Signatures).
func (e *Entry) validate() error {
	var errs []error
	fail := func(format string, args ...any) { errs = append(errs, fmt.Errorf(format, args...)) }
	if e.Callee.Pkg == "" || e.Callee.Name == "" && e.Callee.Recv == "" {
		fail("a rule names its callee's package and name, or a type's package and name for every member of the type")
	}
	params := uint8(0)
	if e.Summary != nil {
		params = e.Summary.Params
	}
	counted := params
	if e.Beside && e.Summary == nil {
		counted = LastFuncIndex // how many parameters there are is the library's summary's to say
	}
	for _, r := range e.Roles {
		if r.Member && (e.Callee.Name != "" || r.At.Kind != model.PositionInvalid || r.Text != "") {
			fail("role %s: the member called names the role only in a rule for every member of a type, at no operand", r.Role)
		}
		for i := range r.If {
			if r.If[i].Form == FormInvalid {
				fail("role %s: a condition on no form of the call", r.Role)
			} else if err := validCondition(&r.If[i], counted); err != nil {
				fail("role %s: %w", r.Role, err)
			}
		}
	}
	if e.Source == "" {
		fail("a rule names its source")
	}
	if err := e.Versions.validate(e.Module); err != nil {
		errs = append(errs, err)
	}
	if err := validBasis(e.Basis, e.pkg); err != nil {
		errs = append(errs, err)
	}
	// Derive across tells a registration's method rows apart only by how link found them (by reflection or through
	// a call in the library) and the operand: one filter of each per handler, and no summary callback of a method
	// on a handler a named filter covers.
	filters := map[[2]any]bool{}
	for i, w := range e.Wiring {
		if f := w.Methods; f != nil && w.Handler != nil {
			k := [2]any{f.Reflective(), *w.Handler}
			if f.Reflective() {
				k[1] = nil
			}
			if filters[k] {
				fail("wiring %d: a second method filter of its form on the call: link's rows of one call cannot tell two apart", i)
			}
			filters[k] = true
			for _, cb := range callbacksOf(e.Summary) {
				if !f.Reflective() && cb.Method != nil && cb.Function == *w.Handler {
					fail("wiring %d: a summary callback of a method on the handler a named filter covers", i)
				}
			}
		}
		if err := validWiring(w, params, e.Summary != nil, false); err != nil {
			fail("wiring %d: %w", i, err)
		}
	}
	for i, x := range e.ModulePaths {
		if x.Kind != model.PositionArg || x.Below || x.Field != "" || x.Part != PartWhole || trailing(x.Index) ||
			e.Summary != nil && x.Index >= e.Summary.Params && x.Keyword == "" {
			fail("module path %d: an argument of the call by its index or keyword, the whole value", i)
		}
	}
	for i, x := range e.Puts {
		if x.Of == "" || x.Name == x.Value || e.Summary != nil && (x.Name >= e.Summary.Params || x.Value >= e.Summary.Params) {
			fail("put %d: an interface, and two arguments of the call", i)
		}
	}
	e.validateAccess(fail)
	e.validateTextLabels(fail)
	e.validateWhere(fail)
	if e.Catches {
		// A raise reaches the call only through a function value it invokes before returning: without such a
		// callback no raise is inside the call, and a call that never returns covers nothing.
		before := false
		for _, cb := range callbacksOf(e.Summary) {
			before = before || cb.When != WhenInvalid && !cb.When.Later()
		}
		if !before || e.Exit != model.LeaveInvalid || e.Summary != nil && e.Summary.NoReturn {
			fail("a rule that catches the panics inside its call states a callback invoked before it returns and returns")
		}
	}
	s := e.Summary
	if s == nil {
		return errors.Join(errs...)
	}
	// in reports an endpoint outside the summary's signature.
	in := func(what string, x Endpoint) {
		if err := validParts(x); err != nil {
			fail("%s: %w", what, err)
		}
		if x.Kind == model.PositionArg && x.Index >= s.Params && !trailing(x.Index) && x.Keyword == "" { // one with a keyword is passed by it alone
			fail("%s: argument %d outside %d parameters", what, x.Index, s.Params)
		}
		if x.Kind == model.PositionResult && x.Index >= s.NResults {
			fail("%s: result %d outside %d results", what, x.Index, s.NResults)
		}
		if x.Depth > 1 && (!x.Below || x.Field == "") {
			fail("%s: a depth names how far below its position a cell is: below and a cell field", what)
		}
	}
	for _, x := range s.Invokes {
		in("invokes", x)
	}
	for _, f := range s.Flows {
		in("flow", f.From)
		in("flow", f.To)
	}
	// passed checks one value an invocation passes.
	passed := func(what string, p Passed) {
		if p.Body != "" && (p.Kind != PassExternal || p.Source != model.InputRequest && p.Source != model.InputMessage) {
			fail("%s: only a request or message value passed from outside names its body member", what)
		}
		switch p.Kind {
		case PassValue, PassBelow:
			switch {
			case p.From == nil:
				fail("%s: a value or pointed-at memory names the input it comes from", what)
			case p.From.Kind == model.PositionResult:
				fail("%s: comes from result %d, not an input", what, p.From.Index)
			default:
				in(what, *p.From)
			}
			if p.Source != model.InputInvalid {
				fail("%s: only an external value has a source", what)
			}
		case PassMade, PassExternal, PassSiteSetter, PassSiteGetter, PassSiteState, PassSiteAction:
			if p.From != nil || p.Derived {
				fail("%s: a made or external value comes from no input", what)
			}
			if (p.Kind == PassExternal) != (p.Source != model.InputInvalid) {
				fail("%s: an external value, and only it, names its source", what)
			}
			if p.Source != model.InputInvalid && !p.Source.Valid() {
				fail("%s: undefined input source %d", what, p.Source)
			}
		case PassInvalid:
			fail("%s: no pass kind", what)
		default:
			fail("%s: undefined pass kind %d", what, p.Kind)
		}
		if p.Into != nil {
			if p.Kind != PassSiteSetter {
				fail("%s: only a setter writes into memory", what)
			}
			if x := p.Into; x.Kind == model.PositionResult || x.Part == PartWhole && x.Field == "" && !x.Below {
				fail("%s: a setter writes a cell below an input (a constructor's object: the receiver), never a whole position", what)
			}
			in(what+" into", *p.Into)
		}
	}
	for _, r := range s.Results {
		if r.Slot >= s.NResults {
			fail("result %d outside %d results", r.Slot, s.NResults)
		}
		for i, y := range r.Yields {
			passed(fmt.Sprintf("result %d yields parameter %d", r.Slot, i), y)
		}
		if r.Cell != "" && ((r.Alias == nil) == (r.Points == nil) || r.Bound != nil || len(r.Yields) > 0 || r.Nil != NilUnknown || r.Shared != nil) {
			fail("result %d: a contract on its cell %s states what the cell holds (an alias or an address) and nothing else", r.Slot, r.Cell)
		}
		if p := r.Points; p != nil {
			if !p.Below || p.Field == "" || p.Kind == model.PositionResult || p.Part != PartWhole {
				fail("result %d: points names a cell below an input (below and a cell field)", r.Slot)
			}
			if r.Alias != nil {
				fail("result %d: a result is an input (alias) or the address of a cell (points), not both", r.Slot)
			}
			in(fmt.Sprintf("result %d points", r.Slot), *p)
		}
		if sh := r.Shared; sh != nil && (sh.Cell == "" || len(sh.Elems) == 0 || r.Alias != nil || r.Points != nil || r.Cell != "") {
			fail("result %d: a shared object names its cell and the tuple elements it is, and nothing else", r.Slot)
		}
	}
	seen := map[Endpoint][]*Callback{}
	for i := range s.Callbacks {
		cb := &s.Callbacks[i]
		w := fmt.Sprintf("callback %d", i)
		switch {
		case cb.Function.Kind == model.PositionResult:
			fail("%s: invokes result %d, not an input", w, cb.Function.Index)
		case cb.Function.Kind == model.PositionReceiver && e.Callee.Recv == "":
			fail("%s: invokes the receiver of a function", w)
		default:
			in(w, cb.Function)
		}
		// One function has one callback, or one per condition of the call's form (an overload), or one per method
		// of the input (context's Done, Err and Value of the parent; fmt's optional Format, Error, String, GoString:
		// whichever its type has).
		for _, prev := range seen[cb.Function] {
			if (prev.If == nil || cb.If == nil) && !distinctMethods(prev, cb) {
				fail("%s: its function is listed by an earlier callback and neither states its own condition", w)
				break
			}
		}
		seen[cb.Function] = append(seen[cb.Function], cb)
		// the predeclared error interface is the one interface of no package
		if m := cb.Method; m != nil && (m.Pkg == "" && m.Recv != "error" || m.Recv == "" || m.Name == "") {
			fail("%s: its method names no interface method (package, interface type and name)", w)
		}
		if cb.Optional && cb.Method == nil {
			fail("%s: optional without a method", w)
		}
		if cb.Match != "" && (cb.Method == nil || cb.Optional) {
			fail("%s: a slot is stated for a method it names, called on every operand", w)
		}
		switch {
		case cb.When == WhenInvalid:
			fail("%s: states when it is called", w)
		case cb.When > WhenRepeated:
			fail("%s: undefined when %d", w, cb.When)
		}
		if cb.This != nil {
			if cb.Method != nil {
				fail("%s: a method's receiver is the value at its function, not a passed receiver", w)
			}
			passed(w+" receiver", *cb.This)
		}
		for j, p := range cb.Params {
			passed(fmt.Sprintf("%s parameter %d", w, j), p)
		}
		if len(cb.ParamsByType) > 0 && (len(cb.Params) > 0 || cb.Accumulate || cb.Rest != nil) {
			fail("%s: parameters are passed by position or by type, never both", w)
		}
		typed := map[Callee]bool{}
		for j, b := range cb.ParamsByType {
			switch {
			case b.Type.Name == "":
				fail("%s typed parameter %d: names no type", w, j)
			case typed[b.Type]:
				fail("%s typed parameter %d: type %s named twice", w, j, b.Type)
			}
			typed[b.Type] = true
			if b.Pass != nil {
				passed(fmt.Sprintf("%s typed parameter %d", w, j), *b.Pass)
			}
		}
		if r := cb.Rest; r != nil {
			if r.Kind != model.PositionArg {
				fail("%s: the rest it passes are arguments of the call or their elements", w)
			}
			in(w+" rest", *r)
		}
		for j, r := range cb.Results {
			if r.To != nil {
				in(fmt.Sprintf("%s result %d", w, j), *r.To)
				if cb.When.Later() && r.To.Kind == model.PositionResult && !r.To.Below && r.To.Part == PartWhole && r.To.Field == "" {
					fail("%s result %d: invoked after the call returns, it cannot be the call's result %d", w, j, r.To.Index)
				}
			}
			if r.How < HowCopy || r.How > HowTransformed {
				fail("%s result %d: undefined how %d", w, j, r.How)
			}
		}
		if cb.Rejects != nil {
			if cb.Unwinds {
				fail("%s: what it raises goes to a destination and leaves the call", w)
			}
			if r := cb.Rejects; r.Kind == model.PositionResult && !r.Below && r.Part == PartWhole && r.Field == "" {
				fail("%s: what it raises is no value of the call's result %d, only of a part below it", w, r.Index)
			}
			in(w+" rejects", *cb.Rejects)
		}
		if cb.Accumulate && len(cb.Params) == 0 {
			fail("%s: an accumulator names what the first invocation receives (parameter 0)", w)
		}
		if err := validCondition(cb.If, s.Params); err != nil {
			fail("%s: %w", w, err)
		}
	}
	validSiteStates(s, in, passed, fail)
	for i, x := range s.Externals {
		in(fmt.Sprintf("external %d", i), x.To)
		if x.Source == model.InputInvalid || !x.Source.Valid() {
			fail("external %d: no input source", i)
		}
		if x.Body != "" && (x.Source != model.InputMessage || x.To.Field != "") {
			fail("external %d: only a whole message value names its payload member", i)
		}
	}
	if s.Reflects && s.Complete {
		fail("a reflective rule is never complete: the code it runs is selected at run time")
	}
	if s.Panics && s.PanicsOnly != "" {
		fail("a rule either says that it may panic or says in words the one case in which it does")
	}
	if s.SelectsMethods && !s.Reflects {
		fail("a rule that selects a method at run time reflects")
	}
	// A complete rule says no other input reaches a result: every result is then stated — by a flow into it, a
	// result contract, or an external source — never left for a reader to take as made from nothing.
	if s.Complete {
		stated := make([]bool, s.NResults)
		mark := func(x Endpoint) {
			if x.Kind == model.PositionResult && x.Index < s.NResults {
				stated[x.Index] = true
			}
		}
		for _, f := range s.Flows {
			mark(f.To)
		}
		for _, x := range s.Externals {
			mark(x.To)
		}
		for _, r := range s.Results {
			mark(Res(r.Slot))
		}
		for _, k := range s.Conditional {
			if k.Result != nil {
				mark(Res(k.Result.Slot))
			}
		}
		for i, ok := range stated {
			if !ok {
				fail("complete, and result %d is stated by no flow, result contract or external source", i)
			}
		}
	}
	for i, k := range s.Conditional {
		if err := validCondition(&k.Cond, s.Params); err != nil {
			fail("conditional %d: %w", i, err)
		}
	}
	e.validateFacts(fail)
	validDeterministic(e, fail)
	return errors.Join(errs...)
}

// Signatures is what a library's declarations say of the functions a rule's callbacks invoke: the catalogue holds
// no language code, so a language's stub or type information answers it.
type Signatures interface {
	// Invoked is the number of parameters and results of the function callback cb of callee invokes: the function
	// value at cb.Function, or cb.Method. ok is false when no declaration of the callee is at hand.
	Invoked(callee Callee, cb Callback) (params, results int, ok bool)
	// InterfaceMethod reports whether m is a method of an interface type; known is false when the type is not at
	// hand.
	InterfaceMethod(m Callee) (is, known bool)
}

// checkSignatures checks every callback of every rule of a package that carries its library's declarations: it
// passes as many values as the invoked function has parameters, states either none of its results or each of them,
// and a method it names is an interface's. Every failure is reported. A callee the declarations do not have is not
// checked.
func (c *Catalog) checkSignatures() error {
	var errs []error
	for _, p := range c.pkgs {
		if p.Signatures == nil {
			continue
		}
		for i := range p.Entries {
			e := &p.Entries[i]
			if e.Summary == nil {
				continue
			}
			for j, cb := range e.Summary.Callbacks {
				w := fmt.Sprintf("%s rule %s callback %d", p.Name, e.Callee, j)
				if m := cb.Method; m != nil {
					if is, known := p.Signatures.InterfaceMethod(*m); known && !is {
						errs = append(errs, fmt.Errorf("%s: %s is no interface method", w, *m))
					}
				}
				params, results, ok := p.Signatures.Invoked(e.Callee, cb)
				if !ok {
					continue
				}
				if len(cb.ParamsByType) == 0 && len(cb.Params) != params && (cb.Rest == nil || len(cb.Params) > params) {
					errs = append(errs, fmt.Errorf("%s: passes %d values, the invoked function has %d parameters", w, len(cb.Params), params))
				}
				if n := len(cb.Results); n != 0 && n != results {
					errs = append(errs, fmt.Errorf("%s: states %d results, the invoked function has %d", w, n, results))
				}
			}
		}
	}
	return errors.Join(errs...)
}

// distinctMethods reports two callbacks of one input that call different methods of it.
func distinctMethods(a, b *Callback) bool {
	return a.Method != nil && b.Method != nil && a.Method.Name != b.Method.Name
}

// callbacksOf is a summary's callbacks; none without a summary.
func callbacksOf(s *Summary) []Callback {
	if s == nil {
		return nil
	}
	return s.Callbacks
}
