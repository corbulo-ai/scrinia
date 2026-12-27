package model

// DeriveStatus says whether a body's derived facts are present.
type DeriveStatus uint8

// Derive statuses.
const (
	DeriveInvalid  DeriveStatus = iota // zero value; never stored
	DeriveComplete                     // every derived fact of the body is present
	DeriveAbsent                       // no derived fact is present: DerivedHead.Reason and Limit say why
)

// DerivedHead describes one body's derived facts.
type DerivedHead struct {
	Status     DeriveStatus // present or absent
	Reason     Reason       // DeriveAbsent: why (ReasonBudget, ReasonInternalFailure)
	Limit      uint8        // ReasonBudget: the capacity limit the group reached (a capacity.LimitID)
	BodyOpen   uint8        // 1 when the body itself is truncated (OpaqueTruncated): its facts cover the translated part
	Work       uint32       // work units the body's derivation charged
	Ops        uint32       // ops of the body (the first merge's value number)
	Cyclomatic uint32       // successor edges − reachable blocks + 2 over the reachable block graph
	Nesting    uint32       // nesting depth: the deepest stack of control structures written in the body (Callables.Nesting)
	Lines      uint32       // source lines the callable spans
}

// BlockTree is a dominator or post-dominator tree over a body's blocks, with DFS intervals: a dominates b iff
// Pre[a] ≤ Pre[b] and Post[b] ≤ Post[a].
type BlockTree struct {
	Parent []BlockIx // immediate (post-)dominator; NoBlock for the root, for unreachable blocks and for blocks that reach no exit
	Pre    []uint32  `none:"index"` // preorder number in the tree; NoIndex outside it
	Post   []uint32  `none:"index"` // postorder number in the tree; NoIndex outside it
}

// NoIndex is the "none" value of a table row number of the derived facts.
const NoIndex = ^uint32(0)

// GuardTable holds the conditional edges that dominate blocks: the guards. Following Up from a block's First row
// gives every edge that was taken on every path to the block.
type GuardTable struct {
	First  []uint32  `none:"index"` // per block: its nearest guard row; NoIndex when no condition decides it
	Branch []BlockIx // per guard row: the deciding block (a Branch or Select exit)
	Succ   []uint32  // per guard row: the successor taken (Branch: 0 true, 1 false; Select: the arm, the default last)
	Up     []uint32  `none:"index"` // per guard row: the next guard row up the dominator tree; NoIndex at the top
}

// PredKind is the form of a typed branch predicate.
type PredKind uint8

// Predicate kinds.
const (
	PredInvalid     PredKind = iota // zero value; never stored
	PredTruth                       // the subject boolean value itself
	PredNot                         // negation of the one child
	PredAnd                         // every child (a short-circuit &&)
	PredOr                          // some child (a short-circuit ||)
	PredCompare                     // Subject Op Other (a value) or Subject Op Lit (a constant)
	PredIsNil                       // the subject is nil
	PredTypeTest                    // the subject's dynamic type is Type
	PredCommaOk                     // the presence result of a comma-ok form (map index, assertion, receive) on Subject
	PredIterMore                    // the iteration over Subject has another step
	PredUntyped                     // the condition has no typed form: Reason says why
	PredIsUndefined                 // the subject is the language's undefined value (distinct from nil)
	PredIsNullish                   // the subject is nil or the undefined value (a loose comparison with either)
	PredTruthy                      // the language's truth test of the subject (a coercion to boolean); true excludes every absent value
)

// AbsentCover is how much of the absent values a subject can hold an absence or truth test excludes:
// whether the test's other outcome proves the subject present, and on what basis.
type AbsentCover uint8

// Absent-value coverages.
const (
	CoverInvalid   AbsentCover = iota // zero value: the row is no absence or truth test
	CoversAll                         // the test excludes every absent value the subject can hold, by the language
	CoversDeclared                    // the same, but only by a declared type the language does not check at run time
	CoversNone                        // another absent value remains possible on the test's other outcome
)

// SubjectOrigin is where a predicate's subject value comes from.
type SubjectOrigin uint8

// Subject origins.
const (
	OriginInvalid    SubjectOrigin = iota // zero value; never stored
	OriginParam                           // a parameter or the receiver
	OriginLocal                           // a local whose definition is not one value (a merge, or open)
	OriginCallResult                      // a call's result
	OriginCallError                       // a call's error result
	OriginField                           // a field read
	OriginElem                            // an element read
	OriginGlobal                          // a package variable
	OriginLen                             // a length
	OriginCap                             // a capacity
	OriginConstant                        // a constant
	OriginValue                           // any other computed value
	OriginOpaque                          // a value whose meaning is not modeled
)

