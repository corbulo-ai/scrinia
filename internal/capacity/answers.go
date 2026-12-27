package capacity

import (
	"context"
	"errors"
	"fmt"
	"math/bits"
	"runtime"
	"runtime/metrics"
	"sync"
	"sync/atomic"
	"weak"
)

// Answers is the ledger of the answers concurrent units read over a held generation (a detector run's units): the
// live bytes of the answer sections each unit has built and still holds, against the bytes the claim leaves beside
// what the process holds (its generations, the store blobs on its heap). It is the one admission helper for
// answers: the reader charges an answer to its unit's meter while it writes it, and the charge ends when the answer
// is collected (Tie), so a unit's charge is what it holds, not what it has read.
//
// Every unit's answers together never hold more than the budget. Under it a unit holds what it reads; a unit's share
// is what it may hold when the budget is full. The shares of the units open at once never sum past the budget: a unit
// opened with share s holds s, or, while the units open ask more than the budget, s scaled down with every other
// share so they sum to the budget (a run's detectors past their time slices beside the ones that took their slots).
// So when the budget is full, the units within their shares hold no more than their part of it, and one is over its
// share: a charge that would take the budget over fails for the unit over its share (ErrOverShare: it is the one
// named, its caller runs it again alone) and waits for room for a unit within its share (the room is held by the unit
// over its share, which ends, or is named at its next charge).
//
// A unit run alone (Alone) opens as soon as no other unit run alone is open, beside what the other units hold: its
// room is the budget minus what they hold, and its share is the whole budget. The other units charge beside it while
// the budget has room. When it needs room the others hold, it waits for it, and while it waits every other unit
// that needs more room is over its share and is named: the others only end or give room back, so its wait ends
// before the run's (a unit run alone used to wait until no other unit held any charge, and every other
// unit's charge waited for it, while their deadlines ran). One over the whole budget alone is irreducible on this
// claim. What a unit answers never depends on its share: a unit that ends, ends with the answer it would give with
// any share.
type Answers struct {
	budget int64
	mu     sync.Mutex
	cond   *sync.Cond // broadcast at every change of what is charged and of the units open
	held   int64      // bytes charged now, every unit
	ended  int64      // of held, the bytes of the units closed (answers dropped, their cleanups pending)
	peak   int64      // the most bytes charged at once
	shares int64      // the shares of the units open, alone aside
	alone  *Meter     // the unit run alone, nil when none
	// wants is the bytes the unit run alone waits to charge (0: it does not wait): room the other units' charges leave
	wants int64
	// forced is the collection cycle the last collection a waiting charge forced completed, 0 when a unit closed
	// since with answers held: a waiting charge forces one only past it, so the charges waiting at once force one
	// collection between two the runtime runs, and one for the answers a closing unit dropped
	forced uint64
	// waiting are the charges and the units run alone waiting for room now
	waiting int
	// since are the bytes every unit charged since the collection cycle numbered cycle (gcCycles): what the next
	// collection can end at most
	since collected
	// ties are the charges tied to an answer's life (Tie) whose answer is not known collected yet; swept is the
	// collection cycle they were last swept at (sweep)
	ties  map[*tie]struct{}
	swept uint64
	// units are the most each unit (by name, every meter it opened) held at once (UnitPeaks)
	units map[string]*UnitPeak
}

// UnitPeak is the most one unit's answers held at once in a ledger (any one of its meters: a unit run again alone
// opens a second), and of those the most its shared tabulations held at once (TieTabulation): what the ledger
// charged it, not a measure of the heap.
type UnitPeak struct {
	Charged, Tabulations int64
}

// collected counts the bytes charged since a collection cycle: only those can be answers dropped and not yet
// collected, so a collection ends at most that many of the charges held. An answer dropped while a cycle marks may
// outlive that cycle, so the count covers the cycle before the current one too.
type collected struct {
	cycle       uint64
	bytes, prev int64 // charged during cycle, and during the one before it
}

