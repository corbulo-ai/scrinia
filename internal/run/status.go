package run

import (
	"errors"
	"fmt"
	"path/filepath"
	"slices"
	"sort"
	"strings"
	"time"
)

// RunningUnit is a unit that started and has not settled.
type RunningUnit struct {
	Step       string        // step
	Unit       string        // unit name
	Elapsed    time.Duration // time since it started
	Subs       int           // sub-units it has settled so far (live work counter)
	Phase      string        // the phase of its own work it last entered (Progress.Phase); "" when it states none
	Sub        string        // its longest-running sub-unit still running; "" when none is
	SubElapsed time.Duration // time since that sub-unit started
}

// KilledUnit is a unit a process started and never settled because the process died: a later process opened the run. It is not running: the process that ran it is gone.
type KilledUnit struct {
	Step, Unit string
	Phase      string    // the phase of its own work it last entered; "" when it stated none
	Process    int       // the process that left it: the run's n-th opening, the first 1
	Started    time.Time // when it started
	Left       time.Time // when the next process opened the run
}

// StepStatus counts the settled units of one step.
type StepStatus struct {
	Step                                  string // step
	Done, Reused, Failed, Running, Killed int    // counts
}

// Snapshot is what a ledger says about a run (O2 status), read without the lease.
type Snapshot struct {
	Run   string       // run identity
	Steps []StepStatus // per step, in order of first appearance
	// Running are the units of the run's last process that started and have not settled, longest-running first: units
	// running now, or, when that process died and no later one has opened the run yet, the ones it was running.
	Running []RunningUnit
	// Killed are the units an earlier process left started and not settled when a later one opened the run, in the
	// order the processes left them.
	Killed  []KilledUnit
	Settled time.Time // when the last unit or sub-unit settled, or the last process opened the run if later
	Closed  bool      // the last process closed the run
	Outcome string    // its outcome when closed
}

// ErrNoLedger is returned by a status read when Out's ledger holds no run record yet: no process has opened the run
// there, or the process holding the lease has not written its first record.
var ErrNoLedger = errors.New("no ledger")

// Status reads Out's ledger. now is the time to measure running units against.
func Status(out string, now time.Time) (Snapshot, error) {
	return NewStatusReader(out).Read(now)
}

// StatusReader reads a run's ledger as it grows (O2 status): each Read folds only the records appended since the
// one before, and stops at a line not yet whole (the writer is mid-line) or torn, to read it again next time.
type StatusReader struct {
	path    string
	off     int64
	run     string
	steps   map[string]*StepStatus
	order   []string
	running map[string]LedgerRecord // by step/unit
	opens   int                     // the processes that opened the run so far
	proc    map[string]int          // by step/unit: the process that started a running unit
	killed  []KilledUnit
	settled time.Time // the last unit-finished record's end, or the last opened record's start if later
	closed  bool
	outcome string
}

// NewStatusReader is the reader of Out's ledger.
func NewStatusReader(out string) *StatusReader {
	return &StatusReader{path: filepath.Join(out, LedgerName), steps: map[string]*StepStatus{}, running: map[string]LedgerRecord{},
		proc: map[string]int{}}
}

// Read folds the records appended since the last Read and returns the run's status, running units measured
// against now.
func (s *StatusReader) Read(now time.Time) (Snapshot, error) {
	recs, err := s.next()
	if err != nil {
		return Snapshot{}, err
	}
	for _, r := range recs {
		s.fold(r)
	}
	if s.run == "" {
		return Snapshot{}, fmt.Errorf("%w in %s", ErrNoLedger, filepath.Dir(s.path))
	}
	snap := Snapshot{Run: s.run, Settled: s.settled, Closed: s.closed, Outcome: s.outcome, Killed: slices.Clone(s.killed)}
	killed := map[string]int{}
	for _, k := range s.killed {
		killed[k.Step]++
	}
	running := map[string]int{} // a running unit's row in snap.Running, by step/unit
	steps := map[string]int{}
	for _, r := range s.running {
		if _, ok := s.running[r.PStep+"/"+r.Parent]; r.Parent == "" || !ok {
			running[r.Step+"/"+r.Unit] = len(snap.Running)
			snap.Running = append(snap.Running, RunningUnit{Step: r.Step, Unit: r.Unit, Elapsed: now.Sub(*r.Start), Subs: r.Units, Phase: r.UnitPhase})
			steps[r.Step]++
		}
	}
	for _, r := range s.running {
		i, ok := running[r.PStep+"/"+r.Parent]
		if r.Parent == "" || !ok {
			continue
		}
		u := &snap.Running[i]
		if e := now.Sub(*r.Start); u.Sub == "" || e > u.SubElapsed || e == u.SubElapsed && r.Unit < u.Sub {
			u.Sub, u.SubElapsed = r.Unit, e
		}
	}
	sort.Slice(snap.Running, func(i, j int) bool {
		a, b := snap.Running[i], snap.Running[j]
		if a.Elapsed != b.Elapsed {
			return a.Elapsed > b.Elapsed
		}
		return a.Step+"/"+a.Unit < b.Step+"/"+b.Unit
	})
	for _, st := range s.order {
		x := *s.steps[st]
		x.Running, x.Killed = steps[st], killed[st]
		snap.Steps = append(snap.Steps, x)
	}
	return snap, nil
}

