package run

import (
	"context"
	"fmt"
	"maps"
	"slices"
	"sync"
	"syscall"
	"time"

	"github.com/corbulo-ai/scrinia/internal/model"
)

// Profile is a unit's account of its own work: the wall and CPU time of each of its phases, its questions'
// count and steps, and its slowest questions with their own time and steps. A unit's coverage lines carry it
// (Lines), so the run's report and the run's kept artifacts (report.json, report.txt) explain a slow unit with no
// profile taken. Every method is safe on a nil Profile (it records nothing) and from concurrent goroutines.
type Profile struct {
	now func() time.Time // the run's clock (Executor.Now): index code reads no clock of its own

	mu        sync.Mutex
	phases    []PhaseTime
	at        map[string]int // phase name → its row of phases
	questions int64          // questions asked
	steps     int64          // their steps, summed
	slowest   []QuestionTime // the slowest ProfileSlowest, slowest first
	cpuUnread int64          // phase ends whose CPU time could not be read (getrusage failed)
	// announce is told each phase the first time it starts (Announce): the unit's live statement of where it is
	announce func(name string)
	// counts are the unit's own counts (Count), by label
	counts map[string]int64
	// tabs is what the unit's shared sub-query tabulations were charged (TabulationsCharged); nil: none recorded
	tabs *TabulationCharge
	// open are the phase runs started and not ended, by a token of their start: a run that stops (is cancelled) in a
	// phase states it measured to the stop (Unfinished)
	open     map[int64]openPhase
	openNext int64
}

// openPhase is one run of a phase that has started and not ended: when it started, and the process's CPU time then.
type openPhase struct {
	name string
	wall time.Time
	cpu  time.Duration
	cok  bool // cpu was read
}

// TabulationCharge is what a unit's shared tabulations (a relation's partition and its sub-query tabulations, a share
// of sub-query tabulations) were charged to it as they grew, and the heap's live
// objects at the most they were charged (the generation the unit holds and everything else beside them: the real heap
// next to the charge).
type TabulationCharge struct {
	Charged, HeapPeak int64
}

// PhaseTime is one phase of a unit: its wall time and the process's CPU time while it ran, summed over every time
// the phase ran (a fixed point's passes).
type PhaseTime struct {
	Name      string
	Wall, CPU time.Duration
	Runs      int64
}

// QuestionTime is one question a unit asked: what identifies it (its start node or key), its wall time and its steps.
type QuestionTime struct {
	ID    string
	Wall  time.Duration
	Steps int64
}

// ProfileSlowest is how many slowest questions a unit's profile keeps. Derived from the report a run can afford to
// carry: a question is two coverage lines (its time and its steps) of about 90 bytes each in report.txt (the label
// names the unit and the question's node id) and about 130 in report.json, so 10 questions are about 4.4 KB per
// unit; a publication has seven profiled units, so a run's report grows by about 31 KB in all, a size the generation
// record's report column and the kept artifacts hold for every run. Ten covers the skew measured (one value
// 11m37s, the next slowest 3.2 s): the slow tail is a handful of questions.
const ProfileSlowest = 10

// NewProfile is a profile timed by now (the run's clock).
func NewProfile(now func() time.Time) *Profile {
	return &Profile{now: now, at: map[string]int{}}
}

// Now is the profile's clock reading (zero on a nil Profile): what a unit times its questions by.
func (p *Profile) Now() time.Time {
	if p == nil {
		return time.Time{}
	}
	return p.now()
}

// Announce has the profile tell fn each phase the first time it starts (a phase run again, a loop's per-item phase,
// is told once): the unit states where it is while it runs (Executor.UnitPhase).
func (p *Profile) Announce(fn func(name string)) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.announce = fn
}

