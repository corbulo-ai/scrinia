package model

// Profile is what one language does where languages differ, one field per row of the table. A
// language package declares it from the language's own reference; a field's zero value means the package states
// nothing for that row, and a rule reading the row does not look at that language's code for it. It names no
// library: what a library function does is the catalogue's and the library summaries'.
type Profile struct {
	WholeNumbers        WholeNumbers        // what a whole number does past its range
	Nothing             Nothing             // what the language's "nothing" is
	TypeExcludesNothing TypeExcludesNothing // whether a declared type rules "nothing" out
	MissingRead         MissingRead         // what reading an element that is not there does
	Failure             FailureTravels      // how a failure travels from where it happens
	Truth               Truth               // what a condition counts as true
	OperatorRunsCode    OperatorRunsCode    // whether an operator or an equality test may run the program's code
	Turns               Turns               // where another actor may run between two operations of one
	Release             Release             // when what the code took is given back
	Aliasing            Aliasing            // whether two names may change one object
	OmittedParameter    OmittedParameter    // what a parameter the call left out holds
	WithoutResult       WithoutResult       // what a function that ends without a result gives
	CharacterWidth      CharacterWidth      // the width of one character of a text
	VariableAddress     VariableAddress     // whether a value can be the address of a variable
	Subtypes            Subtypes            // how a type comes to stand for another
}

// Common is the profile of the rows p and q state alike; a row they state differently, or one of them does not
// state, is not stated. It is the profile of code that may be of either (a language of several dialects).
func (p Profile) Common(q Profile) Profile {
	var out Profile
	if p.WholeNumbers == q.WholeNumbers {
		out.WholeNumbers = p.WholeNumbers
	}
	if p.Nothing == q.Nothing {
		out.Nothing = p.Nothing
	}
	if p.TypeExcludesNothing == q.TypeExcludesNothing {
		out.TypeExcludesNothing = p.TypeExcludesNothing
	}
	if p.MissingRead == q.MissingRead {
		out.MissingRead = p.MissingRead
	}
	if p.Failure == q.Failure {
		out.Failure = p.Failure
	}
	if p.Truth == q.Truth {
		out.Truth = p.Truth
	}
	if p.OperatorRunsCode == q.OperatorRunsCode {
		out.OperatorRunsCode = p.OperatorRunsCode
	}
	if p.Turns == q.Turns {
		out.Turns = p.Turns
	}
	if p.Release == q.Release {
		out.Release = p.Release
	}
	if p.Aliasing == q.Aliasing {
		out.Aliasing = p.Aliasing
	}
	if p.OmittedParameter == q.OmittedParameter {
		out.OmittedParameter = p.OmittedParameter
	}
	if p.WithoutResult == q.WithoutResult {
		out.WithoutResult = p.WithoutResult
	}
	if p.CharacterWidth == q.CharacterWidth {
		out.CharacterWidth = p.CharacterWidth
	}
	if p.VariableAddress == q.VariableAddress {
		out.VariableAddress = p.VariableAddress
	}
	if p.Subtypes == q.Subtypes {
		out.Subtypes = p.Subtypes
	}
	return out
}

// WholeNumbers is what a whole number of the language does when a result does not fit its type.
type WholeNumbers uint8

// Whole numbers.
const (
	WholeNumbersInvalid             WholeNumbers = iota // zero value: the language's package does not state it
	WholeNumbersWraps                                   // fixed width: a result that does not fit wraps round
	WholeNumbersFails                                   // fixed width: a result that does not fit fails the operation
	WholeNumbersUnbounded                               // no fixed width: every result fits
	WholeNumbersFloating                                // the language has no whole numbers: every number is a floating one
	WholeNumbersUndefinedWhenSigned                     // fixed width: a signed result that does not fit is not defined; an unsigned one wraps round
	WholeNumbersFailsOrWraps                            // fixed width: a result that does not fit fails the operation or wraps round, by a setting of the build; it is an error of the program either way
)

// Nothing is what the language's "nothing" is: the value a name holds that refers to no object.
type Nothing uint8

// What "nothing" is.
const (
	NothingInvalid      Nothing = iota // zero value: the language's package does not state it
	NothingOneValue                    // one value
	NothingTwoValues                   // two values, told apart
	NothingOptionalOnly                // none outside an optional type: only a value of such a type may be "nothing"
	NothingZeroAddress                 // the zero address
)

// TypeExcludesNothing is whether a declared type rules "nothing" out of the values a name of that type holds.
type TypeExcludesNothing uint8

// Whether a declared type rules "nothing" out.
const (
	TypeExcludesNothingInvalid      TypeExcludesNothing = iota // zero value: the language's package does not state it
	TypeExcludesNothingNever                                   // never: a name of a type that refers to an object may hold "nothing"
	TypeExcludesNothingAlways                                  // always: only a type that says so admits "nothing"
	TypeExcludesNothingBuildSetting                            // by a setting of the build
)

// MissingRead is what reading an element that is not there does (an index past the end).
type MissingRead uint8

