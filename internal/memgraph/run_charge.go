package memgraph

import (
	"reflect"

	"github.com/corbulo-ai/scrinia/internal/capacity"
)

// What a publication run holds beyond its tabulations and the graph's lifetime caches (its own tables: the functions
// it indexes, the call sites it reads, the portions it settles, the rows it buffers, the answers it holds) is charged
// to its unit as it is made (runCharge, UseCharge) and returned when the run drops it. Each table states its bytes
// from its shape: a slice by its capacity times its element's size, a map by capacity.MapBytes, each element's own variable
// part (a string, a slice it points to) by its length or capacity.

// heapBytes is capacity.HeapBytes of v, not following notHeld's pointers: what a held value points to that it
// shares with every run (a question's Desc, the held graph, a function's held facts).
func heapBytes(v any) int64 { return capacity.HeapBytes(v, notHeld) }

var notHeld = map[reflect.Type]bool{reflect.TypeFor[*Desc](): true, reflect.TypeFor[*Graph](): true, reflect.TypeFor[*fnInfo](): true}

// runCharge is what one run holds of its own (above), charged to the unit the graph's runs are charged to (UseCharge;
// none without one): set states what the run holds now, the difference grown or returned, and release returns all of
// it once the run has dropped it.
type runCharge struct {
	gr      *Graph
	charged int64
	pool    *chargePool // nil: grown from and returned to the unit directly
}

func (gr *Graph) newRunCharge() *runCharge { return &runCharge{gr: gr} }

// chargePool is charge a run has dropped and keeps for the tables it makes next (a run's later pass, its record),
// so the unit's charge moves from what was dropped to what is made with no return and grow between: a runCharge of
// the pool grows from it first, the unit only for the rest, and returns to it. close returns what is left to the unit.
type chargePool struct {
	gr *Graph
	n  int64
}

func (gr *Graph) newChargePool() *chargePool { return &chargePool{gr: gr} }

// charge is a runCharge growing from the pool first.
func (p *chargePool) charge() *runCharge { return &runCharge{gr: p.gr, pool: p} }

// dropShare puts what share sh was charged into the pool (the share is dropped: its tabulations are garbage).
func (p *chargePool) dropShare(sh *SubShare) {
	if m := sh.meter; m != nil {
		p.n += m.charged
		m.charged = 0
	}
}

// close returns what the pool holds to the unit.
func (p *chargePool) close() error {
	n := p.n
	p.n = 0
	if n == 0 || p.gr.charge.shrink == nil {
		return nil
	}
	return p.gr.charge.shrink(n)
}

// set charges what the run holds to n bytes. A nil charge charges nothing.
func (c *runCharge) set(n int64) error {
	if c == nil {
		return nil
	}
	n = max(n, 0)
	switch {
	case c.gr.charge.grow == nil:
	case n > c.charged:
		more := n - c.charged
		if c.pool != nil {
			took := min(more, c.pool.n)
			c.pool.n -= took
			more -= took
		}
		if more > 0 {
			if err := c.gr.charge.grow(more); err != nil {
				return err
			}
		}
	case n < c.charged && c.pool != nil:
		c.pool.n += c.charged - n
	case n < c.charged && c.gr.charge.shrink != nil:
		if err := c.gr.charge.shrink(c.charged - n); err != nil {
			return err
		}
	}
	c.charged = n
	return nil
}

// release returns everything charged.
func (c *runCharge) release() error {
	if c == nil {
		return nil
	}
	return c.set(0)
}
