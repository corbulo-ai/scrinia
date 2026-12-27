package model

// MayPanic is the set of implicit panics an op can raise: run-time failures the language raises without a panic
// statement. It is a mark on the op, not a control edge; the explicit panic statement is the Panic block exit.
type MayPanic uint16

// Implicit panic causes.
const (
	PanicNilDeref        MayPanic = 1 << iota // dereference of a nil pointer, a call of a nil function value, or a conversion or operator reading through a null reference (Java's unboxing, an array's length)
	PanicIndexRange                           // index out of range
	PanicSliceRange                           // slice bounds out of range, or a slice-to-array length mismatch
	PanicDivideByZero                         // integer division or remainder by zero
	PanicFailedAssertion                      // a type assertion without the ok form fails
	PanicSendOnClosed                         // send on a closed channel
	PanicCloseInvalid                         // close of a nil or already closed channel
	PanicNilMapWrite                          // store into a nil map
	PanicNegativeShift                        // shift by a negative count
	PanicMakeSize                             // a negative or too large length or capacity when making a collection
	PanicUninitialized                        // read of a variable before it is initialised
	PanicOverflow                             // an arithmetic result outside its type's range where the language checks it (checked integer arithmetic)
	PanicEnumRange                            // a conversion of an integer to an enumeration that has no member of that value
	PanicPopEmpty                             // removal of the last element of an empty collection
	PanicCorruptEncoding                      // an access to stored data whose encoding is invalid (a storage byte array's length encoding)
	PanicOverflowChecked                      // an integer result outside its type's range, only in builds that check overflow (Rust debug builds, or overflow-checks = true); other builds wrap. The op's value is the same either way when it returns: only whether it raises depends on the build
)
