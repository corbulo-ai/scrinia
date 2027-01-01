package golang

import "github.com/corbulo-ai/scrinia/internal/model"

// Profile is what Go does where languages differ (lang.Language). Each row names the section of The Go Programming
// Language Specification that states it.
func (*Language) Profile() model.Profile {
	return model.Profile{
		// "Integer overflow": unsigned arithmetic is computed modulo 2^n, and a signed +, -, *, / or << "may legally
		// overflow" with the result the signed representation gives; neither raises a run-time panic
		WholeNumbers: model.WholeNumbersWraps,
		// "The zero value": nil, the zero value of pointers, functions, interfaces, slices, channels and maps
		Nothing: model.NothingOneValue,
		// "The zero value": every pointer, function, interface, slice, channel and map type holds nil
		TypeExcludesNothing: model.TypeExcludesNothingNever,
		// "Index expressions": an index out of range at run time is a run-time panic (a map's missing key gives the
		// zero value of the element type instead)
		MissingRead: model.MissingReadFails,
		// "Errors": the predeclared type error is "the conventional interface for representing an error condition",
		// a result the caller tests
		Failure: model.FailureTravelsReturned,
		// "If statements": the condition is a boolean expression, and no conversion makes another value one
		Truth: model.TruthOnlyTrue,
		// "Operators" and "Comparison operators": every operator is defined there for the operand types it admits,
		// and the language has no declaration of an operator
		OperatorRunsCode: model.OperatorRunsCodeNo,
		// "Go statements": a goroutine is "an independent concurrent thread of control" in the same address space;
		// nothing states where one stops for another
		Turns: model.TurnsAnyOperation,
		// "Defer statements": the deferred call runs when the surrounding function returns
		Release: model.ReleaseWhereStated,
		// "Slice types": a slice "shares storage with its array and with other slices of the same array"; "Pointer
		// types": any number of pointers hold one variable's address
		Aliasing: model.AliasingFree,
		// "Calls": an argument is passed for every parameter, or the call does not compile
		OmittedParameter: model.OmittedParameterImpossible,
		// "Function declarations": a function that declares results ends in a terminating statement, or it does not
		// compile
		WithoutResult: model.WithoutResultImpossible,
		// "String types": "A string value is a (possibly empty) sequence of bytes"; its length and index count bytes
		CharacterWidth: model.CharacterWidthBits8,
		// "Address operators": &x gives a pointer to the variable x
		VariableAddress: model.VariableAddressTaken,
		// Go spec "Implementing an interface": a type implements an interface by its methods, which nobody has to name
		Subtypes: model.SubtypesByShape,
	}
}
