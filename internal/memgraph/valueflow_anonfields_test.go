package memgraph_test

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestValueFlow_anonStructFields: a function stored in a field of an anonymous struct (a test table's element) and
// read through a closure's capture runs that function (EF storeNoGapsChain's newTxn from `t.Run(name, func(t){
// storeNoGapsChain(..., tc.newTxn, ...) })`, sdRecreateLifecycle's recreate, cosmos-sdk pruneEmptyKeys' f from
// spec.srcFunc): link names no declaration for such a field, so the run gives it one place per struct type and name.
func TestValueFlow_anonStructFields(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "anonStructFields")
	for at, want := range map[string][]string{
		"store1:5": {"Legacy"},                       // a map table with positional fields, captured
		"store2:6": {"Legacy"},                       // a slice table captured by a t.Run closure
		"store3:7": {"TestSliceCapturedLocal.func1"}, // captured by a local closure
		"store4:8": {"Legacy"},                       // an anonymous struct held in a named type's field
	} {
		s := vfAt(t, sites, model.ValueSiteCall, at)
		require.Equal(t, model.ReasonInvalid, s.Why, at)
		require.Equal(t, want, s.Callees, at)
	}
}

// TestValueFlow_anonStructFieldsOpen: a value of the anonymous struct type reaching code outside the repository (a
// library call's operand: fmt.Println(c)) may have its field read there, and a field whose address is taken is
// written through a pointer the run does not follow: either place is Open, never closed over the writes it sees.
func TestValueFlow_anonStructFieldsOpen(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "anonStructFields")
	for _, at := range []string{"store5:9", "store6:10"} {
		s := vfAt(t, sites, model.ValueSiteCall, at)
		require.NotEqual(t, model.ReasonInvalid, s.Why, at)
	}
}
