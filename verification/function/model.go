// Package function makes the model of one function, and of those who call it (join), from the graph's answers alone (spec
// 48, section 8b): its blocks, the ways between them with what decides each, the values computed on them by a closed list
// of operations, and the places that may fail. What the graph does not say, or this package is not sure of, is an unknown
// value with its operation and its place. It knows no engine, and the import rules keep it from starting a process:
// package smt puts the model to one.
package function

import "github.com/corbulo-ai/scrinia/verification/model"

// Function is one function as the graph gives it.
type Function struct {
	Name     string
	Language string
	Values   []Value   // each names only values before it
	Blocks   []Block   // the first is the entry
	Places   []Failure // in the order of the blocks and of the operations in them
	Calls    []Call    // those the model was asked for
	Paused   bool      // a call of it does not run it: what it gives is run by who takes values from it
	Complete bool      // false: some way, block or value may be missing, and nothing in it is known to be safe
	Gaps     []Gap     // why not
}

// Gap is something the graph does not know of the function, or that has no place in the model.
type Gap struct {
	Reason string
	Place  string
	Read   string // what to read to close it, where the graph says it
}

type (
	// Operation is that of every model, as are the three below.
	Operation = model.Operation
	// Kind is what the values of a domain are.
	Kind = model.Kind
	// Domain is what a value can be.
	Domain = model.Domain
	// Overflow is what comes of a result that has no room.
	Overflow = model.Overflow
)

// The values of these, by the names this package has for them.
const (
	Constant   = model.Constant
	Parameter  = model.Parameter
	Unknown    = model.Unknown
	Length     = model.Length
	KeyOf      = model.KeyOf // from 0 on and below Args[1], where the truth Args[0] holds
	Exceeds    = model.Exceeds
	Meet       = model.Meet
	Choice     = model.Choice
	Add        = model.Add
	Sub        = model.Sub
	Mul        = model.Mul
	Quo        = model.Quo
	Rem        = model.Rem
	Neg        = model.Neg
	Min        = model.Min
	Max        = model.Max
	And        = model.And
	Or         = model.Or
	Xor        = model.Xor
	AndNot     = model.AndNot
	Not        = model.Not
	Shl        = model.Shl
	Shr        = model.Shr
	UShr       = model.UShr
	Resize     = model.Resize
	Eq         = model.Eq
	Default    = model.Default
	Ne         = model.Ne
	Lt         = model.Lt
	Le         = model.Le
	Gt         = model.Gt
	Ge         = model.Ge
	Neither    = model.Neither
	Both       = model.Both
	Either     = model.Either
	Whole      = model.Whole
	Number     = model.Number
	Truth      = model.Truth
	NoNumber   = model.NoNumber
	Other      = model.Other
	Never      = model.Never
	Wraps      = model.Wraps
	Stops      = model.Stops
	WrapsStops = model.WrapsStops
	AnyValue   = model.AnyValue
)

// IsNothing is the truth that Args[0] is nothing. In a model it is an Eq with the constant Nothing; of two values that are
// both not known an Eq is what the operator of the language says, and that it says so of nothing is not known here.
const IsNothing Operation = "IsNothing"

// What a loop leaves in a variable that it only adds to, or only takes from: not known, but not below, or not above, Args[0].
const (
	AtLeast Operation = "AtLeast"
	AtMost  Operation = "AtMost"
)

// Cause is why a value is unknown.
type Cause string

// The causes.
const (
	NotRead     Cause = "NotRead"     // an operation of which the model reads no value
	ByLoop      Cause = "ByLoop"      // a loop gives the variable another value, and this is its value at the loop's head
	ByRaise     Cause = "ByRaise"     // a failure leaves the block that assigns the variable, before or after it
	OtherCode   Cause = "OtherCode"   // other code than the operations listed may give the variable a value
	NoValue     Cause = "NoValue"     // no assignment to the variable is seen on a way
	WhichOne    Cause = "WhichOne"    // a truth: whether an assignment to the name is one to the variable read
	Untold      Cause = "Untold"      // a truth: what decides a way is not told in a form the model has
	FromNowhere Cause = "FromNowhere" // the ways into the block are not told
	NotPassed   Cause = "NotPassed"   // a call gives the parameter a value in a way that is not followed
)