// Reading what is not there.
const (
	MissingReadInvalid      MissingRead = iota // zero value: the language's package does not state it
	MissingReadFails                           // the read fails
	MissingReadGivesNothing                    // the read gives "nothing"
	MissingReadUndefined                       // the read is not defined
)

// FailureTravels is how a failure travels from the operation it happens at to the code that deals with it.
type FailureTravels uint8

// How a failure travels.
const (
	FailureTravelsInvalid           FailureTravels = iota // zero value: the language's package does not state it
	FailureTravelsReturned                                // as a returned value the caller tests
	FailureTravelsRaised                                  // raised, and caught by a handler up the call chain
	FailureTravelsTransactionUndone                       // the whole transaction is undone
)

// Truth is what a condition counts as true. Each value states exactly which values are false, so that a condition
// is read from it without knowing the language.
type Truth uint8

// What counts as true.
const (
	TruthInvalid            Truth = iota // zero value: the language's package does not state it
	TruthOnlyTrue                        // only the value true: a condition is of the truth type, and no value of another type is one
	TruthNotNothing                      // every value but false and "nothing": a zero, an empty text and an empty collection are true
	TruthNotZero                         // a number unequal to zero and a pointer that is not "nothing": a condition is a number or a pointer, and no other value is one
	TruthNotZeroOrEmptyText              // every value but false, "nothing", a zero number, the floating value that is no number, and the empty text: every object is true, an empty collection too
	TruthTypeDecides                     // false, "nothing", a zero number, an empty text and an empty collection are false; a value of a type of the program is what that type's own code answers, so a condition may run code of the program
)

// OperatorRunsCode is whether an operator or an equality test may run code of the program.
type OperatorRunsCode uint8

// Whether an operator may run the program's code.
const (
	OperatorRunsCodeInvalid OperatorRunsCode = iota // zero value: the language's package does not state it
	OperatorRunsCodeNo                              // no: every operator does what the language defines, whatever its operands
	OperatorRunsCodeYes                             // yes: an operator on a value of a type of the program may run that type's code
)

// Turns is where another actor of the program may run between two operations of one.
type Turns uint8

// How actors take turns.
const (
	TurnsInvalid            Turns = iota // zero value: the language's package does not state it
	TurnsAnyOperation                    // at any operation
	TurnsOnlyAtWaits                     // only where the running actor waits
	TurnsNeverInTransaction              // never inside a transaction, but a call to outside code may come back in before it returns
)

// Release is when what the code took (a file, a lock, memory) is given back.
type Release uint8

// When what is taken is given back.
const (
	ReleaseInvalid      Release = iota // zero value: the language's package does not state it
	ReleaseWhereStated                 // where the code says, with a construct that runs the release as its block or function ends
	ReleaseEndOfScope                  // at the end of the scope of the name that holds it, without the code saying so
	ReleaseOnlyExplicit                // only by an explicit operation
)

// Aliasing is whether two names may change one object.
type Aliasing uint8

// Whether two names may change one object.
const (
	AliasingInvalid    Aliasing = iota // zero value: the language's package does not state it
	AliasingFree                       // freely
	AliasingOneAtATime                 // only one name at a time, which the compiler keeps
)

// OmittedParameter is what a parameter holds that the call left out.
type OmittedParameter uint8

// A parameter the call left out.
const (
	OmittedParameterInvalid      OmittedParameter = iota // zero value: the language's package does not state it
	OmittedParameterImpossible                           // the language does not let a call leave a parameter out
	OmittedParameterFails                                // the call fails, unless the function states a value for the parameter
	OmittedParameterGivesNothing                         // the parameter holds "nothing", unless the function states a value for it
)

// WithoutResult is what a function gives that ends without stating a result.
type WithoutResult uint8

// A function that ends without a result.
const (
	WithoutResultInvalid      WithoutResult = iota // zero value: the language's package does not state it
	WithoutResultImpossible                        // the language does not let a function that declares a result end without one
	WithoutResultGivesNothing                      // the function gives "nothing"
)

// CharacterWidth is the width of one character of a text: the unit a text's length counts and its index selects.
type CharacterWidth uint8

// Width of one character of a text.
const (
	CharacterWidthInvalid CharacterWidth = iota // zero value: the language's package does not state it
	CharacterWidthBits8                         // 8 bits
	CharacterWidthBits16                        // 16 bits
	CharacterWidthBits32                        // 32 bits
)

// VariableAddress is whether a value can be the address of a variable, so that code holding the value reads and writes the variable.
type VariableAddress uint8

// Whether a value can be the address of a variable.
const (
	VariableAddressInvalid VariableAddress = iota // zero value: the language's package does not state it
	VariableAddressTaken                          // yes: an operator, or passing by reference, gives it
	VariableAddressNever                          // no: a variable is reached by its name alone; what it holds may have any number of names
)

// Subtypes is how a type comes to stand for another: whether code that does not know a type can have a value that is used as one of it.
type Subtypes uint8

// How a type comes to stand for another.
const (
	SubtypesInvalid  Subtypes = iota // zero value: the language's package does not state it
	SubtypesDeclared                 // a type stands for the types it names as its bases, and for no other: code that does not know a type has none that does
	SubtypesByShape                  // a type with the members of another stands for it, whoever wrote it
)
