package model

// PositionKind is which part of a call or callable a Position names.
type PositionKind uint8

// Position kinds.
const (
	PositionInvalid  PositionKind = iota // zero value; never stored
	PositionWhole                        // the op itself: a call's value, a field write's stored value
	PositionReceiver                     // the receiver
	PositionArg                          // argument / parameter number Index
	PositionResult                       // result slot number Index
)

// Position names a receiver, argument or result of a call or callable.
type Position struct {
	Kind  PositionKind // which part
	Index uint8        // argument or result number for PositionArg and PositionResult; 0 otherwise
}

// RuleRef names the catalogue rule that produced a fact.
type RuleRef struct {
	Framework FrameworkID // catalogue package
	Rule      uint32      // rule number inside that package (its rule table row)
}
