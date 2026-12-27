package memgraph

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"sync/atomic"
	"time"

	"github.com/corbulo-ai/scrinia/internal/capacity"
	"github.com/corbulo-ai/scrinia/internal/query"
)

// A view's share (Shared) is asked by every question of the askers sharing the view, several at once: detectors
// asking the same questions share one view for as long as any of them runs, so each sub-query
// tabulation is made once for all of them rather than once per detector. A tabulation's facts depend only on the
// sub-query and the code it reads (subRun), never on the question or the asker, so an answer read from a tabulation
// another asker grew is the answer the question gets alone.
//
// Each tabulation answers one question at a time: the question holds its turn (subRun.turn) while it reads or grows
// it, and the other questions asking it wait for the turn; questions asking different tabulations, or none, run on.
// A tabulation grows charged to the unit meter of the question growing it (capacity.MeterOf its context), so a unit
// is charged for what its own questions made, once: a fact another asker made is not charged again. A tabulation's
// charges end when it is collected: with the view, after the last asker drops it, or once it is dropped from the view.

// newViewShare is an empty share for a view's concurrent questions.
func newViewShare() *SubShare {
	sh := NewSubShare()
	sh.view = true
	return sh
}

// viewCharges are the bytes a view's tabulation was charged, by the unit meter charged: each meter's tied to the
// tabulation's life (capacity.Tie), so the ledger ends them once a collection finds the tabulation unreachable.
type viewCharges struct {
	mu  sync.Mutex
	tab *subRun // the tabulation each tie holds weakly (capacity.Tie); reachable only from it
	by  map[*capacity.Meter]*atomic.Int64
}

// add counts n bytes charged to m, tying m's count to the tabulation's life at its first charge; they are m's
// shared tabulations' bytes while they last (capacity.TieTabulation).
func (c *viewCharges) add(m *capacity.Meter, n int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	k := c.by[m]
	if k == nil {
		k = new(atomic.Int64)
		c.by[m] = k
		capacity.TieTabulation(m, c.tab, k)
	}
	k.Add(n)
	m.Tabulated(n)
}

// viewTab makes tabulation s, kept under key, one of the view's: a turn for its questions, and a meter of its own
// facts charging the question growing it. Its charges end when it is collected: with the view, or once it is dropped
// (leave) and no question holds it. Ended with the view only, a dropped tabulation's charges outlived it (pgx: the
// table secret-to-log left over its share held the budget full for the sharers after it, each of whose charges then
// waited and forced collections that freed nothing); the caller holds sh.mu.
func (sh *SubShare) viewTab(s *subRun, key subShareKey) {
	s.turn = make(chan struct{}, 1)
	s.turn <- struct{}{}
	s.share, s.key = sh, key
	c := &viewCharges{tab: s, by: map[*capacity.Meter]*atomic.Int64{}}
	s.charges = c
	sr := s.r
	m := &meter{facts: func() int64 { return int64(len(sr.log.facts)) }, extra: s.heldBesideFacts}
	m.grow = func(n int64) error {
		um := capacity.MeterOf(sr.ctx) // the question growing it (run.loop sets ctx)
		if um == nil {
			return nil // a question outside a metered run charges nothing
		}
		if !um.ChargeNow(n) {
			return &needRoom{m: um, n: n, want: m.charged + n}
		}
		c.add(um, n)
		return nil
	}
	sr.meter = m
}

// needRoom is a view's tabulation's growth that does not fit in the ledger now: the question lets go of the
// tabulation's turn, charges its own meter waiting for room (capacity.Meter.Charge: a unit over its share is named
// there), takes the turn again and resumes. The tabulation stops between two expansions (run.loop charges before
// taking a fact off its queue), so it resumes where it stopped.
type needRoom struct {
	m       *capacity.Meter
	n, want int64 // the bytes asked, and what the tabulation's meter is charged with them
}

func (e *needRoom) Error() string {
	return fmt.Sprintf("memgraph: a shared tabulation's %d more bytes wait for room", e.n)
}

// hold is a question's turn on a tabulation (take); a tabulation that is no view's needs none, and its hold does
// nothing.
type hold struct {
	s     *subRun
	held  bool
	ended bool // the question's reading ended (not a panic through it)
}

