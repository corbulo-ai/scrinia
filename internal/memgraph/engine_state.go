package memgraph

import (
	"context"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
	"github.com/corbulo-ai/scrinia/internal/query"
)

const root = ^uint32(0)

// noRead is the read of a fact on no cell read's other-code chain.
const noRead = ^uint32(0)

// An entryKey is a callee entry: the node a Push edge entered the callable at and the lane it entered in.
type entryKey struct {
	node uint32
	lane uint8
	cell uint32 // the cell a memory follow entered the callee for (memcall.go); 0 otherwise
	obj  uint32 // the object the callee was entered with (objects.go); noObj otherwise
}

// rootEntry is the start's context (any caller).
var rootEntry = entryKey{node: root}

// popAt is a Pop fact a callee entry reached: its node, its lane (each Pop rule's lane follows from it) and its read
// (a Pop rule's Carry and the read it arrives with follow from it).
type popAt struct {
	node uint32
	lane uint8
	read uint32
	obj  uint32 // the object the Pop fact follows (objects.go)
	// state is the Pop fact in the run's record of its routes (route_log.go); 0 in a run keeping none
	state uint32
}

type popKey struct {
	e entryKey
	p popAt
}

// incoming is a site that entered a callee entry, under its caller's entry; in a sub-query's tabulation also the
// caller's fact (its return edges start there).
type incoming struct {
	entry      entryKey
	site, fact uint32
	// objIn is the object the callee entry was entered with (entryKey.obj) and objCaller the caller's fact's own:
	// a return of objIn through this site is the caller's object again (objects.go)
	objIn, objCaller uint32
}

type fact struct {
	entry entryKey
	node  uint32
	lane  uint8
	id    uint32 // the fact's number in a sub-query's tabulation (subLog)
	read  uint32
	obj   uint32 // the object the fact follows (objects.go); noObj: not known
}

type factKey struct {
	entry entryKey
	node  uint32
	lane  uint8
	read  uint32
	obj   uint32
}

