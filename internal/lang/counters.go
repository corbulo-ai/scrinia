package lang

import "github.com/corbulo-ai/scrinia/internal/model"

// TranslateFailures is the call-class key under which a unit counts its failed translate sub-units, and the label
// of that coverage row of its publication record.
const TranslateFailures = "translate failures"

// Counters are the translation counters every language keeps per sub-unit and per unit, with its outputs, so a
// reused unit still reports them: the run report's Translate section and the coverage rows of the unit's
// publication record. A language keeps its own counters beside them and stores both in its own section layout.
type Counters struct {
	Ops        int64
	ByBasis    map[string]int64 // ops by basis
	Calls      map[string]int64 // call sites by resolution class; failed translate sub-units under TranslateFailures
	Opaque     map[string]int64 // not-modelled records by reason
	NotModeled map[string]int64 // not-modelled occurrences by construct row
	Rows       map[uint16]int64 // construct rows that fired
	Bodies     int64            // callable bodies translated
	MaxOps     int64            // ops of the largest callable
	Truncated  int64            // callables stored Absent at the MaxOpsPerCallable fuse (Fuse)
}

// NewCounters returns empty counters.
func NewCounters() Counters {
	return Counters{ByBasis: map[string]int64{}, Calls: map[string]int64{}, Opaque: map[string]int64{},
		NotModeled: map[string]int64{}, Rows: map[uint16]int64{}}
}

// Add adds o to c.
func (c *Counters) Add(o *Counters) {
	c.Ops += o.Ops
	c.Bodies += o.Bodies
	c.MaxOps = max(c.MaxOps, o.MaxOps)
	c.Truncated += o.Truncated
	AddCounts(c.ByBasis, o.ByBasis)
	AddCounts(c.Calls, o.Calls)
	AddCounts(c.Opaque, o.Opaque)
	AddCounts(c.NotModeled, o.NotModeled)
	AddCounts(c.Rows, o.Rows)
}

// CountBody adds a finished callable body: one body, its ops (and by basis), and its not-modelled records by reason.
func (c *Counters) CountBody(b *model.Body) {
	c.Bodies++
	c.Ops += int64(len(b.Ops.Kind))
	c.MaxOps = max(c.MaxOps, int64(len(b.Ops.Kind)))
	for _, p := range b.Ops.Prov {
		c.ByBasis[p.Basis.String()]++
	}
	for _, r := range b.Opaques.Reason {
		c.Opaque[r.String()]++
	}
}

// Coverage is the unit's coverage rows (label → count) as its publication record carries them (UnitParts.Publish
// keeps the non-zero ones).
func (c *Counters) Coverage() map[string]int64 {
	cov := map[string]int64{"callable bodies": c.Bodies, "ops": c.Ops, TranslateFailures: c.Calls[TranslateFailures],
		"truncated bodies": c.Truncated}
	for k, v := range c.Opaque {
		cov["not-modeled records: "+k] = v
	}
	return cov
}

// AddCounts adds every count of src to dst.
func AddCounts[K comparable](dst, src map[K]int64) {
	for k, v := range src {
		dst[k] += v
	}
}
