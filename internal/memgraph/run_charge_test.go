package memgraph

import (
	"fmt"
	"math"
	"runtime"
	"runtime/metrics"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/testexec"
)

// liveAfterGC is the bytes of the heap's objects after a collection.
func liveAfterGC() int64 {
	runtime.GC()
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	return int64(s[0].Value.Uint64())
}

// leastLive is the smallest of several live readings: what else the process holds at a moment only adds to one.
func leastLive() int64 {
	least := liveAfterGC()
	for range 2 {
		least = min(least, liveAfterGC())
	}
	return least
}

// TestHeapBytes_isTheLiveHeap: what heapBytes states a run's tables hold (mapBytes, allocBytes) is the live heap
// they add (the least of five of each shape: a reading carries what else the process holds), within 0.95 to 1.2 times (measured 0.98 to 1.14: a string shared by many entries is counted at each), for the shapes the runs charge (a portion's maps of small slices and flags, sets
// of names, a table of strings), from tens of thousands of entries to hundreds of thousands (fewer leave the reading in the noise of the heap). Before, a map was charged at
// the power of two of its slots at or above n·8/7 times its key's and value's sizes unaligned, no table's
// allocation rounded to its size class and no slice to its: 0.79 of the live heap of a persist run's portions at
// 20,000 callables.
func TestHeapBytes_isTheLiveHeap(t *testing.T) {
	// the live readings are the process's heap, so no other test may run in its process: among the package's parallel
	// tests their allocations moved a reading (sets n=20000 read 1.21 in a gate)
	if testexec.RanAlone(t) {
		return
	}
	shapes := map[string]func(n int) any{
		"portion": func(n int) any {
			own := &persistOwn{calls: map[uint32][]storeCall{}, others: map[uint32][]model.OpIx{}, chains: map[uint32]bool{}, kv: map[uint32]bool{}}
			for i := range n {
				c := uint32(i * 7)
				var os []model.OpIx
				for j := range i % 5 {
					os = append(os, model.OpIx(j))
				}
				own.others[c], own.chains[c], own.kv[c] = os, i%3 == 0, false
				if i%10 == 0 {
					own.calls[c] = append(own.calls[c], storeCall{params: []paramRef{{1, 2}}})
				}
			}
			return own
		},
		"sets": func(n int) any {
			var sets []*nameSet
			for i := range n / 50 {
				s := &nameSet{m: map[uint32]bool{}}
				for j := range 1 + i%97 {
					s.m[uint32(j)] = true
				}
				sets = append(sets, s)
			}
			return sets
		},
		"texts": func(n int) any {
			m := map[uint32][]string{}
			for i := range n {
				m[uint32(i)] = []string{fmt.Sprintf("operand %d is argument %d", i, i%7), "the receiver"}
			}
			return m
		},
	}
	for name, mk := range shapes {
		for _, n := range []int{20000, 50000, 200000} {
			live, stated := int64(math.MaxInt64), int64(0)
			for range 5 {
				before := leastLive()
				v := mk(n)
				live = min(live, leastLive()-before)
				stated = heapBytes(v)
				runtime.KeepAlive(v)
			}
			t.Logf("%s n=%d: stated %d, live %d (%.2f)", name, n, stated, live, float64(stated)/float64(live))
			require.GreaterOrEqual(t, float64(stated), 0.95*float64(live), "%s n=%d: stated %d, live %d", name, n, stated, live)
			require.LessOrEqual(t, float64(stated), 1.2*float64(live), "%s n=%d: stated %d, live %d", name, n, stated, live)
		}
	}
}
