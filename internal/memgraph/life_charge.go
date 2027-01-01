package memgraph

import (
	"fmt"
	"reflect"
	"sync"
	"sync/atomic"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// The caches a held graph keeps for its life, made as its questions ask for them: the cell table (cellTab), the key
// writer rows (keyWriters), what each package variable holds (varHolds), each callable's caller sites and each call's bound callees (callers), each body's
// rooted objects (fnInfo.rooted), and the entry rows (entryRows). They are charged as they grow to whoever holds the graph — the publication unit
// running on it (UseCharge: run.Unit.Grow) or the holder's claim (Holder: capacity.Claim.Grow) — and returned when
// they are dropped: the caller memo when a join replaces the adjacency it was read from, the rest with the graph.
//
// A cache states its bytes as it adds an entry (lifeGrew); the charge follows at each question's charge points (run
// charge: every 1,024 expansions and at its end) and at its end (observed), so a cache is charged while the questions
// growing it run, not after.

// lifeCharge is the bytes the graph's lifetime caches hold (held) and what of them is charged where: to the running
// unit (unit, since its UseCharge) and to the holder's claim (claimed, through claim).
type lifeCharge struct {
	held atomic.Int64
	mu   sync.Mutex
	unit int64
	// claim grows the holder's charge of the graph by n bytes (a negative n returns them); nil when no holder holds it
	claim   func(n int64)
	claimed int64
}

// lifeGrew states that the lifetime caches grew by n bytes (negative: shrank).
func (gr *Graph) lifeGrew(n int64) { gr.life.held.Add(n) }

// LifeBytes is the bytes the graph's lifetime caches hold now (as their entries state them).
func (gr *Graph) LifeBytes() int64 { return gr.life.held.Load() }

// chargeLife charges what the lifetime caches hold beyond what is charged: to the running unit when one runs on the
// graph (UseCharge), else to the holder's claim. A unit's refused grow (past its step's budget) is the error.
func (gr *Graph) chargeLife() error {
	l := &gr.life
	want := l.held.Load()
	l.mu.Lock()
	defer l.mu.Unlock()
	if gr.charge.grow != nil {
		switch {
		case want > l.unit:
			if err := gr.charge.grow(want - l.unit); err != nil {
				return err
			}
		case want < l.unit && gr.charge.shrink != nil:
			if err := gr.charge.shrink(l.unit - want); err != nil {
				return err
			}
		}
		l.unit = want
		return nil
	}
	if l.claim != nil && want != l.claimed {
		l.claim(want - l.claimed)
		l.claimed = want
	}
	return nil
}

// useLifeUnit ends the running unit's charge of the lifetime caches, returning it (the unit no longer holds the graph),
// and starts the next unit's (nil grow: none): the next unit holds the graph with the caches it has, so its first
// charge is all of them. A return the unit refuses is a broken invariant: it returns exactly what it was charged here.
func (gr *Graph) useLifeUnit(next unitCharge) {
	l := &gr.life
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.unit > 0 && gr.charge.shrink != nil {
		if err := gr.charge.shrink(l.unit); err != nil {
			panic(fmt.Sprintf("memgraph: returning the lifetime caches' %d bytes to their unit: %v", l.unit, err))
		}
	}
	l.unit = 0
	gr.charge = next
}

// Per-entry bytes of the lifetime caches, measured: the live heap after a collection of n entries of each, made as
// the caches make them (a callable with one caller site, a call binding one callable, a key with one writer
// row), divided by n, on go1.25 amd64. A map's bytes per entry move with where its fill stands between two growths,
// so each constant is the most measured at n = 3,000, 5,600, 10⁴ and 10⁵: what a cache holds is charged, never less.
// The cell table has no constant: its map is charged as it grows, from its key's type (cellEntryBytes), and its keys
// slice by its capacity (cellOf). Each entry's own variable part (a cell's path, more sites, rows or bound
// callables) is added at its element size. TestHeldGraph_lifetimeCachesCharged holds the whole charge within
// requireChargeNearLive's band of the live heap the caches add.
const (
	callersEntryBytes0     = 57                       // a callable's caller sites: its at map entry and callersOf record, without its sites
	bindsEntryBytes0       = 368                      // a call's bound callees: its sites map entry, siteBinds record and its own small map
	bindsOwnerBytes        = 24                       // each callable a call binds: its list's allocation
	keyWritersEntryBytes   = 141                      // a key's writer rows: its sync.Map entry (read and dirty maps, boxed key and value)
	ownersEntryBytes       = keyWritersEntryBytes + 8 // a call target's writers of a key: as keyWritersEntryBytes, its key 8 bytes more
	dispatchAuxEntryBytes0 = 66                       // a callable's dispatched rows' aux bits: its aux map entry and slice header, without its nodes
	// each node of it: a dispatchAuxAt is 12 bytes, allocated in size classes of 16 bytes or less per element
	dispatchAuxAtBytes = 16
)

var (
	cellKeyBytes    = int64(reflect.TypeFor[cellKey]().Size())
	keyWriterBytes  = int64(reflect.TypeFor[keyWriter]().Size())
	callerSiteBytes = int64(reflect.TypeFor[callerSite]().Size())
	calleeBytes     = int64(reflect.TypeFor[callee]().Size())
	// an object or a write of a callable's carriedObjects: a map entry of a uint32 and a bool, with its control byte and
	// the map's spare room
	carriedEntryBytes = int64(16)
	sliceHeadBytes    = int64(reflect.TypeFor[[]bool]().Size())
	anchorBytes       = int64(reflect.TypeFor[anchor]().Size())
	// a package variable's entry is a key's writer rows' entry (one sync.Map, a uint32 key, a boxed value) with an
	// anchors for the slice
	varHoldsEntryBytes = keyWritersEntryBytes + int64(reflect.TypeFor[anchors]().Size()) - sliceHeadBytes
)

// cellEntryBytes is what the n-th cell k adds to the table's ids map: the map's growth by it, by its type
// (capacity.MapBytes), and the bytes of the key's strings (its keys slot: cellOf).
func cellEntryBytes(n int, k cellKey) int64 {
	slot := capacity.SlotOf[cellKey, uint32]()
	grew := capacity.MapBytes(n, slot) - capacity.MapBytes(n-1, slot)
	if n == 1 {
		grew = capacity.MapBytes(1, slot)
	}
	return grew + capacity.AllocBytes(int64(len(k.path))) + capacity.AllocBytes(int64(len(k.way))) + capacity.AllocBytes(int64(len(k.gone)))
}

// keyWritersBytes is one key node's writer rows held in keyWriters.
func keyWritersBytes(rows []keyWriter) int64 {
	return keyWritersEntryBytes + int64(cap(rows))*keyWriterBytes
}

// dispatchAuxEntryBytes is one callable's dispatched rows' aux bits held in the caller memo (dispatchAux).
func dispatchAuxEntryBytes(xs []dispatchAuxAt) int64 {
	return dispatchAuxEntryBytes0 + int64(cap(xs))*dispatchAuxAtBytes
}

// callersOfEntryBytes is one callable's caller sites held in the caller memo.
func callersOfEntryBytes(cs *callersOf) int64 {
	return callersEntryBytes0 + int64(cap(cs.sites))*callerSiteBytes
}

// siteBindsEntryBytes is one call's bound callees held in the caller memo.
func siteBindsEntryBytes(b *siteBinds) int64 {
	n := int64(bindsEntryBytes0)
	for _, l := range b.of {
		n += bindsOwnerBytes + int64(cap(l))*calleeBytes
	}
	return n
}