// PredTable holds one predicate per Branch exit. A condition value's predicate is one row, shared by every
// predicate containing it (a left-nested a && b && c: each prefix's row is the left child of the next), so the
// rows form a DAG of rows built once per body.
type PredTable struct {
	Root     []uint32        `none:"index"` // per block: the row of its exit's predicate; NoIndex if not a Branch
	Kind     []PredKind      // per row: form
	Op       []OperatorKind  // per row: PredCompare's comparison
	Subject  []uint32        `none:"index"` // per row: the derived value tested; NoIndex for Not/And/Or
	Origin   []SubjectOrigin // per row: where the subject comes from
	Other    []uint32        `none:"index"` // per row: PredCompare against another value; NoIndex when Lit is set
	Lit      []LitIx         // per row: PredCompare against a constant; NoLit otherwise
	Type     []TypeIx        // per row: PredTypeTest's type; NoType otherwise
	Children []Span          // per row: Not/And/Or operands, a run of Child
	Reason   []Reason        // per row: PredUntyped's reason; ReasonInvalid otherwise
	Covers   []AbsentCover   // per row: which absent values an absence or truth test excludes; CoverInvalid otherwise
	// LenTrue is, per row comparing a length (Origin OriginLen) with an integer constant, the least length the
	// comparison leaves on its true side (len(b) > 3: 4); NoBound when that side bounds the length from above only, or
	// the row compares no length with a constant.
	LenTrue []int64
	// LenFalse is the same on the row's false side (len(b) > 3: none; len(b) <= 3: 4).
	LenFalse []int64
	// Merge is, per row, the short-circuit Merge op (&&, ||) whose value the row is the predicate of, whether or not a
	// branch tests that value (ok := a && b states one too); NoIndex for any other row.
	Merge []uint32 `none:"index"`
	// Read is, per row whose subject is a field read (Origin OriginField), that read op: the subject's value through
	// its exact definitions, the field the predicate checks (its link row names the field); NoIndex otherwise.
	Read  []uint32 `none:"index"`
	Child []uint32 // operand rows of Not/And/Or
}

// NoBound is a PredTable LenTrue or LenFalse that states no least length.
const NoBound int64 = -1

// MergeFlags describe a merge of local versions.
type MergeFlags uint8

// Merge flags.
const (
	MergeLoopCarried MergeFlags = 1 << iota // an input comes along a back edge: the value of a previous iteration
	MergeIrreducible                        // the merge is at an entry of a cycle with several entries (goto)
	// MergeRecovered is the value of a local at the start of a catcher block: a protected region's
	// Handler or Finally, whose inputs are the value reaching the region's head (From the head) and every definition
	// of the local in the region's range (a raise can come after any of them), each From the block of the
	// definition; or the recovered-return block, the catcher of the callable-wide range, whose inputs are every
	// definition of the local the body can reach, the entry definition included.
	MergeRecovered
)

// MergeTable holds the merges of local versions at control joins. A merge is value Ops+row of the derived value
// space (the body's op numbers, then the merges).
type MergeTable struct {
	Block []BlockIx    // the join
	Local []LocalIx    // the local
	In    []Span       // its inputs, a run of MergeInputs
	Flags []MergeFlags // flags
}

// MergeInputs are merge inputs: the value of the local reaching the join from each predecessor.
type MergeInputs struct {
	From  []BlockIx // predecessor
	Value []uint32  `none:"index"` // derived value; NoIndex when no definition reaches along that edge
}

// DefUseReason says whether a reaching definition is exact and, when not, why ("all candidates, marked").
type DefUseReason uint8

// Def-use reasons.
const (
	DefUseInvalid             DefUseReason = iota // zero value; never stored
	DefUseExact                                   // the definition reaches the use and nothing else can change the local in between
	DefUsePointerReceiver                         // a pointer method was called on the local in between: it may have written it
	DefUseAddressEscaped                          // the local's address was taken and a store or call ran in between
	DefUseClosureMayWrite                         // a closure that writes the local was created and a call ran in between
	DefUseCapturedByReference                     // a closure's captured cell: the enclosing function or a sibling may write it
	DefUsePartialWrite                            // a field or element of the local was written through its own address in between
)

// DefUses are the reaching definitions of local uses: definition value → Use op. Every definition the analysis
// sees is stored; one that is not exact is marked with its reason and an Open provenance.
type DefUses struct {
	From   []uint32       // derived value defining the local (a Param/CaptureIn op, a Define/Assign value, a merge)
	To     []OpIx         // the Use op
	Reason []DefUseReason // exact or why not
	Prov   []Provenance   // evidence: Derived, Exact or Open
}

// ReturnOrigin is what a returned value comes from inside the callable.
type ReturnOrigin uint8