// charged adds n bytes charged during cycle now.
func (c *collected) charged(now uint64, n int64) {
	switch now {
	case c.cycle:
	case c.cycle + 1:
		c.prev, c.bytes = c.bytes, 0
	default:
		c.prev, c.bytes = 0, 0
	}
	c.cycle = now
	c.bytes += n
}

// at is the bytes charged since the cycle before now's.
func (c *collected) at(now uint64) int64 {
	switch now {
	case c.cycle:
		return c.bytes + c.prev
	case c.cycle + 1:
		return c.bytes
	}
	return 0
}

// gcCycles is the number of collection cycles the runtime has completed.
func gcCycles() uint64 {
	s := []metrics.Sample{{Name: "/gc/cycles/total:gc-cycles"}}
	metrics.Read(s)
	return s[0].Value.Uint64()
}

// ErrOverShare is a unit's answers holding more than its share when every unit's together fill the budget.
var ErrOverShare = errors.New("answers over the unit's memory share")

// NewAnswers is the ledger of a run whose units' answers may hold budget bytes together.
func NewAnswers(budget int64) (*Answers, error) {
	if budget <= 0 {
		return nil, fmt.Errorf("capacity: an answers budget of %d bytes", budget)
	}
	a := &Answers{budget: budget, ties: map[*tie]struct{}{}, units: map[string]*UnitPeak{}}
	a.cond = sync.NewCond(&a.mu)
	return a, nil
}

// Budget is the bytes every unit's answers may hold together.
func (a *Answers) Budget() int64 { return a.budget }

// Held is the bytes charged now.
func (a *Answers) Held() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.held
}

// Peak is the most bytes charged at once.
func (a *Answers) Peak() int64 {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.peak
}

// UnitPeaks are the most each unit that opened a meter held at once, by its name.
func (a *Answers) UnitPeaks() map[string]UnitPeak {
	a.mu.Lock()
	defer a.mu.Unlock()
	out := make(map[string]UnitPeak, len(a.units))
	for n, p := range a.units {
		out[n] = *p
	}
	return out
}

// peakOf is unit name's peak; the caller holds mu.
func (a *Answers) peakOf(name string) *UnitPeak {
	p := a.units[name]
	if p == nil {
		p = &UnitPeak{}
		a.units[name] = p
	}
	return p
}

// Waiting is the number of charges, and of units to run alone, waiting for room now.
func (a *Answers) Waiting() int {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.waiting
}

// wait waits, holding mu, for the next change of the ledger or the end of ctx (stop ends the latter's watch; the
// caller calls it once it no longer waits).
func (a *Answers) wait(ctx context.Context, stop *func() bool) {
	if *stop == nil {
		*stop = context.AfterFunc(ctx, func() {
			a.mu.Lock()
			defer a.mu.Unlock()
			a.cond.Broadcast()
		})
	}
	a.waiting++
	a.cond.Broadcast() // a waiter is news to whoever reads Waiting
	a.cond.Wait()
	a.waiting--
}

// Meter is one unit's account in a ledger: the bytes of its answers held now, and its share. Its fields are the
// ledger's, under its mu.
type Meter struct {
	name   string
	share  int64 // the share it was opened with
	alone  bool
	closed bool
	waited bool // a charge of the unit waited for room the other units held
	of     *Answers
	held   int64
	since  collected // the unit's bytes charged since the last collection (Answers.since)
	tabs   int64     // of held, its shared tabulations' bytes (TieTabulation)
	peak   *UnitPeak // its unit's (Answers.units)
}

// Meter opens unit name's account with share bytes (at most the budget); Close closes it.
func (a *Answers) Meter(name string, share int64) (*Meter, error) {
	if share <= 0 || share > a.budget {
		return nil, fmt.Errorf("capacity: unit %s's answers share %d bytes of a %d-byte budget", name, share, a.budget)
	}
	a.mu.Lock()
	defer a.mu.Unlock()
	a.shares += share
	a.cond.Broadcast() // every open share may have shrunk
	return &Meter{name: name, share: share, of: a, peak: a.peakOf(name)}, nil
}