// Phase starts phase name and returns its end: wall and process CPU time from the start to the end are added to the
// phase. A phase that runs again (a fixed point's pass) adds to its row.
func (p *Profile) Phase(name string) (end func()) {
	if p == nil {
		return func() {}
	}
	p.mu.Lock()
	_, seen := p.at[name]
	announce := p.announce
	if !seen {
		p.at[name] = len(p.phases)
		p.phases = append(p.phases, PhaseTime{Name: name})
	}
	p.mu.Unlock()
	if !seen && announce != nil {
		announce(name)
	}
	wall := p.now()
	cpu, cok := processCPU()
	p.mu.Lock()
	token := p.openNext
	p.openNext++
	if p.open == nil {
		p.open = map[int64]openPhase{}
	}
	p.open[token] = openPhase{name: name, wall: wall, cpu: cpu, cok: cok}
	p.mu.Unlock()
	return func() {
		w := p.now().Sub(wall)
		cpuEnd, eok := processCPU()
		p.mu.Lock()
		defer p.mu.Unlock()
		delete(p.open, token)
		c := cpuEnd - cpu
		if !cok || !eok {
			c = 0
			p.cpuUnread++ // stated in the lines: the phase's CPU time is not known, never read as none
		}
		i := p.at[name] // registered when the phase first started
		p.phases[i].Wall += w
		p.phases[i].CPU += c
		p.phases[i].Runs++
	}
}

// Question records one question the unit asked: id what identifies it, wall its time (Now's readings), steps its
// steps.
func (p *Profile) Question(id string, wall time.Duration, steps int64) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.questions++
	p.steps += steps
	q := QuestionTime{ID: id, Wall: wall, Steps: steps}
	if len(p.slowest) == ProfileSlowest && !slower(q, p.slowest[len(p.slowest)-1]) {
		return
	}
	i, _ := slices.BinarySearchFunc(p.slowest, q, func(a, b QuestionTime) int {
		if slower(a, b) {
			return -1
		}
		if slower(b, a) {
			return 1
		}
		return 0
	})
	p.slowest = slices.Insert(p.slowest, i, q)
	if len(p.slowest) > ProfileSlowest {
		p.slowest = p.slowest[:ProfileSlowest]
	}
}

// slower orders questions slowest first, ties by id: the kept set and its order do not depend on when each finished.
func slower(a, b QuestionTime) bool {
	if a.Wall != b.Wall {
		return a.Wall > b.Wall
	}
	return a.ID < b.ID
}

// Phases are the profile's phases in the order they first started.
func (p *Profile) Phases() []PhaseTime {
	if p == nil {
		return nil
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.phases)
}

// Slowest are the profile's slowest questions, slowest first, and the questions asked and their steps in all.
func (p *Profile) Slowest() (slowest []QuestionTime, questions, steps int64) {
	if p == nil {
		return nil, 0, 0
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	return slices.Clone(p.slowest), p.questions, p.steps
}

// TabulationsCharged records what the unit's shared sub-query tabulations were charged (TabulationCharge); a nil
// Profile records nothing.
func (p *Profile) TabulationsCharged(c TabulationCharge) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	p.tabs = &c
}

// Count adds n to the unit's count under label (a run's own measure of its work: values settled, facts tabulated),
// reported with its phases (Lines); a nil Profile counts nothing.
func (p *Profile) Count(label string, n int64) {
	if p == nil {
		return
	}
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.counts == nil {
		p.counts = map[string]int64{}
	}
	p.counts[label] += n
}

// HeapLive is the heap's live objects now, in bytes (what the run's ledger records as a unit's peak).
func HeapLive() int64 { return heapLive() }

// Lines are the profile as coverage lines of step stage under the unit's label prefix ("sync run"): per phase its
// wall and CPU microseconds, the questions and their steps, and per slowest question its microseconds and steps
// (labelled by its id). They count this run's work: Written.
func (p *Profile) Lines(stage model.Stage, prefix string) []CoverageLine {
	if p == nil {
		return nil
	}
	var out []CoverageLine
	add := func(label string, n int64) {
		out = append(out, CoverageLine{Stage: stage, Label: prefix + " " + label, N: n, Written: true})
	}
	for _, ph := range p.Phases() {
		add("phase "+ph.Name+" wall microseconds", ph.Wall.Microseconds())
		add("phase "+ph.Name+" cpu microseconds", ph.CPU.Microseconds())
		if ph.Runs > 1 {
			add("phase "+ph.Name+" runs", ph.Runs)
		}
	}
	p.mu.Lock()
	unread, tabs := p.cpuUnread, p.tabs
	counts := maps.Clone(p.counts)
	p.mu.Unlock()
	for _, label := range slices.Sorted(maps.Keys(counts)) {
		add(label, counts[label])
	}
	if tabs != nil {
		add("shared tabulations charged bytes", tabs.Charged)
		add("heap live at the most charged bytes", tabs.HeapPeak)
	}
	if unread > 0 {
		add("phase cpu time unread", unread)
	}
	slowest, questions, steps := p.Slowest()
	if questions > 0 {
		add("questions", questions)
		add("question steps", steps)
	}
	for i, q := range slowest {
		add(fmt.Sprintf("slowest question %d %s microseconds", i+1, q.ID), q.Wall.Microseconds())
		add(fmt.Sprintf("slowest question %d %s steps", i+1, q.ID), q.Steps)
	}
	return out
}