// Return origins.
const (
	ReturnInvalid    ReturnOrigin = iota // zero value; never stored
	ReturnNil                            // nil
	ReturnLiteral                        // another constant
	ReturnFresh                          // a fresh object, collection, channel or closure
	ReturnParam                          // a parameter
	ReturnCallResult                     // a call's result (its freshness is the callee's: slice 6)
	ReturnField                          // a field read
	ReturnGlobal                         // a package variable
	ReturnMerge                          // several definitions reach it: see the merge's inputs
	ReturnOpaque                         // a value whose meaning is not modeled
	ReturnValue                          // any other computed value
	ReturnUndefined                      // the language's undefined value (a bare return, or falling off the end)
)

// ReturnTable has one row per (Return exit, result slot).
type ReturnTable struct {
	Exit   []BlockIx      // the Return block
	Slot   []uint32       // result slot
	Origin []ReturnOrigin // what the value comes from
	Value  []uint32       // the derived value behind the returned one (through locals)
	Prov   []Provenance   // Exact, or Open when a reaching definition is open or a deferred closure writes the result
}

// InductionDir is the direction of an induction variable.
type InductionDir uint8

// Induction directions.
const (
	InductionInvalid InductionDir = iota // zero value: no induction variable is recognised
	InductionUp                          // increased by a constant each iteration
	InductionDown                        // decreased by a constant each iteration
)

// LoopTable has one row per natural loop (a back edge to a block dominating its source).
type LoopTable struct {
	Head  []BlockIx      // the loop header
	Merge []uint32       `none:"index"` // the induction variable's merge (derived value); NoIndex when none
	Init  []uint32       // its value entering the loop
	Step  []OpIx         // the add or subtract that steps it
	Delta []LitIx        // the constant step
	Test  []BlockIx      // the Branch block whose predicate compares it; NoBlock when none
	Dir   []InductionDir // direction
}

// LoopMembers has one row per block and natural loop the block is in, in (Block, Head) order: the loop's header (a
// LoopTable Head) and a block of the loop — the header itself, and every block that reaches the source of a back edge
// into the header (an edge from a block the header dominates) without passing it, over the reachable flow derive
// placed its merges on (a call that never returns ends its block's flow).
type LoopMembers struct {
	Block []BlockIx // the block
	Head  []BlockIx // the header of a loop it is in
}

// CleanupSteps are a body's cleanup steps, one row per step, in From order (a node's steps in the order its chain
// makes them): at each exit block whose EdgeCCleanup rows are all Exact and which holds a Cleanup op, the op → the
// first deferred call to run (the rows' order, last registered first) → … → the last → what follows the Cleanup op.
// What follows an op is the next op of its block that is no deferred call (a call op of mode CallDefer), or the
// block's end. A node is an op index, or the body's op count plus a block index for that block's end (its exit,
// after its last op).
type CleanupSteps struct {
	From []uint32 // the node a step leaves
	To   []uint32 // the node it reaches
}

// CleanupOpen are, ascending, the nodes (CleanupSteps' numbering) where a body's stored cleanup rows do not decide
// what runs: the end of an exit block with an EdgeCCleanup row that is not Exact or with no Cleanup op, and a
// deferred call ending the cleanup of exits that leave differently (not all returns, or not all raises leaving the
// body: one node for every exit, so a path through it cannot tell which exit it leaves by).
type CleanupOpen struct {
	Node []uint32 // the node
}

// DeferBefore has one row per deferred call (a call op of mode CallDefer, in a block) and op of the body that cannot
// run after the call registers its deferred call, in (Defer, Op) order: an op earlier in the call's block, or in a
// block the call's block does not reach by one or more Body.Succs steps (a loop back to the call's block puts its
// earlier ops after it). A panic such an op raises unwinds before the deferred call exists. An op in no block is never
// before.
type DeferBefore struct {
	Defer []OpIx // the deferred call
	Op    []OpIx // an op that runs only before it is registered
}