// Alone opens unit name's account to run alone, with the whole budget as its share: it waits until no other unit
// run alone is open, or ctx ends (its error), and opens beside what the other units hold. While it waits for room,
// every other unit that needs more is named over its share (room). Close closes it.
func (a *Answers) Alone(ctx context.Context, name string) (*Meter, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	var stop func() bool
	defer func() {
		if stop != nil {
			stop()
		}
	}()
	for a.alone != nil {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		a.wait(ctx, &stop)
	}
	m := &Meter{name: name, share: a.budget, alone: true, of: a, peak: a.peakOf(name)}
	a.alone = m
	a.cond.Broadcast()
	return m, nil
}

// Close closes the unit's account: its share is no longer open, and the answers it still holds are dropped ones
// whose charges end when they are collected.
func (m *Meter) Close() {
	a := m.of
	a.mu.Lock()
	defer a.mu.Unlock()
	if m.closed {
		return
	}
	m.closed = true
	if m.alone {
		a.alone = nil
	} else {
		a.shares -= m.share
	}
	a.ended += m.held
	if m.held > 0 {
		a.forced = 0
	}
	a.cond.Broadcast()
}

// Share is the bytes the unit may hold when the budget is full, now.
func (m *Meter) Share() int64 {
	m.of.mu.Lock()
	defer m.of.mu.Unlock()
	return m.shareNow()
}

// shareNow is Share; the caller holds the ledger's mu. Scaled, a share is share × budget / shares, exact in 128 bits:
// a share is at most the shares, so the quotient fits.
func (m *Meter) shareNow() int64 {
	a := m.of
	if m.alone || m.closed || a.shares <= a.budget {
		return m.share
	}
	hi, lo := bits.Mul64(uint64(m.share), uint64(a.budget))
	q, _ := bits.Div64(hi, lo, uint64(a.shares))
	return int64(q)
}

// Waited reports whether a charge of the unit waited for room the other units held: its time was not all its own.
func (m *Meter) Waited() bool {
	m.of.mu.Lock()
	defer m.of.mu.Unlock()
	return m.waited
}

// Held is the bytes the unit's answers hold now.
func (m *Meter) Held() int64 {
	m.of.mu.Lock()
	defer m.of.mu.Unlock()
	return m.held
}

// room is what a charge of n more bytes to m can do now; the caller holds the ledger's mu.
type room int

const (
	roomFits  room = iota // charged now
	roomOver              // the unit over its share (or, run alone, over the whole budget): it fails
	roomWaits             // the room is held by other units: it waits
)

func (m *Meter) room(n int64) room {
	a := m.of
	if m.alone {
		switch {
		case a.held+n <= a.budget:
			return roomFits
		case m.held+n > a.budget:
			return roomOver // over the whole budget with nothing beside it: irreducible on this claim
		}
		return roomWaits // the other units hold the room: they end, or are named at their next charge
	}
	switch {
	case a.held+n+a.wants <= a.budget:
		return roomFits
	case a.wants > 0:
		return roomOver // the unit run alone waits for room: a unit that needs more is the one named
	case m.held+n > m.shareNow():
		return roomOver
	}
	return roomWaits
}