// Unfinished are the profile's lines (Lines) as at now, for a unit that has not settled when its run stops (a
// cancelled run, Executor.Close): every phase run still open is measured to now and counted as a run, each open
// phase is stated ("phase <name> open"), and every label ends in "(unfinished at close)".
func (p *Profile) Unfinished(stage model.Stage, prefix string, now time.Time) []CoverageLine {
	if p == nil {
		return nil
	}
	cpuNow, nok := processCPU()
	p.mu.Lock()
	at := &Profile{now: p.now, phases: slices.Clone(p.phases), questions: p.questions, steps: p.steps,
		slowest: slices.Clone(p.slowest), cpuUnread: p.cpuUnread, counts: maps.Clone(p.counts), tabs: p.tabs}
	open := map[string]int64{}
	for _, o := range p.open {
		i := p.at[o.name]
		at.phases[i].Wall += now.Sub(o.wall)
		at.phases[i].Runs++
		if o.cok && nok {
			at.phases[i].CPU += cpuNow - o.cpu
		} else {
			at.cpuUnread++
		}
		open[o.name]++
	}
	p.mu.Unlock()
	if at.counts == nil {
		at.counts = map[string]int64{}
	}
	for name, n := range open {
		at.counts["phase "+name+" open"] = n
	}
	lines := at.Lines(stage, prefix)
	for i := range lines {
		lines[i].Label += " (unfinished at close)"
	}
	return lines
}

// processCPU is the process's user and system CPU time so far: a phase's CPU is the process's while it ran, every
// goroutine of the unit's fan-out included (and any other unit running beside it, which a publication unit rarely
// has: it runs alone at QuestionMemory). ok is false when the process's CPU time cannot be read.
func processCPU() (time.Duration, bool) {
	var ru syscall.Rusage
	if err := syscall.Getrusage(syscall.RUSAGE_SELF, &ru); err != nil {
		return 0, false
	}
	return time.Duration(ru.Utime.Nano() + ru.Stime.Nano()), true
}

// ProgressEvery is how often a long phase states where it is among its items (Progress): a stall line names the units
// running every StallQuiet, so each one names a position at most a third of its period old.
const ProgressEvery = StallQuiet / 3

// PhaseProgress is a long phase's progress over its items: the phase states its position through the unit's
// announcement (Announce) and stops when its run is cancelled. One per loop over a phase's items.
type PhaseProgress struct {
	p     *Profile
	ctx   context.Context
	phase string
	total int
	done  int
	next  time.Time // when the next statement is due; zero: at the first item
}

// Progress starts phase's progress over total items, under ctx. On a nil Profile it states nothing and only checks
// ctx.
func (p *Profile) Progress(ctx context.Context, phase string, total int) *PhaseProgress {
	return &PhaseProgress{p: p, ctx: ctx, phase: phase, total: total}
}

// Item is called before each item of the phase: it returns the context's error when the run is cancelled, and, when
// a statement is due, states "<phase> <done>/<total>: <name>" (name is asked only then; an item it cannot name is an
// error). It adds no phase row: the phase's time is its own (Phase).
func (pp *PhaseProgress) Item(name func() (string, error)) error {
	if err := pp.ctx.Err(); err != nil {
		return err
	}
	pp.done++
	if pp.p == nil {
		return nil
	}
	now := pp.p.now()
	if !pp.next.IsZero() && now.Before(pp.next) {
		return nil
	}
	pp.next = now.Add(ProgressEvery)
	n, err := name()
	if err != nil {
		return fmt.Errorf("naming item %d of phase %s: %w", pp.done, pp.phase, err)
	}
	pp.p.mu.Lock()
	announce := pp.p.announce
	pp.p.mu.Unlock()
	if announce != nil {
		announce(fmt.Sprintf("%s %d/%d: %s", pp.phase, pp.done, pp.total, n))
	}
	return nil
}
