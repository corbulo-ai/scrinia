// Package bindings gives every entry of the graph's closed lists its meaning in a model, once and for all code, or says why
// it has none. An entry without a meaning, or with one that nothing uses yet, is an open part of the model it comes up in,
// never left out of it.
//
// It names no kind of the map, no rule, no language and no library. What languages do differently is a list of its own: the
// facts of the language profile.
package bindings

import (
	"cmp"
	"fmt"
	"slices"

	"github.com/corbulo-ai/scrinia/verification/model"
)

// Holder is what the state is part of that an operation reads or writes.
type Holder string

// The holders. An operation that takes a reference to one of them has it too: what is done through it is done to that state.
const (
	OfField       Holder = "a field of the object"
	OfApplication Holder = "a variable of the application" // there is one of it
	OfElements    Holder = "the elements of a collection"
	OfReference   Holder = "what a reference leads to"
)

// AnyNothing is each of the values that say that there is no value.
const AnyNothing = "any"

// Binding is the line of one entry.
type Binding struct {
	List  string
	Entry string
	// Means is what is true of the program wherever the graph gives the entry: a sentence that a person can say true or
	// false of. A result that rests on the entry prints it.
	Means string
	// Unsaid is what the meaning leaves open.
	Unsaid string
	// Open is why the entry has no meaning. A line has one of Means and Open.
	Open string
	// Lacks is what of the meaning a model does not use yet, where the entry comes up in one. The graph lacks nothing there.
	Lacks string
	// Form is what an answer to Open or Unsaid looks like.
	Form model.OpenForm

	// Below is what a model uses of the meaning. A line that has nothing of it is an open part too, until a check that rests
	// on it is run.

	// Does is the operation of an operator or a conversion on numbers, OfTruths that on truths.
	Does     model.Operation
	OfTruths model.Operation
	// Sized says that Does is of whole numbers with a width alone.
	Sized bool
	// Mirrored is, of a comparison, the operator that says the same with the operands changed over, and Denies says of an operator
	// that it is true where the two are not equal.
	Mirrored string
	Denies   bool
	// Loose says of a comparison that the language converts the two first, by rules of its own.
	Loose bool
	// Overflow is what becomes of a number that has no room where an operation may fail in this way.
	Overflow model.Overflow
	// Gives is the operation of a value that is computed from no numbers.
	Gives model.Operation
	// Keeps says that what a function made in another has is a copy, that the result of a conversion is the value itself under another type, and that a condition is the value itself
	// as a truth.
	Keeps bool
	// Counts says that the result of a conversion to a truth is whether the value counts as true.
	Counts bool
	// Said is how a person names what the operation gives; %s stands for the name that it has, else for what it is made of.
	Said string
	// Is is the kind of the values of a basic type, or of what an operation gives whatever its type, and Signless says that none of them is below 0.
	Is       model.Kind
	Signless bool
	// Itself says of a gap of a list of calls that it is a call that may be one of them: where that stands, it says so itself.
	Itself bool
	// On is the role of the operand that the operation works on, where that is no receiver and no base.
	On string
	// Acts is what an operation, an event or the use of a store does to the state it is of, and Of which state that is.
	Acts model.Action
	Of   Holder
	// Finds says that what the operation or the condition tells is whether something is there: an element, a value, a type, and of a
	// failure that the operation fails exactly where it is not; By
	// is the operation beside the condition that looks for it, "" for the one that the condition is said of. Missing is why
	// it is not known of an operation whose second result tells it.
	Finds   bool
	By      string
	Missing string
	// Nothing is the value that a condition compares with, as the graph writes it; AnyNothing where it is each that says that
	// there is no value.
	Nothing string
	// Checks are what should hold where the entry stands.
	Checks []model.CheckForm
	// Fails is when an operation fails in this way.
	Fails *Fails
	// Harmless are the checks that do not depend on what the line leaves unsaid. Each other one has it for an open part.
	Harmless []model.CheckForm
	// Plain says of an operation that it cannot fail in any language.
	Plain bool
	// Way is what a way between two blocks is, or the one that is left after a call that does not come back.
	Way model.WayKind
	// New says that the result is there because it was just made or named: it is never nothing.
	New bool
	// Filled says that what is made has as many elements as the size that is asked for, where that size may make it fail.
	Filled bool
	// Outside says that whoever is outside the program chooses the value.
	Outside bool
	// Later says of a mode of a call that what it runs runs when the function around it is left.
	Later bool
	// Numbered says of a form of types, or of what a loop goes over, that the elements have the numbers from 0 on, and Counted of
	// what a loop goes over that its keys are the numbers from 0 on below the operand.
	Numbered, Counted bool
	// Room says of a length that it is for how many elements there is room.
	Room bool
	// Waits says of an effect that an actor may wait here for what another one does; an event may say for what.
	Waits bool
	// Adds is what is added to a count, where that is not what is passed.
	Adds string
	// Side is the truth of the condition for which control takes a way, Within that it takes it where an operation in the block
	// fails, and Past that it does not go on past the call that the way is of.
	Side         string
	Within, Past bool
	// Final says that the program ends in the call.
	Final bool
	// Message says that what is called runs as a message of its own (model.Run), and Here that it works on the state of the object
	// that calls it.
	Message, Here bool
	// Chosen is, of what a value may come from, who chooses it.
	Chosen Chooser
	// Text says that a text that goes in is there, unchanged, in what comes out: of what an operation is given or finds, of the
	// operands of an operator or a conversion, and of the arguments of a library call.
	Text bool
	// NoText says that nothing of a text that goes in is left in what comes out.
	NoText bool
	// Alone says that what comes out is computed from what goes in and from nothing else.
	Alone bool
	// Uncalled says of a class of files that nothing in the application calls what is in one.
	Uncalled bool
	// Elsewhere says of an origin that others than the sender of what the program receives had the value there.
	Elsewhere bool
	// OfObject says of a kind of function that it belongs to an object: who has the object may run it. IsFunction says of a type that its
	// values are functions.
	OfObject, IsFunction bool
	// Follows is what a model takes for true of a language because of its answer.
	Follows []Follow
}

