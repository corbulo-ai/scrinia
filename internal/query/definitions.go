package query

// Definition is one value that another is taken from: a local where it is read, or a value that depends on the way by which
// control came (a join, a Merge). Reader.Definitions.
type Definition struct {
	Value  string // the handle of what gives the value, an operation or a join; "" where nothing does on the way From
	Op     *Node  // where Value is an operation
	Reason string // of a local's read: Exact, or why another value may be seen (a DefUseReason name)
	From   string // of a join or a Merge: the block control comes from, by its number in the function
	Join   *Join  // where Value is a join of a local's values
}

// Join is a local at the start of a block that control reaches by several ways.
type Join struct {
	ID        string
	Local     string // "" for one the language makes itself
	Block     string // by its number in the function
	Recovered bool   // the block runs after a failure: each definition is given with the block it stands in, not with a way into this one
}
