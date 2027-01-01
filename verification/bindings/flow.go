package bindings

import "github.com/corbulo-ai/scrinia/verification/model"

// The roles of operands that the failures are said of.
const (
	base     = "RoleBase"
	receiver = "RoleReceiver"
	callee   = "RoleCallee"
	bound    = "RoleBound" // of a method as a value: the object that it is of
	flows    = "RoleFlow"
	stored   = "RoleStored"
	keyed    = "RoleKey"
	sizes    = "RoleSize"
)

// whichNothing is of a language that has two values that say that there is no value.
const whichNothing = "which of the two values it is that say that there is none"

// Why it is not known whether something is there that is looked for.
const (
	notThere     = "whether there is an element at this key, or a value to receive"
	holdsNothing = "whether a variable that can hold values of several types counts as nothing once a value that is nothing, of a type of its own, has been put into it"
	notOfType    = "whether it is of the type that is asked for when the program runs"
)

var ways = of(Ways,
	Binding{Entry: "CNext", Means: "At the end of the first block control comes to the second.", Way: model.Next},
	Binding{Entry: "CTrue", Side: "true", Means: "Control takes this way exactly when the condition at the end of the block holds.", Way: model.Next},
	Binding{Entry: "CFalse", Side: "false", Means: "Control takes this way exactly when the condition at the end of the block does not hold.", Way: model.Next},
	Binding{Entry: "CDefault", Means: "Control takes this way exactly when none of the other arms can be taken.", Way: model.Next},
	Binding{Entry: "CBack", Means: "At the end of the block one more round of the loop begins.", Way: model.Back},
	Binding{Entry: "CBreak", Means: "At the end of the block the loop or choice around it is left.", Way: model.Next},
	Binding{Entry: "CContinue", Means: "At the end of the block the rest of this round of the loop is skipped.", Way: model.Next},
	Binding{Entry: "CGoto", Means: "At the end of the block control jumps to the second.", Way: model.Next},
	Binding{Entry: "CFallthrough", Means: "At the end of this arm control comes into the next one without its test.", Way: model.Next},
	Binding{Entry: "CSelectArm", Means: "Control takes this way only when the send or receive of this arm can be done, and then it is done.", Unsaid: "which arm is taken where several can be", Form: model.AValue, Way: model.Next},
	Binding{Entry: "CReturn", Means: "The function ends here once its deferred calls have run, and its caller has its result.", Unsaid: "whether a deferred call changes the result", Form: model.AValue, Way: model.Leave},
	Binding{Entry: "CPanic", Means: "At the end of the block a failure is raised; it is caught by the block this way leads to, or leaves the function.", Way: model.Raise},
	Binding{Entry: "CCleanup", Means: "Before the function is left from this block, this deferred call runs, if control came past where it was deferred.", Way: model.Cleanup},
	Binding{Entry: "CRecover", Means: "A deferred call stops the failure, and the function ends as if it had not failed."},
	Binding{Entry: "CExit", Past: true, Means: "Nothing after this call runs in this function: the call does not come back.", Unsaid: "whether it comes back after all, where the program can replace the function that is called", Form: model.Callees},
	Binding{Entry: "MayRaise", Within: true, Means: "Where an operation of the block fails, control comes to this handler and the rest of the block is not done.", Unsaid: "whether one fails", Form: model.ACall, Way: model.Raise},
)

var conditions = of(Conditions,
	Binding{Entry: "Truth", Means: "The condition holds exactly when the value is true.", Keeps: true},
	Binding{Entry: "Not", Means: "The condition holds exactly when the one in it does not."},
	Binding{Entry: "And", Means: "The condition holds exactly when all in it hold."},
	Binding{Entry: "Or", Means: "The condition holds exactly when at least one in it holds."},
	Binding{Entry: "Compare", Means: "The condition holds exactly when the operator that is named gives true of the two values."},
	Binding{Entry: "IsNil", Means: "The condition holds exactly when the value is nothing, of the kind that is compared with.", Unsaid: whichNothing, Form: model.AValue, Nothing: "nil"},
	Binding{Entry: "TypeTest", Means: "The condition holds exactly when the value is of the type that is asked for.", Unsaid: notOfType, Form: model.AValue, Finds: true, By: "TypeAssert"},
	Binding{Entry: "CommaOk", Means: "The condition holds exactly when the key, the value or the type that was asked for is there.", Unsaid: notThere, Form: model.AValue, Finds: true},
	Binding{Entry: "IterMore", Means: "The condition holds exactly when the loop has one more element to visit.", Unsaid: "whether it goes on for one more round here", Form: model.AValue, Finds: true, By: "IterNext"},
	Binding{Entry: "Untyped", Open: "what the condition is: it is written in a form that is not read", Form: model.AValue},
	Binding{Entry: "IsUndefined", Means: "The condition holds exactly when the value is the nothing that a variable has that was given none.", Unsaid: whichNothing, Form: model.AValue, Nothing: "undefined"},
	Binding{Entry: "IsNullish", Means: "The condition holds exactly when the value is nothing, of whichever kind the language has.", Nothing: AnyNothing},
	Binding{Entry: "Truthy", Means: "The condition holds exactly when the value counts as true in the language.", Unsaid: "whether an object counts as true, where its type has code of its own for that", Form: model.ACall, Keeps: true},
	Binding{Entry: "Middleware", Means: "The handler of the route runs only if this function hands the request on.", Unsaid: "when it does", Form: model.ACall},
)

