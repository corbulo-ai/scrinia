// Package shape holds the constructors the TypeScript/JavaScript catalogue packages (catalog/js/...) state their
// contracts with: a small builder of one callee's summary, labels, events and wiring (S), and the recurring shapes
// written once (shapes.go, async.go): an array's higher-order methods, a timer, a promise chain, a listener
// registration, a Node error-first callback, a promise-returning API.
//
// A contract is only what changes the graph: value relations, callbacks invoked with what they receive,
// exits, result allocation, alias and nullishness, wiring, concurrency events and effect kinds. Judgements (a taint
// sink, a sanitizer) are reader-side and have no constructor here.
//
// Conventions of the values: a promise's fulfilled value is the
// promise's Elem part, its rejection reason its Rejected part; an object's member values are its Elem part and its
// member names its Keys part; "absent" is null or undefined (catalog.NilMaybe: may be absent; NilAlways: always
// undefined, a void result). A constructor's contract describes the constructor called with the new object as its
// receiver: what it writes into the receiver; it has no result.
package shape

import (
	c "github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Global is the module identity of the environment's globals (lib.d.ts and @types/node global declarations).
const Global = "globalThis"

// Endpoints every contract names: arguments 0 to 3, result 0 and the receiver (a trailing callback is
// c.LastFunc()).
var (
	A0   = c.Arg(0)
	A1   = c.Arg(1)
	A2   = c.Arg(2)
	A3   = c.Arg(3)
	R0   = c.Res(0)
	Self = c.Recv()
)

// S is one callee's contract under construction. Every method returns S for chaining; Entry ends it.
type S struct {
	e c.Entry
}

// Sig starts a complete contract of a callee with n parameters and one result whose value is made by the callee
// (no input reaches it, never absent): the methods below add what does reach it.
func Sig(n uint8) *S {
	return &S{e: c.Entry{Summary: &c.Summary{Params: n, NResults: 1, Complete: true, Results: []c.Result{{Slot: 0, Nil: c.NilNever}}}}}
}

// Variadic marks the last parameter variadic: an endpoint of it names every argument from its index on.
func (s *S) Variadic() *S { s.e.Summary.Variadic = true; return s }

// Void says the callee returns nothing (undefined, or a constructor's contract).
func (s *S) Void() *S { s.result(func(r *c.Result) { r.Nil = c.NilAlways }); return s }

// Copy says each input reaches result 0 unchanged (the result is one of them).
func (s *S) Copy(from ...c.Endpoint) *S { return s.flows(R0, c.HowCopy, from) }

// Derive says result 0 is computed from each input.
func (s *S) Derive(from ...c.Endpoint) *S { return s.flows(R0, c.HowDerived, from) }

// Into says each input reaches to unchanged: a part or field of result 0, or the memory below an argument or the
// receiver (a write).
func (s *S) Into(to c.Endpoint, from ...c.Endpoint) *S { return s.flows(to, c.HowCopy, from) }

// DeriveInto says the value or memory at to is computed from each input.
func (s *S) DeriveInto(to c.Endpoint, from ...c.Endpoint) *S { return s.flows(to, c.HowDerived, from) }

func (s *S) flows(to c.Endpoint, how c.How, from []c.Endpoint) *S {
	for _, f := range from {
		s.e.Summary.Flows = append(s.e.Summary.Flows, c.Flow{From: f, To: to, How: how})
	}
	return s
}

// Clears says the callee writes the memory at e with no input as the source (a removal, a reset).
func (s *S) Clears(e ...c.Endpoint) *S {
	s.e.Summary.Writes = append(s.e.Summary.Writes, e...)
	return s
}

// Fresh says result 0 is a new object.
func (s *S) Fresh() *S { s.result(func(r *c.Result) { r.Fresh, r.Nil = true, c.NilNever }); return s }

// Maybe says result 0 may be absent (null or undefined).
func (s *S) Maybe() *S { s.result(func(r *c.Result) { r.Nil = c.NilMaybe }); return s }

// Alias says result 0 is the object at e.
func (s *S) Alias(e c.Endpoint) *S {
	s.result(func(r *c.Result) { r.Alias, r.Nil = &e, c.NilNever })
	return s.Copy(e)
}

func (s *S) result(f func(*c.Result)) { f(&s.e.Summary.Results[0]) }

// Calls adds a callback the callee makes of an input.
func (s *S) Calls(cb c.Callback) *S {
	sum := s.e.Summary
	if !hasEndpoint(sum.Invokes, cb.Function) {
		sum.Invokes = append(sum.Invokes, cb.Function)
	}
	sum.Callbacks = append(sum.Callbacks, cb)
	if !cb.When.Later() {
		sum.Panics = true // a synchronous callback's throw leaves through the callee
	}
	return s
}

// SiteState adds state the callee keeps per call site.
func (s *S) SiteState(st c.SiteState) *S {
	if st.Lazy && st.Init != nil && !hasEndpoint(s.e.Summary.Invokes, *st.Init) {
		s.e.Summary.Invokes = append(s.e.Summary.Invokes, *st.Init) // a function initialiser is called
	}
	s.e.Summary.SiteStates = append(s.e.Summary.SiteStates, st)
	return s
}

// Throws says the callee may throw.
func (s *S) Throws() *S { s.e.Summary.Panics = true; return s }

// Deterministic marks the result a function of the operands' values, citing the specification (catalog.Summary).
func (s *S) Deterministic(cite string) *S { s.e.Summary.Deterministic = cite; return s }

// Open says the contract is incomplete: the library does more than it states (an input reaches what it does not
// name), so the summary is Open.
func (s *S) Open() *S { s.e.Summary.Complete = false; return s }

// Label adds effect labels.
func (s *S) Label(ls ...model.LabelKind) *S { s.e.Labels = append(s.e.Labels, ls...); return s }

// Access states which way the effect of a directional label moves data (catalog.Access).
func (s *S) Access(as ...c.Access) *S { s.e.Access = append(s.e.Access, as...); return s }

// Event adds a concurrency event acting on the object at e.
func (s *S) Event(k c.EventKind, e c.Endpoint) *S {
	s.e.Events = append(s.e.Events, c.Event{Kind: k, Object: e})
	return s
}

// Wire adds a wiring shape.
func (s *S) Wire(w c.Wiring) *S { s.e.Wiring = append(s.e.Wiring, w); return s }

// WireIf says every registration of the call applies only under cond (an overload's form).
func (s *S) WireIf(cond *c.Condition) *S {
	for i := range s.e.Wiring {
		s.e.Wiring[i].If = cond
	}
	return s
}

// Exit says the callee never returns, and how.
func (s *S) Exit(k model.NoReturnKind) *S {
	s.e.Exit = k
	if s.e.Summary != nil {
		s.e.Summary.NoReturn = true
	}
	return s
}

// Entry is the finished entry (its callee and source are set by catalog.Rule at the rule's definition).
func (s *S) Entry() c.Entry { return s.e }

func hasEndpoint(es []c.Endpoint, e c.Endpoint) bool {
	for _, x := range es {
		if x == e {
			return true
		}
	}
	return false
}

// P is a pointer to an endpoint (wiring and callback fields take pointers).
func P(e c.Endpoint) *c.Endpoint { return &e }

// Ret is where the invoked function's one result goes: it reaches to unchanged; nil to states nothing (the callee
// drops the result).
func Ret(to *c.Endpoint) []c.Returned {
	if to == nil {
		return nil
	}
	return []c.Returned{{To: to, How: c.HowCopy}}
}

// T is a pointer to a passed value (a callback's this).
func T(a c.Passed) *c.Passed { return &a }

// Row is one member of a member table: its name, its contract, and the table line that states it.
type Row struct {
	Name   string
	Shape  func() *S
	source string
}

// R is a row whose source is the caller's line. It must not be inlined: an inlined call in a package-level table
// is attributed to the compiler's generated initialiser, not to the table's line.
//
//go:noinline
func R(name string, f func() *S) Row { return Row{Name: name, Shape: f, source: c.Here()} }

// Rule is the row's entry for callee, with the row's line as its source.
func (r Row) Rule(callee c.Callee) c.Entry {
	e := r.Shape().Entry()
	e.Callee, e.Source = callee, r.source
	return e
}

// Catches says a throw of a synchronous callback does not leave the callee: it rejects the callee's promise.
func (s *S) Catches() *S { s.e.Summary.Panics = false; return s }
