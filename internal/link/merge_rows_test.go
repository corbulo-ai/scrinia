package link

import (
	"fmt"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A range's digest is read from the portion's cumulative digests (two entries, no row read): it equals the sum of its
// rows' digests, is unchanged by an edit of a row outside the range and changes with an edit inside it.
func TestRangeDigest(t *testing.T) {
	t.Parallel()
	keys := &model.IndexKeys{}
	for i := 0; i < 64; i++ {
		keys.Key, keys.Kind = append(keys.Key, digest([]byte(fmt.Sprint(i)))), append(keys.Kind, model.IndexCallee)
	}
	sortKeys(keys.Key)
	view := func(k *model.IndexKeys) *portionView {
		v := &portionView{keys: k}
		v.digests = &model.PortionDigests{Index: cumulative(v, structIndex)}
		return v
	}
	v := view(keys)
	lo, hi := 10, 40
	var sum model.KeyHash
	for i := lo; i < hi; i++ {
		sum = laneAdd(sum, rowsDigest(v, structIndex, i, i+1), false)
	}
	got := rangeDigest(v, structIndex, lo, hi)
	require.Equal(t, sum[:], got[:len(sum)])

	edited := func(row int) *portionView {
		k := &model.IndexKeys{Key: append([]model.KeyHash(nil), keys.Key...), Kind: append([]uint8(nil), keys.Kind...)}
		k.Kind[row] = model.IndexMember
		return view(k)
	}
	require.Equal(t, got, rangeDigest(edited(50), structIndex, lo, hi), "an edit outside the range")
	require.NotEqual(t, got, rangeDigest(edited(20), structIndex, lo, hi), "an edit inside the range")
}
