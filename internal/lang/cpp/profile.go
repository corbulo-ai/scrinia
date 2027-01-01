package cpp

import "github.com/corbulo-ai/scrinia/internal/model"

// Profile is what C++ does where languages differ (cfamily.Dialect), stated whole: no row is C's by inheritance.
// Each row names the section of ISO/IEC 14882 (C++20) that states it, by its stable name.
//
// Not stated: whether a declared type rules the null pointer out (a pointer type never does; a reference type
// always does, [dcl.ref]); what counts as true (a value contextually converted to bool, [conv.bool], which a class
// of the program may define); a parameter left out and a function ending without a result; the width of a
// character.
func (Dialect) Profile() model.Profile {
	return model.Profile{
		// [expr.pre] ¶4: an arithmetic result outside the range of representable values of its type is undefined
		// behaviour; [basic.fundamental] ¶2: unsigned arithmetic is modulo 2^N
		WholeNumbers: model.WholeNumbersUndefinedWhenSigned,
		// [conv.ptr] ¶1: the null pointer value
		Nothing: model.NothingOneValue,
		// [expr.add] ¶4: pointer arithmetic past the array is undefined behaviour
		MissingRead: model.MissingReadUndefined,
		// [except]: an exception is thrown ([except.throw]) and caught by a handler ([except.handle])
		Failure: model.FailureTravelsRaised,
		// [over.oper]: an operator on a class or enumeration type calls the operator function the program declares
		OperatorRunsCode: model.OperatorRunsCodeYes,
		// [intro.multithread]: threads run at once on shared memory ([intro.races])
		Turns: model.TurnsAnyOperation,
		// [stmt.dcl] ¶2: when control leaves the scope of a block variable of automatic storage duration, the
		// variable is destroyed, by its destructor ([class.dtor])
		Release: model.ReleaseEndOfScope,
		// [basic.lval] ¶11: an object is reached through any number of pointers and references (the rule limits the
		// types it is read through, never how many names reach it)
		Aliasing: model.AliasingFree,
		// [expr.unary.op]: the unary & operator gives a pointer to its operand; [dcl.ref]: a reference names the variable
		VariableAddress: model.VariableAddressTaken,
		// [class.derived]: a class derives from those it names as its bases
		Subtypes: model.SubtypesDeclared,
	}
}
