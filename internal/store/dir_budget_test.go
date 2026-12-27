package store

import (
	"bytes"
	"context"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Past the process's mapping budget a blob is read onto the heap and reads the same: three blobs open at once
// under a budget of one more than the process holds (MCPJam inspector's call layer held 152,596 blobs, past the
// kernel's mapping limit). Not parallel: it sets the package's budget.
func TestDirOpen_pastTheMappingBudget(t *testing.T) {
	ctx := context.Background()
	saved := mapBudget
	budget := mappedBlobs.Load() + 1
	mapBudget = func() (int64, error) { return budget, nil }
	defer func() { mapBudget = saved }()
	d := leased(t, Dir{Root: t.TempDir()}, "p")
	data := sampleBlob(t)
	a := AddrOf(data)
	require.NoError(t, d.Put(ctx, "p", a, bytes.NewReader(data)))
	before, heapBefore := mappedBlobs.Load(), capacity.HeapHeld()
	var open []*Mapped
	for i := 0; i < 3; i++ {
		m, err := d.Open(ctx, "p", a)
		require.NoError(t, err)
		var body model.Body
		require.NoError(t, m.View(0, SecBody, &body))
		require.Equal(t, 1, len(body.Locals.Role), "blob %d", i)
		open = append(open, m)
	}
	require.NotNil(t, open[0].data, "the first is mapped")
	require.Nil(t, open[1].data, "past the budget a blob is read")
	require.Nil(t, open[2].data)
	require.Equal(t, before+1, mappedBlobs.Load())
	require.Equal(t, heapBefore+2*int64(len(data)), capacity.HeapHeld(), "the two blobs read onto the heap hold their bytes of the claim")
	for _, m := range open {
		require.NoError(t, m.Close())
	}
	require.Equal(t, before, mappedBlobs.Load(), "closing unmaps the mapped one")
	require.Equal(t, heapBefore, capacity.HeapHeld(), "closing releases the heap-read ones' charge")
}
