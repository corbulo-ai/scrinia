// Package boundary holds the types the module's public packages (indexer, held, gql, detect) share, so each is
// defined once: the public event and its sink ("Event is the one public form of the run's events"),
// the published generation's pointer and the module-internal form of a pinned generation. The public packages name
// them through aliases; nothing outside the module imports this package.
package boundary

import (
	"context"
	"encoding/hex"
	"fmt"
	"sync"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/run"
)

// EventKind is which observation an Event is. The set is closed: the constants below.
type EventKind uint8

// The event kinds. The first twelve mirror the run's own events (run/event.go) one for one; Notice and Stall are the
// lines an indexing run states beside them; UnitCharged mirrors the run's event added after them.
const (
	EventOpened         EventKind = iota + 1 // a process attached to a run: Run, Mode, At
	EventStepStarted                         // a step started: Step, Units, At
	EventStepFinished                        // a step finished: Step, At
	EventUnitStarted                         // a unit started running: Unit, Key, Attempt, At, Charged, Parent
	EventUnitFinished                        // a unit settled: Unit, Key, State, Ran, Failure, Start, End, Work, Charged, Peak, Held, Check, Refused
	EventLimitHit                            // a unit reached a limit: Unit, Limit, LimitOutcome
	EventProgress                            // a running unit settled another sub-unit: Unit, Subs
	EventLedgerRepaired                      // a torn ledger tail was removed on open: Lines
	EventClosed                              // the run closed: Outcome, At
	EventGraphLoaded                         // a generation was loaded into a holder: Load
	EventQueryAnswered                       // a query over a held generation ended: Query
	EventQueryProgress                       // a long query's heartbeat: Query
	EventNotice                              // a statement of the run's setup or of its publication: Text
	EventStall                               // a run that says nothing else is at work: Text names its longest-running units, or how far the deletion of old graphs is
	EventUnitCharged                         // a running unit's charge beyond its admitted cost changed: Unit, Charged (bytes more; negative: returned)
	EventQueryPlaced                         // a query's answer was built after its walk: Query (Name, Generation, Nodes placed, Duration)
)

var eventKindNames = [...]string{"invalid", "opened", "step-started", "step-finished", "unit-started", "unit-finished",
	"limit-hit", "progress", "ledger-repaired", "closed", "graph-loaded", "query-answered", "query-progress", "notice", "stall",
	"unit-charged", "query-placed"}

func (k EventKind) String() string {
	if int(k) < len(eventKindNames) {
		return eventKindNames[k]
	}
	return fmt.Sprintf("EventKind(%d)", uint8(k))
}

// Event is one observation of an indexing run or of a held generation. Kind says which fields it sets (see the
// kind constants); every other field is its zero value.
type Event struct {
	Kind EventKind
	At   time.Time // when (opened, step started and finished, unit started, closed)

	Run   string // the run identity, project/repository/commit (opened)
	Mode  string // the run mode (opened): run, plan, retry-failed, from-step or explain
	Step  string // the step (step started and finished)
	Phase string // the step within its stage, when the stage runs several (step started and finished)
	Units int    // units planned (step started)

	Unit      Unit             // the unit (unit started and finished, limit hit, progress)
	Key       string           // the unit's input key, hex (unit started and finished)
	Attempt   int              // 1 for the unit's first run in this ledger (unit started)
	Parent    Unit             // a sub-unit's unit; zero for a unit (unit started)
	State     string           // how the unit settled: done, reused, failed, split or planned (unit finished)
	Ran       bool             // its work function ran (unit finished)
	Failure   *UnitFailure     // its failure, when it failed (unit finished)
	Start     time.Time        // when it started (unit finished)
	End       time.Time        // when it settled (unit finished)
	Work      map[string]int64 // work charged per limit (unit finished)
	Charged   int64            // bytes of claim it held (unit started and finished); bytes more or returned (unit charged)
	Peak      int64            // live heap bytes sampled when it settled (unit finished)
	Held      int64            // bytes of its output the run holds for later steps (unit finished)
	Check     time.Duration    // its reuse decision: key, cache lookup, store checks (unit finished)
	Refused   bool             // it ran though the cache held its output: a blob the output names was gone (unit finished)
	Limit     string           // the limit reached (limit hit)
	Reached   string           // what happened at the limit: split, recorded-open, ran-alone or fuse-defect (limit hit)
	Subs      int              // sub-units settled so far (progress)
	UnitPhase string           // the phase of its own work a unit entered (progress; run.Progress.Phase)
	Lines     int              // ledger records dropped (ledger repaired)
	Outcome   string           // how the run ended: completed, cancelled or tool-failure (closed)
	Load      *GraphLoad       // the load (graph loaded)
	Query     *Query           // the query (query answered, query progress)
	Text      string           // the statement (notice, stall)
}

