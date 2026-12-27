package run

import (
	"errors"
	"os"
	"path/filepath"
	"runtime"
	"runtime/pprof"
	"time"
)

// MemoryMeasure measures a publication unit's run on a held load: the most
// live heap the run adds over its load, read after a forced collection at each phase start (Phase) and at most every
// 2 s of charging (Grow), beside the most the run is charged at once as publication's ledger tallies it (Grow,
// Shrink: the unit's UseCharge). What capacity's per-item costs and the charges built from them are measured by;
// slow. With a profile directory it writes the heap profiles at the base (base.pprof) and at the most live
// (peak.pprof), each after its collection: go tool pprof -diff_base base.pprof peak.pprof shows what the run holds.
type MemoryMeasure struct {
	now      func() time.Time
	profiles string // "" none
	base     int64
	live     int64 // the most live over base
	lastRead time.Time
	held     int64 // charged now
	charged  int64 // the most charged at once
	err      error // the first profile write's failure
}

// NewMemoryMeasure starts a measurement over what is live now (Rebase). With profiles set it samples allocations
// every 64 KiB (finer than the default 512 KiB: a unit adds megabytes over a load of gigabytes) from here on.
func NewMemoryMeasure(now func() time.Time, profiles string) *MemoryMeasure {
	if profiles != "" {
		runtime.MemProfileRate = 64 << 10
	}
	m := &MemoryMeasure{now: now, profiles: profiles}
	m.Rebase()
	return m
}

// Rebase measures the run's heap over what is live now (its load, joined with the records it reads).
func (m *MemoryMeasure) Rebase() {
	runtime.GC()
	m.base, m.live = HeapLive(), 0
	m.lastRead = m.now()
	m.profile("base.pprof")
}

// Read reads the live heap after a collection (at most every 2 s unless forced).
func (m *MemoryMeasure) Read(force bool) {
	if !force && m.now().Sub(m.lastRead) < 2*time.Second {
		return
	}
	runtime.GC()
	m.lastRead = m.now()
	if l := HeapLive() - m.base; l > m.live {
		m.live = l
		m.profile("peak.pprof")
	}
}

// Phase is a Profile announcement: a phase starting reads the live heap.
func (m *MemoryMeasure) Phase(string) { m.Read(true) }

// Grow is the unit's charge growing by n (UseCharge's grow).
func (m *MemoryMeasure) Grow(n int64) error {
	m.held += n
	m.charged = max(m.charged, m.held)
	m.Read(false)
	return nil
}

// Shrink is the unit's charge returning n (UseCharge's shrink).
func (m *MemoryMeasure) Shrink(n int64) error {
	m.held -= n
	return nil
}

// Base is the live heap the run is measured over (its load), read after a collection.
func (m *MemoryMeasure) Base() int64 { return m.base }

// Charged is the most the run was charged at once.
func (m *MemoryMeasure) Charged() int64 { return m.charged }

// Live is the most live heap the run added over its base, read last as the caller ends (Read(true) with its record
// held).
func (m *MemoryMeasure) Live() int64 { return m.live }

// Err is the first heap profile that could not be written.
func (m *MemoryMeasure) Err() error { return m.err }

func (m *MemoryMeasure) profile(name string) {
	if m.profiles == "" || m.err != nil {
		return
	}
	f, err := os.Create(filepath.Join(m.profiles, name))
	if err != nil {
		m.err = err
		return
	}
	m.err = errors.Join(pprof.WriteHeapProfile(f), f.Close())
}
