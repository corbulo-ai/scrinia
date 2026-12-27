package run

import (
	"sort"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// CoverageLine is one count of the coverage report (ST5): what was indexed, skipped, unresolved or recorded open,
// by reason, for one step.
type CoverageLine struct {
	Stage   model.Stage // step
	Label   string      // what is counted ("files skipped: no-language")
	N       int64       // count
	Written bool        // counts only this run's writes (a typed counter's property): never stored with a generation
}

// UnitTime names a unit and how long it ran.
type UnitTime struct {
	Unit     string        // unit name
	Duration time.Duration // how long it ran
}

// FailureLine names a failed unit and its failure.
type FailureLine struct {
	Unit    string // unit name
	Class   string // failure class
	Reason  string // typed reason
	Message string // what happened
	At      string // an internal failure that panicked: the function and file:line that raised it
	Reused  bool   // the failure came from the cache (the input did not change)
}

// StepReport is one step of the run report (I3).
type StepReport struct {
	Stage            model.Stage    // step
	Units            int            // units planned
	Reused           int            // outputs found in the cache
	Done             int            // units that ran and stored their output
	Failed           int            // failed units (including cached failures)
	Unresolved       int            // library units (Spec.Library) that failed deterministically or internally: unresolved, never Failed
	UnresolvedUnits  []FailureLine  // every unresolved library unit (the text names the first ReportFailures)
	Split            int            // units split
	Planned          int            // -plan: units that would run
	Wall             time.Duration  // step start to finish
	Busy             time.Duration  // sum of the durations of units that ran
	Reuse            time.Duration  // sum of its units' reuse decisions (UnitFinished.Check): keys, cache lookups, store checks
	Refused          int            // units that ran though the cache held their output: a blob it names was gone (UnitFinished.Refused)
	Held             int64          // bytes of its units' outputs the run holds for the steps after it
	P50, P95, Max    time.Duration  // durations of units that ran
	Slowest          []UnitTime     // every unit that ran with its time, slowest first (the text names the first ReportSlowest)
	Failures         []FailureLine  // every failed unit (the text names the first ReportFailures)
	FailuresByReason map[string]int // failed units per class/reason
	OverClaim        []string       // units whose cost exceeded the whole claim and ran alone (S1-4)
	FuseTrips        []string       // "<limit> <unit>": units a fuse stopped (index defects)
	// Wide are the failed units that are repository-wide by construction (a repository or generation unit): one
	// cannot fail alone, so its failure is systemic (exit 4). A unit stopped at its budget
	// (UnitError.StoppedAtBudget) is not one: it is irreducible at this claim, its step records its output Absent
	// (pipeline/below.go belowRun, sync.go syncRun) and the generation publishes.
	Wide      []string
	LimitHits map[string]int // limit hits per limit and outcome; a unit that ran alone over the claim counts once
	HitRate   float64        // reused / (reused + done + failed that ran)
	// BudgetStops are the units stopped at their budget (UnitError.StoppedAtBudget) on a growth of their own, each
	// with what it needed (a unit stopped because its input record stopped is not one: that input names the need):
	// their outputs are recorded Absent with reason Budget, and the project's next run claims what they need
	// (Report.NeededClaim).
	BudgetStops []BudgetStop
}

// BudgetStop is a unit stopped at its step's budget: the limit, the bytes of it the unit needed (UnitError.Needs) and
// the smallest claim that holds them (UnitError.NeedsClaim).
type BudgetStop struct {
	Unit       string
	Limit      string
	Needs      int64
	NeedsClaim int64
}

// Report is the run report: per step counts, times and failures, memory, limits and coverage.
type Report struct {
	Run            string           // run identity
	Mode           Mode             // run mode
	Until          model.Stage      // the last step run when the run stopped early (nothing published); zero otherwise
	Outcome        Outcome          // how the run ended
	Started, Ended time.Time        // first and last event
	Steps          []StepReport     // in step order
	Claim          int64            // memory claim
	MemLimit       int64            // the process's GOMEMLIMIT in bytes as the run opened; math.MaxInt64 when none is set
	GCPercent      int64            // the process's GOGC percent as the run opened; -1 when off
	ChargedPeak    int64            // most claim bytes held by running units at once
	HeapPeak       int64            // most live heap bytes sampled at a unit's end
	RSSPeak        int64            // peak resident memory of the process; set by the caller (0 if unknown)
	HeapBlobsPeak  int64            // most bytes of store blobs read onto the heap at once (capacity.HeapHeldPeak)
	Limits         []capacity.Limit // effective limits
	Coverage       []CoverageLine   // coverage report
	LedgerRepaired int              // torn ledger records removed on open
	CacheBytes     int64            // project cache size after eviction
	CacheBound     int64            // its bound
	CacheEvicted   int              // entries evicted while the run wrote and at its close
	CacheTrimmed   int64            // bytes over the bound evicted when the run opened (a run killed before its close left them)
	CacheRefused   int              // sub-unit outputs not cached: no room under the bound (the unit recomputes them when it runs again)
	// NeededClaim is the most claim any unit stopped at its budget needed (StepReport.BudgetStops), NeededBy that
	// unit as "<step> <unit>"; 0 and "" when none stopped. The project's next run claims at least it.
	NeededClaim int64
	NeededBy    string
}

type stepAcc struct {
	rep       StepReport
	started   time.Time
	durations []time.Duration
	slowest   []UnitTime
}

// reportBuilder folds the event stream into a Report.
type reportBuilder struct {
	r        Report
	steps    map[model.Stage]*stepAcc
	order    []model.Stage
	charged  int64
	coverage []CoverageLine
	lim      *capacity.Limits
	// alone are the units reported to have run alone over the claim, by step: a unit admitted over the claim may also
	// be forced on a Grow, and is one unit over the claim (OverClaim, LimitHits count units)
	alone map[model.Stage]map[string]bool
}

func newReportBuilder(run string, mode Mode, until model.Stage, claim int64, lim *capacity.Limits) *reportBuilder {
	return &reportBuilder{r: Report{Run: run, Mode: mode, Until: until, Claim: claim, Limits: lim.Table()},
		steps: map[model.Stage]*stepAcc{}, lim: lim, alone: map[model.Stage]map[string]bool{}}
}

func (b *reportBuilder) step(st model.Stage) *stepAcc {
	a, ok := b.steps[st]
	if !ok {
		a = &stepAcc{rep: StepReport{Stage: st, FailuresByReason: map[string]int{}, LimitHits: map[string]int{}}}
		b.steps[st] = a
		b.order = append(b.order, st)
	}
	return a
}

// Emit folds one event.
func (b *reportBuilder) Emit(ev Event) {
	switch ev := ev.(type) {
	case Opened:
		b.r.Started, b.r.MemLimit, b.r.GCPercent = ev.At, ev.MemLimit, ev.GCPercent
	case StepStarted:
		a := b.step(ev.Stage)
		a.rep.Units += ev.Units
		a.started = ev.At
	case StepFinished:
		a := b.step(ev.Stage)
		a.rep.Wall += ev.At.Sub(a.started)
	case UnitStarted:
		b.charged += ev.Charged
		b.r.ChargedPeak = max(b.r.ChargedPeak, b.charged)
	case UnitFinished:
		b.finished(ev)
	case UnitCharged:
		b.charged += ev.Bytes
		b.r.ChargedPeak = max(b.r.ChargedPeak, b.charged)
	case LimitHit:
		a := b.step(ev.ID.Step)
		if ev.Outcome == OutcomeRanAlone {
			if b.alone[ev.ID.Step][ev.ID.Name] {
				return
			}
			if b.alone[ev.ID.Step] == nil {
				b.alone[ev.ID.Step] = map[string]bool{}
			}
			b.alone[ev.ID.Step][ev.ID.Name] = true
			a.rep.OverClaim = append(a.rep.OverClaim, ev.ID.Name)
		}
		a.rep.LimitHits[b.lim.Get(ev.Limit).Name+" "+ev.Outcome.String()]++
		if ev.Outcome == OutcomeFuseDefect {
			a.rep.FuseTrips = append(a.rep.FuseTrips, b.lim.Get(ev.Limit).Name+" "+ev.ID.Name)
		}
	case LedgerRepaired:
		b.r.LedgerRepaired += ev.Lines
	case Progress:
	case Closed:
		b.r.Outcome, b.r.Ended = ev.Outcome, ev.At
	case GraphLoaded, QueryAnswered, QueryProgress, QueryPlaced:
		// reads of a held generation: not part of an index run's report
	}
}

func (b *reportBuilder) finished(ev UnitFinished) {
	a := b.step(ev.ID.Step)
	b.r.HeapPeak = max(b.r.HeapPeak, ev.Peak)
	ran := ev.Ran
	if ran {
		b.charged -= ev.Charged
	}
	a.rep.Held += ev.Held
	a.rep.Reuse += ev.Check
	if ev.Refused {
		a.rep.Refused++
	}
	switch ev.State {
	case StateReused:
		a.rep.Reused++
	case StateDone:
		a.rep.Done++
	case StateFailed:
		if ev.Library && ev.Err != nil && ev.Err.Class != ClassTransient {
			// a defect reading a library's code: that library unit is unresolved, named, and fails no run (Spec.Library)
			a.rep.Unresolved++
			a.rep.UnresolvedUnits = append(a.rep.UnresolvedUnits, FailureLine{Unit: ev.ID.Name, Class: ev.Err.Class.String(),
				Reason: ev.Err.Reason.String(), Message: ev.Err.Message, At: capacity.PanicSite(ev.Err.Stack), Reused: !ran})
			break
		}
		a.rep.Failed++
		a.rep.FailuresByReason[ev.Err.Class.String()+"/"+ev.Err.Reason.String()]++
		if (ev.ID.Kind == UnitRepository || ev.ID.Kind == UnitGeneration) && !ev.Err.StoppedAtBudget() {
			a.rep.Wide = append(a.rep.Wide, ev.ID.Name)
		}
		if ev.Err.StoppedAtBudget() { // every stop names the claim that holds what it needs (handle.stopped)
			a.rep.BudgetStops = append(a.rep.BudgetStops, BudgetStop{Unit: ev.ID.Name, Limit: ev.Err.Limit,
				Needs: ev.Err.Needs, NeedsClaim: ev.Err.NeedsClaim})
			if ev.Err.NeedsClaim > b.r.NeededClaim {
				b.r.NeededClaim, b.r.NeededBy = ev.Err.NeedsClaim, ev.ID.Step.String()+" "+ev.ID.Name
			}
		}
		a.rep.Failures = append(a.rep.Failures, FailureLine{Unit: ev.ID.Name, Class: ev.Err.Class.String(),
			Reason: ev.Err.Reason.String(), Message: ev.Err.Message, At: capacity.PanicSite(ev.Err.Stack), Reused: !ran})
	case StateSplit:
		a.rep.Split++
	case StatePlanned:
		a.rep.Planned++
	case StateInvalid, StatePending, StateRunning:
	}
	if ran && (ev.State == StateDone || ev.State == StateFailed) {
		d := ev.End.Sub(ev.Start)
		a.durations = append(a.durations, d)
		a.rep.Busy += d
		a.slowest = append(a.slowest, UnitTime{Unit: ev.ID.Name, Duration: d})
	}
}

// build returns the report as folded so far.
func (b *reportBuilder) build() Report {
	r := b.r
	r.Steps = nil
	for _, st := range b.order {
		a := b.steps[st]
		rep := a.rep
		ds := append([]time.Duration(nil), a.durations...)
		sort.Slice(ds, func(i, j int) bool { return ds[i] < ds[j] })
		if n := len(ds); n > 0 {
			rep.P50, rep.P95, rep.Max = ds[n/2], ds[(n*95)/100], ds[n-1]
		}
		// slowest first, ties in the order the units settled
		rep.Slowest = append([]UnitTime(nil), a.slowest...)
		sort.SliceStable(rep.Slowest, func(i, j int) bool { return rep.Slowest[i].Duration > rep.Slowest[j].Duration })
		rep.Failures = append([]FailureLine(nil), rep.Failures...)
		rep.UnresolvedUnits = append([]FailureLine(nil), rep.UnresolvedUnits...)
		if ran := rep.Done + rep.Reused + rep.Failed; ran > 0 {
			rep.HitRate = float64(rep.Reused) / float64(ran)
		}
		r.Steps = append(r.Steps, rep)
	}
	r.Coverage = append([]CoverageLine(nil), b.coverage...)
	return r
}