// Follow is something that an answer of the language profile entails.
type Follow string

// What follows from the answers. Of a language with several dialects it does only where it follows from each of theirs.
const (
	TypesHold          Follow = "a number is of the type that the code declares, with its width"
	DigitsLost         Follow = "a number without room loses its highest digits where the operation does not fail"
	DigitsLostSignless Follow = "so does one without a sign"
	OneNothing         Follow = "only one value says that there is none"
	TypeRulesOut       Follow = "a value of a type that does not allow it is never nothing"
	FailureGiven       Follow = "a call that fails gives its failure back as a result, and control goes on after it"
	OperatorOnly       Follow = "an operator runs no function of the program"
	EndsWithNothing    Follow = "a function that ends without a result gives nothing"
	WholeIfNotZero     Follow = "a whole number counts as true exactly when it is not 0"
	NumberIfNotZero    Follow = "a number with a fraction counts as true exactly when it is not 0"
	KeepsLength        Follow = "a collection has as many elements as when it was made, as long as it exists"
)

// Fails is a comparison that holds exactly when an operation fails: of its operand that has the first of the roles that
// one of them has; the last where several have it.
type Fails struct {
	Of   []string
	Does model.Operation // Exceeds is of the operation's own value
	Than string          // see the constants
	// Each says that it fails where the comparison holds of any operand that has the role.
	Each bool
	// Besides is what the line leaves unsaid and the operation may fail for too.
	Besides *Besides
}

// Besides is a comparison of the same operand for which the operation may fail too: whether it does is what Ask asks, of the
// language, or of the place where the operand is compared with a Limit, a number that is asked of the language.
type Besides struct {
	Does  model.Operation
	Than  string
	Limit string
	Ask   string
}

// What an operand is compared with.
const (
	ThanZero    = "zero"
	ThanNothing = "nothing"
	ThanLength  = "length" // of the collection that the operation works on
	ThanLimit   = "limit"  // see Besides
)

