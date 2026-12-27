package model

import "strconv"

// lenSide is the least length one side of "length op c" leaves: c plus add, or none. A length is never negative, so
// a side that only excludes 0 (length != 0, length == 0 false) leaves 1.
type lenSide struct {
	none   bool // the side bounds the length from above only
	add    int64
	ifZero bool // the side leaves 1 when c is 0, none otherwise
}

// lenSides are, per comparison of a length with a constant c, the least length its true and its false side leave.
var lenSides = map[OperatorKind][2]lenSide{
	OperatorGt: {{add: 1}, {none: true}},
	OperatorGe: {{}, {none: true}},
	OperatorLt: {{none: true}, {}},
	OperatorLe: {{none: true}, {add: 1}},
	OperatorEq: {{}, {ifZero: true}},
	OperatorNe: {{ifZero: true}, {}},
}

// LengthBounds are the least lengths the true and the false side of "length op c" leave (the comparison normalised
// with the length on the left): PredTable's LenTrue and LenFalse, NoBound for a side that bounds the length from
// above only; ok is false for an operator that is no comparison. Code-side: derive stores it for a length its own
// ops measure (OperatorLen); a reader states it for a length a library call's rule guarantees (a Rust v.len()).
func LengthBounds(op OperatorKind, c int64) (onTrue, onFalse int64, ok bool) {
	sides, known := lenSides[op]
	if !known {
		return NoBound, NoBound, false
	}
	at := func(b lenSide) int64 {
		switch {
		case b.none, b.ifZero && c != 0:
			return NoBound
		case b.ifZero:
			return 1
		}
		return c + b.add
	}
	return at(sides[0]), at(sides[1]), true
}

// IntLiteral is integer literal l's value from its exact text (a value that does not fit 64 bits states none); ok is
// false for no literal or one of another kind.
func IntLiteral(lits *Lits, strs *Strings, l LitIx) (int64, bool) {
	if l == NoLit || int(l) >= len(lits.Kind) || lits.Kind[l] != LitInt {
		return 0, false
	}
	if lits.Text[l] == NoStr {
		return int64(lits.Bits[l]), true
	}
	v, err := strconv.ParseInt(strs.At(lits.Text[l]), 0, 64)
	return v, err == nil
}
