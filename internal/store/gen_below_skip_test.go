package store

import (
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// TestCheckSkips: a below record's def-use edges are read only when their columns agree, name the record's
// nodes in (node, op) order and end at a memory node of a kind.
func TestCheckSkips(t *testing.T) {
	t.Parallel()
	ok := func() *model.BelowRecord {
		return &model.BelowRecord{SkipNode: []uint32{0, 0, 2}, SkipOp: []uint32{3, 7, 1},
			SkipKind: []model.MemNodeKind{model.MemEntry, model.MemDef, model.MemMerge}, SkipRef: []uint32{0, 3, 0},
			SpawnKind: []model.MemNodeKind{model.MemEntry, model.MemDef, model.MemDef}, SpawnRef: []uint32{0, 3, 0}}
	}
	require.NoError(t, checkSkips(ok(), 3))
	short := ok()
	short.SpawnRef = short.SpawnRef[:2]
	require.Error(t, checkSkips(short, 3), "columns differ")
	require.Error(t, checkSkips(ok(), 2), "a node outside the record")
	unordered := ok()
	unordered.SkipOp[1] = 3
	require.Error(t, checkSkips(unordered, 3), "two rows of one (node, op)")
	noKind := ok()
	noKind.SpawnKind[2] = model.MemInvalid
	require.Error(t, checkSkips(noKind, 3), "an end of no kind")
}
