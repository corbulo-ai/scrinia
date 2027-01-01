package model

import (
	"math/big"
	"regexp"
	"slices"
)

// Value is one value of a procedure: computed from others of it, given by a constant, or not known.
type Value struct {
	Of       Subject   `json:"of"`
	Does     Operation `json:"does"`
	Is       Domain    `json:"is"`
	Args     []int     `json:"args,omitempty"` // in Procedure.Values; of an OfStep that makes something, what is put into it then
	Constant string    `json:"constant,omitempty"`
	Overflow Overflow  `json:"overflow,omitempty"`
	// Block is that of a Meet: it has a value for each way into the block, in the order of the blocks they come from and of
	// the ways of each, those back to the head of a loop too, so a value may rest on one that comes after it.
	Block int       `json:"block,omitempty"`
	By    *Position `json:"by,omitempty"` // of an OfStep: the step, in the same procedure
	Open  int       `json:"open"`         // of an Unknown, a Cast, a Length and a Ne, in Model.Open; else None
}

// Operation is what a value is computed by.
type Operation string

// The closed list of operations.
const (
	Constant  Operation = "Constant"  // Value.Constant
	Parameter Operation = "Parameter" // what a caller passes
	OfStep    Operation = "OfStep"    // what the step Value.By gives: what it finds in a state, what it makes, or what the procedure it runs gives
	Unknown   Operation = "Unknown"   // Value.Open says what is not known
	Meet      Operation = "Meet"      // Args has a value for each way into Value.Block
	Choice    Operation = "Choice"    // Args[1] where the truth Args[0] holds, else Args[2]
	Cast      Operation = "Cast"      // Args[0] under another type: the same object or number; Value.Open, where there is one, is whether nothing is still nothing then

	// Length is how many elements Args[0] has when it is asked, a whole number not below 0; two lengths of one value are the
	// same number, or where there is a Value.Open if that is answered so. Args[1], where it is there, is how many it was made with.
	Length Operation = "Length"
	// KeyOf is an index or a key that the collection Args[0] has when a loop over it comes to it, in each round another one.
	// Where there is more, the keys are whole numbers: where the truth Args[1] holds, that the loop goes on, it is from 0 on
	// and below Args[2].
	KeyOf Operation = "KeyOf"
	// Refer is the reference to a variable, a field or an element, or the function, that Value.Of names: of the object Args[0],
	// where there is one, at the key Args[1]. It is never nothing, and one of the same is the same.
	Refer Operation = "Refer"
	// Default is what a variable has that was given no value: nothing, where its type may be nothing. Each is a value of its own,
	// for it may be an object that has nothing in it yet; whether that one is nothing no code can ask.
	Default Operation = "Default"

	Add    Operation = "Add"
	Sub    Operation = "Sub"
	Mul    Operation = "Mul"
	Quo    Operation = "Quo" // of numbers with a width: rounded toward 0 or down, which the graph does not say
	Rem    Operation = "Rem" // likewise
	Neg    Operation = "Neg"
	Min    Operation = "Min"
	Max    Operation = "Max"
	And    Operation = "And" // to Not, bit by bit
	Or     Operation = "Or"
	Xor    Operation = "Xor"
	AndNot Operation = "AndNot"
	Not    Operation = "BitNot"
	Shl    Operation = "Shl" // the count, Args[1], is a constant below every width
	Shr    Operation = "Shr"
	UShr   Operation = "UShr"
	Resize Operation = "Resize" // the same number in another width

	// Eq to Ge are of two numbers; of two texts, that they are equal or how they are ordered; and of any other two what the
	// operator of the language says, which is that they are equal where they are one object or one number. A Ne with a
	// Value.Open is that Args[0] counts as true in a condition: where it is no number, that is what is open.
	Eq      Operation = "Eq"
	Same    Operation = "Same" // the two are one object: two that are not equal never are, and two equal numbers or texts need not be
	Ne      Operation = "Ne"
	Lt      Operation = "Lt"
	Le      Operation = "Le"
	Gt      Operation = "Gt"
	Ge      Operation = "Ge"
	Neither Operation = "Neither" // the truth that Args[0] does not hold
	Both    Operation = "Both"
	Either  Operation = "Either"
	Exceeds Operation = "Exceeds" // the type of Args[0] has no room for the exact result of what it is computed by
)

// Nothing is the constant that is no value: null, nil or what else the language calls it.
const Nothing = "nothing"

// Kind is what a value is.
type Kind string

// The kinds of values.
const (
	Whole    Kind = "Whole"    // a whole number
	Number   Kind = "Number"   // a number that may have a fraction or be none (NaN)
	Truth    Kind = "Truth"    // true or false
	NoNumber Kind = "NoNumber" // a text or a collection
	Other    Kind = "Other"    // anything: it may be a number and may be none
)

// Domain is the values a value may have.
type Domain struct {
	Kind Kind `json:"kind"`
	// Bits are the widths a whole number may have, more than one where the platform decides: what is said of the
	// function has to hold in each. Empty: no bound.
	Bits   []int  `json:"bits,omitempty"`
	Signed bool   `json:"signed,omitempty"`
	Named  string `json:"named,omitempty"` // the graph's name of the type, for the kind Other
	// Nothing says that it may also be nothing: null, nil or what else the language calls it.
	Nothing bool `json:"nothing,omitempty"`
}

// Overflow is what happens where a result has no place in its domain.
type Overflow string

// The kinds of overflow.
const (
	Never      Overflow = ""           // there is no bound
	Wraps      Overflow = "Wraps"      // it is taken modulo the width
	Stops      Overflow = "Stops"      // control does not come past it
	WrapsStops Overflow = "WrapsStops" // one or the other, by the build
	AnyValue   Overflow = "AnyValue"   // it may then be any value of the domain
)

var digits = regexp.MustCompile(`^-?(0|[1-9]\d*)$`)

// Holds says whether the whole number s has a place in the domain, whatever the width.
func (d Domain) Holds(s string) bool {
	if !digits.MatchString(s) {
		return false
	}
	n, _ := new(big.Int).SetString(s, 10)
	for _, bits := range d.Bits {
		low, high := new(big.Int), new(big.Int).Lsh(big.NewInt(1), uint(bits))
		if d.Signed {
			high.Rsh(high, 1)
			low.Neg(high)
		}
		if n.Cmp(low) < 0 || n.Cmp(high) >= 0 {
			return false
		}
	}
	return true
}

// Same says whether the two are one domain.
func (d Domain) Same(as Domain) bool {
	return d.Kind == as.Kind && d.Signed == as.Signed && d.Named == as.Named && d.Nothing == as.Nothing && slices.Equal(d.Bits, as.Bits)
}
