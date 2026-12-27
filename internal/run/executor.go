package run

import (
	"bytes"
	"cmp"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"runtime/metrics"
	"slices"
	"sync"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/config"
	"github.com/corbulo-ai/scrinia/internal/model"
)

// Executor runs the steps of one run. It holds the run's lease from Open to Close.
type Executor struct {
	cfg      config.Config
	lim      *capacity.Limits
	opt      Options
	run      string
	cache    *cache
	ledger   *ledgerWriter
	lease    *lease
	attempts map[string]int
	report   *reportBuilder

	mu    sync.Mutex // serializes emit: sinks see events one at a time, in order
	sinks []Sink
	err   error // first ledger write failure
	// profiles are the running units' profiles (UnitProfile), guarded by mu: a unit that has not settled when the run
	// closes has its profile so far written to the report (Close)
	profiles map[UnitID]*Profile
	// phased are, per step, the slowest units that ran at least UnitPhaseQuiet and marked phases, slowest first, at
	// most ReportSlowest (guarded by mu): Close writes their profiles to the report
	phased map[model.Stage][]phasedUnit
}

// UnitPhaseQuiet is how long a unit runs before its phases are stated: in the ledger as it enters each (so a stall
// line names where it is) and, for its step's ReportSlowest slowest units, in the report. A stall line names the units
// running every StallQuiet, so a unit that has run a third of that is stated before the first stall line could name
// it, and the many units that finish sooner (a large repository's link and resolve run tens of thousands) add no
// record.
const UnitPhaseQuiet = StallQuiet / 3

// phasedUnit is a settled unit's profile kept for the report: how long it ran and its profile's lines.
type phasedUnit struct {
	id    UnitID
	ran   time.Duration
	lines []CoverageLine
}

// Open starts (or resumes) the run described by cfg. In ModePlan it takes no lease and writes nothing. It returns
// ErrInFlight when another process runs the same identity, and ErrOtherRun when Out belongs to another identity.
func Open(cfg config.Config, lim *capacity.Limits, opt Options) (*Executor, error) {
	if opt.Clock == nil {
		return nil, errors.New("run: a clock is required")
	}
	if opt.Mode == ModeInvalid || opt.Mode > ModeExplain {
		return nil, fmt.Errorf("run: invalid mode %d", opt.Mode)
	}
	memLimit, gogc, err := processMemory()
	if err != nil {
		return nil, err
	}
	e := &Executor{
		cfg: cfg, lim: lim, opt: opt, run: cfg.RunID(),
		cache:    newCache(cfg.ProjectCache(), opt.Clock),
		attempts: map[string]int{}, profiles: map[UnitID]*Profile{}, phased: map[model.Stage][]phasedUnit{},
	}
	e.report = newReportBuilder(e.run, opt.Mode, opt.Until, cfg.Claim, lim)
	e.sinks = append([]Sink{e.report}, opt.Sinks...)
	dropped := 0
	if opt.Mode != ModePlan && opt.Mode != ModeExplain {
		l, err := takeLease(cfg.Out, e.run)
		if err != nil {
			return nil, err
		}
		e.lease = l
		w, recs, d, err := openLedger(filepath.Join(cfg.Out, LedgerName), e.run)
		if err != nil {
			return nil, errors.Join(err, l.release())
		}
		e.ledger, dropped = w, d
		for _, r := range recs {
			if r.Event == "unit-started" {
				e.attempts[r.Step+"/"+r.Unit]++
			}
		}
		if err := sweep(cfg.RunScratch()); err != nil {
			return nil, errors.Join(err, w.close(), l.release())
		}
		// the cache holds its bound while the run writes; what a run killed before its close left over it goes now
		trimmed, err := openSpace(e.cache, cfg.CacheBound)
		if err != nil {
			return nil, errors.Join(err, w.close(), l.release())
		}
		e.report.r.CacheTrimmed = trimmed.BytesBefore - trimmed.BytesAfter
		e.sinks = append(e.sinks, &ledgerSink{w: w, exec: e, charges: map[UnitID]*charge{}})
	}
	e.emit(Opened{Run: e.run, Mode: opt.Mode, At: opt.Clock.Now(), MemLimit: memLimit, GCPercent: gogc})
	if dropped > 0 {
		e.emit(LedgerRepaired{Lines: dropped})
	}
	return e, nil
}

// sweep removes and recreates a run's scratch directory: whatever a killed run left there is an orphan.
func sweep(dir string) error {
	if err := os.RemoveAll(dir); err != nil {
		return fmt.Errorf("sweeping scratch %s: %w", dir, err)
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("creating scratch %s: %w", dir, err)
	}
	return nil
}

// Scratch is the run's scratch directory (config.Config.RunScratch): made empty when the run opens, removed when it
// closes. A unit's files there are named so units running at once never share one (os.CreateTemp).
func (e *Executor) Scratch() string { return e.cfg.RunScratch() }

