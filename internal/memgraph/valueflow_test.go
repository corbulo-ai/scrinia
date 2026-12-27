package memgraph_test

import (
	"context"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// vfArchive runs the value-flow run on fixture testdata/value-flow/<name>.txtar and names its sites.
func vfArchive(t *testing.T, name string) []memgraph.ValueFlowSite {
	t.Helper()
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "value-flow", name+".txtar"))
	ctx := context.Background()
	r, _, err := h.Graph.ValueFlowRun(ctx)
	require.NoError(t, err)
	sites, err := memgraph.ValueFlowSites(ctx, h.Graph, r)
	require.NoError(t, err)
	return sites
}

// vfAt is the one site of kind k at "<callable>:<line>" at.
func vfAt(t *testing.T, sites []memgraph.ValueFlowSite, k model.ValueSiteKind, at string) memgraph.ValueFlowSite {
	t.Helper()
	var found []memgraph.ValueFlowSite
	var all []string
	for _, s := range sites {
		all = append(all, s.At+" "+s.Kind.String())
		if s.Kind == k && s.At == at {
			found = append(found, s)
		}
	}
	require.Len(t, found, 1, "one %v site at %s among %v", k, at, all)
	return found[0]
}

// TestValueFlow_conversionChangesMethods: a value conversion to another named type makes the object run the target
// type's methods (pgx QueryRow().Scan: (*connRow)(rows.(*baseRows)) runs connRow.Scan). The origin set names the
// allocation through the conversion, so the object is of both types (sound, not exact).
func TestValueFlow_conversionChangesMethods(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "conversionChangesMethods")
	s := vfAt(t, sites, model.ValueSiteDispatch, "use:23")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Contains(t, s.Callees, "connRow.Scan")
}

// TestValueFlow_assertedCapture: a value asserted to an interface (comma-ok) and captured by a closure runs the
// asserted value's methods (pgx connect.func1's connectTracer.TraceConnectEnd).
func TestValueFlow_assertedCapture(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "assertedCapture")
	s := vfAt(t, sites, model.ValueSiteDispatch, "connect.func1:13")
	require.Contains(t, s.Callees, "tracer.End")
}

// TestValueFlow_openReceiverBindsEveryCandidate: a dispatch call whose receiver is not known (read from a variadic's
// elements) may run every candidate, so what it passes reaches each (pgx mapRowScanner.ScanRow).
func TestValueFlow_openReceiverBindsEveryCandidate(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "openReceiverBindsEveryCandidate")
	s := vfAt(t, sites, model.ValueSiteCall, "ms.ScanRow:7")
	require.Contains(t, s.Callees, "hello")
}

// TestValueFlow_openReceiverResultOpen: a dispatch call whose receiver is not known may run a library type's method,
// so its result is not known (pgx PgConn.CancelRequest's serverAddr.Network()).
func TestValueFlow_openReceiverResultOpen(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "openReceiverResultOpen")
	s := vfAt(t, sites, model.ValueSiteDispatch, "Cancel:16")
	require.NotEqual(t, model.ReasonInvalid, s.Why)
}

// TestValueFlow_openCalleeResultOpen: a call through a function value not known (read from a slice's elements) may run
// code outside the repository, so its result is not known (pgx Map.planEncode's wrapperPlan.SetNext).
func TestValueFlow_openCalleeResultOpen(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "openCalleeResultOpen")
	s := vfAt(t, sites, model.ValueSiteDispatch, "Map.Plan:14")
	require.NotEqual(t, model.ReasonInvalid, s.Why)
}

// TestValueFlow_promotedLibraryMethodOpen: an object whose type gets a library interface's method by embedding a
// library value runs that value's method, which no repository candidate states: open (pgx sslcertmode conn.Write).
func TestValueFlow_promotedLibraryMethodOpen(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "promotedLibraryMethodOpen")
	s := vfAt(t, sites, model.ValueSiteDispatch, "Use:12")
	require.NotEqual(t, model.ReasonInvalid, s.Why)
}

// TestValueFlow_rangeOverFunction: a range over a function hands what the iterator's yield calls pass to the loop's
// targets (erigon UDPv4.loop's `for p, el := range iterList[*replyMatcher](plist)`).
func TestValueFlow_rangeOverFunction(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "rangeOverFunction")
	s := vfAt(t, sites, model.ValueSiteCall, "loop:19")
	require.Contains(t, s.Callees, "hello")
}

// TestValueFlow_fieldOfLiteral: an interface field set by a composite literal runs what the literal stores (a field
// write stores its value C).
func TestValueFlow_fieldOfLiteral(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "fieldOfLiteral")
	s := vfAt(t, sites, model.ValueSiteDispatch, "pr.Close:11")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"r1.Close"}, s.Callees)
}

// TestValueFlow_exportedParamOpen: a parameter of an exported interface type of a function code outside the
// repository calls holds what that code passes: open.
func TestValueFlow_exportedParamOpen(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "exportedParamOpen")
	s := vfAt(t, sites, model.ValueSiteDispatch, "Use:9")
	require.NotEqual(t, model.ReasonInvalid, s.Why)
}

// TestValueFlow_callbackOfRepositoryOnly: a closure handed only to repository code is called only there: its
// parameters hold what that code passes, so a call through one of them is closed and exact. Handed to a library call
// too, it escapes: its parameters are open.
func TestValueFlow_callbackOfRepositoryOnly(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "callbackOfRepositoryOnly")
	s := vfAt(t, sites, model.ValueSiteCall, "main.func1:14")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Equal(t, []string{"hello"}, s.Callees)
}

