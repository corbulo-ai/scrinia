package memgraph_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestValueFlow_libraryCallbacks: a closure a library call invokes and does not keep (sort.Slice's less: an
// EndCallback row to its slot, no EndMemory row from it) is called by that call alone: it does not escape, and the
// library call is a site of it (ValueSiteInvoked). A closure a library call keeps (sync.Map.Store's value: an
// EndMemory row from its slot) may be called by any code outside the repository: it escapes. An invoked closure's
// parameters hold what the library passes (slices.SortFunc's cmp): open.
func TestValueFlow_libraryCallbacks(t *testing.T) {
	t.Parallel()
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "value-flow", "libraryCallbacks.txtar"))
	esc, err := memgraph.ValueFlowEscapes(context.Background(), h.Graph)
	require.NoError(t, err)
	require.NotContains(t, esc, "main.func1", "sort.Slice invokes its less and keeps it nowhere")
	require.Contains(t, esc, "main.func2", "sync.Map.Store keeps its value")
	sites := vfArchive(t, "libraryCallbacks")
	s := vfAt(t, sites, model.ValueSiteInvoked, "main:17")
	require.Equal(t, []string{"main.func1"}, s.Callees)
	require.Len(t, s.Makes, 1)
	// the library passes the invoked closure's arguments: its parameters hold what outside code passes
	d := vfAt(t, sites, model.ValueSiteDispatch, "main.func3:23")
	require.Equal(t, model.ReasonOutsideCode, d.Why)
}

// TestValueFlow_libraryMethodValue: unlock() runs sync.(*Mutex).Unlock and wait() sync.(*WaitGroup).Wait, the
// library methods whose values Lock and waiter return: each call names its callee, closed (it was opened as running
// nothing the run binds).
func TestValueFlow_libraryMethodValue(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "libraryMethodValue")
	for at, want := range map[string]string{"use:21": "Mutex.Unlock", "use:23": "WaitGroup.Wait"} {
		s := vfAt(t, sites, model.ValueSiteCall, at)
		require.Equal(t, model.ReasonInvalid, s.Why, at)
		require.Len(t, s.Callees, 1, at)
		require.Contains(t, s.Callees[0], want, at)
	}
}

// TestValueFlow_libraryResultOfAStatedType: a library call's result whose stated type is a type some dispatch
// candidate is stored for (cmp.Or[third](): the generic's zero value, of type third) is a value of that type made by
// the library: a dispatch on it runs that type's method, closed. Before, the result was open (OutsideCode) and the
// dispatch left third.Log undecided.
func TestValueFlow_libraryResultOfAStatedType(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "libraryMadeType")
	s := vfAt(t, sites, model.ValueSiteDispatch, "Use:6")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"prodLogger.Log", "third.Log"}, s.Callees)
}

// TestValueFlow_libraryCallsAMethod: a library calls a method of a value it is handed (http's mux its handler's
// ServeHTTP, sort.Sort its data's Len, Less and Swap). What runs there is chosen by that value's type, never by the
// call's own receiver: register's Handle runs the ServeHTTP of the two handlers main registers, not epoch's, which
// nothing makes, and order's Sort the methods of byAge alone. The library passes the methods' arguments: what w is in
// gzip's ServeHTTP is code outside the repository's.
func TestValueFlow_libraryCallsAMethod(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "libraryCallsAMethod")
	h := vfAt(t, sites, model.ValueSiteDispatch, "register:21")
	require.Equal(t, []string{"gzip.ServeHTTP", "metrics.ServeHTTP"}, h.Callees)
	require.Equal(t, model.ReasonInvalid, h.Why)
	o := vfAt(t, sites, model.ValueSiteDispatch, "order:37")
	require.Equal(t, []string{"byAge.Len", "byAge.Less", "byAge.Swap"}, o.Callees)
	require.Equal(t, model.ReasonInvalid, o.Why)
	w := vfAt(t, sites, model.ValueSiteDispatch, "gzip.ServeHTTP:14")
	require.Equal(t, model.ReasonOutsideCode, w.Why)
}