// UnitPhase states that running unit id entered phase (run.Progress.Phase): the ledger, the stall lines and the
// run's sinks then say where a slow unit is while it runs.
func (e *Executor) UnitPhase(id UnitID, phase string) {
	e.emit(Progress{ID: id, Phase: phase, At: e.opt.Clock.Now()})
}

// UnitProfile registers running unit id's profile: when the run closes before the unit settles (a cancelled run),
// Close writes the profile so far to the report, its open phase measured to the close (Profile.Unfinished). A unit
// that settles writes its own profile; its registration ends when it settles.
func (e *Executor) UnitProfile(id UnitID, p *Profile) {
	if p == nil {
		return
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	e.profiles[id] = p
}

// unitProfile is the profile of unit id, started at start (Unit.Profile), registered (UnitProfile): each phase it
// enters once it has run UnitPhaseQuiet is stated (UnitPhase).
func (e *Executor) unitProfile(id UnitID, start time.Time) *Profile {
	p := NewProfile(e.opt.Clock.Now)
	p.Announce(func(phase string) {
		if e.opt.Clock.Now().Sub(start) >= UnitPhaseQuiet {
			e.UnitPhase(id, phase)
		}
	})
	e.UnitProfile(id, p)
	return p
}

// settled ends unit id's profile registration (UnitProfile): it settled after running ran. Its profile p (Unit.Profile)
// is kept for the report when the unit ran at least UnitPhaseQuiet and marked phases, and is among its step's
// ReportSlowest slowest so kept.
func (e *Executor) settled(id UnitID, p *Profile, ran time.Duration) {
	keep := ran >= UnitPhaseQuiet && len(p.Phases()) > 0
	var lines []CoverageLine
	if keep {
		lines = p.Lines(id.Step, id.Name)
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	delete(e.profiles, id)
	if !keep {
		return
	}
	e.phased[id.Step] = append(e.phased[id.Step], phasedUnit{id: id, ran: ran, lines: lines})
	units := e.phased[id.Step]
	slices.SortStableFunc(units, func(a, b phasedUnit) int {
		return cmp.Or(cmp.Compare(b.ran, a.ran), cmp.Compare(a.id.Name, b.id.Name))
	})
	e.phased[id.Step] = units[:min(len(units), int(e.lim.Value(capacity.ReportSlowest)))]
}

// Planning runs plan, the planning of a step that is no unit (a language's resolve plan, which reads the checkout's and
// the held libraries' declarations before any resolve unit runs), and records it as a step of its own under stage and
// phase: its time is in the ledger, the report's step wall and the run's sinks, not a silence between two steps
// (the TypeScript resolve plan of a 19-repository project took over two minutes and no record named it).
func (e *Executor) Planning(stage model.Stage, phase string, plan func() error) error {
	e.emit(StepStarted{Stage: stage, Phase: phase, At: e.opt.Clock.Now()})
	err := plan()
	e.emit(StepFinished{Stage: stage, Phase: phase, At: e.opt.Clock.Now()})
	return err
}

func (e *Executor) emit(ev Event) {
	e.mu.Lock()
	defer e.mu.Unlock()
	for _, s := range e.sinks {
		s.Emit(ev)
	}
}

func (e *Executor) setErr(err error) {
	if e.err == nil {
		e.err = err
	}
}

// Coverage adds a line to the run report's coverage section (ST5): a count under a label, for one step.
func (e *Executor) Coverage(line CoverageLine) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.report.coverage = append(e.report.coverage, line)
}

// Now is the run's clock: index packages read no clock of their own.
func (e *Executor) Now() time.Time { return e.opt.Clock.Now() }

// UseBase makes b answer every key the run cache does not hold (an earlier generation's stored outputs), before the
// run's first step: an output it gives is written into the cache and reused as the cache's own would be.
func (e *Executor) UseBase(b Base) { e.cache.base = b }

// FromBase is how many unit outputs the run has read from its base (UseBase).
func (e *Executor) FromBase() int64 { return e.cache.fromBase.Load() }

// EachOutput calls f with every output the run's units settled to, read or written by this run (never a failure),
// in step and key order, with the blobs it names that its reuse reads (Spec.Holds).
func (e *Executor) EachOutput(f func(stage model.Stage, key Key, output []byte, holds [][32]byte) error) error {
	return e.eachOutput(false, f)
}

// EachSubOutput calls f with every output the run's whole-generation units' sub-units settled to (cache.subs), read or
// written by this run, in step and key order; one whose cache entry the bound evicted before it is read is left out
// (SubOutputsLost).
func (e *Executor) EachSubOutput(f func(stage model.Stage, key Key, output []byte) error) error {
	return e.eachOutput(true, func(stage model.Stage, key Key, output []byte, _ [][32]byte) error { return f(stage, key, output) })
}

// SubOutputsLost is how many sub-unit outputs of the run EachSubOutput left out: their cache entries were evicted
// before it read them.
func (e *Executor) SubOutputsLost() int64 { return e.cache.subsLost.Load() }

// eachOutput is EachOutput (subs false) or EachSubOutput (subs true).
func (e *Executor) eachOutput(subs bool, f func(stage model.Stage, key Key, output []byte, holds [][32]byte) error) error {
	c := e.cache
	c.mu.Lock()
	var keys []StageKey
	holds := make(map[StageKey][][32]byte, len(c.holds))
	if subs {
		for k := range c.subs {
			if !c.settled[k] {
				keys = append(keys, k)
			}
		}
	} else {
		for k := range c.settled {
			keys = append(keys, k)
		}
		for k, h := range c.holds {
			holds[k] = h
		}
	}
	c.mu.Unlock()
	slices.SortFunc(keys, func(a, b StageKey) int {
		return cmp.Or(cmp.Compare(a.Stage, b.Stage), bytes.Compare(a.Key[:], b.Key[:]))
	})
	for _, k := range keys {
		b, err := os.ReadFile(c.path(k.Stage, k.Key))
		if subs && errors.Is(err, fs.ErrNotExist) {
			c.subsLost.Add(1) // a sub-unit's entry the cache's bound evicted during the run: not listed
			continue
		}
		if err != nil {
			return &ToolError{Err: fmt.Errorf("reading the run's output %v %s: %w", k.Stage, k.Key, err)}
		}
		if len(b) < outputHeader || b[0] != entryOutput {
			continue // a failure: the unit runs again where it is reused
		}
		if err := f(k.Stage, k.Key, b[outputHeader:], holds[k]); err != nil {
			return err
		}
	}
	return nil
}

// Runs reports whether step st runs in this run: every step does, unless Options.Until names an earlier one.
func (e *Executor) Runs(st model.Stage) bool {
	return e.opt.Until == model.StageInvalid || st <= e.opt.Until
}

// Step runs (or reuses) every unit of s and returns their results in input order. It returns an error when the
// run itself cannot go on (cancellation, ledger or cache I/O); unit failures are results, never errors.
func (e *Executor) Step(ctx context.Context, s Step) ([]Result, error) {
	n := len(s.Units)
	results := make([]Result, n)
	units := make([]capacity.Unit, n)
	deps := make([][]int, n)
	for i, u := range s.Units {
		units[i] = capacity.Unit{Name: u.ID.Name, Cost: u.Cost}
		deps[i] = u.Deps
	}
	e.emit(StepStarted{Stage: s.Stage, Phase: s.Phase, Units: n, At: e.opt.Clock.Now()})
	over := func(i int, _, _ int64) {
		e.emit(LimitHit{ID: s.Units[i].ID, Limit: s.Memory, Outcome: OutcomeRanAlone})
	}
	err := capacity.DAG(ctx, e.lim, s.Memory, s.Stage.String(), units, deps, over, func(ctx context.Context, i int, mem capacity.Memory) error {
		r, err := e.unit(ctx, s, i, results, mem)
		results[i] = r
		return err
	})
	e.emit(StepFinished{Stage: s.Stage, Phase: s.Phase, At: e.opt.Clock.Now()})
	e.mu.Lock()
	lerr := e.err
	e.mu.Unlock()
	if err := errors.Join(err, lerr); err != nil {
		return results, fmt.Errorf("step %v: %w", s.Stage, err)
	}
	if e.ledger != nil {
		if err := e.ledger.sync(); err != nil {
			return results, err
		}
	}
	return results, nil
}

// processMemory reads the process's GOMEMLIMIT (bytes; math.MaxInt64 when none is set) and GOGC (percent; -1 when
// off) from runtime/metrics, which reads them without changing them (debug.SetMemoryLimit and debug.SetGCPercent
// would set them to read them).
func processMemory() (limit, gogc int64, err error) {
	s := []metrics.Sample{{Name: "/gc/gomemlimit:bytes"}, {Name: "/gc/gogc:percent"}}
	metrics.Read(s)
	for _, x := range s {
		if x.Value.Kind() != metrics.KindUint64 {
			return 0, 0, fmt.Errorf("run: the runtime does not report %s", x.Name)
		}
	}
	// GOGC=off reads as the largest uint64: -1 as an int64, the value debug.SetGCPercent states it by
	return int64(s[0].Value.Uint64()), int64(s[1].Value.Uint64()), nil
}

func heapLive() int64 {
	s := []metrics.Sample{{Name: "/memory/classes/heap/objects:bytes"}}
	metrics.Read(s)
	if s[0].Value.Kind() != metrics.KindUint64 {
		return 0
	}
	return int64(s[0].Value.Uint64())
}
