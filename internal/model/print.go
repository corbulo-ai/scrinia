package model

import "fmt"

// Prints is a Body's side table of what its calls of functions that print or encode by reflection (Go's fmt, log, log/slog, encoding/json,
// text/template) run of the values that they are given, and of what those hold: the Error of an error in a field of a struct, the MarshalJSON of an
// element of a slice. The call hands over the value, and no op names the method. One row per call and method, and one per call and type of which the
// method is not known; a call without a row runs none of them. A file whose language states these rows says so (UnitPrintsStated).
type Prints struct {
	Call   []OpIx   // the call, ascending
	Method []SymIx  // the method that it runs; NoSym: it is not known, as the value is of an interface or its type is not known
	Type   []TypeIx // the type that has the method, or of which it is not known
}

// AddPrint records what call prints of a value of type t: method, or NoSym where that is not known.
func (b *BodyBuilder) AddPrint(call ValIx, method SymIx, t TypeIx) {
	if int(call) >= len(b.body.Ops.Kind) || int(t) >= len(b.body.Types.Kind) || method != NoSym && int(method) >= len(b.body.Syms.Kind) {
		b.fail("print row of op %d, method %d, type %d outside the body", call, method, t)
		return
	}
	p := &b.body.Prints
	if n := len(p.Call); n > 0 && p.Call[n-1] > call {
		b.fail("print row of op %d after one of op %d", call, p.Call[n-1])
		return
	}
	for i := len(p.Call) - 1; i >= 0 && p.Call[i] == call; i-- {
		if p.Method[i] == method && p.Type[i] == t {
			return
		}
	}
	p.Call, p.Method, p.Type = append(p.Call, call), append(p.Method, method), append(p.Type, t)
}

// prints checks the Prints side table: rows in the order of their calls, which name what the body has.
func (c *checker) prints(b *Body) {
	p := &b.Prints
	if len(p.Method) != len(p.Call) || len(p.Type) != len(p.Call) {
		c.failf("prints: %d calls, %d methods, %d types", len(p.Call), len(p.Method), len(p.Type))
		return
	}
	for i, op := range p.Call {
		w := fmt.Sprintf("print row %d", i)
		switch {
		case int(op) >= len(b.Ops.Kind) || b.Ops.Kind[op] != OpCall:
			c.failf("%s: op %d is no call", w, op)
		case i > 0 && op < p.Call[i-1]:
			c.failf("%s: rows not in op order", w)
		case p.Method[i] != NoSym && int(p.Method[i]) >= len(b.Syms.Kind):
			c.failf("%s: method %d outside %d", w, p.Method[i], len(b.Syms.Kind))
		case int(p.Type[i]) >= len(b.Types.Kind):
			c.failf("%s: type %d outside %d", w, p.Type[i], len(b.Types.Kind))
		}
	}
}
