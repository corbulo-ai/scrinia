package memgraph_test

import (
	"context"
	"path/filepath"
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestValueFlow_sliceOfFuncs: a function stored in a slice (a literal's element, an append, an element write) and
// called from it in another function runs what the slice's creation holds: one abstract place per creation of the
// slice (its literal, its make, its append), never per index. A slice made elsewhere holding another function does
// not connect.
func TestValueFlow_sliceOfFuncs(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "sliceOfFuncs")
	for _, at := range []string{"runAll:11", "first:16"} {
		s := vfAt(t, sites, model.ValueSiteCall, at)
		require.Equal(t, model.ReasonInvalid, s.Why, at)
		require.Equal(t, []string{"a", "b"}, s.Callees, at)
	}
	s := vfAt(t, sites, model.ValueSiteCall, "first2:30")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"c"}, s.Callees)
}

// TestValueFlow_mapOfHandlers: handlers stored in a map held by a field and dispatched on (or called) after a map
// read or a range over the map run exactly what was stored; a type of the interface no map holds is no candidate.
func TestValueFlow_mapOfHandlers(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "mapOfHandlers")
	s := vfAt(t, sites, model.ValueSiteDispatch, "router.dispatch:34")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"h1.serve", "h2.serve"}, s.Callees)
	s = vfAt(t, sites, model.ValueSiteCall, "router.dispatch:37")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"hello"}, s.Callees)
}

// TestValueFlow_chanOfFuncs: functions sent on a channel and received in another function (a range over the channel,
// a receive) run what the channel's make was sent; channels are told apart by their makes.
func TestValueFlow_chanOfFuncs(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "chanOfFuncs")
	s := vfAt(t, sites, model.ValueSiteCall, "worker:11")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"a", "b"}, s.Callees)
	s = vfAt(t, sites, model.ValueSiteCall, "worker:14")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"c"}, s.Callees)
}

// TestValueFlow_chanOfChan: a channel sent on a channel and used after the receive (chan origins: a reply channel
// handed over a request channel) is the reply channel's make, and no other.
func TestValueFlow_chanOfChan(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "chanOfChan")
	s := vfAt(t, sites, model.ValueSiteChannel, "serve:5")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"main:12"}, s.Makes)
}

// TestValueFlow_containerFromOutside: a container code outside the repository made (a parameter outside code passes,
// a library call's channel), or one handed to a library that keeps it, holds what that code puts in it: open.
func TestValueFlow_containerFromOutside(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "containerFromOutside")
	for _, at := range []string{"Run:13", "use:32"} {
		require.NotEqual(t, model.ReasonInvalid, vfAt(t, sites, model.ValueSiteCall, at).Why, at)
	}
	require.NotEqual(t, model.ReasonInvalid, vfAt(t, sites, model.ValueSiteChannel, "Wait:19").Why)
}

// TestValueFlow_elementAddressed: an element written through its address is a write the run does not follow: the
// container's elements are Open, never closed without it. A copy hands the source's elements to the destination.
func TestValueFlow_elementAddressed(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "elementAddressed")
	s := vfAt(t, sites, model.ValueSiteCall, "viaAddr:8")
	require.True(t, s.Why != model.ReasonInvalid || slices.Contains(s.Callees, "d"), "%+v", s)
	s = vfAt(t, sites, model.ValueSiteCall, "viaCopy:12")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"a"}, s.Callees)
}

// TestValueFlow_testTable: a function stored in a field of a test table's struct element and passed from the range's
// copy runs that function (EF storeNoGapsChain's newTxn(nonce) from tc.newTxn): the element's struct, an aggregate
// held in place, is no function value, so it adds no callee and no unknown.
func TestValueFlow_testTable(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "testTable")
	s := vfAt(t, sites, model.ValueSiteCall, "store:6")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"Legacy"}, s.Callees)
}

// TestValueFlow_conversionOfItsType: a value conversion gives its type only to objects of its operand's type. An
// object of another type in the operand's set (both passed through one function returning any) is not converted: a
// call on it runs its own type's method alone.
func TestValueFlow_conversionOfItsType(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "conversionOfItsType")
	s := vfAt(t, sites, model.ValueSiteDispatch, "main:25")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"X.M"}, s.Callees)
}

// TestValueFlow_conversionFromTypeParameter: a conversion whose operand is of a type parameter converts whatever object
// reaches it: the object then runs the target type's method too.
func TestValueFlow_conversionFromTypeParameter(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "conversionOfItsType")
	s := vfAt(t, sites, model.ValueSiteDispatch, "useGeneric:17")
	require.Contains(t, s.Callees, "D.M")
}

// TestValueFlow_conversionOfFunctionValue: a function value converted to a named function type with methods runs
// that type's methods (cosmos-sdk's IteratorFunc(func...)), also when another conversion gave it another named
// function type first.
func TestValueFlow_conversionOfFunctionValue(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "conversionOfItsType")
	require.Contains(t, vfAt(t, sites, model.ValueSiteDispatch, "useFunc:20").Callees, "RunFunc.Run")
	require.Contains(t, vfAt(t, sites, model.ValueSiteDispatch, "useFunc:22").Callees, "IterFunc.Close")
}

// TestValueFlow_chanClosesAndEscapes: a close is a channel site naming the makes it may close (a field's, through the
// object; a parameter's, through the call that passes it), and a make handed to code outside the repository
// (signal.Notify keeps the channel and sends on it) is a channel escape; a make no outside code receives is none.
func TestValueFlow_chanClosesAndEscapes(t *testing.T) {
	t.Parallel()
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "value-flow", "chanCloseEscape.txtar"))
	ctx := context.Background()
	r, _, err := h.Graph.ValueFlowRun(ctx)
	require.NoError(t, err)
	sites, err := memgraph.ValueFlowSites(ctx, h.Graph, r)
	require.NoError(t, err)
	s := vfAt(t, sites, model.ValueSiteChannel, "client.shutdown:17")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"newClient:14"}, s.Makes)
	s = vfAt(t, sites, model.ValueSiteChannel, "finish:21")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"run:24"}, s.Makes)
	esc, err := memgraph.ValueFlowChanEscapes(ctx, h.Graph, r)
	require.NoError(t, err)
	require.Len(t, esc, 1, "%v", esc)
	require.Contains(t, esc[0], "newClient:14 ")
}