var covers = of(Covers,
	Binding{Entry: "CoversAll", Means: "Where the test comes out the other way, the value is not nothing, of whichever kind the language has.", Unsaid: "whether what the value holds is nothing, where a value can hold another", Form: model.AValue},
	Binding{Entry: "CoversDeclared", Means: "Where the test comes out the other way, the value is not nothing, if it is of the type that is declared.", Unsaid: "whether it is of that type", Form: model.AValue},
	Binding{Entry: "CoversNone", Means: "Where the test comes out the other way, the value may still be nothing."},
)

var failures = of(Failures,
	Binding{Entry: "NilDeref", Means: "The operation fails if the object or function that it uses is nothing, and for that reason only then.", Unsaid: "what happens instead in a language that does not check it", Form: model.AValue, Checks: []model.CheckForm{model.CheckNever}, Fails: &Fails{Of: []string{base, receiver, callee, flows}, Does: model.Eq, Than: ThanNothing}, Harmless: []model.CheckForm{model.CheckNever}},
	Binding{Entry: "IndexRange", Means: "The operation fails when the index is not less than the number of elements.", Unsaid: "whether it fails for an index below 0, or counts it from the end", Form: model.AValue, Checks: []model.CheckForm{model.CheckNever}, Fails: &Fails{Of: []string{keyed}, Does: model.Ge, Than: ThanLength, Besides: &Besides{Does: model.Lt, Than: ThanZero, Ask: "whether an index below 0 makes the operation fail, and does not count from the end"}}},
	Binding{Entry: "SliceRange", Lacks: "the bounds of a part are not compared yet", Means: "The operation fails when the lower bound is above the upper one, when a bound is past the room the collection has, or when an array is made of a collection that is too short for it.", Unsaid: "whether it fails for a bound below 0, or counts it from the end", Form: model.AValue, Checks: []model.CheckForm{model.CheckNever}},
	Binding{Entry: "NilMapWrite", Means: "The operation fails exactly when the collection that is written to is nothing.", Checks: []model.CheckForm{model.CheckNever}, Fails: &Fails{Of: []string{base}, Does: model.Eq, Than: ThanNothing}},
	Binding{Entry: "FailedAssertion", Open: "whether the value is of the type that is asked for when the program runs", Form: model.AValue, Finds: true},
	Binding{Entry: "DivideByZero", Means: "The operation fails if it divides by a number that is 0, and for that reason only then.", Unsaid: "what happens instead in a language that does not check it", Form: model.AValue, Checks: []model.CheckForm{model.CheckNever}, Fails: &Fails{Of: []string{flows}, Does: model.Eq, Than: ThanZero}, Harmless: []model.CheckForm{model.CheckNever}},
	Binding{Entry: "MakeSize", Means: "The operation fails when the size is below 0.", Unsaid: "from which size on it is too large", Form: model.AValue, Checks: []model.CheckForm{model.CheckNever}, Fails: &Fails{Of: []string{sizes}, Does: model.Lt, Than: ThanZero, Each: true, Besides: &Besides{Does: model.Gt, Than: ThanLimit, Limit: "up to how many elements a new collection is surely not too large, whatever its elements and the machine are", Ask: "whether a new collection of more elements than that is too large here"}}},
	Binding{Entry: "SendOnClosed", Lacks: "whether the channel is closed by then is not followed yet", Means: "The operation fails exactly when the channel is closed.", Checks: []model.CheckForm{model.CheckNever}},
	Binding{Entry: "CloseInvalid", Lacks: "whether the channel is closed by then is not followed yet", Means: "The operation fails exactly when the channel is closed already or is nothing.", Checks: []model.CheckForm{model.CheckNever}},
	Binding{Entry: "NegativeShift", Means: "The operation fails exactly when the count is below 0.", Checks: []model.CheckForm{model.CheckNever}, Fails: &Fails{Of: []string{flows}, Does: model.Lt, Than: ThanZero}},
	Binding{Entry: "Overflow", Means: "The operation fails exactly when the type has no room for the exact result.", Checks: []model.CheckForm{model.CheckNever}, Fails: &Fails{Does: model.Exceeds}, Overflow: model.Stops},
	Binding{Entry: "OverflowChecked", Means: "In a build that checks for it, the operation fails exactly when the type has no room for the exact result; in any other it never fails for that.", Checks: []model.CheckForm{model.CheckNever}, Fails: &Fails{Does: model.Exceeds}, Overflow: model.WrapsStops},
	Binding{Entry: "PopEmpty", Lacks: "how many elements were added and taken is not followed yet", Means: "The operation fails exactly when the collection has no element.", Checks: []model.CheckForm{model.CheckNever}},
	Binding{Entry: "CorruptEncoding", Open: "which bytes are stored", Form: model.AValue},
	Binding{Entry: "EnumRange", Open: "which numbers the enumeration has", Form: model.AValue},
	Binding{Entry: "Uninitialized", Open: "whether the variable has been given a value by then", Form: model.AValue},
	Binding{Entry: "CalleeMayPanic", Open: "when this function of a library fails", Form: model.ACall},
)