// Derived is one body's derived facts (section SecDerived of a KindDerived blob, keyed like the body's section).
type Derived struct {
	Head        DerivedHead   // status, work and metrics
	Dom         BlockTree     // dominators; the entry is the root
	PostDom     BlockTree     // post-dominators over a virtual exit every Return, Panic and NoReturn block reaches
	Guards      GuardTable    // conditional edges dominating blocks
	Preds       PredTable     // typed branch predicates
	Merges      MergeTable    // merges of local versions
	In          MergeInputs   // merge inputs
	DefUse      DefUses       // reaching definitions
	Edges       BodyEdges     // control facts: EdgeCControlDep, EdgeCReturn, EdgeCPanic, EdgeCExit, EdgeCCleanup, EdgeCRecover
	Returns     ReturnTable   // return value origins
	Loops       LoopTable     // natural loops and induction variables
	Captures    CaptureTable  // closure bodies: by-reference captures whose value the parent body fixes
	Cuts        CutTable      // calls that never return: where control flow ends inside a block
	Uses        UseTable      // the use index: value → the ops and block exits it is an operand of
	Covers      RecoverCovers // ops a deferred call registered before them may recover a panic at
	InLoops     LoopMembers   // the natural loops each block is in
	Cleanup     CleanupSteps  // the order deferred calls run in at each exit
	CleanupOpen CleanupOpen   // where the cleanup rows do not decide what runs
	BeforeDefer DeferBefore   // per deferred call, the ops that run only before it is registered
	Receiver    ReceiverOps   // the values that are the body's own receiver
	Exit        ExitGuards    // what every normal exit of the body runs past: the guards and the calls
}

// ExitGuards is what every normal exit of a body (a reachable block ending in ExitReturn) runs past (spec 8 §11): the
// guard rows on the guard chain of every normal exit — the conditions the body returns normally only past, such as
// a require's true side — and the calls whose block dominates every normal exit, which run before every normal
// return (a helper that checks, a modifier's placeholder). A body with no normal exit has no rows.
type ExitGuards struct {
	Guard []uint32 // a row of the body's guard table (Derived.Guards) on every normal exit's chain, in table order
	Call  []OpIx   // a call op whose block dominates every normal exit, in op order
}

// ReceiverOps lists, in op order, the ops of a body whose value is the body's own receiver (a method's self or
// this): its Param op of kind Receiver, and each Use whose one reaching definition is that Param, exactly (DefUseExact).
// A call whose Receiver operand is one of them is a call on the callable's own receiver.
type ReceiverOps struct {
	Op []OpIx // an op whose value is the receiver, ascending
}

// UseTable is a body's use index: the reverse of its operand columns. It has one row per value operand of an op
// (the A, B, C and Extra slots the op's schema types as values) and per argument of a block exit of any kind (a
// Branch's condition, a Return's results, a Panic's value), in (Value, user, Slot) order with op users in op order
// before exit users in block order: the users of a value are one run, found by binary search on Value. It restates
// the Ops and Blocks.Args columns and adds nothing to them; unreachable code is included.
type UseTable struct {
	Value []OpIx    // the op whose value is used
	Op    []OpIx    // the op using it; NoOp when a block exit uses it
	Block []BlockIx // the block whose exit uses it; NoBlock when an op uses it
	Slot  []uint32  // which operand of the op: 0, 1, 2 for A, B, C; 3+i for Extra[i] (the i-th incoming of a merge op); the argument index of an exit
}

// NoReturnKind is how a call that never returns leaves: what runs after it (deferred calls) and who can stop it.
type NoReturnKind uint8

// No-return kinds.
const (
	LeaveInvalid       NoReturnKind = iota // zero value: the call may return
	LeaveProcessExit                       // the process exits (os.Exit, log.Fatal): no deferred call runs
	LeaveGoroutineExit                     // the goroutine exits (runtime.Goexit, t.Fatal): deferred calls run, no recover stops it
	LeavePanic                             // a panic (log.Panic): deferred calls run and a recover may resume
	LeaveHook                              // exits through a replaceable hook (logrus, zap Fatal): it may return; stored Open, not cut
	LeaveMixed                             // never returns, by more than one of the kinds above on different paths
)

// CutTable has one row per block that ends early at a call that never returns (the first such call of the block):
// control does not reach the block's later ops or its exit. A Hook row is Open and cuts nothing. An Invalid row is
// a call whose never-return status is unknown, with the reason: the callee's never-returns unit failed, or the
// callee never returns only under a presence condition the body's own does not imply (ReasonBuildModeDependent).
// It is Open, it cuts nothing, and it never tells the block the call returns.
type CutTable struct {
	Block  []BlockIx      // the block
	Op     []OpIx         // the call
	Kind   []NoReturnKind // how it leaves; Invalid: unknown
	Prov   []Provenance   // Exact; Open for a hook (it may return) and for an unknown status
	Reason []Reason       // per row: why the status is unknown (an Invalid row); ReasonInvalid otherwise
}

// CaptureTable lists a closure body's by-reference captures that are exact: in the same function group, the parent
// body never writes the captured variable after creating the closure, takes no address of it, and no closure
// writes it, so every use of the capture sees one value of the parent body.
type CaptureTable struct {
	Local  []LocalIx // the closure's capture local
	Parent []uint32  // the parent body's derived value reaching the Closure op (an op or a merge of the parent)
	Ord    []uint32  // the parent body's closure ordinal (0: the top-level callable)
}
