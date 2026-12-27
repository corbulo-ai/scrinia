package main

import "fmt"

// loud's String panics. fmt calls it under its own deferred catchPanic (fmt/print.go handleMethods), which recovers
// the panic and prints it into the text: the panic never leaves fmt.Sprint's call.
type loud struct{}

func (loud) String() string {
	panic("loud")
}

// sprintReported: the recover returns nothing loud's String panics with; fmt has recovered it.
func sprintReported() (r any) {
	defer func() {
		r = recover()
	}()
	return fmt.Sprint(loud{})
}

func init() {
	sprintReported()
}
