package gql

import (
	"context"
	"fmt"

	"github.com/corbulo-ai/scrinia/gql/callertest"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// What a library's function writes, whose code is not in the graph, as the summary of its source states it.

// libraryWrites are the writes of the library's functions that call n may run (Op.libraryWrites); nil for an operation that is no call of one,
// and in a language whose declarations state no effect on state.
func (e *Engine) libraryWrites(ctx context.Context, n *query.Node) (any, error) {
	if attr(n, "callForm") == "" && attr(n, "callFormOpen") == "" {
		return (*obj)(nil), nil
	}
	sums, err := e.rn.rd.CallSummaries(ctx, []string{n.Handle})
	if err != nil {
		return nil, fmt.Errorf("gql: what the library functions a call runs write: %w", err)
	}
	of := sums[n.Handle]
	if len(of) == 0 {
		if len(attrs(n, "libSlice")) == 0 {
			return (*obj)(nil), nil
		}
		return e.writesOf(place(n), nil), nil // summarised by an index that kept no more of it than lines
	}
	return e.writesOf(place(n), of...), nil
}

// writesOf are the writes the summaries of what stands at place at state; none: no summary tells any.
func (e *Engine) writesOf(at string, of ...*query.CallSummary) *obj {
	o := newObj("LibraryWrites")
	rows, gaps, complete := []*obj{}, []*obj{}, true
	untold := func(reason, read string) {
		complete, gaps = false, append(gaps, buildGap(reason, at, read))
	}
	for _, s := range of {
		switch {
		case s == nil:
			untold("NotBuilt", "what it writes: this index was made before it told that")
			continue
		case s.Absent != "":
			untold("InternalFailure", "what "+s.Callee+" writes is not told: "+s.Absent)
			continue
		case !s.WritesRead:
			untold("NotBuilt", "what "+s.Callee+" writes is not told: which code runs, or the code itself, is not known")
			continue
		}
		for _, w := range callertest.Writes(s) {
			complete = complete && w.Told
			rows = append(rows, e.libraryWrite(s, w))
		}
	}
	o.vals["complete"], o.vals["gaps"], o.vals["rows"] = complete, gaps, rows
	return o
}

func (e *Engine) libraryWrite(s *query.CallSummary, w callertest.Write) *obj {
	o := newObj("LibraryWrite")
	kind, text := "NotRead", "something that is not read"
	switch w.Kind {
	case query.LibraryWritten:
		kind, text = "Written", w.Place+" = "+orDefault(w.Value, "…")
	case query.LibraryDelegated:
		kind, text = "Delegated", "the code at "+orDefault(w.Value, "…")
	}
	if w.When.Found() {
		text += " when " + w.When.String()
	}
	o.vals["kind"], o.vals["function"], o.vals["text"] = kind, s.Callee, text
	o.vals["place"], o.vals["variable"], o.vals["value"] = nilIfEmpty(w.Place), nilIfEmpty(w.Variable), nilIfEmpty(w.Value)
	o.vals["when"] = e.callerTest(w.When, wrap(&query.Section{Complete: true}))
	return o
}
