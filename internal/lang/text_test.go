package lang

import (
	"math"
	"testing"

	"github.com/stretchr/testify/require"

	"github.com/corbulo-ai/scrinia/internal/store"
)

func TestLineStartsAndNonBlankLines(t *testing.T) {
	tests := []struct {
		name     string
		text     string
		starts   []uint32
		nonBlank uint32
	}{
		{"empty", "", []uint32{0}, 0},
		{"one line without newline", "a", []uint32{0}, 1},
		{"a final newline starts no line", "a\n", []uint32{0}, 1},
		{"blank lines of white space", "a\n \t\n\r\nb", []uint32{0, 2, 5, 7}, 2},
		{"only white space", " \n\t\n", []uint32{0, 2}, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			require.Equal(t, tt.starts, LineStarts([]byte(tt.text)))
			require.Equal(t, tt.nonBlank, NonBlankLines([]byte(tt.text)))
		})
	}
}

func TestOffset32(t *testing.T) {
	n, err := Offset32(math.MaxUint32)
	require.NoError(t, err)
	require.Equal(t, uint32(math.MaxUint32), n)
	_, err = Offset32(math.MaxUint32 + 1)
	require.ErrorIs(t, err, store.ErrTooLarge)
	_, err = Offset32(-1)
	require.ErrorIs(t, err, store.ErrTooLarge)
}
