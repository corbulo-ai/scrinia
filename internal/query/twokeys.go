package query

// RequestKey is a part of a request that is read by name: where it is (the query, the path, the body; empty where that is not known) and its
// name, "?" where it is computed.
type RequestKey struct {
	Source string
	Name   string
}

// KeyedLookup is a call that is given what a request holds under a name: an object is looked up by it.
type KeyedLookup struct {
	Call  string       // the call's handle
	Owner string       // the handle of the function it is in
	Keys  []RequestKey // sorted by name, then source
	// Either: the value is the first of several names that is given (a || b), so the sender chooses which of them names the object
	Either bool
}

// TwoKeys is an object of one kind that is looked up twice while one request is answered, by different names.
type TwoKeys struct {
	Kind   string // what is looked up: the table or collection, else the function that looks it up
	First  KeyedLookup
	Others []KeyedLookup // by other names than First, each in code that runs for a route that First runs for
	// Routes are the handles of the registrations of the routes that run First and one of Others; Front is how many of them run First in
	// front of their handler
	Routes []string
	Front  int
}

// TwoKeysAnswer is every TwoKeys of a generation's production code, the sharpest first.
type TwoKeysAnswer struct {
	Rows []TwoKeys
	// Lookups is how many calls are given a part of a request by name, Single those of them whose kind of object every other call of the same
	// routes looks up by the same names
	Lookups, Single int
	// Unrouted is how many of them no known route reaches
	Unrouted int
}
