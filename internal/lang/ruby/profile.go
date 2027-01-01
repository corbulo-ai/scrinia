package ruby

import "github.com/corbulo-ai/scrinia/internal/model"

// Profile is what Ruby does where languages differ (lang.Language). Each row names the page of Ruby's own
// documentation (the doc/syntax pages of its source tree, and its core reference) that states it.
//
// Not stated, each for the reason the documentation gives:
//   - whether a declared type rules nil out: a parameter is a name in the method's argument list, and the page
//     describes no declaration of a type for it or for what the method returns (doc/syntax/methods.rdoc,
//     "Arguments" and "Return Values");
//   - a method ending without a result: by default a method returns the last expression evaluated in its body
//     (doc/syntax/methods.rdoc, "Return Values"). A method declares no result and the page states no case of a
//     method ending without one, so neither of the row's values is Ruby's;
//   - the width of a character: a string's length counts characters, not bytes, and its index selects the
//     one-character substring at a character offset (core reference, String#length and String#[]); a string has
//     an encoding, and an encoding such as UTF-8 takes one to four bytes for a character
//     (doc/language/encodings.rdoc, "String Encoding" and "The Basics"), so no one width is the language's.
func (*Language) Profile() model.Profile {
	return model.Profile{
		// doc/syntax/literals.rdoc, "Integer Literals": an integer may be written in any size
		WholeNumbers: model.WholeNumbersUnbounded,
		// doc/syntax/literals.rdoc, "Boolean and Nil Literals": nil, the one value that stands for no value
		Nothing: model.NothingOneValue,
		// core reference, Array#[] with an integer offset: an offset out of range returns nil. Array#fetch is the
		// method that raises IndexError for one ("Accessing Elements")
		MissingRead: model.MissingReadGivesNothing,
		// doc/syntax/exceptions.rdoc, "Exception Handling": an exception is rescued up the call chain
		Failure: model.FailureTravelsRaised,
		// doc/syntax/control_expressions.rdoc: "nil and false are false-values and true and any other object are
		// true-values": 0, the empty string and an empty array are true
		Truth: model.TruthNotNothing,
		// doc/syntax/methods.rdoc, "Method Names": "Method names may be one of the operators": an operator is a
		// method, which a class of the program may define
		OperatorRunsCode: model.OperatorRunsCodeYes,
		// Ruby's documentation, contributing, "Concurrency Guide": a thread gives up its timeslice when its time is
		// up, wherever it is, and another runs
		Turns: model.TurnsAnyOperation,
		// doc/syntax/exceptions.rdoc, "Exception Handling": the code of an ensure clause always runs, whether an
		// exception was raised or not, after the body and its rescue or else clause
		Release: model.ReleaseWhereStated,
		// the official Ruby FAQ (ruby-lang.org), "Why did my object change unexpectedly?": "Variables hold
		// references to objects"
		Aliasing: model.AliasingFree,
		// doc/syntax/methods.rdoc, "Arguments": the caller must provide an argument, and "Keyword Arguments": its
		// example of a call that leaves required keywords out ends in ArgumentError, which the core reference
		// says is raised for passing the wrong number of arguments. doc/syntax/calling_methods.rdoc, "Unpacking
		// Positional Arguments": a number of objects that does not match the method's number of arguments raises
		// it; "Default Positional Arguments": a parameter with a default value takes it when its argument is
		// left out
		OmittedParameter: model.OmittedParameterFails,
		// variables hold references to objects (the FAQ above); no value refers to a variable
		VariableAddress: model.VariableAddressNever,
		// a method is found by its name on the object, whatever its class
		Subtypes: model.SubtypesByShape,
	}
}
