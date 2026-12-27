package capacity

import (
	"fmt"
	"sync"
)

// Claim is what a process holds against its memory claim beyond its fan-outs' units: the generations it keeps. It is the one admission helper for holdings: a holder Charges the bytes it keeps on
// the heap and Releases them when it drops the holding. Nothing is refused: a holding that does not fit is
// spilled by its holder, and a holding larger than the whole budget is held anyway and reported over-claim.
type Claim struct {
	mu     sync.Mutex
	budget int64
	held   map[string]int64
}

// NewClaim is the holdings ledger of a process run with limits l: its budget is HeldMemory.
func NewClaim(l *Limits) *Claim {
	return &Claim{budget: l.Value(HeldMemory), held: map[string]int64{}}
}

// Budget is the bytes holdings may keep on the heap together.
func (c *Claim) Budget() int64 { return c.budget }

// Held is the bytes charged now.
func (c *Claim) Held() int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	var n int64
	for _, b := range c.held {
		n += b
	}
	return n
}

// Of is the bytes holding name is charged now: its placement and what it grew by since (0 when it is not charged).
func (c *Claim) Of(name string) int64 {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.held[name]
}

// Left is the bytes of the claim no holding and no store blob read onto the heap holds now (the claim is the budget
// with the smallest claim, which the budget leaves for the process's questions): what the process's questions may
// hold beside them.
func (c *Claim) Left() int64 {
	return max(c.budget+fixed[MinClaim].Value-c.Held()-HeapHeld(), 0)
}

// Placement is where a holding keeps its bytes: on the heap when they fit beside what is
// charged, else with its spillable arrays in a memory-mapped scratch file; a holding whose heap part is larger than
// the whole claim is held anyway and reported over-claim (§9.2), never refused.
type Placement struct {
	Spill     bool  // the arrays go to a mapped scratch file
	OverClaim bool  // the heap part alone exceeds the whole claim
	Charged   int64 // bytes charged to the claim: the heap part
}

// Place decides where holding name keeps heap bytes, of which arrays are spillable, and charges the heap part.
// A name placed twice, negative bytes, or arrays above heap are defects of the caller.
func (c *Claim) Place(name string, heap, arrays int64) (Placement, error) {
	if heap < 0 || arrays < 0 || arrays > heap {
		return Placement{}, fmt.Errorf("capacity: holding %s places %d heap bytes of which %d arrays", name, heap, arrays)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, dup := c.held[name]; dup {
		return Placement{}, fmt.Errorf("capacity: holding %s is already charged", name)
	}
	var held int64
	for _, b := range c.held {
		held += b
	}
	p := Placement{Charged: heap}
	if heap > c.budget-held-HeapHeld() { // store blobs read onto the heap hold claim bytes too (heap.go)
		p.Spill, p.Charged = true, heap-arrays
	}
	p.OverClaim = p.Charged > c.budget+fixed[MinClaim].Value
	c.held[name] = p.Charged
	return p, nil
}

// Grow adds n bytes to holding name's charge as it grows after its placement (a negative n returns them): what the
// holding keeps beside its placed bytes, a held graph's caches (memgraph life_charge.go). Nothing is refused, as
// Place refuses nothing; a name not charged gains nothing (its holding was released first).
func (c *Claim) Grow(name string, n int64) {
	c.mu.Lock()
	defer c.mu.Unlock()
	if b, ok := c.held[name]; ok {
		c.held[name] = b + n
	}
}

// Release ends holding name's charge; releasing a name not charged is a defect of the caller.
func (c *Claim) Release(name string) error {
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, ok := c.held[name]; !ok {
		return fmt.Errorf("capacity: holding %s is not charged", name)
	}
	delete(c.held, name)
	return nil
}

// RuntimeMemoryLimit is the soft memory limit a command gives the language runtime (runtime/debug.SetMemoryLimit)
// for a process run with the given claim: the claim itself. Only a command sets it: a process-global limit belongs to whoever owns the process, so the library entry points
// never set one. A worker embedding them runs other work in the same runtime: its admission pool sets the limit to
// its shared reservation plus the claims it holds (workadmission.RuntimeMemory), which is this claim's limit while
// a run's claim is the one held.
//
// What the claim bounds and what the limit adds. The claim is the process's budget. Admission bounds what is live
// against it: a step's running units hold their estimated costs within the step's budget (ResolveMemory,
// DiscoverMemory), and the generations held their charged bytes within HeldMemory. Nothing bounded what the
// collector leaves uncollected: at its default pace the runtime lets the heap grow to twice the live data, whatever
// the claim (measured: 36.8 GB resident at a 32 GiB claim, with 21.4 GB the largest heap sampled). The limit makes
// the runtime collect so that what it manages (heap, stacks, its own structures) stays within the claim.
//
// What is outside the limit, and why no share is taken off for it. Mapped store blobs and a spilled generation's
// arrays are file-backed: the kernel drops their pages under pressure, and admission does not charge them
// (Placement.Spill takes them off the claim). The C heap of syntax trees is charged inside its unit's cost
// (SyntaxTreeBytesPerSourceByte) but is no memory of the runtime's, and a unit's cost does not say which of its
// bytes are which; the tools a front end runs (clang, an interpreter) are other processes. So the limits state no
// non-heap share that could be taken off the claim, and none is invented here: while trees are held, the process
// may stand above its claim by the trees its running units hold, which their costs bound. The limit is soft: a
// process whose live data alone exceeds it is slowed by the collector (the runtime caps that at half the
// processors' time), never failed by it.
//
// A claim below the smallest supported one is a configuration error, as it is for a run's limits (Effective).
func RuntimeMemoryLimit(claim int64) (int64, error) {
	if claim < fixed[MinClaim].Value {
		return 0, fmt.Errorf("claim %d is below the smallest supported claim %d", claim, fixed[MinClaim].Value)
	}
	return claim, nil
}
