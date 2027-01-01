package typescript

import (
	"github.com/corbulo-ai/scrinia/internal/lang"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// The dialects of the language a profile is declared for: a file's path says which it is written in (dialectOf).
// The names are stored (store.DialectTable); an answer shows one as the language of the file's code.
const (
	profileTypeScript = "TypeScript"
	profileJavaScript = "JavaScript"
)

// Profile is the rows TypeScript and JavaScript state alike (lang.Language, model.Profile.Common): every row but
// whether a declared type rules null and undefined out, which only TypeScript declares types for.
func (l *Language) Profile() model.Profile {
	ds := l.Dialects()
	return ds[0].Profile.Common(ds[1].Profile)
}

// Dialects are TypeScript and JavaScript, each with its own answer for declared types (lang.Dialects).
func (*Language) Dialects() []lang.Dialect {
	return []lang.Dialect{
		// TypeScript's strictNullChecks option (TSConfig reference): off, "null and undefined are effectively
		// ignored by the language"; on, they "have their own distinct types"
		{Name: profileTypeScript, Profile: languageProfile(model.TypeExcludesNothingBuildSetting)},
		// a JavaScript file declares no type: nothing is stated
		{Name: profileJavaScript, Profile: languageProfile(model.TypeExcludesNothingInvalid)},
	}
}

// DialectOf is the dialect the path of a source file says it is written in (lang.Dialects): JavaScript for the
// javascript grammar's files, TypeScript for every other dialect of the front end (declarations and TSX included).
func (*Language) DialectOf(p string) string {
	d, _, ok := dialectOf(p)
	if !ok {
		return ""
	}
	if d == DialectJavaScript {
		return profileJavaScript
	}
	return profileTypeScript
}

// languageProfile is what JavaScript, and TypeScript which compiles to it, does where languages differ, with the
// given answer for declared types. Each row names the clause of the ECMAScript Language Specification (ECMA-262)
// that states it.
func languageProfile(typed model.TypeExcludesNothing) model.Profile {
	return model.Profile{
		// "The Number Type": every Number is a double-precision 64-bit IEEE 754 value
		WholeNumbers: model.WholeNumbersFloating,
		// "The Undefined Type" and "The Null Type": undefined and null, one value each
		Nothing: model.NothingTwoValues,
		// the dialect's own answer (Dialects)
		TypeExcludesNothing: typed,
		// "OrdinaryGet": a property that is not there reads undefined
		MissingRead: model.MissingReadGivesNothing,
		// "The throw Statement", "The try Statement"
		Failure: model.FailureTravelsRaised,
		// "ToBoolean": undefined, null, false, +0, -0, 0n, NaN and the empty String are false; every other value
		// is true, an Object always (an empty Array too). The one Object that is false has an [[IsHTMLDDA]]
		// internal slot, which a host gives, never the program
		Truth: model.TruthNotZeroOrEmptyText,
		// "ToPrimitive" and "OrdinaryToPrimitive": an operator on an object calls its conversion methods, which
		// the program may define
		OperatorRunsCode: model.OperatorRunsCodeYes,
		// "Jobs and Host Operations to Enqueue Jobs": a job starts only when no execution context is running and
		// the execution context stack is empty
		Turns: model.TurnsOnlyAtWaits,
		// "The try Statement", "Runtime Semantics: Evaluation": the Finally block is evaluated after the try
		// block, and after the Catch clause where there is one, however that completed. A second construct of the
		// kind is the using declaration of ECMA-262's draft ("Let, Const, Using, and Await Using Declarations"):
		// the evaluation of a block ends by disposing the resources its using declarations bound ("Block",
		// "Runtime Semantics: Evaluation", DisposeResources)
		Release: model.ReleaseWhereStated,
		// "The Object Type": a value of the type is the object itself, so every name assigned it is the same object
		Aliasing: model.AliasingFree,
		// "Runtime Semantics: IteratorBindingInitialization": a parameter the arguments do not reach is undefined
		OmittedParameter: model.OmittedParameterGivesNothing,
		// "Runtime Semantics: EvaluateFunctionBody": a body evaluated past its end returns undefined
		WithoutResult: model.WithoutResultGivesNothing,
		// "The String Type": a String is a sequence of "16-bit unsigned integer values"
		CharacterWidth: model.CharacterWidthBits16,
		// "ECMAScript Language Types": none of the types of a value is a reference to a binding
		VariableAddress: model.VariableAddressNever,
		// TypeScript handbook "Type Compatibility": types are related by their members
		Subtypes: model.SubtypesByShape,
	}
}
