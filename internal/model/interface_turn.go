package model

import "fmt"

// InterfaceTurns is a Body's side table of the interfaces whose values the body makes values of another interface: one row per pair of types, without
// repeats, in the order the body first does it. Nothing happens there at run time and no op says it (the value stays what it was), so only this table
// tells what may stand behind an interface that a value of no concrete type was put into. A value of a concrete type has its conversion op
// (ConvertToInterface), and one asserted to be of an interface has its OpTypeAssert; neither has a row. A file whose language states these rows says so
// (UnitTurnsStated).
type InterfaceTurns struct {
	From []TypeIx // the interface type of the value
	To   []TypeIx // the interface type it is used as
}

// AddInterfaceTurn records that the body makes a value of interface type from one of interface type to.
func (b *BodyBuilder) AddInterfaceTurn(from, to TypeIx) {
	if int(from) >= len(b.body.Types.Kind) || int(to) >= len(b.body.Types.Kind) {
		b.fail("interface turn from type %d to %d outside %d types", from, to, len(b.body.Types.Kind))
		return
	}
	t := &b.body.InterfaceTurns
	for i := range t.From {
		if t.From[i] == from && t.To[i] == to {
			return
		}
	}
	t.From, t.To = append(t.From, from), append(t.To, to)
}

// interfaceTurns checks the InterfaceTurns side table: rows name two different types of the body.
func (c *checker) interfaceTurns(b *Body) {
	t := &b.InterfaceTurns
	if len(t.From) != len(t.To) {
		c.failf("interface turns: %d from, %d to", len(t.From), len(t.To))
		return
	}
	for i := range t.From {
		w := fmt.Sprintf("interface turn %d", i)
		if n := len(b.Types.Kind); int(t.From[i]) >= n || int(t.To[i]) >= n {
			c.failf("%s: type %d or %d outside %d", w, t.From[i], t.To[i], n)
		} else if t.From[i] == t.To[i] {
			c.failf("%s: from type %d to itself", w, t.From[i])
		}
	}
}
