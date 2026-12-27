package memgraph_test

import (
	"context"
	"fmt"
	"path/filepath"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
)

// TestValueFlowGrowsWithTheReassignments: n conditional assignments of a string or a number from itself. The
// read after the k-th one is reached by all k: what it can be is stated by its k definitions, not by a list copied from
// each, which doubled with every one of them. The same for a slice appended to under a condition: the constructors of
// gnostic's OpenAPIv2, vendored by coredns, collect their errors so, dozens of times in one function (220 GB, of which
// 121 MB was charged). There every append is a container of its own that holds what all before it hold, k of them at
// the k-th: that may grow fourfold where the assignments double.
// Every shape at every size is a function of one fixture, which is indexed once; the run is asked for one function at
// a time, less what it allocates for none. Allocations are what grew and no step counted it, so they are measured; the
// test is not parallel, since the allocations of others are counted too.
func TestValueFlowGrowsWithTheReassignments(t *testing.T) {
	sizes := []int{5, 10, 20}
	h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "value-flow-growth", "reassigned.txtar"))
	ctx := context.Background()
	allocated := func(callables ...uint32) uint64 {
		var before, after runtime.MemStats
		runtime.ReadMemStats(&before)
		_, err := memgraph.ValueFlowRecordOrdered(ctx, h.Graph, func([]uint32) []uint32 { return callables }, nil, false)
		runtime.ReadMemStats(&after)
		require.NoError(t, err)
		return after.TotalAlloc - before.TotalAlloc
	}
	allocated([]uint32{}...) // what the graph makes once and keeps
	none := allocated([]uint32{}...)
	for shape, most := range map[string]float64{"cut": 2.5, "number": 2.5, "crosswise": 2.5, "collected": 4, "looped": 2.5} {
		t.Run(shape, func(t *testing.T) {
			bytes := make([]float64, len(sizes))
			for k, n := range sizes {
				c, err := memgraph.CallableNamed(ctx, h.Graph, fmt.Sprint(shape, n))
				require.NoError(t, err)
				allocated(c) // what is made once per function read
				bytes[k] = float64(allocated(c)) - float64(none)
			}
			t.Logf("bytes %v at %v assignments, %d for no function", bytes, sizes, none)
			require.Positive(t, bytes[0])
			for k := 1; k < len(sizes); k++ {
				require.LessOrEqual(t, bytes[k], most*bytes[k-1], "bytes %v at %v assignments", bytes, sizes)
			}
		})
	}
}
