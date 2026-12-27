package query

// Schema is what a written query may name: the node kinds with the attributes and flags each carries,
// the edge families with the node kinds each connects in its stored direction, and the break kinds.
type Schema struct {
	Kinds    []SchemaKind   `json:"kinds"`
	Families []SchemaFamily `json:"families"`
	// BreakKinds are the kinds a break may have, a fixed list: what a query's break rules may name and
	// what an answer's breaks are named with, sorted.
	BreakKinds []string `json:"break_kinds"`
}

// SchemaKind is one node kind a query's predicates may name, with the predicate attributes and the flags its nodes
// carry (a predicate naming one on another kind is refused by the schema check).
type SchemaKind struct {
	Name       string   `json:"name"`
	Attributes []string `json:"attributes"`
	// FromOwner are the attributes the kind's nodes hold as their owner callable holds them (its file class, path,
	// repository and name): a predicate on one tests the callable the node belongs to.
	FromOwner []string `json:"from_owner,omitempty"`
	Flags     []string `json:"flags"`
	// AnswerLocal: the kind's nodes exist only in an answer that made them (a group), never in the held graph; a
	// query names them only when it is run on such an answer.
	AnswerLocal bool `json:"answer_local,omitempty"`
}

// SchemaFamily is one edge family a rule may step: the (from kind, to kind) pairs of its edges, stored direction.
type SchemaFamily struct {
	Name  string      `json:"name"`
	Pairs [][2]string `json:"pairs"`
	// AnswerLocal: the family's edges exist only in an answer that made them (a group's member and keyed-by edges).
	AnswerLocal bool `json:"answer_local,omitempty"`
	// Slot, when set, says what the operand position an answer's edge of the family carries is (Edge Slot).
	Slot string `json:"slot,omitempty"`
}
