package store

import (
	"encoding/binary"
	"reflect"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A section's head holds one bit per column and a row count only for the columns that have rows: a table set with
// no rows is its column count, its bitmap and its scalars, and a column marked as having rows with a count of
// zero, or a head cut short, is corrupt.
func TestSectionHeadCountsOnlyColumnsWithRows(t *testing.T) {
	p, err := planOf(reflect.TypeOf(model.AcrossFacts{}))
	require.NoError(t, err)
	empty, err := EncodeSection(nil, &model.AcrossFacts{})
	require.NoError(t, err)
	require.Len(t, empty, 4+bitmapBytes(p.cols)+int(p.scalars), "no row count is stored for a column without rows")

	x := &model.AcrossFacts{}
	x.Gaps.Op = []model.OpIx{3, 9}
	x.Gaps.Reason = []model.Reason{model.ReasonOutsideCode, model.ReasonRuntime}
	x.Gaps.Callee = []model.KeyHash{{1}, {2}}
	b, err := EncodeSection(nil, x)
	require.NoError(t, err)
	var got model.AcrossFacts
	require.NoError(t, ViewSection(b, &got))
	require.Equal(t, x.Gaps, got.Gaps)
	require.Empty(t, got.Origins.Op)
	rows, head, err := sectionRows(p, b)
	require.NoError(t, err)
	with := 0
	for _, n := range rows {
		if n > 0 {
			with++
		}
	}
	require.Equal(t, 3, with)
	require.Equal(t, uint64(4+bitmapBytes(p.cols)+4*3), head)

	zero := append([]byte(nil), b...)
	binary.LittleEndian.PutUint32(zero[4+bitmapBytes(p.cols):], 0) // the first counted column counts no rows
	require.ErrorIs(t, ViewSection(zero, &got), ErrCorrupt)
	require.ErrorIs(t, ViewSection(b[:4+bitmapBytes(p.cols)+2], &got), ErrCorrupt)
}
