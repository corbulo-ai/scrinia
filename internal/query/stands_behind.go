package query

// StandsBehind is a type of the program of which a value may stand behind the library interface that a call goes through: its method then runs.
type StandsBehind struct {
	Type      string // by its full name
	Interface string // the library's
	Method    string // the handle of the type's method
	Turned    string // the handle of the operation that first turns a value of the type into an interface on the way there
}
