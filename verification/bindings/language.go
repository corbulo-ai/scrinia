package bindings

import (
	"slices"

	"github.com/corbulo-ai/scrinia/verification/model"
)

const byTheBuild = "how the program was built"

// languages are the facts of the language profile: each is a list of its own.
// failsBeside is of a failure that does not go to a caller, since there is none.
const failsBeside = "whether a failure that nothing stops in work that runs beside ends the whole program, or that work alone, and whether it reaches who waits for the work"

var languages = slices.Concat(
	of(WholeNumbers,
		Binding{Entry: "Wraps", Means: "Where the result of an operator on whole numbers has no room in its type, its highest binary digits are lost and the program continues.", Follows: []Follow{TypesHold, DigitsLost}},
		Binding{Entry: "Fails", Means: "Where the result of an operator on whole numbers has no room in its type, the operation fails, unless the code turns that off.", Unsaid: "where the code turns it off", Form: model.AValue, Follows: []Follow{TypesHold, DigitsLost}},
		Binding{Entry: "Unbounded", Means: "Every whole number has room.", Unsaid: "whether a number of a library's own type has", Form: model.AValue},
		Binding{Entry: "Floating", Means: "Every number is a floating one, whole numbers too, but those of the type for whole numbers of any size.", Unsaid: "what operators on binary digits give", Form: model.AValue},
		Binding{Entry: "UndefinedWhenSigned", Means: "Where the result of an operator on whole numbers without a sign has no room in its type, its highest binary digits are lost.", Unsaid: "what happens where one with a sign has no room", Form: model.AValue, Follows: []Follow{TypesHold, DigitsLostSignless}},
		Binding{Entry: "FailsOrWraps", Means: "Where the result of an operator on whole numbers has no room in its type, the operation fails or its highest binary digits are lost, the same everywhere in one build.", Unsaid: byTheBuild, Form: model.AValue, Follows: []Follow{TypesHold, DigitsLost}},
	),
	of(Nothings,
		Binding{Entry: "OneValue", Means: "There is one value that says that there is no value.", Follows: []Follow{OneNothing}},
		Binding{Entry: "TwoValues", Means: "There are two different values that say that there is no value."},
		Binding{Entry: "OptionalOnly", Means: "A value can be missing only where its type says so.", Follows: []Follow{OneNothing}},
		Binding{Entry: "ZeroAddress", Means: "A missing address is the address 0; no other type can be without a value.", Follows: []Follow{OneNothing}},
	),
	of(TypesAndNothing,
		Binding{Entry: "Never", Means: "A declared type does not say that a variable that refers to an object is not nothing."},
		Binding{Entry: "Always", Means: "A variable is nothing only where its declared type allows it.", Unsaid: "whether code that the compiler does not check breaks this", Form: model.AValue, Follows: []Follow{TypeRulesOut}},
		Binding{Entry: "BuildSetting", Open: "whether a declared type rules nothing out: a setting of the build decides it", Form: model.AValue},
	),
	of(MissingReads,
		Binding{Entry: "Fails", Means: "Reading an index past the end of a collection fails."},
		Binding{Entry: "GivesNothing", Means: "Reading an index past the end of a collection gives nothing, and the program continues."},
		Binding{Entry: "Undefined", Open: "what reading past the end of a collection does", Form: model.AValue},
	),
	of(FailuresTravel,
		Binding{Entry: "Returned", Means: "A function that fails gives its failure back as a result, and the caller continues with it.", Unsaid: "where a failure of the second kind goes, that is raised unless it is stopped; and " + failsBeside, Form: model.ACall, Follows: []Follow{FailureGiven}},
		Binding{Entry: "Raised", Means: "A failure leaves every function up to the first one that catches one of its kind.", Unsaid: failsBeside, Form: model.ACall},
		Binding{Entry: "TransactionUndone", Means: "A failure undoes every change of state of the message it happens in and of those sent from there, and is raised in the caller; where nothing catches it, the whole transaction is undone.", Unsaid: "whether the caller only has it as a result, where the message was sent by a call that reports it so", Form: model.ACall, Message: true},
	),
	of(Truths,
		Binding{Entry: "OnlyTrue", Means: "Only the value true counts as true."},
		Binding{Entry: "NotNothing", Means: "Every value counts as true but false and nothing; 0 and an empty text count as true."},
		Binding{Entry: "NotZero", Means: "A number counts as true exactly when it is not 0, and a reference exactly when it is not nothing.", Follows: []Follow{WholeIfNotZero, NumberIfNotZero}},
		Binding{Entry: "NotZeroOrEmptyText", Means: "Every value counts as true but false, nothing, 0, what is no number, and the empty text.", Follows: []Follow{WholeIfNotZero}},
		Binding{Entry: "TypeDecides", Means: "Every value counts as true but false, nothing, 0 and what is empty, unless its type has code of its own for that.", Unsaid: "whether its type has", Form: model.ACall, Follows: []Follow{WholeIfNotZero, NumberIfNotZero}},
	),
	of(OperatorsRunCode,
		Binding{Entry: "No", Means: "An operator never runs a function of the program.", Follows: []Follow{OperatorOnly}},
		Binding{Entry: "Yes", Means: "An operator on objects may run a function that their type has for it.", Unsaid: "which function that is", Form: model.Callees},
	),
	of(Turns,
		Binding{Entry: "AnyOperation", Means: "Another actor may run between any two operations of this one."},
		Binding{Entry: "OnlyAtWaits", Means: "Another actor runs only while this one waits.", Unsaid: "whether parts of the program run beside it on memory they share", Form: model.Together},
		Binding{Entry: "NeverInTransaction", Means: "No other actor runs before the transaction has ended; only a contract that is called may call back into this one."},
	),
	of(Releases,
		Binding{Entry: "WhereStated", Means: "What was taken is given back where the code says so, and it can say so once for every way out.", Unsaid: "whether it is given back earlier or later without that, when nothing refers to it any more", Form: model.ACall},
		Binding{Entry: "EndOfScope", Means: "What was taken is given back when the variable that owns it then ends, on every way out.", Unsaid: "whether it has been handed on to another owner, or is kept from being given back", Form: model.Places},
		Binding{Entry: "OnlyExplicit", Means: "What was taken is given back only by a call that control comes to."},
	),
	of(Aliasing,
		Binding{Entry: "Free", Means: "Two variables may refer to one object, and what is changed through one is seen through the other."},
		Binding{Entry: "OneAtATime", Means: "While an object can be changed through one variable, it can be read and changed through no other, unless its type allows a change through a shared reference.", Unsaid: "whether its type does, as a lock or an atomic does, and whether code that the compiler does not check breaks this", Form: model.SameObject},
	),
	of(LeftOut,
		Binding{Entry: "Impossible", Means: "A call always passes every parameter that has no default."},
		Binding{Entry: "Fails", Means: "A call that leaves out a parameter without a default fails before the body of the function begins."},
		Binding{Entry: "GivesNothing", Means: "A parameter that the call leaves out and that has no default is nothing."},
	),
	of(WithoutResult,
		Binding{Entry: "Impossible", Means: "A function that has a result never ends without giving one."},
		Binding{Entry: "GivesNothing", Means: "The result of a function that ends without giving one is nothing.", Follows: []Follow{EndsWithNothing}},
	),
	of(Characters,
		Binding{Entry: "Bits8", Means: "The length of a text counts its bytes."},
		Binding{Entry: "Bits16", Means: "The length of a text counts units of 16 bits; a rare character has two."},
		Binding{Entry: "Bits32", Means: "The length of a text counts its characters."},
	),
)
