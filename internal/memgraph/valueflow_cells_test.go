package memgraph_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A local a closure captures by reference is one cell: every function sharing it (the declaring function and each
// closure capturing it, nested ones too) writes and reads that cell. The cell holds what any of them writes, in any
// order (valueflow_cells.go).

// TestValueFlow_cellWrittenBeforeCall: the declaring function writes the cell after making the closure and before
// calling it: the closure's call through the cell runs what was written.
func TestValueFlow_cellWrittenBeforeCall(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "cellWrittenBeforeCall")
	s := vfAt(t, sites, model.ValueSiteCall, "before.func1:7")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"hello"}, s.Callees)
}

// TestValueFlow_cellWrittenAfterCall: the declaring function writes the cell after a first call of the closure: a
// later call runs it.
func TestValueFlow_cellWrittenAfterCall(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "cellWrittenAfterCall")
	s := vfAt(t, sites, model.ValueSiteCall, "after.func1:9")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"hello"}, s.Callees)
}

// TestValueFlow_cellWrittenInClosure: a closure (or a closure inside it) writes the cell and the declaring function
// reads it after calling the closure.
func TestValueFlow_cellWrittenInClosure(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "cellWrittenInClosure")
	for _, at := range []string{"inside:9", "nested:19"} {
		s := vfAt(t, sites, model.ValueSiteCall, at)
		require.Equal(t, model.ReasonInvalid, s.Why, at)
		require.Equal(t, []string{"hello"}, s.Callees, at)
	}
}

// TestValueFlow_cellSharedByClosures: one closure writes the cell, a sibling closure reads it.
func TestValueFlow_cellSharedByClosures(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "cellSharedByClosures")
	s := vfAt(t, sites, model.ValueSiteCall, "shared.func2:8")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"hello"}, s.Callees)
}

// TestValueFlow_cellAddressTaken: a cell whose address is taken is written through pointers the run does not follow:
// a read of it stays open, never closed over the writes it sees.
func TestValueFlow_cellAddressTaken(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "cellAddressTaken")
	s := vfAt(t, sites, model.ValueSiteCall, "taken.func1:11")
	require.NotEqual(t, model.ReasonInvalid, s.Why)
}

// TestValueFlow_zeroValue: a zero value whose type's zero is nil (a cell's `var f func()`) makes no creation; one of an
// aggregate type is an object, never nothing: a dispatch reaching it runs its type's method or is open.
func TestValueFlow_zeroValue(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "zeroValue")
	s := vfAt(t, sites, model.ValueSiteDispatch, "use:13")
	require.Contains(t, s.Callees, "U.M")
	require.True(t, s.Why != model.ReasonInvalid || slices.Contains(s.Callees, "T.M"), "closed without T.M: %+v", s)
}

// TestValueFlow_cellDefaultParam: a TypeScript parameter with a default, captured by nested closures, holds the
// argument or the default: the merge of the two is what each incoming value is (lodestar waitForEvent's condition).
func TestValueFlow_cellDefaultParam(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "cellDefaultParam")
	s := vfAt(t, sites, model.ValueSiteCall, "waitFor.func2.func3:6")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"isOne", "waitFor.func1"}, s.Callees)
}