// Value is one value of the function. In a loop it is that of the last round.
type Value struct {
	Does     Operation
	Of       Domain
	Args     []int // of an Unknown: what its operation uses
	Constant string
	Overflow Overflow
	Cause    Cause
	Name     string   // the variable, or the field read
	ID       string   // the graph's operation, of a Parameter
	Position int      // of a Parameter whose calls are followed: that of what a call passes to it; -1: none is followed
	Source   string   // the graph's operation
	Block    int      // of a Meet
	Places   []string // where it is computed or read; of a read of memory each one, for nothing else may write between them
	// First are the assignments that gave the value to a name that had none before. Each is taken for one to the variable
	// that is read: where a variable can be read that was given no value, it may be one to another variable of that name.
	First []Assigned
	// Open is, of an Unknown and a Parameter of a run (Runs), what is not known.
	Open *model.Open
	// Entry says of a Parameter that the one who begins the run gives it, with whatever comes from outside; of another value that
	// the check is of whatever it is.
	Entry bool
	// shut is, of an unknown one of a run, what is not opened that would tell more of it: a call, or theCallers; "" for nothing.
	shut string
	// twice says, of an unknown one of a run, that a later read is taken to give it too: nothing else changes it between them.
	twice bool
}

// computed says whether the value is computed from others.
func (v Value) computed() bool {
	switch v.Does {
	case Constant, Parameter, Unknown, Length, KeyOf, AtLeast, AtMost, Default:
		return false
	}
	return true
}

// Assigned is an assignment to a name.
type Assigned struct{ Name, Place string }

// Block is a run of operations that control goes through in order.
type Block struct {
	ID    string // the graph's
	Of    string // the function it is of, where the model has several
	Place string // of its first operation, "" for none
	In    []Way
	// Runs are the values of the block, in order, whose overflow stops control.
	Runs []int
}

// Way leads into a block. The ways back to a loop's head are left out: what the loop changes is unknown at its head.
type Way struct {
	From int // the block, or Nowhere
	When int // the truth that decides it, or Always
	Is   bool
	// MayRaise says that it may not be taken where the rest allows it, and may leave from the middle of the block.
	MayRaise bool
	// Past says that it is the way past an operation that may fail, and When whether that fails.
	Past bool
	// Call is the place of the call by which the way leads into the function that is called, "" where it is no call.
	Call string
	// Unsure, of a Call: where control comes to it, it may run another function, or none. A Question takes it to run this one.
	Unsure bool
	// shut is, of a way by which a call fails that is not opened, that call.
	shut string
}

// A way that comes from no block, and one that nothing decides.
const (
	Nowhere = -1 // Way.From: control may come here with any values
	Always  = -1 // Way.When: nothing decides it
)

// Failure is a place that fails if a truth holds there.
type Failure struct {
	ID      string // the graph's operation
	Place   string
	Block   int
	Past    int   // how many of the block's Runs come before it
	At      int   // its place among the operations of the block
	If      int   // the truth
	Numbers []int // the values that are numbers there, if it is to fail in this way at all
	// ByNoNumber says that an operand is a text or a collection: it is no operation on numbers.
	ByNoNumber bool
}

// Call is a call that leads to the place a question is about.
type Call struct {
	ID    string // the graph's operation
	Place string
	Block int
	Past  int         // how many of the block's Runs come before it
	At    int         // its place among the operations of the block
	Args  map[int]int // the values it passes, by the position of the parameter; a position it lacks is not followed
	Sure  bool        // it runs the function where control comes to it, and nothing else
}
