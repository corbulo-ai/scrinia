// Package local is what the programs know of this machine: where Scrinia keeps the graphs of the checkouts it indexed, which of them
// a path or a name means, and how much memory a run may take.
package local

import "fmt"

// Refused is an error that whoever typed the command can put right.
type Refused struct{ err error }

func (r Refused) Error() string { return r.err.Error() }
func (r Refused) Unwrap() error { return r.err }

func refuse(format string, args ...any) error { return Refused{fmt.Errorf(format, args...)} }
