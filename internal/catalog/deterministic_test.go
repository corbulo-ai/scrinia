package catalog

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// pureRule is a valid deterministic rule of a function F(s string) string: complete, its result computed from its
// argument's value alone, with a citation of the library's source.
func pureRule() Entry {
	return Entry{Callee: Fn("example.com/lib", "F"), Source: "lib source, line 1",
		Summary: &Summary{Params: 1, NResults: 1, Complete: true,
			Flows:         []Flow{{From: Arg(0), To: Res(0), How: HowDerived}},
			Deterministic: "example.com/lib@v1.0.0 f.ts:3-5: F returns its argument with its case changed"}}
}

// A Deterministic mark holds only on a summary saying the callee reads nothing but its operands' values and changes
// nothing; writing nothing is not enough: a callee reading the clock (time.Now's rule: an external source) is
// refused. Each case breaks one condition of a valid rule.
func TestDeterministicValidation(t *testing.T) {
	t.Parallel()
	_, err := New(&Package{ID: 7, Name: "lib", Entries: []Entry{pureRule()}})
	require.NoError(t, err)
	below := Arg(0)
	below.Below = true
	tests := []struct {
		name   string
		mutate func(e *Entry)
		want   string
	}{
		{"no citation", func(e *Entry) { e.Summary.Deterministic = "pure" }, "is no citation of the library's source"},
		{"not complete", func(e *Entry) { e.Summary.Complete = false }, "its summary is not complete"},
		{"reads the clock", func(e *Entry) {
			e.Summary.Flows = nil
			e.Summary.Externals = []External{{To: Res(0), Source: model.InputClock}}
		}, "it reads from outside the program"},
		{"writes memory", func(e *Entry) { e.Summary.Writes = []Endpoint{Arg(0)} }, "it writes memory"},
		{"reads below an operand", func(e *Entry) { e.Summary.Flows[0].From = below }, "a flow reads more than an operand's own value"},
		{"a fresh result", func(e *Entry) { e.Summary.Results = []Result{{Slot: 0, Fresh: true}} }, "a result is a fresh object"},
		{"a lock event", func(e *Entry) { e.Events = []Event{{Kind: EventLockAcquire, Object: Arg(0)}} }, "it acts on shared state"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			t.Parallel()
			e := pureRule()
			tt.mutate(&e)
			_, err := New(&Package{ID: 7, Name: "lib", Entries: []Entry{e}})
			require.ErrorContains(t, err, tt.want)
		})
	}
}