// fold applies one ledger record.
func (s *StatusReader) fold(r LedgerRecord) {
	if r.Event == "opened" && s.run == "" {
		s.run = r.Run // an older ledger states the run on every record; the opened record has it either way
	}
	if r.Step != "" && s.steps[r.Step] == nil {
		s.steps[r.Step] = &StepStatus{Step: r.Step}
		s.order = append(s.order, r.Step)
	}
	id := r.Step + "/" + r.Unit
	switch r.Event {
	case "opened":
		s.closed = false
		s.leave(r)
		if r.Start != nil && r.Start.Compare(s.settled) > 0 {
			s.settled = *r.Start
		}
	case "unit-started":
		s.running[id] = r
		s.proc[id] = s.opens
	case "progress":
		if run, ok := s.running[id]; ok {
			if r.UnitPhase != "" {
				run.UnitPhase = r.UnitPhase // a phase record counts no sub-units
			} else {
				run.Units = r.Units
			}
			s.running[id] = run
		}
	case "unit-finished":
		delete(s.running, id)
		delete(s.proc, id)
		if r.End != nil && r.End.Compare(s.settled) > 0 {
			s.settled = *r.End
		}
		switch r.State {
		case "done":
			s.steps[r.Step].Done++
		case "reused":
			s.steps[r.Step].Reused++
		case "failed":
			s.steps[r.Step].Failed++
		}
	case "closed":
		s.closed, s.outcome = true, r.Outcome
	}
}

// leave folds a process opening the run: the units the earlier process left started and not settled are killed (a
// sub-unit is its unit's), in the order they started, and none is running any more.
func (s *StatusReader) leave(opened LedgerRecord) {
	if s.opens > 0 && opened.Start != nil {
		var left []KilledUnit
		for id, r := range s.running {
			if _, ok := s.running[r.PStep+"/"+r.Parent]; r.Parent != "" && ok {
				continue
			}
			left = append(left, KilledUnit{Step: r.Step, Unit: r.Unit, Phase: r.UnitPhase, Process: s.proc[id], Started: *r.Start,
				Left: *opened.Start})
		}
		sort.Slice(left, func(i, j int) bool {
			if !left[i].Started.Equal(left[j].Started) {
				return left[i].Started.Before(left[j].Started)
			}
			return left[i].Step+"/"+left[i].Unit < left[j].Step+"/"+left[j].Unit
		})
		s.killed = append(s.killed, left...)
	}
	clear(s.running)
	clear(s.proc)
	s.opens++
}

// next reads the whole, valid records appended since the last read, advancing past them only (ReadLedger's reading).
func (s *StatusReader) next() ([]LedgerRecord, error) {
	var recs []LedgerRecord
	for r, err := range readLedgerFrom(s.path, s.off, func(n int) { s.off += int64(n) }) {
		if err != nil {
			return nil, err
		}
		recs = append(recs, r)
	}
	return recs, nil
}

// StallQuiet is how long no unit settles before a run names the units still running, and how often it names them
// again while the stall lasts.
const StallQuiet = 30 * time.Second

// stallNamed is how many of the longest-running units a stall line names; it counts the rest.
const stallNamed = 3

// Stalls watches a run's ledger for a stall: no unit or sub-unit settling for StallQuiet.
type Stalls struct {
	r       *StatusReader
	printed time.Time
}

// NewStalls watches Out's ledger.
func NewStalls(out string) *Stalls { return &Stalls{r: NewStatusReader(out)} }

// Check reads the ledger's new records. When no unit has settled for StallQuiet (nor has the run opened since),
// units are running, and no stall line was given within StallQuiet, it returns one line naming the longest-running
// units: step, unit, its longest-running sub-unit and the seconds each has run.
func (s *Stalls) Check(now time.Time) (line string, stalled bool, err error) {
	snap, err := s.r.Read(now)
	if err != nil {
		return "", false, err
	}
	since := snap.Settled
	if snap.Closed || len(snap.Running) == 0 || now.Sub(since) < StallQuiet || now.Sub(s.printed) < StallQuiet {
		return "", false, nil
	}
	s.printed = now
	var b strings.Builder
	fmt.Fprintf(&b, "no unit settled for %ds; running:", int(now.Sub(since).Seconds()))
	for i, u := range snap.Running {
		if i == stallNamed {
			fmt.Fprintf(&b, "; %d more", len(snap.Running)-stallNamed)
			break
		}
		if i > 0 {
			b.WriteString(";")
		}
		fmt.Fprintf(&b, " %s %q %ds", u.Step, u.Unit, int(u.Elapsed.Seconds()))
		if u.Phase != "" {
			fmt.Fprintf(&b, " phase %q", u.Phase)
		}
		if u.Sub != "" {
			fmt.Fprintf(&b, " sub-unit %q %ds", u.Sub, int(u.SubElapsed.Seconds()))
		}
	}
	// the units the process before this one left: why this one is running them again
	var left []KilledUnit
	for _, k := range snap.Killed {
		if len(left) > 0 && !k.Left.Equal(left[0].Left) {
			left = left[:0]
		}
		left = append(left, k)
	}
	for i, k := range left {
		if i == stallNamed {
			fmt.Fprintf(&b, "; %d more killed", len(left)-stallNamed)
			break
		}
		fmt.Fprintf(&b, "; killed with process %d: %s %q after %ds", k.Process, k.Step, k.Unit, int(k.Left.Sub(k.Started).Seconds()))
		if k.Phase != "" {
			fmt.Fprintf(&b, " in phase %q", k.Phase)
		}
	}
	return b.String(), true, nil
}
