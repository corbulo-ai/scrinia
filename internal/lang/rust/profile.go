package rust

import "github.com/corbulo-ai/scrinia/internal/model"

// Profile is what Rust does where languages differ (lang.Language). Each row names the section of The Rust
// Reference that states it.
func (*Language) Profile() model.Profile {
	return model.Profile{
		// "Operator expressions", Overflow: integer operators panic on overflow in a build with overflow checks (a
		// debug build; -C overflow-checks). A build without them wraps round, and the overflow is an error of the
		// program in both ("Behavior not considered unsafe", Integer overflow)
		WholeNumbers: model.WholeNumbersFailsOrWraps,
		// "Behavior considered undefined", invalid values: a reference or a box "must be aligned and non-null";
		// only a value of an optional type may be none
		Nothing: model.NothingOptionalOnly,
		// the same section: no reference type admits null (a raw pointer does, and reading through one is unsafe)
		TypeExcludesNothing: model.TypeExcludesNothingAlways,
		// "Array and array index expressions": an index out of bounds panics
		MissingRead: model.MissingReadFails,
		// "Operator expressions", the try propagation expression (the ? operator): an error value is returned to
		// the caller
		Failure: model.FailureTravelsReturned,
		// "if expressions": a condition operand is an expression of the boolean type (or a let match)
		Truth: model.TruthOnlyTrue,
		// "Operator expressions": the arithmetic and comparison operators call the method of the operand type's
		// trait implementation, which the program may write
		OperatorRunsCode: model.OperatorRunsCodeYes,
		// "Behavior considered undefined", data races: threads run at once on shared memory
		Turns: model.TurnsAnyOperation,
		// "Destructors": "When an initialized variable or temporary goes out of scope, its destructor is run"
		Release: model.ReleaseEndOfScope,
		// "Pointer types", mutable references: while one exists nothing else reads or writes its referent, which
		// the compiler checks ("Behavior considered undefined", breaking the pointer aliasing rules)
		Aliasing: model.AliasingOneAtATime,
		// "Call expressions": a call passes every parameter, or it does not compile
		OmittedParameter: model.OmittedParameterImpossible,
		// "Block expressions": a function body's value has the declared return type, or it does not compile
		WithoutResult: model.WithoutResultImpossible,
		// "String slice type": "A value of type str is represented in the same way as [u8], a slice of 8-bit
		// unsigned bytes"
		CharacterWidth: model.CharacterWidthBits8,
		// "Borrow operators": & and &mut give a reference to the place they are applied to, a static among them
		VariableAddress: model.VariableAddressTaken,
		// Rust reference "Implementations": a type has a trait only by an impl that names it
		Subtypes: model.SubtypesDeclared,
	}
}
