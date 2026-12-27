package model

// ReachRecord is the generation's reach run: the reach run once from every
// entry over the call layer, its indirect calls resolved by their values' flow, stored once when the generation is
// published (a named record under its manifest address, store.GenReachName). Every column has one entry per call-layer
// node (CallLayer numbering).
type ReachRecord struct {
	Head     ReachHead // its size
	Reached  []uint8   // the entry kinds (Callable{Main,Init,Test,Outside}) whose calls reach the node
	Complete []uint8   // 1: the node's caller set is complete — every caller is a stored call row or an indirect call a forward trajectory of its values reaches, and no such trajectory breaks
	Escapes  []uint8   // 1: some forward trajectory of a value of the node (a creation of it) breaks: its calls are not all named, and a fallback may list it
	Indirect []uint8   // 1: an indirect call some trajectory of a value of the node reaches calls it: its callers are not all stored call rows
	Why      []Reason  // why the caller set is not complete: the call layer's reason, or for a value that escapes the least reason its trajectories break for; ReasonInvalid when complete
	// Creations are the function values (a creation of a callable taken as a value) whose trajectories the run
	// followed: their node ids (memgraph.NodeID), one row each, ascending by the publication load's node
	Creations Strings
	// CreationClosed is 1 for a creation every trajectory of whose value closed: no break, and every end a known value
	CreationClosed []uint8
	// CreationCalls is, per creation, its run of CallSites: the indirect calls (calls through a function value) its
	// trajectories reach as the callee, the stored answer to who calls it through a function value
	CreationCalls []Span
	CallSites     []uint32 // rows of Sites, ascending within a creation's run
	// Sites are the indirect calls some creation's run names: their node ids (memgraph.NodeID), one row each
	Sites Strings
	// Detail is, on an Absent record (Head.Absent set), what failed: one string; empty otherwise
	Detail Strings
	// Dispatch is, per forward call-layer row (CallLayer.Fwd, in row order), for a row from a dispatch node to a
	// candidate, whether code outside tests may hold a value of the candidate's receiver type (rapid type analysis
	// over the non-test entries: Main, Init, Outside): CandidateInvalid on every other row. Empty on a record of a
	// run that made no such decision: every candidate is kept
	Dispatch []CandidateReach
	// DispatchWhy is, per row of Dispatch, why a CandidateUndecided row is not decided; ReasonInvalid otherwise
	DispatchWhy []Reason
	// SiteClosed is, per Sites row, 1 where the call's callee set is closed: the backward callee query from its callee
	// operand ended with every origin a creation whose stored run (CreationCalls) names the call, and no break (no
	// library return, no outside parameter, no open dispatch); 0 otherwise. Empty in a record written before it was
	// stored: every site is then open.
	SiteClosed []uint8
}

// CandidateReach is what the reach run decided of one dispatch candidate row.
type CandidateReach uint8

// Candidate reach decisions.
const (
	CandidateInvalid   CandidateReach = iota // zero value: a row that is no dispatch candidate row
	CandidateLive                            // code a non-test entry reaches makes a value of the receiver type
	CandidateTestOnly                        // only code test entries reach makes a value of the receiver type
	CandidateUndecided                       // values of the receiver type may be made where no op is seen (DispatchWhy)
)

// ReachHead states the record's size, or that the reach run failed. How long the run took is a run-report line,
// never stored.
type ReachHead struct {
	Nodes uint32 // call-layer nodes; 0 on an Absent record, whose columns are empty
	// Absent is why the reach run failed alone at publication: the generation has no reach facts and
	// every answer that needs them is incomplete; ReasonInvalid when the run succeeded
	Absent Reason
}
