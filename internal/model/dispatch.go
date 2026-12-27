package model

// DispatchKind is what a dispatch node stands for.
type DispatchKind uint8

// Dispatch node kinds.
const (
	DispatchInvalid    DispatchKind = iota // zero value; never stored
	DispatchInterface                      // an interface's method: its candidates are its implementers' methods
	DispatchStructural                     // a method of an interface type literal, by match key and signature: every concrete repository method with both
	DispatchFallback                       // a fallback node: the open marker of an indirect call whose value's flow breaks, stating by Basis which callable values could arrive; it stores the posting keys its rule reads (FallbackReads) and no candidate; never followed
	DispatchVirtual                        // an overridable method of a class: the method the class has, if it has a body, and each override of it in a class inheriting from the class (for a nominal class, model.DeclNominal: the member each instance's linearisation gives; for a super call, the member after the calling class in it)
)

// DispatchNode is a table of dispatch nodes, one row per node: a call through an interface method or an interface
// type literal refers to its node by Key, with one row per call site, and the node holds its candidate set once
// (a span of DispatchCandidates), with the set's completeness. Closed only when the interface is sealed (its own
// method set makes implementation from outside the repository impossible); otherwise Open (OutsideCode). In a link
// output the rows name the nodes its calls refer to, without candidates.
type DispatchNode struct {
	Kind   []DispatchKind  // what the node stands for
	Key    []KeyHash       // the node's identity: digest of the interface type and method match key, or of the match key and signature
	Pkg    []StrIx         // the interface's or class's package (DispatchInterface, DispatchVirtual); NoStr otherwise
	Type   []StrIx         // the interface's or class's name, prefixed by its local owner (DispatchInterface, DispatchVirtual); NoStr otherwise
	Name   []StrIx         // the method's name; a fallback node of basis FallbackNameArity: the member's name
	Match  []StrIx         // the method's match key (the language's: its name, qualified when only its package can declare it)
	Sig    []KeyHash       // the method's signature key
	Cand   []Span          // its candidates: a run of DispatchCandidates (empty in a link output)
	Compl  []Completeness  // Exact (closed) or Open
	Reason []Reason        // why an open set is open; ReasonInvalid when closed
	Digest []KeyHash       // canonical digest of the candidate set (zero in a link output)
	Basis  []FallbackBasis // a fallback node's basis; FallbackInvalid for any other node
	Arity  []uint32        // a fallback node of basis FallbackArity or FallbackNameArity: the call's argument count (ArityAny for a call with a spread argument); 0 otherwise
}

// FallbackBasis is the rule a fallback node selects values by: the identity an indirect
// call states of the values that could arrive when its value's flow cannot be followed.
type FallbackBasis uint8

// Fallback bases.
const (
	FallbackInvalid   FallbackBasis = iota // zero value; never stored
	FallbackSignature                      // the call's underlying signature: no value converts between signatures (Go)
	FallbackArity                          // the call's argument count, which selects nothing: every value taken (a language of UnitArityCalls: a call runs its callee whatever number of arguments it passes)
	FallbackNameArity                      // a call of a member read by name from a value of no established type, and its argument count: every value FallbackArity lists (any value may reach the member) and the methods of that name, whatever number of parameters they declare (a language of UnitArityCalls)
)

// ArityAny is the Arity of a fallback node of a call with a spread argument: the call may pass any number of
// arguments, so the node reads every value of its basis whatever parameters it requires.
const ArityAny uint32 = ^uint32(0)

// DispatchCandidates are dispatch nodes' candidates: the declaration a call dispatched to the candidate reaches
// (Unit: a row of the containing table's unit table; Key: the callable's key), and whether only a pointer to the
// implementer satisfies the interface.
type DispatchCandidates struct {
	Unit []uint32        // the candidate's unit: a row of the containing table's unit table
	Key  []KeyHash       // the candidate callable's key (an external declaration's key for a library implementer)
	Ptr  []uint8         // 1: only a pointer to the implementer satisfies the interface
	Recv []KeyHash       // the implementer's type key (TypeKeys): a narrowed call's types select by it
	Rule []CandidateRule // what states the candidate's behaviour: its body (a repository declaration), or a catalogue rule
}

// FallbackReads are the value sets the fallback nodes of a node portion select from: one row per
// (fallback node, value-posting key its rule reads). The values that could arrive at a call naming the node are the
// callables posted under those keys (ValuePostings, published once per generation: the manifest's value-posting
// range parts); the node stores none of them. Rows are sorted by Node, then in the order the rule reads the keys.
type FallbackReads struct {
	Node []uint32  // the fallback node: a row of the portion's Nodes
	Key  []KeyHash // a value-posting key the node's rule reads (ValuePostings.Sig)
	// Methods is 1 when the key is a name-arity method posting key: its values are methods posted by their declared
	// name (called through their object, which may arrive at the call), of which no value is taken, so whether a
	// value's trajectories escape (D1.4b) does not narrow them; 0 for a key of values taken
	Methods []uint8
}

// CandidateRule is what states a dispatch candidate's behaviour.
type CandidateRule uint8

// Candidate rule states.
const (
	CandidateRuleInvalid CandidateRule = iota // zero value; never stored
	RuleNone                                  // a repository declaration: its body is indexed, no rule applies
	RuleStated                                // a library declaration whose catalogue rule is complete
	RuleMissing                               // a library declaration no catalogue rule states
	RuleIncomplete                            // a library declaration whose rule is not complete: its hops are known candidates, not the whole truth
)
