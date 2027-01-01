package bindings

import "github.com/corbulo-ai/scrinia/verification/model"

const (
	noFit      = "what the result is where it has no room for it, or has a fraction"
	noComplex  = "a model has no numbers of two parts yet"
	byLayout   = "it is decided by the compiler and the machine"
	unchecked  = "whether the value is of its declared type, where the language does not check that"
	looseRules = "whether the two count as equal: the language converts them first, by rules of its own"
)

var operators = of(Operators,
	Binding{Entry: "Add", Text: true, Means: "Of two whole numbers, the result is their sum, if the type has room for it.", Unsaid: noFit, Form: model.AValue, Does: model.Add},
	Binding{Entry: "Sub", Means: "Of two whole numbers, the result is the first less the second, if the type has room for it.", Unsaid: noFit, Form: model.AValue, Does: model.Sub},
	Binding{Entry: "Mul", Means: "Of two whole numbers, the result is their product, if the type has room for it.", Unsaid: noFit, Form: model.AValue, Does: model.Mul},
	Binding{Entry: "Quo", Means: "Of two whole numbers of a fixed width, the result is the first divided by the second, without its fraction, if the type has room for it.", Unsaid: "whether a result below 0 is rounded toward 0 or down, and what it is where it does not fit", Form: model.AValue, Does: model.Quo, Sized: true},
	Binding{Entry: "Rem", Means: "Of two whole numbers, the result is what is left of the first when it is divided by the second: it is nearer to 0 than the second, and the first less it is a multiple of the second.",
		Unsaid: "whether it has the sign of the first or of the second", Form: model.AValue, Does: model.Rem},
	Binding{Entry: "And", Lacks: "operators on binary digits are computed only of whole numbers with a width", Means: "Of two whole numbers, the result has a 1 in each binary digit where both have a 1; of two truths, it is true, or 1, exactly when both are.", Does: model.And, OfTruths: model.Both, Sized: true},
	Binding{Entry: "Or", Lacks: "operators on binary digits are computed only of whole numbers with a width", Means: "Of two whole numbers, the result has a 1 in each binary digit where at least one has a 1; of two truths, it is true, or 1, exactly when at least one is.", Does: model.Or, OfTruths: model.Either, Sized: true},
	Binding{Entry: "Xor", Lacks: "operators on binary digits are computed only of whole numbers with a width", Means: "Of two whole numbers, the result has a 1 in each binary digit where exactly one has a 1.", Does: model.Xor, Sized: true},
	Binding{Entry: "AndNot", Lacks: "operators on binary digits are computed only of whole numbers with a width", Means: "Of two whole numbers, the result has a 1 in each binary digit where the first has a 1 and the second has a 0.", Does: model.AndNot, Sized: true},
	Binding{Entry: "Shl", Lacks: "only a count that is a constant below the width is computed", Means: "Of a whole number, the binary digits are moved up by the count and zeros come in below, if the count is less than the width of the type and nothing is moved out.", Unsaid: "the result of a count that is not a constant below the width, and what comes of digits that are moved out where the graph and the facts of the language do not say it", Form: model.AValue, Does: model.Shl, Sized: true},
	Binding{Entry: "Shr", Lacks: "only a count that is a constant below the width is computed", Means: "Of a whole number, the binary digits are moved down by the count, if that is less than the width of the type; above come in ones if the number is below 0, else zeros.", Unsaid: "the result of a count that is not a constant below the width", Form: model.AValue, Does: model.Shr, Sized: true},
	Binding{Entry: "UShr", Lacks: "only a count that is a constant below the width is computed", Means: "Of a whole number, the binary digits are moved down by the count and zeros come in above, if the count is less than the width of the type.", Unsaid: "the result of a count that is not a constant below the width", Form: model.AValue, Does: model.UShr, Sized: true},
	Binding{Entry: "Eq", Means: "Of two numbers or two truths, the result is true exactly when they are equal.", Unsaid: "whether the two count as equal, where their type has code of its own for that", Form: model.SameObject, Does: model.Eq, Mirrored: "Eq"},
	Binding{Entry: "Ne", Means: "Of two numbers or two truths, the result is true exactly when they are not equal.", Unsaid: "whether the two count as equal, where their type has code of its own for that", Form: model.SameObject, Does: model.Ne, Mirrored: "Ne", Denies: true},
	Binding{Entry: "Lt", Means: "Of two numbers, the result is true exactly when the first is less than the second.", Unsaid: "which of the two comes first, where their type has code of its own for that", Form: model.AValue, Does: model.Lt, Mirrored: "Gt"},
	Binding{Entry: "Le", Means: "Of two numbers, the result is true exactly when the first is less than the second or equal to it.", Unsaid: "which of the two comes first, where their type has code of its own for that", Form: model.AValue, Does: model.Le, Mirrored: "Ge"},
	Binding{Entry: "Gt", Means: "Of two numbers, the result is true exactly when the first is greater than the second.", Unsaid: "which of the two comes first, where their type has code of its own for that", Form: model.AValue, Does: model.Gt, Mirrored: "Lt"},
	Binding{Entry: "Ge", Means: "Of two numbers, the result is true exactly when the first is greater than the second or equal to it.", Unsaid: "which of the two comes first, where their type has code of its own for that", Form: model.AValue, Does: model.Ge, Mirrored: "Le"},
	Binding{Entry: "Not", Means: "The result is true, or 1, exactly when the operand does not count as true in the language.", Unsaid: "whether an object counts as true, where its type has code of its own for that", Form: model.ACall, OfTruths: model.Neither},
	Binding{Entry: "Neg", Means: "Of a whole number, the result is the number with the other sign, if the type has room for it.", Unsaid: noFit, Form: model.AValue, Does: model.Neg},
	Binding{Entry: "Plus", Lacks: "the sign alone is not computed", Means: "Of a number, the result is the number itself.", Unsaid: "the result of any other value", Form: model.AValue},
	Binding{Entry: "BitNot", Lacks: "operators on binary digits are computed only of whole numbers with a width", Means: "Of a whole number, the result has a 1 in each binary digit where the number has a 0, and a 0 where it has a 1.", Does: model.Not, Sized: true},
	Binding{Entry: "Len", Means: "The result is how many elements the collection has, or how many units the text has that the language counts: a whole number that is not below 0.", Unsaid: "which number it is", Form: model.AValue, Does: model.Length},
	Binding{Entry: "Cap", Means: "The result is how many elements the collection has room for: a whole number that is not below its length.", Unsaid: "which number it is", Form: model.AValue, Does: model.Length, Room: true},
	Binding{Entry: "Min", Means: "Of two whole numbers, the result is the smaller.", Does: model.Min},
	Binding{Entry: "Max", Means: "Of two whole numbers, the result is the greater.", Does: model.Max},
	Binding{Entry: "Complex", Means: "The result is the number that has the two as its parts.", Lacks: noComplex},
	Binding{Entry: "Real", Means: "The result is the first part of a number that has two.", Lacks: noComplex},
	Binding{Entry: "Imag", Means: "The result is the second part of a number that has two.", Lacks: noComplex},
	Binding{Entry: "SizeOf", Open: byLayout, Form: model.AValue},
	Binding{Entry: "AlignOf", Open: byLayout, Form: model.AValue},
	Binding{Entry: "OffsetOf", Open: byLayout, Form: model.AValue},
	Binding{Entry: "LooseEq", Loose: true, Open: looseRules, Form: model.AValue},
	Binding{Entry: "LooseNe", Loose: true, Open: looseRules, Form: model.AValue, Denies: true},
	Binding{Entry: "Exp", Means: "Of two numbers, the result is the first to the power of the second.", Unsaid: noFit, Form: model.AValue, Lacks: "powers are not computed yet"},
	Binding{Entry: "TypeOf", Open: "which type the value has when the program runs", Form: model.AValue},
	Binding{Entry: "In", Means: "The result is true exactly when the second has the first in it.", Lacks: "what a collection or a text has in it is not followed yet"},
	Binding{Entry: "Is", Means: "The result is true exactly when the two are one object.", Unsaid: "whether they are", Form: model.SameObject, Gives: model.Same},
)

