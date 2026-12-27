package gql

import (
	"fmt"
	"runtime"
	"testing"

	"github.com/stretchr/testify/require"
)

// TestHeldBytes_estimate: the bytes an answer is counted as holding (heldObjectBytes, heldFieldBytes, heldBytes)
// are within a quarter of what its objects hold on the heap, for objects of a few fields and of many.
func TestHeldBytes_estimate(t *testing.T) {
	for _, fields := range []int{2, 5, 12} {
		t.Run(fmt.Sprintf("%d fields", fields), func(t *testing.T) {
			const n = 20000
			keys := make([]string, fields)
			for i := range keys {
				keys[i] = fmt.Sprintf("field%d", i)
			}
			x := &executor{}
			var before, after runtime.MemStats
			runtime.GC()
			runtime.ReadMemStats(&before)
			outs := make([]*out, n)
			for i := range outs {
				o := &out{typ: "Function", name: map[string]string{}, vals: map[string]any{}}
				x.hold(heldObjectBytes)
				for j, k := range keys {
					var v any = fmt.Sprintf("example.com/m.F%d:%d", i, j)
					if j%3 == 1 {
						v = 1000 + i
					}
					o.set(k, k, v)
					x.hold(heldFieldBytes + heldBytes(v))
				}
				outs[i] = o
			}
			runtime.GC()
			runtime.ReadMemStats(&after)
			heap := int64(after.HeapAlloc) - int64(before.HeapAlloc) - int64(8*n) // less the slice of outs
			runtime.KeepAlive(outs)
			t.Logf("%d objects of %d fields: estimated %d bytes, heap %d (%.0f / %.0f per object)", n, fields, x.held, heap,
				float64(x.held)/n, float64(heap)/n)
			require.Greater(t, x.held, heap*3/4)
			require.Less(t, x.held, heap*5/4)
		})
	}
}
