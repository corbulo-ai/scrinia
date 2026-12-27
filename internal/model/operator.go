package model

// OperatorKind is the Sub of an OpOperator (primitive V13). Short-circuit && and || are not operators: they are
// branches joined by an OpMerge, so the right operand's ops are control-dependent on the left.
type OperatorKind uint8

// Operator kinds.
const (
	OperatorInvalid  OperatorKind = iota // zero value; never stored
	OperatorAdd                          // A + B (numbers; strings: concatenation)
	OperatorSub                          // A - B
	OperatorMul                          // A * B
	OperatorQuo                          // A / B
	OperatorRem                          // A % B
	OperatorAnd                          // bitwise A & B
	OperatorOr                           // bitwise A | B
	OperatorXor                          // bitwise A ^ B
	OperatorAndNot                       // bitwise A &^ B
	OperatorShl                          // A << B
	OperatorShr                          // A >> B
	OperatorEq                           // A == B (strict: no conversion between types; identity when the op is not Overloadable)
	OperatorNe                           // A != B
	OperatorLt                           // A < B
	OperatorLe                           // A <= B
	OperatorGt                           // A > B
	OperatorGe                           // A >= B
	OperatorNot                          // logical not A
	OperatorNeg                          // arithmetic negation of A
	OperatorPlus                         // unary plus of A
	OperatorBitNot                       // bitwise complement of A
	OperatorLen                          // length of A
	OperatorCap                          // capacity of A
	OperatorMin                          // least of A, B and Extra
	OperatorMax                          // greatest of A, B and Extra
	OperatorComplex                      // complex number from real part A and imaginary part B
	OperatorReal                         // real part of A
	OperatorImag                         // imaginary part of A
	OperatorSizeOf                       // size in bytes of A's type
	OperatorAlignOf                      // alignment of A's type
	OperatorOffsetOf                     // offset of field selection A within its struct
	OperatorLooseEq                      // A equals B after the language's implicit conversions
	OperatorLooseNe                      // A does not equal B after the language's implicit conversions
	OperatorExp                          // A raised to the power B
	OperatorUShr                         // A >> B filling with zero bits (unsigned shift of a signed value)
	OperatorTypeOf                       // the run-time type tag of A
	OperatorIn                           // whether A is a key, member or element of B
	OperatorIs                           // whether A and B are one object (identity, Python is): no protocol of an operand runs, it never dispatches to a method
)

// Binary reports an operator over two operands, A and B: B is a value it reads, never absent. Min and Max take one
// or more (Go's min(x)), so B may be absent for them.
func (k OperatorKind) Binary() bool {
	switch k {
	case OperatorAdd, OperatorSub, OperatorMul, OperatorQuo, OperatorRem, OperatorAnd, OperatorOr, OperatorXor,
		OperatorAndNot, OperatorShl, OperatorShr, OperatorEq, OperatorNe, OperatorLt, OperatorLe, OperatorGt, OperatorGe,
		OperatorComplex, OperatorLooseEq, OperatorLooseNe, OperatorExp, OperatorUShr, OperatorIn, OperatorIs:
		return true
	case OperatorNot, OperatorNeg, OperatorPlus, OperatorBitNot, OperatorLen, OperatorCap, OperatorMin, OperatorMax,
		OperatorReal, OperatorImag, OperatorSizeOf, OperatorAlignOf, OperatorOffsetOf, OperatorTypeOf:
		return false
	}
	return false
}

// ConvertKind is the Sub of an OpConvert (primitive V14).
type ConvertKind uint8

// Conversion kinds.
const (
	ConvertInvalid             ConvertKind = iota // zero value; never stored
	ConvertValue                                  // between types with the same or numerically related representation
	ConvertToInterface                            // a concrete value boxed into an interface value, or a library interface's value made a repository interface's (Go: the dynamic value unchanged)
	ConvertReinterpret                            // the bits reinterpreted as another type (unsafe pointer conversions)
	ConvertStringToBytes                          // a string copied into a fresh byte slice
	ConvertBytesToString                          // a byte slice copied into a string
	ConvertStringToRunes                          // a string decoded into a fresh code-point slice
	ConvertRunesToString                          // a code-point slice encoded into a string
	ConvertIntToString                            // an integer taken as one code point
	ConvertSliceToArray                           // a slice copied into an array of its length
	ConvertSliceToArrayPointer                    // a pointer to a slice's backing array
	ConvertTypeOnly                               // a claim about the type that changes nothing at run time (a cast the language does not check)
	ConvertCoerce                                 // the language's implicit coercion (to string, number or boolean); may run a conversion callable
)