// The lists, by the name of the enumeration that defines them in the graph's schema or the index's model.
const (
	Operations       = "OpKind"
	Operators        = "OperatorKind"
	Conversions      = "ConvertKind"
	OperandRoles     = "OperandRole"
	Exposures        = "ExposureState"
	BasicTypes       = "BasicKind"
	Captures         = "CaptureMode"
	Definitions      = "DefinitionReason"
	Ways             = "FlowEdge"
	Conditions       = "ConditionKind"
	Covers           = "AbsentCover"
	Failures         = "Panic"
	Events           = "EventKind"
	SyncObjects      = "SyncObjectKind"
	Anchors          = "LockAnchor"
	SameInstances    = "SameInstance"
	Closers          = "Closer"
	Effects          = "Effect"
	CallModes        = "CallMode"
	Callbacks        = "CallbackWhen"
	Classes          = "CodeClass"
	FunctionKinds    = "FunctionKind"
	NoReturns        = "NoReturnKind"
	ArgumentForms    = "ArgumentForm"
	CallRuns         = "CallRun"
	Roles            = "CallRoleFact"
	StoreModes       = "StoreMode"
	StoreRoles       = "StoreRole"
	Gaps             = "GapKind"
	WholeNumbers     = "WholeNumbers"
	Nothings         = "Nothing"
	TypesAndNothing  = "TypeExcludesNothing"
	MissingReads     = "MissingRead"
	FailuresTravel   = "FailureTravels"
	Truths           = "Truth"
	OperatorsRunCode = "OperatorRunsCode"
	Turns            = "Turns"
	Releases         = "Release"
	Aliasing         = "Aliasing"
	LeftOut          = "OmittedParameter"
	WithoutResult    = "WithoutResult"
	Characters       = "CharacterWidth"
	Addresses        = "VariableAddress"
	Subtypes         = "Subtypes"
	OriginKinds      = "OriginKind"
	InputSources     = "InputSource"
	EntryKinds       = "EntryKind"
	TypeForms        = "TypeForm"
	IterSources      = "IterSource"
)

// Table is every line.
func Table() []Binding { return slices.Clone(table) }

var table = slices.Concat(operations, operators, conversions, operandRoles, exposures, basicTypes, captures, definitions, ways, conditions, covers,
	failures, events, syncObjects, anchors, sameInstances, closers, effects, callModes, callbacks, classes, functionKinds, noReturns, argumentForms, callRuns,
	roles, storeModes, storeRoles, gaps, languages, originKinds, inputSources, entryKinds, typeForms, iterSources)

// of are the lines of a list.
func of(list string, lines ...Binding) []Binding {
	for i := range lines {
		lines[i].List = list
	}
	return lines
}

type key struct{ list, entry string }

var byEntry = func() map[key]Binding {
	out := make(map[key]Binding, len(table))
	for _, b := range table {
		k := key{b.List, b.Entry}
		if _, twice := out[k]; twice {
			panic(fmt.Sprintf("bindings: %s of %s has two lines", b.Entry, b.List))
		}
		out[k] = b
	}
	return out
}()

// Of is the line of an entry, false where it has none.
func Of(list, entry string) (Binding, bool) {
	b, ok := byEntry[key{list, entry}]
	return b, ok
}

// because is why something is not known: the reason, and its words for this place.
type because struct {
	model.Reason
	text string
}

// open is the open part for that reason.
func (w because) open(form model.OpenForm, about model.Subject) model.Open {
	return model.Open{Form: form, About: []model.Subject{about}, Reason: w.Reason, Why: w.text}
}

// unsaid is why the line does not tell all, with the words of the line; what it says of a model that does not use it yet comes first.
func (l Binding) unsaid() because {
	if l.Lacks != "" {
		return because{model.NotUsed, l.Lacks}
	}
	if text := cmp.Or(l.Open, l.Unsaid); text != "" {
		return because{model.OfEntry, text}
	}
	return because{}
}
