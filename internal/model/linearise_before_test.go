package model_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestLineariseBefore: what stands before a type comes first in its linearisation, with its own bases, and in that of the types below it
// directly before the type; one that a base has too stands where the type puts it.
func TestLineariseBefore(t *testing.T) {
	t.Parallel()
	bases := map[string][]string{"Sub": {"Base"}, "Base": {"Mixed", "Object"}, "Front": {"Help"}}
	before := map[string][]string{"Base": {"Last", "Front"}, "Again": {"Front"}}
	bases["Again"] = []string{"Base"}
	of := func(root string) []string {
		lin, known, ok := model.LineariseIn(root, func(k string) []string { return bases[k] }, func(k string) []string { return before[k] }, nil,
			func(string) bool { return true }, nil)
		require.True(t, ok)
		require.Len(t, lin, known)
		return lin
	}
	require.Equal(t, []string{"Last", "Front", "Help", "Base", "Mixed", "Object"}, of("Base"))
	require.Equal(t, []string{"Sub", "Last", "Front", "Help", "Base", "Mixed", "Object"}, of("Sub"))
	require.Equal(t, []string{"Front", "Help", "Again", "Last", "Base", "Mixed", "Object"}, of("Again"))
}

// TestLineariseMixedIn: bases that are mixed in go in one after another, as Ruby's include does, and one that is there keeps its place. C3
// refuses the same types, as two of them name the same bases in another order.
func TestLineariseMixedIn(t *testing.T) {
	t.Parallel()
	// module M; end; module N; end
	// module One; include N; include M; end -> One, M, N
	// module Two; include M; include N; end -> Two, N, M
	bases := map[string][]string{"One": {"M", "N"}, "Two": {"N", "M"},
		"Both": {"Two", "One", "Object"},           // class Both; include One; include Two; end
		"Sub":  {"Two", "Both"},                    // class Sub < Both; include Two; end
		"Late": {"More", "N", "Object"},            // class Late; include N; include More; end
		"More": {"Top", "N", "End"}, "Object": nil} // module More; include End; include N; include Top; end
	of, read := func(k string) []string { return bases[k] }, func(string) bool { return true }
	_, _, ok := model.LineariseIn("Both", of, nil, nil, read, nil)
	require.False(t, ok, "C3 merges no such bases")
	mixed := func(k string) (mixed, derived bool) { return true, k == "Both" || k == "Sub" || k == "Late" }
	for root, want := range map[string][]string{
		"One":  {"One", "M", "N"},
		"Both": {"Both", "Two", "One", "M", "N", "Object"},
		"Sub":  {"Sub", "Both", "Two", "One", "M", "N", "Object"},
		"Late": {"Late", "More", "Top", "N", "End", "Object"},
	} {
		lin, _, ok := model.LineariseIn(root, of, nil, mixed, read, nil)
		require.True(t, ok)
		require.Equal(t, want, lin, root)
	}
}
