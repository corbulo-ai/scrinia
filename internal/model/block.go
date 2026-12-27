package model

// ExitKind is how control leaves a block (primitive C1's typed exits).
type ExitKind uint8

// Exit kinds. Succs and Args of a block must match its exit (see Validate).
const (
	ExitInvalid  ExitKind = iota // zero value; never stored
	ExitJump                     // C7 one successor; its edge kind says why (next, back, break, continue, goto, fallthrough)
	ExitBranch                   // C2 two successors, True then False; Args holds the condition value
	ExitReturn                   // C8 leave the callable; Args holds the returned values, one per result slot
	ExitPanic                    // C9 raise a panic or an exception; Args holds the raised value
	ExitSelect                   // C16 wait on the communication arms; one SelectArm successor per arm, then at most one Default
	ExitNoReturn                 // C18 the block ends in a call that never returns
)

// BlockFlags are properties of a block.
type BlockFlags uint8

// Block flags.
const (
	// BlockRecovered marks the recovered-return block of a callable with a defer statement: where the callable
	// returns after a deferred call recovered a panic. It holds the cleanup op, per result slot a use of the named
	// result or the zero value of the result type, and a Return exit; no successor edge enters it (control arrives
	// from a panic anywhere in the body). Derive states whether it is reachable: only when a deferred call recovers.
	BlockRecovered BlockFlags = 1 << iota
)

// Blocks is a Body's block table (primitive C1). Block 0 is the entry block.
type Blocks struct {
	Ops   []Span       // the block's run of Ops rows
	Exit  []ExitKind   // how control leaves it
	Args  []Span       // values the exit uses: a run of Body.Operands
	Succs []Span       // successors: a run of Body.Succs
	Site  []Site       // anchor of the exit
	Prov  []Provenance // evidence for the exit
	Try   []RegionIx   // the innermost RegionTry protecting the block (see Regions); NoRegion if none
	Flags []BlockFlags // flags
}

// Succs is a Body's successor table: the control edges (family C) of the body.
type Succs struct {
	To   []BlockIx  // successor block
	Kind []EdgeKind // a family-C edge kind
}