// Charge charges n bytes of an answer the unit is writing; Release (or the answer's collection, Tie) ends them.
// Within the budget it charges at once. Over it, a unit over its share collects, when a collection can make the room,
// and fails with ErrOverShare if it still does not fit, charging nothing. A unit within its share waits for room
// (collecting first when a collection can make it), until ctx ends (its error). It collects only when a collection
// can make the room: the charges a collection can end are at most the ones made since the last collection (the
// unit's against its share, every unit's against the budget) and the ones of units closed. A unit whose live answers
// fill its share fails at once: forcing a collection for each such charge cost error-flow/value-used-on-error-path on
// a large project 255 s of CPU, and freed nothing. A unit run alone over the whole budget collects once before it fails:
// that failure is final, so it is decided on what the unit holds live, never on charges a collection would end.
//
// What a collection ends is read from the collection itself (sweep: the answers it found unreachable), never from
// when the runtime's cleanup goroutines get to run, so the verdict does not depend on scheduling.
func (m *Meter) Charge(ctx context.Context, n int64) error {
	if n < 0 {
		return fmt.Errorf("capacity: unit %s charges %d answer bytes", m.name, n)
	}
	a := m.of
	a.mu.Lock()
	defer a.mu.Unlock()
	var stop func() bool
	defer func() {
		if stop != nil {
			stop()
		}
		if m.alone && a.wants != 0 {
			a.wants = 0
			a.cond.Broadcast() // the room it waited for is no longer kept from the others
		}
	}()
	collected := false // this charge over its share forced its collection
	for {
		if err := ctx.Err(); err != nil {
			return err
		}
		now := gcCycles()
		if now != a.swept {
			a.sweep(now) // a collection ran since the last sweep: the answers it found dropped end their charges now
		}
		switch m.room(n) {
		case roomFits:
			m.charged(now, n)
			return nil
		case roomOver:
			if !collected && (m.alone || m.collectable(now, n)) {
				collected = true
				a.collect()
				continue
			}
			// the failure states the unit's charge and, unless it runs alone, the ledger's (a unit over its share is
			// named when the budget is full: who held the budget, and which charges waited for it); alone, the failure
			// is final and the others' charges are not its cause
			a.mu.Unlock()
			err := fmt.Errorf("unit %s: %d bytes held and %d more, run alone with the whole %d-byte budget: %w", m.name, m.Held(), n,
				a.budget, ErrOverShare)
			if !m.alone {
				err = fmt.Errorf("unit %s: %d bytes held and %d more of a %d-byte share, with %d bytes of the %d-byte budget held and %d charges waiting: %w",
					m.name, m.Held(), n, m.Share(), a.Held(), a.budget, a.Waiting(), ErrOverShare)
			}
			a.mu.Lock()
			return err
		case roomWaits:
			if now != a.forced && a.collectable(now, n) {
				a.collect()
				continue
			}
			if m.alone {
				a.wants = n // the others' charges leave it this room from now on (room)
			}
			m.waited = true
			a.wait(ctx, &stop)
		}
	}
}

// ChargeNow is Charge where it needs neither a wait nor a collection: it charges n bytes and reports true when they
// fit now, and charges nothing and reports false otherwise (the budget full, or a unit run alone waiting for room). A
// caller holding what another unit's question waits for (a view's tabulation, memgraph viewshare.go) lets go of it
// and then Charges: waiting for room while holding it, the unit over its share could be the one waiting behind it,
// never charging, so never named, and every charge would wait until the run's deadline.
func (m *Meter) ChargeNow(n int64) bool {
	a := m.of
	a.mu.Lock()
	defer a.mu.Unlock()
	now := gcCycles()
	if now != a.swept {
		a.sweep(now) // as Charge: the answers a collection found dropped end their charges first
	}
	if n < 0 || m.room(n) != roomFits {
		return false
	}
	m.charged(now, n)
	return true
}

// charged adds n bytes that fit to m during collection cycle now; the caller holds the ledger's mu.
func (m *Meter) charged(now uint64, n int64) {
	a := m.of
	m.held += n
	m.since.charged(now, n)
	m.peak.Charged = max(m.peak.Charged, m.held)
	a.held += n
	a.since.charged(now, n)
	a.peak = max(a.peak, a.held)
}

// collect forces a collection without holding mu (the cleanups it lets run take mu), records the cycle it completed
// (forced) and ends the charges of the answers it found unreachable (sweep); the caller holds mu.
func (a *Answers) collect() {
	a.mu.Unlock()
	runtime.GC()
	a.mu.Lock()
	a.forced = gcCycles()
	a.sweep(a.forced)
}

// sweep ends the tied charges whose answers the collections up to cycle now found unreachable; the caller holds mu.
// A collection clears the weak pointer of every answer it finds unreachable before it returns (runtime.GC returns
// once it has), so what a sweep ends after a collection is exactly what that collection collected.
func (a *Answers) sweep(now uint64) {
	a.swept = now
	for t := range a.ties {
		if !t.alive() {
			a.untie(t)
		}
	}
}

