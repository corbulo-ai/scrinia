package memgraph_test

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
)

// TestValueFlow_escapeReasons: a callable that escapes carries the reason of where its value went, as the break
// there states it: stored through a pointer the run does not follow (NoPointsTo); handed
// to a dispatch whose receiver outside code gives (the reason of the call's open candidate set: OutsideCode, its
// implementers outside the repository); kept by a library call
// (OutsideCode); handed to a module not in the checkout (MissingDependency).
func TestValueFlow_escapeReasons(t *testing.T) {
	t.Parallel()
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "value-flow", "escapeReasons.txtar"))
	got, err := memgraph.ValueFlowEscapeReasons(context.Background(), h.Graph)
	require.NoError(t, err)
	require.Equal(t, []string{"a NoPointsTo", "b OutsideCode", "c OutsideCode", "viaExternal.func1 MissingDependency"}, got)
}

// TestValueFlow_escapeToMissingModule: a function value handed to a call into a module not in the checkout (main's
// ext.Run(cb), go.mod requiring example.com/ext) escapes: code outside the repository may call cb.
func TestValueFlow_escapeToMissingModule(t *testing.T) {
	t.Parallel()
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "value-flow", "escapeToMissingModule.txtar"))
	got, err := memgraph.ValueFlowEscapeReasons(context.Background(), h.Graph)
	require.NoError(t, err)
	require.Equal(t, []string{"cb MissingDependency"}, got)
}

// TestValueFlow_calleeIsNotHanded: use's g.get()() calls what impl.get returns (a); the dispatch's receiver is not
// known (use has no caller), so the call through its result may run code outside the repository, which gets the
// call's arguments, never the value called: a does not escape. Control: c is stored into the exported Sink.
func TestValueFlow_calleeIsNotHanded(t *testing.T) {
	t.Parallel()
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "value-flow", "calleeIsNotHanded.txtar"))
	got, err := memgraph.ValueFlowEscapeReasons(context.Background(), h.Graph)
	require.NoError(t, err)
	require.Equal(t, []string{"c NoPointsTo"}, got)
}

// TestValueFlow_openReceiverClosedNode: useA has no caller, so the receiver of r.run(a) is not known; runner is
// unexported and impl its one implementer, so the call runs impl.run alone, never code outside the repository: a does
// not escape. b goes to apply's g, which only twice is. c is handed to the exported Runner's Run, which outside
// implementers may receive: it escapes.
func TestValueFlow_openReceiverClosedNode(t *testing.T) {
	t.Parallel()
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "value-flow", "openReceiverClosedNode.txtar"))
	got, err := memgraph.ValueFlowEscapeReasons(context.Background(), h.Graph)
	require.NoError(t, err)
	require.Equal(t, []string{"c OutsideCode"}, got)
}

// TestValueFlow_initializedExportedVariable: `var Hook = mk` stores mk where code outside the repository reads it
// (Hook is exported): mk escapes, and so does d, which mk returns to that code; f, written to the exported Late by an
// assignment, escapes the same way.
func TestValueFlow_initializedExportedVariable(t *testing.T) {
	t.Parallel()
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "value-flow", "initializedExportedVariable.txtar"))
	got, err := memgraph.ValueFlowEscapeReasons(context.Background(), h.Graph)
	require.NoError(t, err)
	require.Equal(t, []string{"d NoPointsTo", "f NoPointsTo", "mk NoPointsTo"}, got)
}
