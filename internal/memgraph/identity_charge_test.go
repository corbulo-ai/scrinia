package memgraph

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestIdentityTables_chargeIsTheirLiveHeap: what a run's identity tables hold (object types by node, entered objects
// by their types' key: objects.go) is charged with its
// tabulation's tables (tabTables), within 0.95 to 1.2 of the live heap (measured 1.00 and 1.01) they add over tens of thousands of entries.
// Before, they were not charged: a stored-candidates question's run held them beside its charge.
func TestIdentityTables_chargeIsTheirLiveHeap(t *testing.T) {
	for _, n := range []int{20_000, 100_000} {
		r := &run{}
		base := liveAfterGC()
		r.objTyped = map[uint32][]model.KeyHash{}
		r.enteredIdx = map[string]uint32{}
		for i := range n {
			ts3 := []model.KeyHash{{3, byte(i), byte(i >> 8), byte(i >> 16)}}
			r.objTyped[uint32(i)] = ts3
			r.idTypes += int64(cap(ts3)) * int64(len(model.KeyHash{}))
			k := typesKey(ts3)
			r.enteredIdx[k] = uint32(len(r.enteredTypes))
			r.enteredTypes = append(r.enteredTypes, ts3)
			r.idTypes += int64(len(k))
		}
		live := liveAfterGC() - base
		charged := identityTables(r)
		t.Logf("n=%d: charged %d, live %d (%.2f)", n, charged, live, float64(charged)/float64(live))
		require.GreaterOrEqual(t, float64(charged), 0.95*float64(live))
		require.LessOrEqual(t, float64(charged), 1.2*float64(live))
		require.Equal(t, tabTables(&run{})-identityTables(&run{}), tabTables(r)-charged, "tabTables counts them")
	}
}