// collectable reports whether a collection can make room for n more bytes to m as of cycle now: whether the charges
// it can end (those made since the last collection) take the unit within its share and every unit within the
// budget. The caller holds the ledger's mu.
func (m *Meter) collectable(now uint64, n int64) bool {
	return m.held-m.since.at(now)+n <= m.shareNow() && m.of.collectable(now, n)
}

// collectable reports whether a collection can take every unit's answers within the budget with n more bytes: the
// charges it can end are those made since the last collection and those of units closed. The caller holds mu.
func (a *Answers) collectable(now uint64, n int64) bool {
	can := max(a.since.at(now), a.ended)
	return can > 0 && a.held-can+n <= a.budget
}

// Release ends n bytes of the unit's charges (an answer collected).
func (m *Meter) Release(n int64) {
	a := m.of
	a.mu.Lock()
	defer a.mu.Unlock()
	m.release(n)
}

// release is Release; the caller holds the ledger's mu.
func (m *Meter) release(n int64) {
	a := m.of
	m.held -= n
	a.held -= n
	if m.closed {
		a.ended -= n
	}
	a.cond.Broadcast()
}

// tie is a charge tied to an answer's life (Tie).
type tie struct {
	alive   func() bool // false once the answer was found unreachable
	charged *atomic.Int64
	m       *Meter
	tab     bool // the charges are a shared tabulation's (TieTabulation)
}

// Tie ties the bytes charged counts, charged to m, to answer's life: they end when it is collected. The ledger ends
// them as soon as a collection has found the answer unreachable (sweep), whichever of the ledger and the runtime's
// cleanup comes first; the other ends nothing. The caller adds to charged only what m.Charge charged.
func Tie[T any](m *Meter, answer *T, charged *atomic.Int64) {
	tieTo(m, answer, charged, false)
}

// TieTabulation is Tie for a shared tabulation's charges (memgraph viewshare.go), which are the unit's tabulation
// bytes too while they last (Tabulated adds to them as they are charged; UnitPeak.Tabulations).
func TieTabulation[T any](m *Meter, tab *T, charged *atomic.Int64) {
	tieTo(m, tab, charged, true)
}

// Tabulated counts n bytes m was charged (Charge, ChargeNow) as its shared tabulations' (TieTabulation ends them).
func (m *Meter) Tabulated(n int64) {
	a := m.of
	a.mu.Lock()
	defer a.mu.Unlock()
	m.tabs += n
	m.peak.Tabulations = max(m.peak.Tabulations, m.tabs)
}

func tieTo[T any](m *Meter, answer *T, charged *atomic.Int64, tab bool) {
	wp := weak.Make(answer)
	t := &tie{alive: func() bool { return wp.Value() != nil }, charged: charged, m: m, tab: tab}
	a := m.of
	a.mu.Lock()
	a.ties[t] = struct{}{}
	a.mu.Unlock()
	runtime.AddCleanup(answer, func(t *tie) {
		a := t.m.of
		a.mu.Lock()
		defer a.mu.Unlock()
		if _, live := a.ties[t]; live { // not ended by a sweep already
			delete(a.ties, t)
			t.end()
		}
	}, t)
}

// untie ends t's charges unless they were ended already (by a sweep, or by the runtime's cleanup); the caller
// holds mu.
func (a *Answers) untie(t *tie) {
	if _, ok := a.ties[t]; !ok {
		return
	}
	delete(a.ties, t)
	t.end()
}

// end ends t's charges; the caller holds the ledger's mu.
func (t *tie) end() {
	n := t.charged.Load()
	if t.tab {
		t.m.tabs -= n
	}
	t.m.release(n)
}

type meterKey struct{}

// WithMeter is ctx carrying unit meter m: the reader charges the answers it writes under ctx to it.
func WithMeter(ctx context.Context, m *Meter) context.Context {
	return context.WithValue(ctx, meterKey{}, m)
}

// MeterOf is the meter ctx carries; nil when none (a read outside a metered run charges nothing).
func MeterOf(ctx context.Context) *Meter {
	m, _ := ctx.Value(meterKey{}).(*Meter)
	return m
}