// Unit names one unit of a run: its step, its granularity and its name (a path, an import path with its
// configuration, or a callable key).
type Unit struct {
	Step string
	Kind string
	Name string
}

// UnitFailure is a failed unit's failure: its class (deterministic, transient, internal, …), its typed reason and
// what happened.
type UnitFailure struct {
	Class   string
	Reason  string
	Message string
}

// GraphLoad is one held generation's load: its phases, the bytes held against the claim, any spill, and what it
// holds per node kind and edge family.
type GraphLoad struct {
	Project        string
	Manifest       string        // the generation's manifest address
	Phases         []LoadPhase   // each load phase's wall time, in order
	Rows           []LoadRows    // the time busy building each family's rows, summed over the units built at once
	Wall           time.Duration // the whole load
	Charged        int64         // bytes charged to the claim
	Budget         int64         // the claim's heap share for holdings
	Spilled        bool          // the arrays live in a memory-mapped scratch file
	SpillBytes     int64         // bytes mapped
	OverClaim      bool          // held over the whole claim
	Nodes          []LoadCount   // held nodes per node kind
	Edges          []LoadCount   // held edges per family, with their bytes in both directions
	Callables      int           // repository callables with stored facts
	Absent         int           // of those, callables whose facts are absent (a stored reason)
	LinkTables     int           // link shards read
	AdjacencyBytes int64         // the held form's adjacency
	NodeBytes      int64         // the held form's node columns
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

// LoadCount is one count of a load: a node kind's nodes, or a family's edges and their bytes.
type LoadCount struct {
	Name  string
	N     int
	Bytes int64
}

// Query is one query over a held generation: when answered, what it visited and how long it took; as a heartbeat,
// its traversal counters so far.
type Query struct {
	Name       string         // the written query's name
	Generation string         // the manifest address read
	Nodes      int            // nodes reached (answered)
	Edges      int            // edges the answer holds (answered)
	Expanded   int64          // facts expanded
	Scanned    int64          // edge rows scanned (heartbeat)
	Breaks     map[string]int // breaks by kind (answered)
	Frontier   int            // frontier handles (answered)
	Duration   time.Duration  // the query's duration (answered)
	Elapsed    time.Duration  // time so far (heartbeat)
	Err        string         // the query's failure, if it failed (answered)
}

// Sink receives events. Every sink of one run or holder receives its events serially and in order.
type Sink interface {
	Emit(e Event)
}

// RunSink is the run's sink delivering to s: every run event converted to its public form (limits named as lim
// names them), serialized with the events the indexing sequence emits itself (Notice, Stall), which may come from
// another goroutine.
func RunSink(s Sink, lim *capacity.Limits) *Serial { return &Serial{sink: s, lim: lim} }

// Serial delivers run events and the indexing sequence's own events to one public sink, one at a time.
type Serial struct {
	mu   sync.Mutex
	sink Sink
	lim  *capacity.Limits
}

// Emit converts e and delivers it.
func (s *Serial) Emit(e run.Event) { s.Deliver(Convert(e, s.lim)) }

// Deliver delivers e as it is.
func (s *Serial) Deliver(e Event) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.sink.Emit(e)
}

