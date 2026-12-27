package derive

import (
	"encoding/binary"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// A never-returns condition's conjunct count has a 2-byte prefix in the facts' canonical encoding: 65,535
// conjuncts encode with that exact count, one more fails with model.ErrTooLarge instead of truncating the prefix
// (two different fact sets would otherwise share a digest).
func TestFactsCanonical_conjunctCountIsChecked(t *testing.T) {
	callee := model.KeyHash{1}
	with := func(n int) facts {
		conj := make([]model.KeyHash, n)
		for i := range conj {
			binary.LittleEndian.PutUint32(conj[i][:], uint32(i))
		}
		return facts{known: NoReturn{callee: model.LeaveProcessExit}, unknown: Unknown{}, cond: Conds{callee: conj},
			recover: map[model.KeyHash]bool{}}
	}
	fs := with(65535)
	b, err := fs.canonical()
	require.NoError(t, err)
	at := len(fs.known.canonical()) + len(callee)
	require.Equal(t, []byte{0xff, 0xff}, b[at:at+2])

	big := with(65536)
	_, err = big.canonical()
	require.ErrorIs(t, err, model.ErrTooLarge)
	_, err = big.partRecord(0)
	require.ErrorIs(t, err, model.ErrTooLarge)
}
