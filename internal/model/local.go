package model

// LocalRole is what a local storage slot holds.
type LocalRole uint8

// Local roles.
const (
	LocalInvalid  LocalRole = iota // zero value; never stored
	LocalVar                       // a variable declared in the body
	LocalParam                     // a parameter
	LocalReceiver                  // the receiver
	LocalResult                    // a named result
	LocalCapture                   // a closure's cell for a captured variable of its parent
	LocalTemp                      // a slot the translation introduces (no name in source)
)

// LocalFlags are what the body does with a slot beyond plain reads and writes.
type LocalFlags uint8

// Local flags.
const (
	LocalAddressTaken    LocalFlags = 1 << iota // its address is taken: reads and writes may happen through pointers
	LocalCaptured                               // a closure captures it
	LocalCapturedWritten                        // a closure writes it
	// LocalConfined: a variable of the body (LocalVar) of a named type that no closure captures, whose value is never
	// read and whose address is taken only as the receiver of calls, in this body, of its own type's methods that
	// yield nothing (MarkConfined). Nothing of the body hands the variable's storage on: only those methods receive
	// its address. Set from the body's own ops by a language whose ops name every reference to a
	// variable (Go); an unset flag states nothing.
	LocalConfined
)

// Locals is a Body's table of local storage slots (the named places of primitive D10 inside a callable).
type Locals struct {
	Name  []StrIx      // name; NoStr for a temporary
	Type  []TypeIx     // declared type
	Role  []LocalRole  // role
	Flags []LocalFlags // flags
	Site  []Site       // declaration anchor
}
