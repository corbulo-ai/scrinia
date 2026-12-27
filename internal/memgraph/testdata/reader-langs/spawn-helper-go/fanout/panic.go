package fanout

import "fmt"

// UnitPanic is a unit's recovered panic.
type UnitPanic struct {
	Lane  string
	Unit  string
	Index int
	Value any
	Stack []byte
}

func (e *UnitPanic) Error() string {
	return fmt.Sprintf("%s: unit %s (#%d) panicked: %v", e.Lane, e.Unit, e.Index, e.Value)
}