type run struct {
	gr      *Graph
	fuse    *capacity.Limit // the steps the run may take (scanSteps), looked at every 1,024 expansions; nil: no bound
	d       *Desc
	live    *liveCounters // kept current for an observed query's heartbeat; nil when unobserved
	mask    *mask         // the earlier answer the question runs on (on.go); nil: the whole held graph
	halting bool          // the edge being followed is of a kind the question is not narrowed to: its node is a frontier
	arrived int           // the sinks the flow arrived at (Desc.Sinks)
	none    bool          // the flow met a node proven to yield nothing (provenNone)
	// openRefused: the edge holdsEdgeTo last tested was refused at an open dispatch whose callee query names none (narrowed)
	openRefused bool
	lastFlow    lastFlow // flowAnswerAgain
	// storedCallers: a sub-query run that steps a parameter's stored indirect callers (SubQuery.StoredCallers)
	storedCallers bool
	declShapes    declShapes // the edge shapes its predicates tested at declarations (has)
	res           *Result
	seen          map[factKey]bool
	queue         []fact
	reached       map[uint32]bool
	classed       map[uint32]bool    // the reached nodes whose breaks are recorded
	edges         map[ResEdge]uint32 // each its position in the result\'s
	routes        *routeLog          // how each fact was first reached, when asked (route_log.go)
	breaks        map[breakID]int    // index in res.Breaks
	memo          *runMemo           // what the question works out once for all facts that ask it (run_memo.go)
	inc           map[entryKey][]incoming
	incSite       map[entryKey]*incomingIndex       // inc by site, made as it is looked up (incomingAt)
	slotEdges     map[slotKey]map[uint32][]slotEdge // a node's edges of a family by slot (edgesAtSlot)
	summary       map[entryKey][]popAt
	sumSeen       map[popKey]bool
	scope         map[uint32]bool // owner callable → inside the scope
	// outside are the facts an edge reached outside the question's scope: not expanded, they are the frontier
	// a continuation resumes (with their call context as the run ends)
	outside []fact
	ctx     context.Context
	err     error
	// subs are the question's sub-query tabulations, one per SubQuery, kept for the whole question
	subs map[*SubQuery]*subRun
	// share holds sub-query tabulations across questions (RelationConfig.Share, runRec; nil: the question's own)
	share *SubShare
	// meter, on a tabulation run of a charged share, is the share's charge (NewChargedSubShare); nil: uncharged
	meter *meter
	// subBase is a shared tabulation's work when the question attached it (work)
	subBase map[*SubQuery]int64
	// defectsTaken are the index-defect breaks of each sub-query the question has stated (indexes of its subLog.defects)
	defectsTaken map[*SubQuery]map[uint32]bool
	// defectsSeen are the components of each sub-query's tabulation whose defects the question has taken
	defectsSeen map[*SubQuery]map[*subAns]bool
	// relDefects are, in a relation's tabulation, the index-defect breaks each sub-query answer reaches (sorted
	// indexes of its subLog.defects), found once per answer: every fact asking the answer states them (takeDefects)
	relDefects map[*SubAnswer][]uint32
	// log is set on a sub-query's tabulation: it records the facts and their edges instead of the Result
	log *subLog
	// keeps is set on the run of a kept lane, kept on a question's run that uses one (kept.go)
	keeps *keptLane
	kept  *keptUse
	// matching is set while a find asked for its matches only (Desc.MatchesOnly) tests its start predicate: a node
	// where a predicate is undecided records no break, it adds to undecided instead
	matching  bool
	undecided int
	// testLeft are the hops from production into test code left out (Result.TestCodeLeftOut counts them)
	testLeft map[ResEdge]bool
	// everyCandidate: the run follows every dispatch candidate whatever its question's code (the reach run's
	// tabulation, candidateCode)
	everyCandidate bool
	// lines are the line tables of the callables whose values' lines the question decoded (held_n7.go)
	lines map[uint32]*lineTable
	// ind are the question's indirect edges (indirect_edges.go), made as the question reaches their nodes
	ind *indirectAdj
	// cc are the memory follow's steps into callees the question made (memcall.go)
	cc *cellCalls
	// du are the def-use edges the question's memory follows took (defuse.go)
	du *defUseMade
	// ce are the entry decisions of the cells the question's memory follows carried to an entry (memcaller.go)
	ce *callerEntries
	// pc are the part-call edges the question made at declarations and callee writes (memdecl.go)
	pc *partCalls
	// fw are the forward follow's steps across calls the question made (memforward.go)
	fw *forwardEdges
	// objs are the object predicate's facts of the functions the question's memory follows met (memobject.go)
	objs map[uint32]*objFn
	// objSteps are the steps every index of objs took (cellbind.Index.Sink): objWork reads them without visiting objs
	objSteps atomic.Int64
	// objHeld is the heap objs hold, their own tables and their indexes' (cellbind.Index.SinkBytes): the run's charge
	// reads it without visiting objs (tabTables)
	objHeld atomic.Int64
	// incoming counts the callers inc holds in all, as they are added: the run's charge reads it (tabTables)
	incoming int64
	// variables are the package variables' writers the question asked for (memvariable.go statedWriters).
	variables map[uint32]variableWrites
	// anchorSteps are the objects the question's anchor walks anchored (anchorWalk.steps): its entry decisions'
	// walks over the objects a package variable roots (memglobal.go)
	anchorSteps int64
	// recounted are the steps of the run's work counts themselves (run.work): every sub-run a count
	// visited
	recounted int64
	// decided are the call decisions the question made, by (other-code node, read): a decision depends on the pair
	// alone (belowcall.go decideCallFor), and the facts reaching one node under different entries and lanes ask it
	// again
	decided map[[2]uint32]callDecision
	// containedAt is, per value read asked, whether it reads a call's fresh result no other code reached (memcontained.go)
	containedAt map[uint32]bool
	// fg is the record of the facts of a cohort's run (cohort_alone.go); nil: none
	fg *factGraph
	// told are the calls whose callees the sites that entered an entry tell (run_told.go); stopped: the question stops early
	told      toldCalls
	stopped   bool
	last      lastLanes // the facts in the lanes followed after all others (run_last.go)
	gateBasic bool      // every start is a composite value: a read of a basic type is not taken (typegate.go)
	// expanding is the node of the fact the run's loop expands; chained is set when that expansion reaches a fact on
	// the memory chain of a cell read at it (stopsAt)
	expanding uint32
	chained   bool
	// members: some rule of the question carries a forward fact's member path (Rule.Member): its facts and written
	// cells carry paths (memmember.go); a question with none follows every value as before paths were followed
	members bool
	// lostInside: the last callee a written cell was bound to copies the object the cell is in, and the cell's place in it is
	// not known (entryCells, enterCallee)
	lostInside bool
	// inside: a rule of a forward question goes from an object to the references to it (MemberInside): a value
	// written into an object made here is followed through every reference to it, wherever the reference goes
	inside bool
	// stored: the run follows the objects its facts carry (objects.go storedOnly): every run but a sub-query's
	// tabulation, which sets it false. A dispatch takes the candidates stored on its dispatch node: a forward fact
	// following a known object as the receiver those of its object's type, else the value-flow record's callees
	// (flow_held.go flowAnswer), every candidate of a closed dispatch node where the record leaves it open and none at
	// an open one (its open_dispatch break, or the refused step's, names them); an indirect call runs the function
	// values the record closes, else none, with its open_dispatch break.
	stored bool
	// objects: the question carries the object each fact follows (stored, objects.go); carry is the object the
	// next fact reached is stamped with, factObj and factRead the object and read of the fact being expanded
	objects           bool
	carry             uint32
	factObj, factRead uint32
	factEntry         entryKey // the entry of the fact being expanded (rootEntry outside expand)
	factNow           fact     // the fact being expanded (outside expand: none)
	// storedTaken, byIdentity, refused: Result's (irun.QueryAnswered)
	storedTaken, byIdentity, refused int
	matchedPop                       bool                        // the edge tested is a Pop's through a site its fact's entry was entered by
	objTyped                         map[uint32][]model.KeyHash  // objTypes by node (nil: no type stated)
	typeKeys                         map[*fnInfo]*model.TypeKeys // the type keys of the bodies objTypes read
	idTypes                          int64                       // the bytes of the type lists objTyped holds and of enteredIdx's keys (identityTables)
	enteredTypes                     [][]model.KeyHash           // the types of each entered object (enteredObj)
	enteredIdx                       map[string]uint32           // its index by types
}

func (gr *Graph) newRun(d *Desc) *run {
	members, inside := false, false
	for i := range d.Rules {
		members = members || d.Rules[i].Member != MemberNone
		// (a backward question's inside step reaches an allocation's own writes: no reference is followed)
		inside = inside || d.Rules[i].Member == MemberInside && d.Direction == query.Forward
	}
	return &run{gr: gr, d: d, res: &Result{Desc: d, Ends: map[uint32][]string{}, ByName: map[uint32]bool{}}, seen: map[factKey]bool{}, declShapes: declShapes{},
		reached: map[uint32]bool{}, classed: map[uint32]bool{}, edges: map[ResEdge]uint32{}, breaks: map[breakID]int{}, memo: newRunMemo(d), inc: map[entryKey][]incoming{},
		summary: map[entryKey][]popAt{}, sumSeen: map[popKey]bool{}, scope: map[uint32]bool{}, members: members, inside: inside,
		stored: true, objects: d.Direction == query.Forward, factEntry: rootEntry}
}