// TestValueFlow_closureEscapesToLibrary: a closure a library call keeps may be called by code outside the repository
// with any argument: its parameters are open.
func TestValueFlow_closureEscapesToLibrary(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "closureEscapesToLibrary")
	s := vfAt(t, sites, model.ValueSiteDispatch, "main.func1:13")
	require.NotEqual(t, model.ReasonInvalid, s.Why, "x is what the library's caller passes")
}

// TestValueFlow_closedSitesNameSomething: on every fixture program, a site the run closes names a creation or runs a
// callable unless its value is only nil: no row the run does not decide is closed.
func TestValueFlow_closedSitesNameSomething(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "closedSitesNameSomething")
	for _, s := range sites {
		if s.Why != model.ReasonInvalid || strings.HasPrefix(s.At, "main:") {
			continue
		}
		require.False(t, len(s.Makes) == 0 && len(s.Callees) == 0, "closed with nothing: %+v", s)
	}
	require.True(t, slices.ContainsFunc(sites, func(s memgraph.ValueFlowSite) bool { return s.Kind == model.ValueSiteChannel }))
}

// TestValueFlow_localClosureCalls: a call through a local variable holding a closure made in the function (derive
// across resolves it inside the function, ResolveLocal: no FlagIndirect) runs that closure: its result is what the
// closure returns and its arguments reach the closure's parameters, never code outside the repository (erigon
// runProfileAndExecute's `_, cleanup := newExecutor(); cleanup()`).
func TestValueFlow_localClosureCalls(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "localClosureCalls")
	for at, want := range map[string][]string{
		"run:12":       {"run.func2"},    // cleanup(): the closure newExecutor() returns
		"run.func3:13": {"bye"},          // g(): what k(bye) passes
		"run:19":       {"bye", "hello"}, // f(): either function value
	} {
		s := vfAt(t, sites, model.ValueSiteCall, at)
		require.Equal(t, model.ReasonInvalid, s.Why, at)
		require.Equal(t, want, s.Callees, at)
	}
}

// TestValueFlow_identityResults: a callable whose result is its parameter as entered hands each call the argument
// that call passes, never another call's (one level of context): identity(a)() runs a alone, identity(b)() b alone.
// What the result holds besides the parameter (pick's z) reaches every call; a parameter reassigned before it is
// returned (keep's f = b) is no longer the argument.
func TestValueFlow_identityResults(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "identityResults")
	for at, want := range map[string][]string{
		"main:24": {"a"},
		"main:25": {"b"},
		"main:26": {"a", "z"},
		"main:27": {"b"},
		"main:31": {"a"}, // through a function value bound to identity
		"main:33": {"b"},
	} {
		s := vfAt(t, sites, model.ValueSiteCall, at)
		require.Equal(t, model.ReasonInvalid, s.Why, at)
		require.Equal(t, want, s.Callees, at)
	}
}

// TestValueFlow_dispatchWithNoCandidate: a dispatch call through an interface no repository type implements is a
// site of its own: its receiver only nil (check's one caller passes nil) closes it with nothing run (the call
// panics); a receiver from outside the repository (Use is exported: its parameter is outside code's) leaves it open.
// Before, such a call was no site: its call ran code outside the repository whatever its receiver.
func TestValueFlow_dispatchWithNoCandidate(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "nilReceiverNoCandidate")
	s := vfAt(t, sites, model.ValueSiteDispatch, "check:6")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Empty(t, s.Callees)
	require.Empty(t, s.Makes)
	require.NotEqual(t, model.ReasonInvalid, vfAt(t, sites, model.ValueSiteDispatch, "pass:14").Why)
}

// TestValueFlow_dispatchOnAnUncheckedTypeIsOpen: a dispatch whose call row rests on a type the language does not check
// (TypeScript: a: Acc is any object of Acc's shape, the call row Open, UncheckedType) is open, whatever its dispatch
// node's candidate set: a receiver from outside the repository may be any object. Before, an open receiver at a
// closed node closed the site on Acc.add.
func TestValueFlow_dispatchOnAnUncheckedTypeIsOpen(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "uncheckedDispatch")
	s := vfAt(t, sites, model.ValueSiteDispatch, "run:5")
	require.Equal(t, model.ReasonUncheckedType, s.Why)
}

// TestValueFlow_closedNodeDecidesAnOpenRow: a dispatch whose receiver is not known (state.Run's channel is its
// caller's, code outside the repository's) at a node no outside code implements (ev's one method is unexported) runs
// one of the node's stored candidates, a.process or b.process: closed on both, whatever the open call row (generic
// receivers: OpenDispatch) says of the node's implementers. Only a row resting on a type the language does not check
// opens it (TestValueFlow_dispatchOnAnUncheckedTypeIsOpen). Before, any open row opened it (ca4's
// outcomeGenerationState.run).
func TestValueFlow_closedNodeDecidesAnOpenRow(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "closedNodeOpenRow")
	s := vfAt(t, sites, model.ValueSiteDispatch, "state.Run:17")
	require.Equal(t, model.ReasonInvalid, s.Why)
	require.Len(t, s.Callees, 2)
}
