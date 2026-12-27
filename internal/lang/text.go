package lang

import (
	"fmt"
	"math"

	"github.com/corbulo-ai/scrinia/internal/store"
)

// LineStarts returns the offset of every line of b (a final newline starts no line).
func LineStarts(b []byte) []uint32 {
	out := []uint32{0}
	for i, c := range b {
		if c == '\n' && i+1 < len(b) {
			out = append(out, uint32(i+1))
		}
	}
	return out
}

// NonBlankLines counts the lines holding anything but white space.
func NonBlankLines(b []byte) uint32 {
	n, blank := uint32(0), true
	for _, c := range b {
		switch c {
		case '\n':
			if !blank {
				n++
			}
			blank = true
		case ' ', '\t', '\r', '\f', '\v':
		default:
			blank = false
		}
	}
	if !blank {
		n++
	}
	return n
}

// Offset32 narrows a file offset or count with a check.
func Offset32(n int) (uint32, error) {
	if n < 0 || uint64(n) > math.MaxUint32 {
		return 0, fmt.Errorf("%w: offset %d", store.ErrTooLarge, n)
	}
	return uint32(n), nil
}
