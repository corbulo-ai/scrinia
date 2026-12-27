package across

import (
	"github.com/corbulo-ai/scrinia/internal/catalog"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// callPositions is the mapping of a rule's endpoints to the operands of call op i (catalog.Positions): an endpoint
// is the operands the call passes for it, and an operand can be invoked when its static type says so.
type callPositions struct {
	a *fn
	i int
}

func (c callPositions) Of(e catalog.Endpoint, s *catalog.Summary) []uint32 {
	return c.a.operandSlots(c.i, e, s)
}

// Absent: an argument endpoint the call passes nothing for, with its slot (3 + its index): a position past the call's
// last argument with no spread before it (an omitted optional argument; a variadic list passed one by one with no
// argument in it), or a variadic parameter a packing call passes as an empty list.
func (c callPositions) Absent(e catalog.Endpoint, s *catalog.Summary) (uint32, bool) {
	a, i := c.a, c.i
	if e.Kind != model.PositionArg || a.b.Ops.Kind[i] != model.OpCall {
		return 0, false
	}
	if k := a.b.FirstSpread(model.OpIx(i)); k >= 0 && uint32(e.Index) >= uint32(k) {
		return 0, false // a spread stands for the arguments from it on
	}
	at := 3 + uint32(e.Index)
	if uint32(e.Index) >= uint32(len(a.extra(i))) {
		return at, true
	}
	variadic := s.Variadic && e.Index+1 == s.Params
	if variadic && !a.unpacked(i) && a.b.Ops.Flags[i]&model.OpSpread == 0 && len(a.b.PackedElems(model.OpIx(i))) == 0 {
		return at, true
	}
	return 0, false
}

func (c callPositions) Inputs() int {
	n := len(c.a.extra(c.i))
	if elems := c.a.b.PackedElems(model.OpIx(c.i)); n > 0 && c.a.b.Ops.Kind[c.i] == model.OpCall {
		if _, packed := c.a.b.Packed(model.OpIx(c.i)); packed {
			n += len(elems) - 1 // the packed arguments, not the slice packing them
		}
	}
	if c.a.valid(c.a.b.Ops.B[c.i]) {
		n++
	}
	return n
}

// Invocable: a function value the library calls itself (an operand of function type, or a reference to a function or
// a closure the call is passed whatever type its language states for it); for a method the rule names, a value that
// may have methods. An operand that is no function value and has no named method has no row: which method the
// library calls on it is not stated, and the call has a gap row (unstatedMethod).
func (c callPositions) Invocable(slot uint32, method bool) bool {
	x := c.a.operand(c.i, slot)
	if method {
		return c.a.mayHaveMethods(x)
	}
	if c.a.valid(x) {
		if k := c.a.b.Ops.Kind[x]; k == model.OpFuncRef || k == model.OpClosure {
			return true
		}
	}
	return c.a.holdsFunction(x)
}
