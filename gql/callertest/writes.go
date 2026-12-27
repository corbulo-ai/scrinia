package callertest

import (
	"slices"

	"github.com/corbulo-ai/scrinia/internal/query"
)

// Write is one write of a library's function to a place that outlives the call, over what the function is handed: its parameters are
// named by their position, as the summary holds no names.
type Write struct {
	Kind     query.LibraryWriteKind
	Place    string // of a LibraryWritten, as its source names it; what is not told in it reads …
	Variable string // the variable that place starts at, by the contract that declares it; "" where it starts at what the function is handed
	Value    string // what is stored, or of a LibraryDelegated the address of the code; "" where it is not told
	When     *Test  // what the run asks before it comes to the write
	Told     bool   // all of the above is told
}

// Writes are the writes the summary s states, in the order of its code.
func Writes(s *query.CallSummary) []Write {
	l := entryOf(s)
	out := make([]Write, len(s.Writes))
	for i, x := range s.Writes {
		w := Write{Kind: x.Kind, When: l.unread("what " + l.callee + " asks before it is not told")}
		if x.When != nil {
			w.When = l.condition(x.When)
		}
		w.Told = w.When.Complete() && x.Value != nil && (x.Kind == query.LibraryWritten && x.Place != nil || x.Kind == query.LibraryDelegated)
		if x.Value != nil {
			w.Value, w.Told = l.text(&Test{}, x.Value), w.Told && !notTold(x.Value)
		}
		if x.Place != nil {
			w.Place, w.Variable, w.Told = l.text(&Test{}, x.Place), variableOf(x.Place), w.Told && !notTold(x.Place)
		}
		out[i] = w
	}
	return out
}

// notTold reports whether v, or something in it, has no form at all. One computed from others in a form not told says from which.
func notTold(v *query.LibraryValue) bool {
	switch v.Kind {
	case query.LibraryInput, query.LibraryField, query.LibraryElement, query.LibraryLiteral, query.LibraryResult, query.LibraryMade:
		return slices.ContainsFunc(v.Of, notTold)
	}
	return true
}

// variableOf is the variable of the contract that place v starts at.
func variableOf(v *query.LibraryValue) string {
	for (v.Kind == query.LibraryField || v.Kind == query.LibraryElement) && len(v.Of) > 0 {
		if b := v.Of[0]; v.Kind == query.LibraryField && b.Kind == query.LibraryInput && b.Input == query.InputReceiver {
			if v.Recv == "" {
				return v.Name
			}
			return v.Recv + "." + v.Name
		}
		v = v.Of[0]
	}
	return ""
}
