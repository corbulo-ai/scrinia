package python

import "github.com/corbulo-ai/scrinia/internal/model"

// Profile is what Python does where languages differ (lang.Language). Each row names the section of The Python
// Language Reference that states it.
func (*Language) Profile() model.Profile {
	return model.Profile{
		// "The standard type hierarchy", int: "These represent numbers in an unlimited range, subject to available
		// (virtual) memory only"
		WholeNumbers: model.WholeNumbersUnbounded,
		// "The standard type hierarchy", None: "This type has a single value"
		Nothing: model.NothingOneValue,
		// "Function definitions": "The presence of annotations does not change the semantics of a function"; a name
		// of any annotated type may hold None
		TypeExcludesNothing: model.TypeExcludesNothingNever,
		// "Emulating container types", __getitem__: a subscript with an inappropriate value raises a LookupError
		// (IndexError for sequences, KeyError for mappings)
		MissingRead: model.MissingReadFails,
		// "Exceptions" (Execution model): an exception is raised and handled by a try statement up the call chain
		Failure: model.FailureTravelsRaised,
		// "Boolean operations": False, None, numeric zero of all types, and empty strings and containers are false,
		// every other value is true, and an object of a class of the program is what its __bool__ method answers;
		// "Basic customization", object.__bool__: without it __len__ is called, and an object of a class with
		// neither is true
		Truth: model.TruthTypeDecides,
		// "Emulating numeric types" and "Basic customization": an operator calls the operand's method (__add__,
		// __eq__), which a class of the program may define
		OperatorRunsCode: model.OperatorRunsCodeYes,
		// threads: Python's Library and Extension FAQ, "What kinds of global value mutation are thread-safe?":
		// "Python offers to switch among threads only between bytecode instructions", of which one statement is
		// several. The Language Reference states nothing of threads. A coroutine gives way only at an await
		// ("Coroutines"), but a program may run threads beside its coroutines, so the weaker statement is the
		// language's
		Turns: model.TurnsAnyOperation,
		// "The with statement": the context manager's exit runs as the block ends
		Release: model.ReleaseWhereStated,
		// "Objects, values and types": "e = f = [] assigns the same object to both e and f"
		Aliasing: model.AliasingFree,
		// "Calls": a parameter no argument fills takes its default value, and without one the call raises TypeError
		OmittedParameter: model.OmittedParameterFails,
		// "The standard type hierarchy", None: "it is returned from functions that don't explicitly return
		// anything"
		WithoutResult: model.WithoutResultGivesNothing,
		// "The standard type hierarchy", Strings: a string is a sequence of Unicode code points, 0 to 0x10FFFF: one
		// character is one code point, which 16 bits do not hold
		CharacterWidth: model.CharacterWidthBits32,
		// "Naming and binding": names refer to objects, and a name is bound again only by a binding operation on it; no
		// value refers to a name
		VariableAddress: model.VariableAddressNever,
		// Python reference 3.3: an operation is supported by an object that has the method, whatever its class
		Subtypes: model.SubtypesByShape,
	}
}
