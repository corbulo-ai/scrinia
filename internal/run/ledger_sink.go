package run

import (
	"fmt"
	"time"
)

// ledgerSink turns events into ledger records.
type ledgerSink struct {
	w    *ledgerWriter
	exec *Executor
	// charges are the running units' charges beyond their admitted cost (UnitCharged), by unit: a unit growing as it
	// goes charges many times a second, so the ledger states a
	// unit's charge at most once per chargeEvery, and once more when it settles.
	charges map[UnitID]*charge
}

// chargeEvery is how often at most a unit's charge is written to the ledger: the cadence of the process's heap
// sampling, so a charge record lines up with a heap sample.
const chargeEvery = time.Second

// charge is one running unit's charge as the ledger last stated it and since.
type charge struct {
	total   int64     // bytes charged beyond its admitted cost now
	peak    int64     // the most total held since the last record
	written time.Time // when the last record was written
	pending bool      // total or peak changed since the last record
}

func ptr(t time.Time) *time.Time { return &t }

func (s *ledgerSink) Emit(ev Event) {
	var r LedgerRecord
	switch ev := ev.(type) {
	case Opened:
		r = LedgerRecord{Event: "opened", Start: ptr(ev.At), MemLimit: &ev.MemLimit, GCPercent: &ev.GCPercent}
	case StepStarted:
		r = LedgerRecord{Event: "step-started", Step: ev.Stage.String(), Phase: ev.Phase, Units: ev.Units, Start: ptr(ev.At)}
	case StepFinished:
		r = LedgerRecord{Event: "step-finished", Step: ev.Stage.String(), Phase: ev.Phase, End: ptr(ev.At)}
	case UnitStarted:
		r = LedgerRecord{Event: "unit-started", Step: ev.ID.Step.String(), Unit: ev.ID.Name, Kind: ev.ID.Kind.String(),
			Key: ev.Key.String(), State: StateRunning.String(), Attempt: ev.Attempt, Start: ptr(ev.At), Charged: ev.Charged,
			Parent: ev.Parent.Name}
		if ev.Parent.Name != "" {
			r.PStep = ev.Parent.Step.String()
		}
	case UnitFinished:
		if c, ok := s.charges[ev.ID]; ok {
			delete(s.charges, ev.ID)
			if c.pending {
				s.write(chargeRecord(ev.ID, c))
			}
		}
		r = LedgerRecord{Event: "unit-finished", Step: ev.ID.Step.String(), Unit: ev.ID.Name, Kind: ev.ID.Kind.String(),
			Key: ev.Key.String(), State: ev.State.String(), Start: ptr(ev.Start), End: ptr(ev.End),
			DurNS: int64(ev.End.Sub(ev.Start)), CheckNS: int64(ev.Check), Refused: ev.Refused, Charged: ev.Charged, Peak: ev.Peak}
		if len(ev.Work) > 0 {
			r.Work = map[string]int64{}
			for id, n := range ev.Work {
				r.Work[s.exec.lim.Get(id).Name] = n
			}
		}
		if ev.Err != nil {
			r.Class, r.Reason, r.Message, r.Stack = ev.Err.Class.String(), ev.Err.Reason.String(), ev.Err.Message, ev.Err.Stack
		}
	case LimitHit:
		r = LedgerRecord{Event: "limit-hit", Step: ev.ID.Step.String(), Unit: ev.ID.Name, Limit: s.exec.lim.Get(ev.Limit).Name,
			Outcome: ev.Outcome.String()}
	case Progress:
		r = LedgerRecord{Event: "progress", Step: ev.ID.Step.String(), Unit: ev.ID.Name, Units: ev.Subs, UnitPhase: ev.Phase, At: ptr(ev.At)}
	case UnitCharged:
		c, ok := s.charges[ev.ID]
		if !ok {
			c = &charge{}
			s.charges[ev.ID] = c
		}
		c.total += ev.Bytes
		c.peak, c.pending = max(c.peak, c.total), true
		now := s.exec.opt.Clock.Now()
		if ok && now.Sub(c.written) < chargeEvery {
			return
		}
		c.written = now
		r = chargeRecord(ev.ID, c)
	case LedgerRepaired:
		r = LedgerRecord{Event: "repaired", Units: ev.Lines}
	case Closed:
		r = LedgerRecord{Event: "closed", Outcome: ev.Outcome.String(), End: ptr(ev.At)}
	case GraphLoaded, QueryAnswered, QueryProgress, QueryPlaced:
		// a read of a held generation is not a step of an index run: one reaching its ledger is a defect
		s.exec.setErr(fmt.Errorf("run: read event %T sent to an index run's ledger", ev))
		return
	}
	s.write(r)
}

func (s *ledgerSink) write(r LedgerRecord) {
	if err := s.w.append(r); err != nil {
		s.exec.setErr(err)
	}
}

// chargeRecord states unit id's charge now and the most it held since the last record, and starts the next interval.
func chargeRecord(id UnitID, c *charge) LedgerRecord {
	r := LedgerRecord{Event: "unit-charged", Step: id.Step.String(), Unit: id.Name, Charged: c.total, Peak: c.peak}
	c.peak, c.pending = c.total, false
	return r
}
