package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// overflowing are the operators whose result solc checks against its type's range in checked arithmetic (Solidity
// documentation, "Checked or Unchecked Arithmetic"; "Operators": +, -, *, ** and unary -, and / of a signed type
// for type(int).min / -1). Shifts, bitwise operators and % never overflow ("Overflow checks are never performed for
// shift operations").
var overflowing = map[model.OperatorKind]bool{model.OperatorAdd: true, model.OperatorSub: true, model.OperatorMul: true,
	model.OperatorExp: true, model.OperatorNeg: true}

// arithPanics are the implicit panics of an integer operator k on operands of type t: division and remainder by zero
// always (Panic 0x12; unchecked does not disable it), overflow (Panic 0x11) when the file's arithmetic is checked
// and the operator is outside an unchecked block. A file's arithmetic is checked unless every compiler its version
// pragmas admit is below 0.8.0 (pragma.go): a file one 0.8 compiler may build may revert on overflow.
func (x *bx) arithPanics(k model.OperatorKind, t *st) model.MayPanic {
	signed, isInt := t.isInt()
	if !isInt {
		return 0
	}
	var p model.MayPanic
	if k == model.OperatorQuo || k == model.OperatorRem {
		p |= model.PanicDivideByZero
	}
	if x.uncheck == 0 && x.p.headers[x.f].Arith != arithWrapping && (overflowing[k] || k == model.OperatorQuo && signed) {
		p |= model.PanicOverflow
	}
	return p
}

// storageBytes reports a storage byte array (bytes or string in storage): its length encoding is read on every
// access, and an invalid one reverts (Panic 0x22, "Panic via assert": an incorrectly encoded storage byte array).
func storageBytes(t *st) bool {
	return t != nil && (t.is("bytes") || t.is("string")) && t.loc == "storage"
}

// indexPanics are the implicit panics of an index into a value of type t: out of range (Panic 0x32) for an array,
// bytes or a fixed-size bytes value (a mapping has every key), and a storage byte array's encoding.
func indexPanics(t *st) model.MayPanic {
	if t == nil || t.k == kMap {
		return 0
	}
	p := model.PanicIndexRange
	if storageBytes(t) {
		p |= model.PanicCorruptEncoding
	}
	return p
}