// take waits for the question's turn on s, or for ctx's end (its error).
func (s *subRun) take(ctx context.Context) (hold, error) {
	if s.turn == nil {
		return hold{}, nil
	}
	if err := s.turnOf(ctx); err != nil {
		return hold{}, err
	}
	return hold{s: s, held: true}, nil
}

// turnOf takes s's turn, at once when it is free; a wait for another asker's question is added to the asker's count
// (query.TurnWaitOf ctx).
func (s *subRun) turnOf(ctx context.Context) error {
	select {
	case <-s.turn:
		return nil
	default:
	}
	s.waiting.Add(1)
	defer s.waiting.Add(-1)
	w := query.TurnWaitOf(ctx)
	var start time.Time
	if w != nil {
		start = w.Now()
	}
	select {
	case <-s.turn:
		if w != nil {
			w.Add(w.Now().Sub(start))
		}
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

// errTabulationDropped is a question's view tabulation dropped by another asker's question that left it unfinished
// (hold.leave): the question is asked again from the start (reader.Run), on a tabulation made afresh.
var errTabulationDropped = errors.New("memgraph: a shared tabulation the question read was dropped")

// leave gives the turn back, with the tabulation's work so far (workDone). A question that leaves the tabulation
// without its answer (an error: over its share, cancelled, a failed step; or a panic through it) may leave facts
// queued that only its own starts needed, or, a panic, the table between two of its steps: the tabulation is dropped
// from its view. The next question makes its own afresh, and the questions that had already attached it (run.subs)
// are asked again (errTabulationDropped). Kept, the next asker's loop expanded what the failed question had queued
// (pgx: secret-to-log over its share left an exploded table, and fetch-response-data, 0.6 s alone, ran out of time
// draining it).
func (h *hold) leave() {
	if !h.held {
		return
	}
	s := h.s
	if !h.ended {
		s.drop()
	}
	s.done.Store(s.r.work())
	h.held = false
	s.turn <- struct{}{}
}

// drop takes s out of its view (leave), once.
func (s *subRun) drop() {
	if s.dropped.Swap(true) {
		return
	}
	s.share.mu.Lock()
	defer s.share.mu.Unlock()
	if s.share.tabs[s.key] == s {
		delete(s.share.tabs, s.key)
	}
}

// room is needRoom's wait: the turn given back while the question's meter waits for room, then taken again and the
// bytes credited to the tabulation's meter, as far as it still needs them (a question that held the turn meanwhile
// may have grown and charged it), the rest released.
func (h *hold) room(ctx context.Context, nr *needRoom) error {
	s := h.s
	s.done.Store(s.r.work())
	h.held = false
	s.turn <- struct{}{}
	if err := nr.m.Charge(ctx, nr.n); err != nil {
		s.drop() // stopped for room it did not get: what it queued is its own (leave)
		return err
	}
	if err := s.turnOf(ctx); err != nil {
		nr.m.Release(nr.n)
		s.drop()
		return err
	}
	h.held = true
	m := s.r.meter
	credit := min(nr.n, max(nr.want-m.charged, 0))
	m.charged += credit
	s.charges.add(nr.m, credit)
	if rest := nr.n - credit; rest > 0 {
		nr.m.Release(rest)
	}
	return nil
}

// answerHeld is answer, the question holding s's turn (h): a view's tabulation whose growth waits for room is
// resumed once the question's meter has it.
func (r *run) answerHeld(q *SubQuery, s *subRun, h *hold, starts []uint32) (*SubAnswer, error) {
	for {
		ans, err := r.answer(q, s, starts)
		var nr *needRoom
		if !errors.As(err, &nr) || !h.held {
			return ans, err
		}
		if err := h.room(r.ctx, nr); err != nil {
			return nil, fmt.Errorf("memgraph: sub-query %s from nodes %v: %w", q.Desc.Name, starts, err)
		}
	}
}

// workDone is the tabulation's work: a view's as of the last question that held its turn.
func (s *subRun) workDone() int64 {
	if s.turn != nil {
		return s.done.Load()
	}
	return s.r.work()
}
