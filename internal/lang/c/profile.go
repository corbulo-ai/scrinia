package c

import "github.com/corbulo-ai/scrinia/internal/model"

// Profile is what C does where languages differ (cfamily.Dialect). Each row names the clause of ISO/IEC 9899:2011
// (C11) that states it.
//
// Not stated: how a failure travels (the language has no construct for one); a parameter left out and a function
// ending without a result (not defined where the result is used, C11 §6.9.1 ¶12); the width of a character (CHAR_BIT,
// which the implementation defines, C11 §5.2.4.2.1).
func (Dialect) Profile() model.Profile {
	return model.Profile{
		// C11 §6.5 ¶5: a result "not in the range of representable values for its type" is undefined behaviour;
		// §6.2.5 ¶9: an unsigned result is reduced modulo the type's range
		WholeNumbers: model.WholeNumbersUndefinedWhenSigned,
		// C11 §6.3.2.3 ¶3: the null pointer
		Nothing: model.NothingOneValue,
		// C11 §6.3.2.3 ¶3: a null pointer constant converts to a null pointer of any pointer type
		TypeExcludesNothing: model.TypeExcludesNothingNever,
		// C11 §6.5.6 ¶8: a pointer past its array object is not to be read through; the behaviour is undefined
		MissingRead: model.MissingReadUndefined,
		// C11 §6.8.4.1 ¶1-2: the controlling expression has scalar type (a number or a pointer), and the
		// substatement runs if the expression compares unequal to 0; §6.3.2.3 ¶3 and §6.5.9 ¶5: a pointer compared
		// with 0 is compared with the null pointer
		Truth: model.TruthNotZero,
		// C11 §6.5: every operator's meaning is given there for the operand types it admits, and the language has
		// no declaration of an operator
		OperatorRunsCode: model.OperatorRunsCodeNo,
		// C11 §5.1.2.4, "Multi-threaded executions and data races"
		Turns: model.TurnsAnyOperation,
		// C11 §6.2.4: an object's storage ends with its block or with an explicit deallocation, and no code of
		// the program runs at either unless the program calls it
		Release: model.ReleaseOnlyExplicit,
		// C11 §6.5.3.2: any number of pointers hold one object's address (§6.5 ¶7 limits the types an object is
		// read through, never how many names reach it)
		Aliasing: model.AliasingFree,
		// C11 §6.5.3.2: the unary & operator gives the address of its operand
		VariableAddress: model.VariableAddressTaken,
		// C17 6.2.7: two types are compatible only where they are the same or declared alike; no type derives from another
		Subtypes: model.SubtypesDeclared,
	}
}
