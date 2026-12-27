package catalog

import (
	"github.com/corbulo-ai/scrinia/internal/model"
)

// SignaturePositions is the mapping of a callee's signature with Params parameters: every endpoint is one position
// (a variadic parameter too), and every position can be invoked.
type SignaturePositions struct{ Params uint8 }

// Of is e's signature position.
func (SignaturePositions) Of(e Endpoint, _ *Summary) []uint32 {
	switch e.Kind {
	case model.PositionReceiver:
		return []uint32{1}
	case model.PositionArg:
		return []uint32{3 + uint32(e.Index)}
	case model.PositionInvalid, model.PositionResult, model.PositionWhole:
	}
	return nil
}

// Inputs counts the parameters and the receiver.
func (p SignaturePositions) Inputs() int { return int(p.Params) + 1 }

// Invocable is always true: a signature states no operand type.
func (SignaturePositions) Invocable(uint32, bool) bool { return true }

// ParamTypes are not known: a signature states no operand type.
func (SignaturePositions) ParamTypes(uint32) ([]Callee, bool) { return nil, false }

// Absent is always false: a signature has every position.
func (SignaturePositions) Absent(Endpoint, *Summary) (uint32, bool) { return 0, false }

// Holds is never known: a signature has no call site whose arguments state a form (a rule stating a condition on
// the call's form is not applied at a signature: Unstored).
func (SignaturePositions) Holds(*Condition) (holds, known bool) { return false, false }
