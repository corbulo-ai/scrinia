package model

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"
)

// Each checked narrowing takes the largest value of its width and fails one above it with ErrTooLarge (never a
// wrapped or clamped value); a negative count fails too.
func TestCheckedNarrowing(t *testing.T) {
	u32, err := U32(uint64(math.MaxUint32), "rows")
	require.NoError(t, err)
	require.Equal(t, uint32(math.MaxUint32), u32)
	_, err = U32(uint64(math.MaxUint32)+1, "rows")
	require.ErrorIs(t, err, ErrTooLarge)
	_, err = U32(1<<32, "rows")
	require.ErrorIs(t, err, ErrTooLarge)
	_, err = U32(-1, "rows")
	require.ErrorIs(t, err, ErrTooLarge)

	u16, err := U16(65535, "bytes")
	require.NoError(t, err)
	require.Equal(t, uint16(65535), u16)
	_, err = U16(65536, "bytes")
	require.ErrorIs(t, err, ErrTooLarge)

	u8, err := U8(255, "children")
	require.NoError(t, err)
	require.Equal(t, uint8(255), u8)
	_, err = U8(256, "children")
	require.ErrorIs(t, err, ErrTooLarge)

	lo, hi := LowHigh(0x1234)
	require.Equal(t, [2]byte{0x34, 0x12}, [2]byte{lo, hi})
}
