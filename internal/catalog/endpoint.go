package catalog

import "github.com/corbulo-ai/scrinia/internal/model"

// Endpoint is a position of a callee's signature: an argument (the variadic one names every argument from its
// index; LastFuncIndex names the last function-valued argument of the call), the receiver, or a result. What it
// names at that position is read in this order: Below, the memory below the position, not the value at it (a flow's
// source or a callback parameter that is what an input points at); Field, when set, a field path below it
// (dot-separated); Part, a part of that value (an element, a key, a promise's rejection reason; the whole value by
// default); Inner, a part of that part (the fulfilled values of the promises an iterable holds).
type Endpoint struct {
	Kind  model.PositionKind // PositionArg, PositionReceiver or PositionResult
	Index uint8
	Field string
	Below bool `json:",omitempty"`
	Part  Part `json:",omitempty"`
	Inner Part `json:",omitempty"`
	// Depth, on a declared cell below the position (Below with a cell Field), is how far below it the cell is: depth
	// n is n−1 loads — what the position points at, then what that points at — and the cell under the objects the
	// last load gives (a channel half's message cell is below the handle the receiver points at: depth 2). Zero and
	// 1 are the cell under the position's own objects.
	Depth uint8 `json:",omitempty"`
	// Keyword, on an argument, is its parameter's name in a language whose calls bind arguments by name (Python's
	// keyword arguments): a call passing an argument under that keyword passes it there. Index is still the
	// position a call passing it positionally passes it at.
	Keyword string `json:",omitempty"`
}

// Part is which part of the value at an endpoint a relation names.
type Part uint8

// Parts. An element of an object is the value of any of its members (a dynamic member).
const (
	PartWhole    Part = iota // the value itself
	PartElem                 // an element: of a collection, an iterator's values, a promise's fulfilled value
	PartKey                  // a key: of a keyed collection, an object's member names
	PartRejected             // a promise's rejection reason (what the asynchronous work it stands for throws)
)

// partTooDeep marks an endpoint given a third part level, which validation rejects.
const partTooDeep Part = 255

// Elem is the endpoint's elements (a promise's fulfilled value). On an endpoint that already names a part it names
// that part's elements (Inner): Arg(0).Elem().Elem() is the fulfilled values of the promises in an iterable.
func (e Endpoint) Elem() Endpoint { return e.part(PartElem) }

// Keys is the endpoint's keys (of its part, when it names one).
func (e Endpoint) Keys() Endpoint { return e.part(PartKey) }

func (e Endpoint) part(p Part) Endpoint {
	switch {
	case e.Part == PartWhole:
		e.Part = p
	case e.Inner == PartWhole:
		e.Inner = p
	default:
		e.Inner = partTooDeep
	}
	return e
}

// Arg is argument i.
func Arg(i uint8) Endpoint { return Endpoint{Kind: model.PositionArg, Index: i} }

// Named is argument i, which a call may also pass by its parameter's name (Endpoint.Keyword); past the summary's parameters, by its
// name alone.
func Named(i uint8, keyword string) Endpoint {
	return Endpoint{Kind: model.PositionArg, Index: i, Keyword: keyword}
}

// Recv is the receiver endpoint.
func Recv() Endpoint { return Endpoint{Kind: model.PositionReceiver} }

// Res is result slot i.
func Res(i uint8) Endpoint { return Endpoint{Kind: model.PositionResult, Index: i} }

// Rejected is the endpoint's rejection reason (of its part, when it names one).
func (e Endpoint) Rejected() Endpoint { return e.part(PartRejected) }

// At is the field path f below the endpoint.
func (e Endpoint) At(f string) Endpoint { e.Field = f; return e }
