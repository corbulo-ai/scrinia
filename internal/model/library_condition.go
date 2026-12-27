package model

// LibraryConditionKind is what a row of a library summary's condition tree says.
type LibraryConditionKind uint8

// Library condition kinds.
const (
	LibCondInvalid     LibraryConditionKind = iota // zero value; never stored
	LibCondAllOf                                   // every child holds; with no child: no condition was found
	LibCondAnyOf                                   // some child holds; with no child: no way to a normal return was found
	LibCondTest                                    // the comparison of Left with Right, or Left's truth, has the outcome Side
	LibCondNotRead                                 // a condition may stand here that is not told; Left says what may have a part in it
	LibCondDecides                                 // no condition: Left says what has a part in the branches of which both sides go on: they decide what the call does
	LibCondStores                                  // no condition: Left (none: nothing handed or read of the surroundings) is written to the place Right, which outlasts the call (no Right: which place is not told)
	LibCondStoresUnder                             // no condition: Left has a part in whether the place Right is written, or in which entry of it
)

// LibraryValueKind is the form of a value a library summary's condition tests.
type LibraryValueKind uint8

// Library value kinds.
const (
	LibValueInvalid LibraryValueKind = iota // zero value; never stored
	LibValueInput                           // the callee's input
	LibValueField                           // the field Name of its one operand; a variable of the package with no operand
	LibValueElement                         // the element of operand 0 under operand 1
	LibValueLiteral                         // a constant
	LibValueResult                          // a result of the callee Name, or of the method Name of operand 0; its operands: the receiver, if any, and the arguments
	LibValueMade                            // computed from its operands in a form not told
	LibValueUnknown                         // from code that is not read
)

// LibraryStoreKind is what a row of a library summary's stores says.
type LibraryStoreKind uint8

// Library store kinds.
const (
	LibStoreInvalid   LibraryStoreKind = iota // zero value; never stored
	LibStoreWritten                           // the callee writes Value to Place
	LibStoreDelegated                         // the code at address Value runs on the callee's state: it writes what that code does
	LibStoreNotRead                           // the callee may write something that is not told
)
