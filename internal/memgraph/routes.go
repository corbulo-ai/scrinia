package memgraph

// MissingEdge is a relation a question needs that the held graph has no edge or attribute for.
type MissingEdge struct {
	Question string
	Needs    string
}

// MissingEdges are the relations the questions here cannot express (the list the stored-edge builder works from).
var MissingEdges = []MissingEdge{
	{"routes", "the middleware on the route's own router only: the registration order (Prev) is the function's, every router's; which router an earlier Use is on is its router operand's value flow, compared per item (object identity, E2)"},
	{"origins", "cross-call memory binding by object: a caller's cell ↔ the callee's entry/exit node of the same object (E1)"},
	{"origins", "object identity on field / element / channel rows (E2): today every writer of the declaration, any object"},
	{"origins", "function value → the calls invoking it, for a value passed through parameters (E3)"},
	{"origins", "library memory rows → the variable a read sees (E4)"},
	{"reach", "the same four, forward; and a value passed to a library callee whose complete rule takes it nowhere (EndLibraryInput): no edge says the rule is complete"},
}
