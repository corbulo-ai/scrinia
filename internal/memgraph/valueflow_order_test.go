package memgraph_test

import (
	"context"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/heldfixture"
	"github.com/corbulo-ai/scrinia/internal/memgraph"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestValueFlow_conversionAfterArrival: an object allocated of A (no String) and converted to B (String) reaches two
// calls of fmt.Stringer.String, a node code outside the repository implements. It is of both types and B's String is
// stored, so both calls run B.String, closed, whether the object reached a call before or after its conversion gave
// it B (the call used to be judged at arrival, on the types the object had then, and opened when it came first;
// TestValueFlow_recordIndependentOfOrder runs this fixture in other orders).
func TestValueFlow_conversionAfterArrival(t *testing.T) {
	t.Parallel()
	sites := vfArchive(t, "conversionAfterArrival")
	for _, at := range []string{"show:13", "early:15"} {
		s := vfAt(t, sites, model.ValueSiteDispatch, at)
		require.Equal(t, model.ReasonInvalid, s.Why, at)
		require.Equal(t, []string{"B.String"}, s.Callees, at)
	}
}

// vfOrder is one delivery order: the order the callables' constraints are added in (nil: node order) and the
// worklist index the solver takes next, of n (nil: the last).
type vfOrder struct {
	callables    func(nodes []uint32) []uint32
	pick         func(n int) int
	rowsReversed bool // the argument bindings met last first
}

// vfOrders are the delivery orders TestValueFlow_recordIndependentOfOrder runs the run in: each makes a fresh order.
// Another order dimension is one more entry.
var vfOrders = map[string]func() vfOrder{
	"first-first": func() vfOrder { return vfOrder{pick: func(int) int { return 0 }} },
	"shuffled-0":  func() vfOrder { return vfOrder{pick: vfShuffled(0)} },
	"shuffled-1":  func() vfOrder { return vfOrder{pick: vfShuffled(1)} },
	"shuffled-2":  func() vfOrder { return vfOrder{pick: vfShuffled(2)} },
	"shuffled-3":  func() vfOrder { return vfOrder{pick: vfShuffled(3)} },
	// the callables' constraints added in another order: which reason reaches a var, a site or a callable first
	// changes, and each keeps the least (reasonBefore), whichever came first
	"callables-reversed":             func() vfOrder { return vfOrder{callables: vfReversed} },
	"callables-reversed-first-first": func() vfOrder { return vfOrder{callables: vfReversed, pick: func(int) int { return 0 }} },
	"callables-shuffled-0":           func() vfOrder { return vfOrder{callables: vfPermuted(0), pick: vfShuffled(0)} },
	// one site's several bindings of one parameter (candidate arguments after a spread or a keyword) met in the other
	// order: the argument row states them all, never the one met first
	"rows-reversed": func() vfOrder { return vfOrder{rowsReversed: true} },
}

// vfReversed is nodes last first.
func vfReversed(nodes []uint32) []uint32 {
	out := slices.Clone(nodes)
	slices.Reverse(out)
	return out
}

// vfPermuted permutes nodes by vfShuffled(seed): an arbitrary order, the same in every run.
func vfPermuted(seed uint64) func(nodes []uint32) []uint32 {
	return func(nodes []uint32) []uint32 {
		out := slices.Clone(nodes)
		next := vfShuffled(seed)
		for i := len(out) - 1; i > 0; i-- {
			j := next(i + 1)
			out[i], out[j] = out[j], out[i]
		}
		return out
	}
}

// vfShuffled picks by a fixed xorshift sequence from seed: an arbitrary order, the same in every run.
func vfShuffled(seed uint64) func(int) int {
	x := seed*0x9e3779b97f4a7c15 + 1
	return func(n int) int {
		x ^= x << 13
		x ^= x >> 7
		x ^= x << 17
		return int(x % uint64(n))
	}
}

// TestValueFlow_recordIndependentOfOrder: on every value-flow fixture the record is the same whatever order the run
// delivers its facts in: its own order (node order, worklist last-first) and each of vfOrders.
func TestValueFlow_recordIndependentOfOrder(t *testing.T) {
	t.Parallel()
	ents, err := os.ReadDir(filepath.Join("testdata", "value-flow"))
	require.NoError(t, err)
	ctx := context.Background()
	for _, e := range ents {
		name := strings.TrimSuffix(e.Name(), ".txtar")
		t.Run(name, func(t *testing.T) {
			t.Parallel()
			h, _ := heldfixture.HoldArchive(t, filepath.Join("testdata", "value-flow", e.Name()))
			want, err := memgraph.ValueFlowRecordOrdered(ctx, h.Graph, nil, nil, false)
			require.NoError(t, err)
			for order, mk := range vfOrders {
				o := mk()
				got, err := memgraph.ValueFlowRecordOrdered(ctx, h.Graph, o.callables, o.pick, o.rowsReversed)
				require.NoError(t, err)
				require.Equal(t, want, got, order)
			}
		})
	}
}