const beforeType = "It is a constant that takes the type of the place where it is used"

var basicTypes = of(BasicTypes,
	Binding{Entry: "Bool", Means: "The value is true or false.", Unsaid: unchecked, Form: model.AValue, Is: model.Truth},
	Binding{Entry: "Int", Means: "The value is a whole number that fits the width of the type; it may be below 0.", Unsaid: unchecked, Form: model.AValue, Is: model.Whole},
	Binding{Entry: "Uint", Means: "The value is a whole number that is not below 0 and fits the width of the type.", Unsaid: unchecked, Form: model.AValue, Is: model.Whole, Signless: true},
	Binding{Entry: "Float", Means: "The value is a number that may have a fraction, or it is none, such as 0 divided by 0.", Unsaid: unchecked, Form: model.AValue, Is: model.Number},
	Binding{Entry: "Complex", Means: "The value is a number of two parts, each of which may have a fraction.", Lacks: noComplex},
	Binding{Entry: "String", Means: "The value is a text; it is no number.", Unsaid: unchecked, Form: model.AValue, Is: model.NoNumber, Numbered: true, Follows: []Follow{KeepsLength}},
	Binding{Entry: "UnsafePointer", Open: "what it refers to", Form: model.SameObject},
	Binding{Entry: "UntypedInt", Means: beforeType + "; until then it is a whole number of any size."},
	Binding{Entry: "UntypedFloat", Means: beforeType + "; until then it is a number that may have a fraction."},
	Binding{Entry: "UntypedRune", Means: beforeType + "; until then it is the number of a character."},
	Binding{Entry: "UntypedString", Means: beforeType + "; it is a text.", Numbered: true, Follows: []Follow{KeepsLength}},
	Binding{Entry: "UntypedBool", Means: beforeType + "; it is true or false."},
	Binding{Entry: "UntypedNil", Means: "The value is nothing."},
	Binding{Entry: "Any", Open: "of which type the value is", Form: model.AValue},
	Binding{Entry: "Unknown", Open: "of which type the value is", Form: model.AValue},
	Binding{Entry: "Never", Means: "No value of this type ever exists: control does not come past the expression."},
	Binding{Entry: "Void", Means: "The type says that there is no value to be used."},
	Binding{Entry: "Undefined", Means: "The value is the nothing that a variable has that was given none."},
	Binding{Entry: "Symbol", Means: "The value is equal to itself alone."},
	Binding{Entry: "BigInt", Means: "The value is a whole number of any size.", Unsaid: unchecked, Form: model.AValue, Is: model.Whole},
	Binding{Entry: "Object", Means: "The value is an object, and no number, text or truth.", Unsaid: unchecked, Form: model.AValue},
)
