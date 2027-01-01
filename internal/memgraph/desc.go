package memgraph

import (
	"cmp"
	"strings"

	"github.com/corbulo-ai/scrinia/internal/graphaccess"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// A Desc is a question as data: where it starts, which edges it follows (family, the adjacency read, predicates on
// the node it leaves, the edge and the node it reaches), how a followed edge changes the call context, which
// nodes are its result ends and its breaks, and its scope and narrowing. One generic traversal (Run) executes every
// Desc; each is decoded from a written query file (notation.go) or a user's written query (UserQuery).
type Desc struct {
	// reads are the families the query names anywhere (its rules, predicates, narrowings and the sub-queries and
	// queries it asks or extends), set by the decoder (famOf): a publication record's absence is the answer's where
	// the query reads a family built from that record (runAbsences)
	reads readSet
	Name  string
	// Hash is the hex SHA-256 of the query file's text (the Section names its query by it).
	Hash string
	Ask  query.Ask
	// Base is the ask of the written query a follow extends (a user's follow on the stored routes query is still
	// the routes question: its starts and item breaks are the routes question's); empty when it extends none.
	Base      query.Ask
	Direction query.Direction
	Rules     []Rule
	Ends      []EndRule
	Breaks    []BreakRule
	// MatchSites declares the path constraint over the site attribute: a Push edge enters a callable through the
	// site its Slot names, and a Pop edge leaves it only through that same site (a pop with no entered site leaves
	// through any). Without it Push and Pop edges are plain.
	MatchSites bool
	// KeptLane, when set, is a lane whose facts the held graph keeps from one question to the next (kept.go): the answer
	// is the same, and what the lane reaches is followed once for all the questions. No lane of the starts (0: none).
	KeptLane uint8
	// Last are the lanes followed when nothing else is left to follow, and for as much work as the routes question may take
	// (run_last.go): what the other lanes find is in the answer however long these go on. A tabulation follows them in turn.
	Last []uint8
	// Content declares a follow of what the starts hold (the text of a request, a taint) rather than of the start
	// values themselves: a part read off a value holds what the value holds, so the type gate (typegate.go) does not
	// cut a part of a basic type.
	Content bool
	// StartsApart has the starts each node states (query.Node.Starts) be those whose own run reaches it, read off the
	// facts the run records (factTags); without it they are read off the answer's edges, over which two starts whose
	// trails share a node are both stated on everything after it.
	StartsApart bool
	// StartsAsOne has no node state the starts that reach it: the question is what any of its starts reaches, and stating
	// it costs the starts times the nodes each reaches.
	StartsAsOne bool
	// written is the hash of the query's text alone (Hash covers the answers it is given too)
	written string
	Scope   Scope
	// NodeKinds are the node kinds a traversal may reach (empty: any).
	NodeKinds []Kind
	// StartKinds, StartWhen: with no start node given, every node of these kinds matching StartWhen is a start.
	StartKinds []Kind
	StartWhen  NodePred
	// Otherwise is the break kind of a node matching OtherwiseWhen that no rule leaves and no end or break rule
	// names ("": none).
	Otherwise     string
	OtherwiseWhen NodePred
	// OtherwiseUnless, when set, is a proven fact at the node that makes no hop no defect (the run tests it, a
	// sub-query included): origins' call through a dispatch whose receiver's values are closed and run no candidate
	// yields no value, a complete empty answer.
	OtherwiseUnless *NodePred
	// OtherwiseInLanes: Otherwise holds only at a node reached in one of these lanes (empty: any).
	OtherwiseInLanes []uint8
	// Endless: every value has what the question asks for, so a whole answer that names no end and no open step has the
	// Otherwise break at its start (run.endless). Not taken by a query that adds rules to this one: it asks something
	// else (the object a value is), of which there may be none.
	Endless bool
	// Narrow is what the asker narrowed the question to (beside Scope); a node it excludes is a frontier.
	Narrow Narrowing
	// In are the earlier answers the query's in predicates name, each name with the answer's AnswerHash (bound by
	// bindIn: Hash then covers them); ins their bound sets, whose answers' breaks and frontier the answer carries.
	In  map[string]string
	ins []*inSet
	// Trajectories is the trajectory key the answer is grouped by (query.GroupEnd or GroupStartEnd; "": the answer is
	// the Section alone), and Claim the claim its verdict decides (query/path.go; "": none). A follow only.
	Trajectories string
	Claim        query.Claim
	// Assume are the assumptions the verdict may rest on (query.Assumption), each stated on it where taken.
	Assume []query.Assumption
	// IfReturns: an unresolved verdict is asked again under AssumeCallsReturn (query.Verdict IfReturns).
	IfReturns bool
	// Here: a start whose claim only another module leaves open is in a group of its own (query.HereGroup).
	Here bool
	// StartArgument, when set, moves each start, a call, to the value it passes as argument n (0 the first; a
	// receiver is no argument): the query is asked of that value. A start that is no call is refused; a call with
	// fewer arguments is answered by a break of its own (reader.go withShort).
	StartArgument *int
	// StartOperand, when set, moves each start, an operation, to the value it uses at operand slot n (an index or a
	// slice: 0 the value indexed). A start with no operand there is refused.
	StartOperand *int
	// StartSubject, when set, moves each start, an operation, to the object it acts on: its one operand of role
	// RoleBase (a channel op's channel, an access's base) or RoleReceiver (a method call's receiver). A start with
	// none is refused.
	StartSubject bool
	// StartFailing, when set, moves each start, an operation that may fail, to the value that decides whether it does
	// (reader.go failingOf): a list's size, the value a method is taken of or called on, else what the operation acts on. A start whose
	// failing value is not stored is answered by a break of its own (reader.go withShort).
	StartFailing bool
	// StartEntry, when set, moves each start, a callable with a body, to its entry: the start of its entry block
	// (its first op, or the block when it holds none), where control flow enters it. A start with no body is refused.
	StartEntry bool
	// KeepEnds, when set, keeps as the answer's results only the ends carrying one of these end names: a query that
	// extends another and adds its own end (ends+) answers with that end alone; the other nodes stay in the answer.
	KeepEnds []string
	// StopUnlessEnds, when set, makes the question one of existence: the traversal stops at the first node it
	// names with an end carrying none of these names and no break at it, the facts it had not yet expanded its
	// frontier (the answer is
	// incomplete and continues from them). A question that only asks whether every end is of these names (are all
	// of a value's origins allocations?) is decided by that node, and the rest of the answer is not paid for; one
	// that meets no such node is the whole answer, the same as without the option.
	StopUnlessEnds []string
	// StopAtBreak, when set, makes the question one of openness: the traversal stops once a break is recorded, the
	// facts it had not yet expanded its frontier. Every fact it expanded is one the whole question expands in the same
	// order, so its nodes, edges and breaks are among the whole answer's: a break it holds is one the whole answer
	// holds (an origins answer open at a node it reaches). One that records no break is the whole answer, the same
	// as without the option.
	StopAtBreak bool
	// nearest (query.Written NearestWay) stops the traversal once every fact as few steps from the start as the first
	// that named an end is expanded: the nearest ends are all named then.
	nearest bool
	// Contents, when set, makes the question one of what the objects at the ends hold as well: an answer says it is
	// complete only where nothing may have changed them. Without it a complete answer states which values may arrive,
	// and says nothing of what an object among them holds since it was made (memvariable.go).
	Contents bool
	// StopPastStarts, when set, makes the question one of existence: whether the starts' values go anywhere. The
	// traversal stops once a fact at a node other than a start is reached (a step left a start: some operation reads
	// the value), the facts it had not yet expanded its frontier; a question whose starts step nowhere is the whole
	// answer, the same as without the option (its starts named discarded, or a break where the value goes). Asked
	// of a call: whether its result is read, not the whole of where it goes (Op.resultUsed).
	StopPastStarts bool
	// ResultsOnly, when set, answers with the starts, the results and the nodes the breaks and frontier stand at,
	// leaving out the nodes and edges of the paths: the same traversal, its results, breaks, frontier and
	// completeness, for a question that reads which ends a start reaches, not how (a test's covers, asked of every
	// test of a file: each walk crosses the same dispatch, and its paths are most of its answer). A follow with no
	// trajectories and no claim, which read the paths.
	ResultsOnly bool
	// FirstBreaks, when set with ResultsOnly, lists of the answer's breaks those at the first place alone and counts the
	// others (Section.BreaksLeftOut): for a question that states how much is open and where it starts, where most of the
	// program lies behind a start and every open call of it would be written out to be counted.
	FirstBreaks bool
	// MatchesOnly, when set, asks a find for its matches only (the asker reads its result, not where it is open):
	// the run tests its start predicate at the nodes that can hold it and records no break where the predicate is
	// undecided (an open call where it names callees: one per open call of the generation, read by no such asker).
	// Such a node is no match, as without the option; the answer counts the nodes it left out
	// (Result.UndecidedLeftOut) and is not complete when it left out any: an undecided node is never a no.
	MatchesOnly bool
	// Group, on a find, groups its matches and keeps the groups its having holds of (find_group.go); nil: none.
	Group *FindGroup
	// Barrier, when set, is an origins or reach question's barrier (query.Flow): a node it holds on is not entered.
	// It is reached, named and a frontier, with the breaks every reached node records, and not expanded (its ends are
	// not named), so what lies past it is not paid for; a start it holds on is gone on from, as every start is
	// (CodeQL's barrier-in: a library result is a source a flow starts at, and where a flow arriving stops).
	// BarrierText is the predicate as written, for the Section's filters.
	Barrier     *NodePred
	BarrierText string
	// All states that an origins or reach question is asked for its whole answer, and why (query.Flow All).
	All string
	// Sinks are the nodes an origins or reach question must arrive at (query.Flow Sinks, bound per question by the
	// reader on a copy of the shared Desc): an exists question, which stops once every sink is arrived at.
	Sinks []uint32
	sink  map[uint32]bool
}

// flowQuestion reports whether d is an origins or reach question, or a follow extending one.
func (d *Desc) flowQuestion() bool {
	q := d.question()
	return q == query.AskOrigins || q == query.AskReach
}

// statesFlow reports whether d's file states what its flow is asked for: a barrier, the whole answer (All), or sinks
// by end name, each with its quantifier (StopUnlessEnds: forall, the first end of another name decides; StopAtBreak:
// exists, the sink a break; StopPastStarts: exists, the sink any node past the starts).
func (d *Desc) statesFlow() bool {
	return d.Barrier != nil || d.All != "" || len(d.StopUnlessEnds) > 0 || d.StopAtBreak || d.StopPastStarts
}

// Adjacency is which stored direction of a family an edge is read in: Out follows the stored direction (Graph.Fwd),
// In against it (Graph.Rev).
type Adjacency uint8

// Adjacencies.
const (
	Out Adjacency = iota
	In
)

// Label is how a followed edge changes the call context.
type Label uint8

// Labels.
const (
	Plain Label = iota
	Push        // into a callable through the site the edge's Slot names
	Pop         // out of a callable through the site the edge's Slot names
)

// CallContext is a condition on the matched call-site context of a fact: whether the fact is in the
// start's context (no site entered: a Pop leaves through every caller) or under a site a Push entered (a Pop leaves
// through that site only). It is the engine's own state, never a number and never a path's history.
type CallContext uint8

// Call contexts.
const (
	AnyContext     CallContext = iota // either
	StartContext                      // no site entered
	EnteredContext                    // under an entered site
)

// holds reports whether a fact under entry e is in context c.
func (c CallContext) holds(e entryKey) bool {
	return c == AnyContext || (c == StartContext) == (e == rootEntry)
}

// Rule is one kind of edge a question follows.
type Rule struct {
	Via   string // the Section edge kind
	Fam   graphaccess.Family
	Adj   Adjacency
	From  NodePred
	Edge  EdgePred
	To    NodePred
	Label Label
	// Stop: the node reached is part of the answer (its node and edge), but the question does not go on from it.
	Stop bool
	// Break: a step of the rule arrives where no stored fact says how it goes on: the node reached is part of the
	// answer with this break at it, and the question does not go on from it. A break rule tests a node, and so
	// stands for every path through it; this one stands only for a path that takes the rule's edge, and under an
	// entered site only for the site the edge names (a callee's raise that one caller routes and another does not).
	Break *ArrivalBreak
	// Carry: stepping from a cell read onto an other-code memory node, the fact carries the read (its key and the
	// end of its other-code chain) while the walk stays on other-code memory nodes (spec 8 §1.2).
	Carry bool
	// Aside: an edge of this rule is no step of the value's own (an Alone end or break, and Otherwise, still hold).
	Aside bool
	// Object: the rule's edge from a write's memory node is tested against the cell read the fact carries (the
	// object predicate, memobject.go); ObjectNone: no test.
	Object ObjectCheck
	// Member: how the rule's step carries a forward fact's member path (memmember.go); MemberNone: it forgets it
	Member MemberStep
	// Pathed: the rule's step is taken only by a fact on a value holding the followed value at a known member path,
	// never by one on the followed value itself (memmember.go: a question that follows a value into the members of an
	// aggregate holding it, and never treats an aggregate it asks about as the sum of its members)
	Pathed bool
	// InLanes: the rule applies only to a fact in one of these lanes (empty: any); Lane: the lane of the fact it
	// reaches when SetsLane (else the fact's own: lane 0 is the first declared lane, no "keep" value). Lanes are a
	// path constraint over the edge labels a fact was reached by (a regular path query's state): a router's value
	// flow is one lane, so its value steps apply to it alone.
	InLanes  []uint8
	Lane     uint8
	SetsLane bool
	// Context: the rule applies only to a fact in this call context (a question that stays inside the activation it
	// started in takes its Pop rule under an entered site only).
	Context CallContext
	// Through: the rule's edge n → h reaches a hub h that is crossed, never a fact: each edge h → m of Through's
	// family is the step n → m (a call bound through its dispatch node, whose candidates are stored once on the node,
	// not per site). A Push or Pop only: the hop on the call's side names the site in its Slot (a Push's first hop, a
	// Pop's second), so a callee entered through the hub is left through the same site.
	Through *Hop
}

// ArrivalBreak is the break a rule's step records at the node it arrives at (Rule.Break): its kind, reason and
// detail. Nothing is stored past the node (ResBreak.NoneStored), which is its own far key.
type ArrivalBreak struct {
	Kind   string
	Reason model.Reason
	Detail string
}

// Hop is the second edge of a rule taken through a hub (Rule.Through): its family, direction and edge predicate, and
// the family the step answers as (As: the one-hop family whose row it stands for, its edge in the answer).
type Hop struct {
	Fam  graphaccess.Family
	Adj  Adjacency
	Edge EdgePred
	As   graphaccess.Family
}

// EndRule makes a node matching When a result end of the named kind (the Section's end names: literal,
// zero_value, allocation, function, entry_input, library_result, global_outside, no_caller, called, condition,
// panic, discarded, ...). Alone: only when no rule left the node.
type EndRule struct {
	Name  string
	When  NodePred
	Alone bool
	// Past: the end holds at a start only where a path of at least one step reaches the start again (a loop, a
	// recursion), never at the start itself (a source that is one of its own sinks reaches it only so).
	Past bool
	// EntryMade: the end holds at an entry memory node whose decision for the fact is that its read holds what an
	// object the function makes held when made (memcaller.go callerEntry), and is the read's (the read holds it); or at the
	// definition node of the library call that makes the object, where its rule states the field unset (libraryMadeAt).
	EntryMade bool
	// EntryLibrary: as EntryMade, where a library call made the object and its rule states that the field holds a value
	// of the library's own (model.EffectMadeOwn).
	EntryLibrary bool
	// Whole: the end holds only for a fact on the followed value itself, never on a value holding it at a member
	// (memmember.go: a struct holding a function value is no call of it where it is called)
	Whole bool
	// UnlessBuilt: the end does not hold for a fact holding the followed value at a member of an object made here
	// whose building ops write the member (every cell, ObjectInit InitWritten; or a literal setting the field of an
	// object made zero, InitZero) or leave it the zero value: the member's value is one of those writes, which the
	// follow reaches (made, held in, memory part), or the zero value (MemberZero), never the object itself
	// (memmember.go memberMade)
	UnlessBuilt bool
	// MemberZero: the end holds only for a fact holding the followed value at a field of an object made with the
	// zero value (InitZero) that none of the ops building it writes (memmember.go memberMade)
	MemberZero bool
	// Reference: the end says what a value itself is (an address, a made object, a zero value), so it does not hold for
	// a fact asking what a pointer points at (memmember.go derefMember)
	Reference bool
	// LibraryInput: the end holds at no node of its own: it is the library call the forward follow of a written cell
	// meets, given an object holding the cell, whose complete rule hands neither on (memlibgiven.go givenToLibrary).
	// When is not read
	LibraryInput bool
	// States are typed attributes the end states as written (an entry input's scope and why it is complete there);
	// Carry names, per attribute, the held attribute whose values the end carries — those of the node that the
	// rule's own predicate lists for it (an external source's source kind).
	States []query.Attr
	Carry  []EndCarry
	// InLanes: only a node reached in one of these lanes (empty: any).
	InLanes []uint8
	// Context: only a node reached in this call context.
	Context CallContext
}

// EndCarry is one carried attribute of an end: As, the attribute's name, from held attribute Held.
type EndCarry struct {
	As   string
	Held *heldAttr
}

// BreakRule makes a node matching When a break of Kind. Its reason is Reason, or the node's own stored reason
// (FromNode: its across gap row or opaque record, the caller set's for a callable's parameter), or the edge's
// (FromEdge: the stored Reason of the node's first edge, in adjacency order, that the first candidate step takes).
// Candidates are the far-side nodes the stored rows name, reached by the candidate steps from the node (or from its
// owner callable).
type BreakRule struct {
	Kind       string
	Detail     string
	Reason     model.Reason
	FromNode   bool
	FromEdge   bool
	When       NodePred
	Alone      bool
	Candidates []CandidateStep // the far side's stored nodes, stepped to from the far key
	// FarKey is the one node the far side is about; NoneStored: the generation stores nothing past it
	// (the break prints far: none_stored); FromFar: the reason is the far key's own stored reason.
	FarKey     FarKey
	NoneStored bool
	FromFar    bool
	FromAbsent bool // the reason is the absent facts' stored derive or across reason
	// FromAttr: the reason is the value of this held attribute at the node (one whose values are reasons,
	// heldAttr.Reasons: a set's open reason; its closed value gives none)
	FromAttr *heldAttr
	// Below: the break is the query-time decision of (call, the carried read's key) at an other-code node defined at
	// a call (spec 8 §1.2): it holds only where that decision is Open or finds writers, which are its far side.
	Below bool
	// NoRead: only for a fact carrying no read; FromEntry: the reason is the fact's entry decision's when Open, else
	// the owner's caller set's (entryReason)
	NoRead, FromEntry bool
	// CellEntry: the test of the fact's entry decision (memcaller.go entryAt); with CellEntryOpen and CellEntryOwn the
	// reason is the decision's
	CellEntry CellEntryCheck
	// InLanes: only a node reached in one of these lanes (empty: any).
	InLanes []uint8
	// Context: only a node reached in this call context.
	Context CallContext
	// CleanupOpen: only where the stored cleanup rows do not decide which deferred calls run, or in which order
	// (cflow.go cleanupOpen).
	CleanupOpen bool
	// UnlessStoredCallers: not in a sub-query run that steps the stored callers of an indirectly called callable
	// (SubQuery.StoredCallers): there the calls this break says the question resolves are stepped.
	UnlessStoredCallers bool
	// UnlessHeldCell: not for a fact carrying a written cell only the follow's own steps read (memforward_calls.go
	// heldCell): where no read of the function sees it, no callee or caller does either.
	UnlessHeldCell bool
}

// CandidateStep is one hop of a break's far side; the hops apply in order and the last hop's nodes are the
// candidates.
type CandidateStep struct {
	Via  string
	Fam  graphaccess.Family
	Adj  Adjacency
	Edge EdgePred
	To   NodePred
}

// Scope keeps a traversal inside packages, files or functions (by prefix of the import path, the file path and
// the callable's name; empty: no filter). A node outside is named but not expanded: its fact is a frontier handle a continuation resumes from.
type Scope struct {
	Packages  []string
	Files     []string
	Functions []string
}

func scopeText(sc Scope) string {
	if len(sc.Packages)+len(sc.Files)+len(sc.Functions) == 0 {
		return "repository"
	}
	var parts []string
	for _, x := range [][2][]string{{{"package"}, sc.Packages}, {{"file"}, sc.Files}, {{"function"}, sc.Functions}} {
		for _, v := range x[1] {
			parts = append(parts, x[0][0]+" "+v)
		}
	}
	return strings.Join(parts, ", ")
}

// Tri is a three-valued predicate field.
type Tri uint8

// Tri values.
const (
	Any Tri = iota
	Yes
	No
)

// NodePred is a predicate over a node's stored attributes; every set field must hold (empty lists hold for any).
type NodePred struct {
	Kinds   []Kind
	Ops     []model.OpKind
	NotOps  []model.OpKind
	Sources []model.SourceKind // the op schema's Source of a value at an op
	Origin  Tri                // the op schema names an origin
	Origins []model.OriginKind
	Merge   Tri // a merge of derived facts (no op)
	All     Flag
	None    Flag
	Mem     []model.MemNodeKind
	Parts   []model.PartitionKind
	// Private: a memory node of a private variable (AcrossPartitions.Owner: an object of the function that is never
	// exposed, whose cells no other code reads or writes).
	Private Tri
	// Carried: what a write leaves in an object another object holds that the function returns or was given, or whose
	// members are copied (memcarried.go): it is read through the other object.
	Carried Tri
	Exits   []model.ExitKind
	// OwnerEntry: the owner callable has an entry flag (main, init, test, callable from outside); OwnerOpen: its caller
	// set is open (the call layer's completeness); OwnerLoop: a library call queues it on its event loop (when it
	// returns, the loop runs on: code no stored row names).
	OwnerEntry Tri
	OwnerOpen  Tri
	OwnerLoop  Tri
	// YieldCall: a call of an iterator's yield function, the loop body of the ranges that alone call the iterator
	// (yield.go): what it is handed goes to the loop targets, no callable runs.
	YieldCall Tri
	// Repo: a call-layer node that is a repository callable with facts (No: an external, dispatch node).
	Repo Tri
	// DefOps: a memory node defined at an op of one of these kinds (MemDef); DefNone: whose op has none of these flags;
	// DefHasNot: whose defining op's value has no edge of each of these shapes.
	DefOps    []model.OpKind
	DefNone   Flag
	DefHasNot []HasEdge
	// DefHas: whose defining op's value has an edge of each of these shapes.
	DefHas []HasEdge
	// IterSources: an IterNext op ranging over one of these sources.
	IterSources []model.IterSource
	// WiringEntry: a wiring item that is an entry (a route, a served handler, a registration); WiringEntries: one of
	// these entry kinds; WiringKinds: an item of one of these kinds.
	WiringEntry   Tri
	WiringEntries []model.EntryKind
	WiringKinds   []model.WiringItemKind
	// Has: for each, the node has an edge of that shape; HasNot: for none.
	Has    []HasEdge
	HasNot []HasEdge
	// Attrs: for each, the node holds a value of that held attribute in its list (heldAttrs).
	Attrs []AttrPred
	// Sub: the predicate over a sub-query's answer at the node holds.
	Sub *SubPred
	// Not: the inner predicate does not hold, on a node carrying every field it names (NotKinds: the kinds that carry
	// them, its predKinds), and on every node of a kind it does not list when it lists kinds. Where the inner predicate is not decided (a value not known, a caller set not closed
	// under a reached test) neither is the negation: the question records a break there.
	Not      *NodePred
	NotKinds kindSet
	// Names: for each, the node holds a name it matches (held_names.go). ByName: the predicate decides a node by a
	// name anywhere inside it (its names, an edge shape's target, its negation, its sub-query); a node it holds on
	// carries basis "name" in the answer.
	Names  []NamePred
	ByName bool
	// In: the node is in an earlier answer the question was given, or shares a key with a node of it (in.go).
	In *InPred
}

func notIn[T comparable](xs []T, x T) bool {
	for _, y := range xs {
		if y == x {
			return false
		}
	}
	return true
}

func in[T comparable](xs []T, x T) bool {
	if len(xs) == 0 {
		return true
	}
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func tri(t Tri, b bool) bool { return t == Any || (t == Yes) == b }

// entryFlags are the callable flags of the program's entries.
const entryFlags = EntryFlags

// SetEntries makes the given callables the program's entries for OwnerEntry (nil: the call layer's entry flags,
// main, init, test and callable from outside), as the questions read them. It is safe to call while questions run:
// each question reads the set in place when it tests OwnerEntry.
func (gr *Graph) SetEntries(nodes []uint32) {
	if nodes == nil {
		gr.entries.Store(nil)
		return
	}
	m := make(map[uint32]bool, len(nodes))
	for _, n := range nodes {
		m[n] = true
	}
	gr.entries.Store(&m)
}

// IsEndName reports whether name is one of the end names a query may state (endNames): a test that writes an
// expected end by name checks it here, so a misspelt name fails instead of grading nothing.
func IsEndName(name string) bool {
	_, ok := endNames[name]
	return ok
}

// question is the ask of the written question d is: its own, or for a follow extending one, that one's.
func (d *Desc) question() query.Ask { return cmp.Or(d.Base, d.Ask) }

// routes reports whether d is the routes question: the stored routes query, or a follow extending it.
func (d *Desc) routes() bool { return d.Ask == query.AskRoutes || d.Base == query.AskRoutes }
