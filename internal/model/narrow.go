package model

import (
	"errors"
	"fmt"
	"math"
)

// This file holds the checked narrowing of the index outside the store (and the store's own, store/narrow.go,
// delegates here): a count, length or offset that becomes a stored single value or encoded bytes is narrowed only
// by U32, U16 or U8, which fail with ErrTooLarge instead of wrapping (spec 7 M-107; conformance TestNarrowRules).
// A value bounded by a column of its own record (an index, a span, a count into a column) needs none of them: the
// store checks every column's row count when it encodes the record (store.EncodeSection).

// ErrTooLarge is returned when a count, length or offset does not fit its stored width.
var ErrTooLarge = errors.New("value too large for its stored width")

// wide are the integer types a checked narrowing takes.
type wide interface {
	~int | ~int64 | ~uint | ~uint64 | ~uint32 | ~int32
}

// U32 narrows n to 32 bits, or fails naming what it counts.
func U32[T wide](n T, what string) (uint32, error) {
	if n < 0 || uint64(n) > math.MaxUint32 {
		return 0, fmt.Errorf("%w: %s is %d (at most %d)", ErrTooLarge, what, n, uint64(math.MaxUint32))
	}
	return uint32(n), nil
}

// U16 narrows n to 16 bits, or fails naming what it counts.
func U16[T wide](n T, what string) (uint16, error) {
	if n < 0 || uint64(n) > math.MaxUint16 {
		return 0, fmt.Errorf("%w: %s is %d (at most %d)", ErrTooLarge, what, n, math.MaxUint16)
	}
	return uint16(n), nil
}

// U8 narrows n to 8 bits, or fails naming what it counts.
func U8[T wide](n T, what string) (uint8, error) {
	if n < 0 || uint64(n) > math.MaxUint8 {
		return 0, fmt.Errorf("%w: %s is %d (at most %d)", ErrTooLarge, what, n, math.MaxUint8)
	}
	return uint8(n), nil
}

// LowHigh splits v into its low and high byte: a byte extraction, lossless by construction.
func LowHigh(v uint16) (lo, hi byte) {
	return byte(v), byte(v >> 8)
}
