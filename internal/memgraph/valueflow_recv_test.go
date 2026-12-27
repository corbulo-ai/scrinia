package memgraph_test

import (
	"slices"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestValueFlow_receiverTakesItsTypes: show's s.String() is reached by a B (main:26), a C (main:27) and an A converted
// to B (main:36). B.String's receiver takes the objects that run it: the B and the converted A, never the C, which
// runs C.String. B.String hands its receiver to name, so name's n.Name() is reached by those two alone, and runs
// B.Name (open: B.String's receiver may be handed by code outside the repository too). The converted A is B's only after its conversion, whenever it reaches show (the order test runs this fixture
// in other orders).
func TestValueFlow_receiverTakesItsTypes(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "receiverTakesItsTypes")
	s := vfAt(t, sites, model.ValueSiteDispatch, "show:23")
	require.Equal(t, []string{"B.String", "C.String"}, s.Callees)
	s = vfAt(t, sites, model.ValueSiteDispatch, "name:19")
	require.Equal(t, []string{"B.Name"}, s.Callees)
	require.Equal(t, []string{"main:26", "main:28"}, s.Makes, "the B and the A converted to B, never the C")
}

// TestValueFlow_receiverReturnedByHub: one and two call Set on the one package variable shared (a dispatch hub of two
// calls on one receiver var), and Set returns its receiver as entered: each call's result is its own receiver, the B
// main stores in shared (main:21), so each Build call runs B.Build on that object. A hub binding its candidates
// by receiver type still states each call's own receiver var, which its results and argument rows read.
func TestValueFlow_receiverReturnedByHub(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "receiverReturnedByHub")
	for _, at := range []string{"one:16", "two:18"} {
		var build *memgraph.ValueFlowSite
		for i, s := range sites {
			if s.At == at && s.Kind == model.ValueSiteDispatch && slices.Contains(s.Callees, "B.Build") {
				build = &sites[i]
			}
		}
		require.NotNil(t, build, "%s: a call running B.Build among %v", at, sites)
		require.Equal(t, []string{"main:21"}, build.Makes, at)
	}
}
