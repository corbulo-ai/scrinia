package catalog

import (
	"strings"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// validDeterministic checks a summary's Deterministic mark: it cites the library's source in the
// form "<library>@<version> <where>: <claim>", and the summary says the callee reads nothing but its operands'
// values and changes nothing — complete, every flow from an operand's own value into a result, no write, external
// input, invocation, site state, reflection or fresh result. Such a callee's result is a function of its operands'
// values, which is what lets value numbering take two calls with equal operands as one value. The summary states
// what the callee touches; the mark adds what no summary row says: equal inputs give an equal result. A callee with
// a concurrency event or a wiring rule acts on shared state and is never deterministic.
func validDeterministic(e *Entry, fail func(string, ...any)) {
	s := e.Summary
	if s.Deterministic == "" {
		return
	}
	lib, claim, ok := strings.Cut(s.Deterministic, ": ")
	if !ok || claim == "" || !strings.Contains(lib, "@") || !strings.Contains(lib, " ") {
		fail("deterministic: %q is no citation of the library's source (<library>@<version> <where>: <claim>)", s.Deterministic)
	}
	why := func(what string) {
		fail("deterministic, and %s: its result is not a function of its operands' values", what)
	}
	switch {
	case !s.Complete:
		why("its summary is not complete")
	case len(s.Writes) > 0 || len(s.Conditional) > 0:
		why("it writes memory")
	case len(s.Externals) > 0:
		why("it reads from outside the program")
	case len(s.Invokes) > 0 || len(s.Callbacks) > 0:
		why("it invokes an input")
	case len(s.SiteStates) > 0:
		why("it keeps state per call site")
	case s.Reflects:
		why("it reflects")
	case len(e.Events) > 0 || len(e.Wiring) > 0:
		why("it acts on shared state (an event or a wiring rule)")
	}
	for _, f := range s.Flows {
		if f.From.Kind == model.PositionResult || f.From.Below || f.From.Field != "" || f.From.Part != PartWhole {
			why("a flow reads more than an operand's own value")
		}
		if f.To.Kind != model.PositionResult || f.To.Below || f.To.Field != "" || f.To.Part != PartWhole {
			why("a flow reaches more than a result's own value")
		}
	}
	for _, r := range s.Results {
		if r.Fresh {
			why("a result is a fresh object")
		}
	}
}
