package run

import (
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Event is one observation of a run. The set is closed: the types below.
type Event interface{ isEvent() }

// Sink receives events, serially and in order.
type Sink interface {
	Emit(e Event)
}

// Opened starts the event stream of one process attached to a run.
type Opened struct {
	Run  string    // run identity
	Mode Mode      // mode
	At   time.Time // when
	// MemLimit and GCPercent are the process's memory limit (GOMEMLIMIT, bytes; math.MaxInt64 when none is set) and GC
	// target (GOGC, percent; -1 when off) as the run opened: they decide when the heap a run's units hold is collected.
	MemLimit, GCPercent int64
}

// StepStarted marks the start of a step.
type StepStarted struct {
	Stage model.Stage // step
	Phase string      // the step within its stage (Step.Phase)
	Units int         // units planned
	At    time.Time   // when
}

// StepFinished marks the end of a step.
type StepFinished struct {
	Stage model.Stage // step
	Phase string      // the step within its stage (Step.Phase)
	At    time.Time   // when
}

// UnitStarted marks a unit that runs (a reused unit does not start).
type UnitStarted struct {
	ID      UnitID    // unit
	Key     Key       // input key
	Attempt int       // 1 for the first run of this unit in this ledger
	At      time.Time // when
	Charged int64     // bytes of claim it holds while it runs
	Parent  UnitID    // a sub-unit's unit; zero for a unit
}

// UnitFinished marks a settled unit: done, reused, failed or planned.
type UnitFinished struct {
	ID      UnitID                     // unit
	Key     Key                        // input key
	State   State                      // how it settled
	Ran     bool                       // its work function ran (false: reused, planned, or failed before starting)
	Err     *UnitError                 // its failure, if failed
	Start   time.Time                  // when it started (equal to End for a reused unit)
	End     time.Time                  // when it settled
	Check   time.Duration              // its reuse decision: key, cache lookup, Reuse and Holds (blobs looked up in the store)
	Refused bool                       // it ran though the cache held its output under its key: its Reuse refused it (a blob the output names is gone)
	Work    map[capacity.LimitID]int64 // work charged per limit
	Charged int64                      // bytes of claim it held
	Peak    int64                      // live heap bytes sampled when it settled
	Held    int64                      // bytes of its output the run holds for the steps after it
	Library bool                       // the unit reads a held library's code alone (Spec.Library)
}

// LimitHit records a unit reaching a limit (CF4).
type LimitHit struct {
	ID      UnitID           // unit
	Limit   capacity.LimitID // limit
	Outcome LimitOutcome     // what happened
}

// UnitCharged records a change of what a running unit is charged beyond its admitted cost (Unit.Grow, Unit.Shrink):
// Bytes more (negative: returned). It is sent after a charge is taken and before one is returned, so the charges the
// events sum to never exceed what the step's ledger holds.
type UnitCharged struct {
	ID    UnitID // the running unit
	Bytes int64  // bytes charged (positive) or returned (negative)
}

// Progress records that a running unit settled another sub-unit, so a long unit is visible with its count (I5).
type Progress struct {
	ID   UnitID // the running unit
	Subs int    // sub-units settled so far
	// Phase is the phase of its own work the unit entered (Profile.Phase); "" for a sub-unit count. A unit
	// states each phase the first time it enters it, so a slow unit's ledger and stall lines say where it is.
	Phase string
	At    time.Time // when it was stated (the run's clock)
}

// LedgerRepaired records that a torn ledger tail was removed on open (a killed run).
type LedgerRepaired struct {
	Lines int // records dropped
}

// Closed ends the event stream.
type Closed struct {
	Outcome Outcome   // how the run ended
	At      time.Time // when
}

// GraphLoaded records one held generation's load: its phases, the
// bytes held against the claim, and any spill.
type GraphLoaded struct {
	Project  string      // project
	Manifest string      // the generation's manifest address
	Phases   []LoadPhase // each load phase's wall time, in order
	// Rows are the time the load was busy building each family's rows, summed over the units built at once (so a
	// family's time may exceed its phase's wall time), in the families' order; a family the load does not time has
	// no entry.
	Rows       []LoadRows
	Wall       time.Duration // the whole load, measuring included
	Charged    int64         // bytes charged to the claim
	Budget     int64         // the claim's heap share for holdings (capacity.HeldMemory)
	Spilled    bool          // the arrays live in a memory-mapped scratch file
	SpillBytes int64         // bytes mapped
	OverClaim  bool          // held over the whole claim
	// Nodes are the held nodes per node kind and Edges the held edges per family, with the bytes each family's
	// edges take in both directions; AdjacencyBytes and NodeBytes are the held form's adjacency and node columns.
	Nodes          []LoadCount
	Edges          []LoadCount
	Callables      int // repository callables with stored facts
	Absent         int // of those, callables whose facts are absent (a stored reason)
	LinkTables     int // link shards read
	AdjacencyBytes int64
	NodeBytes      int64
}

// LoadCount is one count of a load: a node kind's nodes, or a family's edges and their bytes.
type LoadCount struct {
	Name  string
	N     int
	Bytes int64
}

// LoadPhase is one load phase's wall time.
type LoadPhase struct {
	Name string
	Wall time.Duration
}

// LoadRows is the time a load was busy building one family's rows.
type LoadRows struct {
	Name string
	Busy time.Duration
}

// QueryAnswered records one query over a held generation: its name, the generation, the nodes and edges it
// visited, its breaks by kind, its frontier and its duration.
type QueryAnswered struct {
	Query      string         // the written query's name
	Generation string         // the manifest address read
	Nodes      int            // nodes reached
	Edges      int            // edges the answer holds
	Expanded   int            // facts expanded
	Scanned    int            // edge rows scanned
	Breaks     map[string]int // breaks by kind
	Frontier   int            // frontier handles
	Duration   time.Duration
	Err        string // the query's failure, if it failed
	// StoredTaken, ByIdentity and Refused are how its dispatches and indirect calls were decided with no callee
	// query (memgraph run.stored): edges taken as stored candidates, edges decided (taken or left) by the stored
	// identity of a receiver, callee value or followed object, and steps refused at an open dispatch, each broken
	StoredTaken, ByIdentity, Refused int
}

// QueryPlaced records a query's answer built over a held generation after its walk (QueryAnswered): its nodes placed
// (each with its file, line and shown attributes) and the time it took. A detector of 177k answers spent 4 of its 4.2
// minutes placing them while its queries' walks took a second (ClickHouse's self-equality): what its walks report
// alone did not show where its time went.
type QueryPlaced struct {
	Query      string // the written query's name
	Generation string // the manifest address read
	Nodes      int    // nodes placed
	Duration   time.Duration
}

// QueryProgress is a long query's heartbeat: its traversal counters so far.
type QueryProgress struct {
	Query      string
	Generation string
	Expanded   int64
	Scanned    int64
	Elapsed    time.Duration
}

func (Opened) isEvent()         {}
func (StepStarted) isEvent()    {}
func (StepFinished) isEvent()   {}
func (UnitStarted) isEvent()    {}
func (UnitFinished) isEvent()   {}
func (LimitHit) isEvent()       {}
func (UnitCharged) isEvent()    {}
func (Progress) isEvent()       {}
func (LedgerRepaired) isEvent() {}
func (Closed) isEvent()         {}
func (GraphLoaded) isEvent()    {}
func (QueryAnswered) isEvent()  {}
func (QueryProgress) isEvent()  {}
func (QueryPlaced) isEvent()    {}

// Outcome is how a run ended.
type Outcome uint8

// Outcomes.
const (
	OutcomeOpen        Outcome = iota // still running
	OutcomeCompleted                  // every step ran (some units may have failed)
	OutcomeCancelled                  // cancelled; the ledger and cache are consistent
	OutcomeToolFailure                // the run itself failed (ledger, lease, cache I/O)
)

var runOutcomeNames = [...]string{"open", "completed", "cancelled", "tool-failure"}

func (o Outcome) String() string { return enumName(runOutcomeNames[:], int(o), "Outcome") }