// Convert is the one conversion of a run event to its public form; lim names the limits.
func Convert(e run.Event, lim *capacity.Limits) Event {
	switch e := e.(type) {
	case run.Opened:
		return Event{Kind: EventOpened, Run: e.Run, Mode: ModeName(e.Mode), At: e.At}
	case run.StepStarted:
		return Event{Kind: EventStepStarted, Step: e.Stage.String(), Phase: e.Phase, Units: e.Units, At: e.At}
	case run.StepFinished:
		return Event{Kind: EventStepFinished, Step: e.Stage.String(), Phase: e.Phase, At: e.At}
	case run.UnitStarted:
		ev := Event{Kind: EventUnitStarted, Unit: unitOf(e.ID), Key: hex.EncodeToString(e.Key[:]), Attempt: e.Attempt,
			At: e.At, Charged: e.Charged}
		if e.Parent != (run.UnitID{}) {
			ev.Parent = unitOf(e.Parent)
		}
		return ev
	case run.UnitFinished:
		ev := Event{Kind: EventUnitFinished, Unit: unitOf(e.ID), Key: hex.EncodeToString(e.Key[:]), State: e.State.String(),
			Ran: e.Ran, Start: e.Start, End: e.End, Charged: e.Charged, Peak: e.Peak, Held: e.Held, Check: e.Check, Refused: e.Refused}
		if e.Err != nil {
			ev.Failure = &UnitFailure{Class: e.Err.Class.String(), Reason: e.Err.Reason.String(), Message: e.Err.Message}
		}
		if len(e.Work) > 0 {
			ev.Work = make(map[string]int64, len(e.Work))
			for id, n := range e.Work {
				ev.Work[lim.Get(id).Name] = n
			}
		}
		return ev
	case run.LimitHit:
		return Event{Kind: EventLimitHit, Unit: unitOf(e.ID), Limit: lim.Get(e.Limit).Name, Reached: e.Outcome.String()}
	case run.Progress:
		return Event{Kind: EventProgress, Unit: unitOf(e.ID), Subs: e.Subs, UnitPhase: e.Phase}
	case run.UnitCharged:
		return Event{Kind: EventUnitCharged, Unit: unitOf(e.ID), Charged: e.Bytes}
	case run.LedgerRepaired:
		return Event{Kind: EventLedgerRepaired, Lines: e.Lines}
	case run.Closed:
		return Event{Kind: EventClosed, Outcome: e.Outcome.String(), At: e.At}
	case run.GraphLoaded:
		l := &GraphLoad{Project: e.Project, Manifest: e.Manifest, Wall: e.Wall, Charged: e.Charged, Budget: e.Budget,
			Spilled: e.Spilled, SpillBytes: e.SpillBytes, OverClaim: e.OverClaim, Callables: e.Callables, Absent: e.Absent,
			LinkTables: e.LinkTables, AdjacencyBytes: e.AdjacencyBytes, NodeBytes: e.NodeBytes}
		for _, p := range e.Phases {
			l.Phases = append(l.Phases, LoadPhase{Name: p.Name, Wall: p.Wall})
		}
		for _, r := range e.Rows {
			l.Rows = append(l.Rows, LoadRows{Name: r.Name, Busy: r.Busy})
		}
		for _, c := range e.Nodes {
			l.Nodes = append(l.Nodes, LoadCount{Name: c.Name, N: c.N, Bytes: c.Bytes})
		}
		for _, c := range e.Edges {
			l.Edges = append(l.Edges, LoadCount{Name: c.Name, N: c.N, Bytes: c.Bytes})
		}
		return Event{Kind: EventGraphLoaded, Load: l}
	case run.QueryAnswered:
		return Event{Kind: EventQueryAnswered, Query: &Query{Name: e.Query, Generation: e.Generation, Nodes: e.Nodes,
			Edges: e.Edges, Expanded: int64(e.Expanded), Scanned: int64(e.Scanned), Breaks: e.Breaks, Frontier: e.Frontier,
			Duration: e.Duration, Err: e.Err}}
	case run.QueryPlaced:
		return Event{Kind: EventQueryPlaced, Query: &Query{Name: e.Query, Generation: e.Generation, Nodes: e.Nodes,
			Duration: e.Duration}}
	case run.QueryProgress:
		return Event{Kind: EventQueryProgress, Query: &Query{Name: e.Query, Generation: e.Generation, Expanded: e.Expanded,
			Scanned: e.Scanned, Elapsed: e.Elapsed}}
	}
	// the run's event set is closed (run/event.go): a new event type is added here with it, and until it is, it
	// reaches the sink as a notice naming it, never dropped
	return Event{Kind: EventNotice, Text: fmt.Sprintf("run event %T has no public form", e)}
}

func unitOf(id run.UnitID) Unit {
	return Unit{Step: id.Step.String(), Kind: id.Kind.String(), Name: id.Name}
}

// ModeName is a run mode's public name.
func ModeName(m run.Mode) string {
	switch m {
	case run.ModeRun:
		return "run"
	case run.ModePlan:
		return "plan"
	case run.ModeRetryFailed:
		return "retry-failed"
	case run.ModeFromStep:
		return "from-step"
	case run.ModeExplain:
		return "explain"
	}
	return fmt.Sprintf("Mode(%d)", uint8(m))
}

// WithQuerySink returns ctx carrying s as the sink of the queries run under it (run.WithQuerySink), receiving their
// events in their public form (held.ObserveQueries).
func WithQuerySink(ctx context.Context, s Sink) context.Context {
	return run.WithQuerySink(ctx, querySink{s})
}

// querySink delivers only query events, converted to their public form.
type querySink struct{ s Sink }

func (q querySink) Emit(e run.Event) {
	switch e.(type) {
	case run.QueryAnswered, run.QueryProgress, run.QueryPlaced:
		q.s.Emit(Convert(e, nil)) // a query event names no limit
	}
}
