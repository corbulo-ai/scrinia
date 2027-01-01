package solidity

import (
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The dialects of the language: the compilers a file's version pragmas admit, on one side of 0.8.0 (pragma.go).
// The names are stored (store.DialectTable); an answer shows one as the language of the file's code.
const (
	dialectChecked  = "Solidity from 0.8.0"
	dialectWrapping = "Solidity before 0.8.0"
)

// Profile is what Solidity does where languages differ, whichever compiler builds the file (lang.Language): every
// row but the whole numbers, which the compiler's version decides (Dialects). A file whose version pragmas admit
// compilers of both sides of 0.8.0, admit none, are not read, or are absent follows this profile: stating either
// side for it would state an overflow that wraps as one that fails.
func (*Language) Profile() model.Profile { return languageProfile(model.WholeNumbersInvalid) }

// Dialects are the two dialects, each with what a whole number does past its range (lang.Dialects).
func (*Language) Dialects() []lang.Dialect {
	return []lang.Dialect{
		// "Expressions and Control Structures", Checked or Unchecked Arithmetic: "Since Solidity 0.8.0, all
		// arithmetic operations revert on over- and underflow by default"; inside an unchecked block they wrap round
		{Name: dialectChecked, Profile: languageProfile(model.WholeNumbersFails)},
		// the same section: before 0.8.0 an arithmetic operation whose result does not fit always wraps round
		{Name: dialectWrapping, Profile: languageProfile(model.WholeNumbersWraps)},
	}
}

// DialectOf is none for every path (lang.Dialects): a file's version pragmas say which compilers build it, never its
// path. The dialect is stated on the unit's file, from the file's header (dialectOf).
func (*Language) DialectOf(string) string { return "" }

// dialectOf is the dialect a file's version pragmas decide, "" where they decide none.
func dialectOf(a arith) string {
	if a == arithChecked {
		return dialectChecked
	}
	if a == arithWrapping {
		return dialectWrapping
	}
	return ""
}

// languageProfile is what Solidity does where languages differ, with the given answer for whole numbers. Each row
// names the page and heading of the Solidity documentation that states it.
//
// Not stated: whether an operator may run the program's code (a program may attach functions as operators to its
// own value types, "Contracts", Using For); when what is taken is given back; a parameter left out and a function
// ending without a result (the first does not compile, the second returns the zero value of its declared results);
// the width of a character.
func languageProfile(numbers model.WholeNumbers) model.Profile {
	return model.Profile{
		// the dialect's own answer (Dialects)
		WholeNumbers: numbers,
		// "Types": "The concept of “undefined” or “null” values does not exist in Solidity"; a variable nothing set
		// holds its type's default, which for an address is the zero address
		Nothing: model.NothingZeroAddress,
		// "Types", Address: an address holds any 20-byte value, the zero address among them
		TypeExcludesNothing: model.TypeExcludesNothingNever,
		// "Expressions and Control Structures", Panic via assert and Error via require: an index out of bounds is a
		// panic (a mapping's missing key gives the zero value of its value type instead, "Mapping Types")
		MissingRead: model.MissingReadFails,
		// "Expressions and Control Structures", Error handling: "Solidity uses state-reverting exceptions to handle
		// errors": the changes of the current call and of the calls it made are undone, and the error passes to the
		// caller
		Failure: model.FailureTravelsTransactionUndone,
		// "Expressions and Control Structures", Control Structures: "there is no type conversion from non-boolean
		// to boolean types"
		Truth: model.TruthOnlyTrue,
		// "Security Considerations", Reentrancy: a transaction runs alone, but a call to another contract hands
		// control over, and that contract may call back in before the call returns
		Turns: model.TurnsNeverInTransaction,
		// "Types", Data location and assignment behavior: an assignment between memory variables, or to a local
		// storage variable, makes a reference, and a change through one name shows through the other
		Aliasing: model.AliasingFree,
		// "Types", Data location and assignment behavior: a local storage variable is a reference to the state variable
		VariableAddress: model.VariableAddressTaken,
		// "Contracts", Interfaces: an address is converted to an interface whatever contract stands there
		Subtypes: model.SubtypesByShape,
	}
}
