package java

import "github.com/corbulo-ai/scrinia/internal/model"

// Profile is what Java does where languages differ (lang.Language). Each row names the section of The Java Language
// Specification, Java SE 21 Edition (JLS) that states it.
//
// Whether an operator may run the program's code is not stated: the arithmetic and comparison operators run none
// (== on two references compares the references, JLS §15.21.3), but + with one string operand converts the other
// "as if by an invocation of the toString method of the referenced object" (JLS §15.18.1, §5.1.11), which a class
// of the program may declare.
func (*Language) Profile() model.Profile {
	return model.Profile{
		// JLS §4.2.2: "The integer operators do not indicate overflow or underflow in any way"; §15.18.2: an
		// addition that overflows gives the low-order bits of the sum
		WholeNumbers: model.WholeNumbersWraps,
		// JLS §4.1: the null reference is the only value of the null type
		Nothing: model.NothingOneValue,
		// JLS §4.1: "The null reference can always be assigned or cast to any reference type"
		TypeExcludesNothing: model.TypeExcludesNothingNever,
		// JLS §15.10.4: an array index below zero or not below the length throws ArrayIndexOutOfBoundsException
		MissingRead: model.MissingReadFails,
		// JLS chapter 11, "Exceptions": an exception is thrown (§14.18) and caught by a try statement (§14.20)
		Failure: model.FailureTravelsRaised,
		// JLS §14.9: the condition of an if statement "must have type boolean or Boolean"
		Truth: model.TruthOnlyTrue,
		// JLS chapter 17, "Threads and Locks": threads run at once on shared memory (§17.4)
		Turns: model.TurnsAnyOperation,
		// JLS §14.20.3: a try-with-resources statement closes its resources as its block ends
		Release: model.ReleaseWhereStated,
		// JLS §4.3.1: "There may be many references to the same object"
		Aliasing: model.AliasingFree,
		// JLS §15.12.2.1: a method is applicable only to a call of its arity
		OmittedParameter: model.OmittedParameterImpossible,
		// JLS §8.4.7: a method with a return type whose body can complete normally does not compile
		WithoutResult: model.WithoutResultImpossible,
		// JLS §3.1: text is "sequences of 16-bit code units, using the UTF-16 encoding"; §4.2.1: a char is one
		CharacterWidth: model.CharacterWidthBits16,
		// JLS §4.3: the values are primitive values and references to objects; none refers to a variable (§4.12)
		VariableAddress: model.VariableAddressNever,
		// JLS §4.10.2, §8.1.4, §8.1.5: the supertypes of a class are those it names, and theirs; a lambda has the type that the code around it names
		Subtypes: model.SubtypesDeclared,
	}
}
