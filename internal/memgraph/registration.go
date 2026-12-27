package memgraph

import (
	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// FamRegistration is a registration: a library call → each repository callable it registers, which code outside the
// repository then calls after the call returns (a registered function is called; no framework knowledge
// is needed to know it). Aux the invocation's timing (model.CallbackWhen, Later or Repeated); every row Open,
// ReasonOutsideCode: the library may call the callable any number of times, at calls the program does not state. Two
// stored facts make a registration, one implementation joining both at load:
//   - by value: a library call a rule states invokes a function value or a method it is handed after it returns
//     (derive across's AcrossLibrary EndCallback and EndMethod rows of timing Later or Repeated, through the operand's
//     origins: callbackEntries) — every language whose library rules state callbacks, decorators included (a
//     decorator is a call handed the function it decorates);
//   - through a repository helper: a call handing a function value to a repository function whose run summary says
//     library code invokes it after it returns (runs_held.go): registered at the call, as at the library call;
//   - by a catalogued registration: a wiring item of an entry kind, or a keyed registration of none (an emitter's
//     listener, ItemRegister), whose handler is one repository callable (its stored Callable key), at the call
//     holding the handler operand (HandlerOp: the call itself, or the call applying a decorator to the declaration),
//     and the methods of a handler object it names by reflection (link's KCallback rows of reason Reflection from the
//     call) — a library whose registration no callback rule states (it registers by reflection, or the decorator's
//     code is not held), or a call whose callback hops are not applied (a TypeScript method of a library type, link's
//     UncheckedType: its wiring is). Its timing is Repeated where no callback row states one: the outside world
//     invokes an entry per request, message or schedule, a listener per event. A test framework's registration (an
//     entry kind the test runner calls) is the runner's, not a registration.
//
// The callers question lists a row's call as a caller of the callable (queries/callers.json); a callable with a row
// and no HTTP route serving it is an entry of kind Registered (entryKind).
const FamRegistration graphaccess.Family = 116

func init() {
	Families = append(Families, FamRegistration)
	familyNames[FamRegistration] = "registration"
	familyDecls[FamRegistration] = famDecl{Fanout: PerSite, Pairs: []pair{{KindValue, KindCallable}}, Compl: true,
		AuxValues: enumVocab(model.CallbackWhenValues())(), AuxInAnswer: func(_ model.EdgeKind, aux uint32) string { return model.CallbackWhen(aux).String() }}
}

// runnerEntries are the entry kinds the test runner calls: a wiring item of one of them registers a test, not a
// callable the outside world invokes.
var runnerEntries = map[model.EntryKind]bool{model.EntryTest: true, model.EntryBenchmark: true, model.EntryFuzz: true, model.EntryExample: true}

// registrationRows appends the registration rows (FamRegistration) of every callable whose facts the load holds, one
// row per (call, callable): the timing a callback rule states where one does, else Repeated.
func (gr *Graph) registrationRows(rows []row) []row {
	gr.registeredFns = map[uint32]bool{}
	for _, f := range gr.fns {
		if f == nil || f.absent || f.x == nil {
			continue
		}
		at := map[[2]uint32]int{} // (call value, callable) → its row in rows
		add := func(call, c uint32, when model.CallbackWhen) {
			k := [2]uint32{call, c}
			if i, ok := at[k]; ok {
				if model.CallbackWhen(rows[i].aux) != model.WhenRepeated && when == model.WhenRepeated {
					rows[i].aux = uint32(when) // several invocations of one value meet to the most frequent
				}
				return
			}
			at[k] = len(rows)
			gr.registeredFns[c] = true
			rows = append(rows, row{from: call, to: c, fam: FamRegistration, aux: uint32(when), compl: model.CompletenessOpen, reason: model.ReasonOutsideCode})
		}
		w := &f.x.Wiring
		runnerCalls := map[uint32]bool{} // the calls registering a test with the runner: their callbacks are the runner's
		for r := range w.Op {
			if runnerEntries[w.Entry[r]] {
				runnerCalls[uint32(w.Op[r])] = true
			}
		}
		gr.callbackEntries(f, func(c uint32, g *fnInfo, when model.CallbackWhen, _ uint32, _ bool) {
			if (when == model.WhenLater || when == model.WhenRepeated) && !runnerCalls[c] {
				add(f.value(c), gr.callableOf(g), when)
			}
		})
		// a call handing a function value to a repository function that hands it on to a library callback: the
		// library calls it after the call returns, as at the library call (runs_held.go)
		gr.helperCallbacks(f, func(c uint32, g *fnInfo, when model.CallbackWhen, _ uint32, outside bool) {
			if outside {
				add(f.value(c), gr.callableOf(g), when)
			}
		})
		nops := uint32(len(f.b.Ops.Kind))
		for r := range w.Op {
			keyed := w.Entry[r] == model.EntryInvalid && w.Kind[r] == model.ItemRegister
			if w.Entry[r] == model.EntryInvalid && !keyed || runnerEntries[w.Entry[r]] || uint32(w.HandlerOp[r]) >= nops || uint32(w.Op[r]) >= nops {
				continue
			}
			site := f.value(uint32(w.HandlerOp[r]))
			registered := func(c uint32) {
				if _, stated := at[[2]uint32{site, c}]; !stated && gr.Fn(c) {
					add(site, c, model.WhenRepeated)
				}
			}
			if w.Callable[r] != (model.KeyHash{}) {
				for _, c := range gr.byKey[w.Callable[r]] {
					registered(c)
				}
			}
			// a handler object whose methods the registration names by reflection (Temporal's RegisterActivity of a
			// struct): link's KCallback rows from the call to each method (registeredMethods), Open by Reflection
			gr.Fwd.Edges(f.value(uint32(w.Op[r])), graphaccess.FamLink, func(k uint32) {
				if gr.Fwd.Kind[k] == model.EdgeKCallback && gr.Fwd.Reason[k] == model.ReasonReflection {
					site = f.value(uint32(w.Op[r]))
					registered(gr.Fwd.To[k])
				}
			})
		}
	}
	return rows
}
